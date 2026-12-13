"""
transcript.py — real-time conversation logging.

Saves every exchange to session_transcript.json immediately
so nothing is lost if the process crashes.
"""

import json
import threading
from datetime import datetime, timezone
from pathlib import Path
from dataclasses import dataclass, asdict
from typing import Literal


Speaker = Literal["User", "Friday"]


@dataclass
class Turn:
    timestamp: str
    speaker: Speaker
    text: str


class Transcript:
    def __init__(self, project_dir: Path):
        self._path = project_dir / "session_transcript.json"
        self._turns: list[Turn] = []
        self._lock = threading.Lock()

        # Load existing transcript if resuming a session
        if self._path.exists():
            try:
                data = json.loads(self._path.read_text())
                self._turns = [Turn(**t) for t in data]
            except Exception:
                pass

    def add(self, speaker: Speaker, text: str) -> None:
        """Append a turn and immediately persist to disk."""
        turn = Turn(
            timestamp=datetime.now(timezone.utc).isoformat(),
            speaker=speaker,
            text=text.strip(),
        )
        with self._lock:
            self._turns.append(turn)
            self._save()

    def all_turns(self) -> list[Turn]:
        with self._lock:
            return list(self._turns)

    def as_text(self) -> str:
        """Return a readable plain-text version of the conversation."""
        lines = []
        for t in self._turns:
            ts = t.timestamp[:19].replace("T", " ")
            lines.append(f"[{ts}] {t.speaker}: {t.text}")
        return "\n".join(lines)

    def as_context_messages(self) -> list[dict]:
        """
        Convert transcript to Groq API message format.
        Friday's turns become assistant messages; User's become user messages.
        """
        messages = []
        for t in self._turns:
            role = "assistant" if t.speaker == "Friday" else "user"
            messages.append({"role": role, "content": t.text})
        return messages

    def token_estimate(self) -> int:
        """Rough token estimate (1 token ≈ 4 chars)."""
        return sum(len(t.text) for t in self._turns) // 4

    def _save(self) -> None:
        data = [asdict(t) for t in self._turns]
        self._path.write_text(json.dumps(data, indent=2, ensure_ascii=False))

    def __len__(self) -> int:
        return len(self._turns)
