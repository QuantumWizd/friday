"""
brd_generator.py — generates a professional Word BRD from the conversation transcript.

Steps:
1. Send the full transcript to the LLM and ask it to produce structured BRD JSON.
2. Parse the JSON into Python objects.
3. Use python-docx to build a properly formatted .docx file.
4. Auto-version: BRD_v1.docx, BRD_v2.docx, etc.
"""

import json
import logging
from datetime import date
from pathlib import Path

from docx import Document
from docx.shared import Pt, RGBColor, Inches
from docx.enum.text import WD_ALIGN_PARAGRAPH
from docx.enum.style import WD_STYLE_TYPE
from tenacity import retry, stop_after_attempt, wait_exponential

from .config import GEMMA_MODEL, MAX_RETRIES, RETRY_WAIT_MIN, RETRY_WAIT_MAX
from .gemma_client import get_gemma_client, extract_content
from .transcript import Transcript

log = logging.getLogger(__name__)

BRD_EXTRACTION_PROMPT = """\
You are a business analyst. Based on the following project planning conversation, \
produce a comprehensive Business Requirements Document in JSON format.

Conversation:
{conversation}

Return ONLY valid JSON (no markdown fences, no explanation) with this exact structure:
{{
  "project_name": "string",
  "version": "1.0",
  "prepared_by": "Friday AI",
  "date": "{today}",
  "executive_summary": "2-3 paragraph overview of the project",
  "objectives": ["objective 1", "objective 2", ...],
  "stakeholders": [
    {{"role": "string", "name_or_group": "string", "responsibility": "string"}}
  ],
  "functional_requirements": [
    {{"id": "FR-001", "title": "string", "description": "string", "priority": "High|Medium|Low"}}
  ],
  "non_functional_requirements": [
    {{"id": "NFR-001", "category": "Performance|Security|Scalability|Usability|etc", "description": "string"}}
  ],
  "constraints": ["constraint 1", "constraint 2", ...],
  "assumptions": ["assumption 1", "assumption 2", ...],
  "success_criteria": ["criterion 1", "criterion 2", ...],
  "out_of_scope": ["item 1", "item 2", ...]
}}

Be thorough — infer reasonable details from context where the user did not explicitly state them.
"""


class BRDGenerator:
    def __init__(self, project_dir: Path):
        self._project_dir = project_dir
        self._client = get_gemma_client()

    def generate(self, transcript: Transcript, project_name: str) -> Path:
        """
        Generate a BRD Word document from the transcript.
        Returns the path to the saved .docx file.
        """
        print("\n[Friday] Analysing conversation and generating BRD…")

        # 1. Extract structured BRD data via LLM
        brd_data = _normalize_brd(self._extract_brd(transcript, project_name))

        # 2. Build Word document
        doc_path = self._next_version_path()
        self._build_docx(brd_data, doc_path)

        # 3. Save raw JSON alongside the docx
        json_path = doc_path.with_suffix(".json")
        json_path.write_text(json.dumps(brd_data, indent=2, ensure_ascii=False))

        return doc_path

    @retry(
        stop=stop_after_attempt(MAX_RETRIES),
        wait=wait_exponential(min=RETRY_WAIT_MIN, max=RETRY_WAIT_MAX),
        reraise=True,
    )
    def _extract_brd(self, transcript: Transcript, project_name: str) -> dict:
        prompt = BRD_EXTRACTION_PROMPT.format(
            conversation=transcript.as_text(),
            today=date.today().isoformat(),
        )
        extra = {}
        if "gpt-oss" in GEMMA_MODEL:
            # Reasoning model: keep thinking short so the JSON fits, and ask
            # Groq for JSON mode.
            extra = {"extra_body": {"reasoning_effort": "low"}, "response_format": {"type": "json_object"}}
        response = self._client.chat.completions.create(
            model=GEMMA_MODEL,
            messages=[
                {"role": "system", "content": "You are a precise business analyst. Output only valid JSON."},
                {"role": "user", "content": prompt},
            ],
            temperature=0.2,
            max_tokens=8192,
            **extra,
        )
        raw = extract_content(response)

        # Strip any accidental markdown fences
        if raw.startswith("```"):
            raw = raw.split("\n", 1)[1]
            raw = raw.rsplit("```", 1)[0]

        try:
            return json.loads(raw)
        except json.JSONDecodeError:
            log.warning("JSON parse failed, retrying…")
            raise ValueError(f"LLM returned invalid JSON: {raw[:200]}")

    def _next_version_path(self) -> Path:
        v = 1
        while (self._project_dir / f"BRD_v{v}.docx").exists():
            v += 1
        return self._project_dir / f"BRD_v{v}.docx"

    def _build_docx(self, data: dict, path: Path) -> None:
        doc = Document()
        self._setup_styles(doc)

        # ── Cover Page ──────────────────────────────────────────────
        _add_cover(doc, data)

        # ── Table of Contents placeholder ───────────────────────────
        doc.add_page_break()
        h = doc.add_heading("Table of Contents", level=1)
        doc.add_paragraph(
            "1. Executive Summary\n"
            "2. Project Objectives\n"
            "3. Stakeholders\n"
            "4. Functional Requirements\n"
            "5. Non-Functional Requirements\n"
            "6. Constraints & Assumptions\n"
            "7. Success Criteria\n"
            "8. Out of Scope"
        )

        doc.add_page_break()

        # ── 1. Executive Summary ─────────────────────────────────────
        doc.add_heading("1. Executive Summary", level=1)
        doc.add_paragraph(data.get("executive_summary", ""))

        # ── 2. Objectives ─────────────────────────────────────────────
        doc.add_heading("2. Project Objectives", level=1)
        for obj in data.get("objectives", []):
            p = doc.add_paragraph(style="List Bullet")
            p.add_run(obj)

        # ── 3. Stakeholders ───────────────────────────────────────────
        doc.add_heading("3. Stakeholders", level=1)
        stakeholders = data.get("stakeholders", [])
        if stakeholders:
            tbl = doc.add_table(rows=1, cols=3)
            tbl.style = "Table Grid"
            hdr = tbl.rows[0].cells
            hdr[0].text, hdr[1].text, hdr[2].text = "Role", "Name / Group", "Responsibility"
            _bold_row(tbl.rows[0])
            for s in stakeholders:
                row = tbl.add_row().cells
                row[0].text = s.get("role", "")
                row[1].text = s.get("name_or_group", "")
                row[2].text = s.get("responsibility", "")

        # ── 4. Functional Requirements ───────────────────────────────
        doc.add_heading("4. Functional Requirements", level=1)
        frs = data.get("functional_requirements", [])
        if frs:
            tbl = doc.add_table(rows=1, cols=4)
            tbl.style = "Table Grid"
            tbl.columns[0].width = Inches(0.8)
            tbl.columns[1].width = Inches(1.8)
            tbl.columns[2].width = Inches(3.4)
            tbl.columns[3].width = Inches(0.8)
            hdr = tbl.rows[0].cells
            hdr[0].text, hdr[1].text, hdr[2].text, hdr[3].text = "ID", "Title", "Description", "Priority"
            _bold_row(tbl.rows[0])
            for fr in frs:
                row = tbl.add_row().cells
                row[0].text = fr.get("id", "")
                row[1].text = fr.get("title", "")
                row[2].text = fr.get("description", "")
                p_cell = row[3]
                p_cell.text = fr.get("priority", "Medium")
                # Colour priority cell
                priority = fr.get("priority", "")
                if priority == "High":
                    _set_cell_bg(p_cell, "FF4444")
                elif priority == "Low":
                    _set_cell_bg(p_cell, "44AA44")

        # ── 5. Non-Functional Requirements ───────────────────────────
        doc.add_heading("5. Non-Functional Requirements", level=1)
        nfrs = data.get("non_functional_requirements", [])
        if nfrs:
            tbl = doc.add_table(rows=1, cols=3)
            tbl.style = "Table Grid"
            hdr = tbl.rows[0].cells
            hdr[0].text, hdr[1].text, hdr[2].text = "ID", "Category", "Description"
            _bold_row(tbl.rows[0])
            for nfr in nfrs:
                row = tbl.add_row().cells
                row[0].text = nfr.get("id", "")
                row[1].text = nfr.get("category", "")
                row[2].text = nfr.get("description", "")

        # ── 6. Constraints & Assumptions ──────────────────────────────
        doc.add_heading("6. Constraints & Assumptions", level=1)
        doc.add_heading("Constraints", level=2)
        for c in data.get("constraints", []):
            doc.add_paragraph(c, style="List Bullet")
        doc.add_heading("Assumptions", level=2)
        for a in data.get("assumptions", []):
            doc.add_paragraph(a, style="List Bullet")

        # ── 7. Success Criteria ───────────────────────────────────────
        doc.add_heading("7. Success Criteria", level=1)
        for sc in data.get("success_criteria", []):
            doc.add_paragraph(sc, style="List Bullet")

        # ── 8. Out of Scope ───────────────────────────────────────────
        doc.add_heading("8. Out of Scope", level=1)
        for oos in data.get("out_of_scope", []):
            doc.add_paragraph(oos, style="List Bullet")

        # Footer note
        doc.add_paragraph()
        footer_p = doc.add_paragraph()
        footer_p.alignment = WD_ALIGN_PARAGRAPH.CENTER
        run = footer_p.add_run(f"Generated by Friday AI · {data.get('date', '')} · Version {data.get('version', '1.0')}")
        run.font.size = Pt(9)
        run.font.color.rgb = RGBColor(0x80, 0x80, 0x80)

        doc.save(path)

    def _setup_styles(self, doc: Document) -> None:
        # Set default font
        style = doc.styles["Normal"]
        style.font.name = "Calibri"
        style.font.size = Pt(11)

        # Heading 1
        h1 = doc.styles["Heading 1"]
        h1.font.name = "Calibri"
        h1.font.size = Pt(16)
        h1.font.bold = True
        h1.font.color.rgb = RGBColor(0x1F, 0x49, 0x7D)

        # Heading 2
        h2 = doc.styles["Heading 2"]
        h2.font.name = "Calibri"
        h2.font.size = Pt(13)
        h2.font.bold = True
        h2.font.color.rgb = RGBColor(0x2E, 0x74, 0xB5)


def _txt(v) -> str:
    """Any JSON value -> display text (models sometimes return lists/dicts where a string is expected)."""
    if v is None:
        return ""
    if isinstance(v, (list, tuple)):
        return "; ".join(_txt(x) for x in v)
    if isinstance(v, dict):
        return "; ".join(f"{k}: {_txt(x)}" for k, x in v.items())
    return str(v)


def _rows(items, prefix: str, text_key: str, defaults: dict) -> list:
    """Coerce a list the model may have returned as plain strings into a list of dicts."""
    if isinstance(items, (str, dict)):
        items = [items]
    out = []
    for i, it in enumerate(items or [], 1):
        if isinstance(it, dict):
            d = {k: _txt(v) for k, v in it.items()}
        else:
            d = {text_key: _txt(it)}
        d.setdefault("id", f"{prefix}-{i:02d}")
        for k, v in defaults.items():
            d.setdefault(k, v)
        out.append(d)
    return out


def _normalize_brd(data) -> dict:
    """Make the extracted JSON safe for _build_docx whatever shape the model used."""
    if not isinstance(data, dict):
        data = {}
    for k in ("objectives", "constraints", "assumptions", "success_criteria", "out_of_scope"):
        v = data.get(k, [])
        if isinstance(v, (str, dict)):
            v = [v]
        data[k] = [_txt(x) for x in (v or [])]
    for k in ("executive_summary", "project_name", "version", "date", "prepared_by"):
        if k in data:
            data[k] = _txt(data[k])
    data["stakeholders"] = _rows(data.get("stakeholders"), "SH", "name_or_group", {"role": "", "responsibility": ""})
    data["functional_requirements"] = _rows(data.get("functional_requirements"), "FR", "description", {"title": "", "priority": "Medium"})
    data["non_functional_requirements"] = _rows(data.get("non_functional_requirements"), "NFR", "description", {"category": ""})
    return data


def _add_cover(doc: Document, data: dict) -> None:
    doc.add_paragraph()
    doc.add_paragraph()
    title_p = doc.add_paragraph()
    title_p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    run = title_p.add_run("BUSINESS REQUIREMENTS DOCUMENT")
    run.font.size = Pt(24)
    run.font.bold = True
    run.font.color.rgb = RGBColor(0x1F, 0x49, 0x7D)

    doc.add_paragraph()
    proj_p = doc.add_paragraph()
    proj_p.alignment = WD_ALIGN_PARAGRAPH.CENTER
    proj_run = proj_p.add_run(data.get("project_name", ""))
    proj_run.font.size = Pt(18)
    proj_run.font.color.rgb = RGBColor(0x2E, 0x74, 0xB5)

    doc.add_paragraph()
    meta_lines = [
        f"Version: {data.get('version', '1.0')}",
        f"Date: {data.get('date', '')}",
        f"Prepared by: {data.get('prepared_by', 'Friday AI')}",
    ]
    for line in meta_lines:
        p = doc.add_paragraph()
        p.alignment = WD_ALIGN_PARAGRAPH.CENTER
        p.add_run(line).font.size = Pt(12)


def _bold_row(row) -> None:
    for cell in row.cells:
        for para in cell.paragraphs:
            for run in para.runs:
                run.bold = True


def _set_cell_bg(cell, hex_color: str) -> None:
    from docx.oxml.ns import qn
    from docx.oxml import OxmlElement
    tc = cell._tc
    tcPr = tc.get_or_add_tcPr()
    shd = OxmlElement("w:shd")
    shd.set(qn("w:val"), "clear")
    shd.set(qn("w:color"), "auto")
    shd.set(qn("w:fill"), hex_color)
    tcPr.append(shd)
