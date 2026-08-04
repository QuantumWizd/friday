#!/usr/bin/env python3
"""
Friday Project Planner — main entry point.

Usage:
    python main.py

Wake phrase:  "Friday, planning mode for [Project Name]"
End phrase:   "Friday, conclude and generate BRD"
"""

import re
import sys
import time
import logging
import threading
from pathlib import Path

from rich.console import Console
from rich.panel import Panel
from rich.text import Text

from modules.config import PROJECTS_DIR
from modules.voice_input import listen_and_transcribe
from modules.voice_output import speak, stop
from modules.transcript import Transcript
from modules.planner_agent import PlannerAgent
from modules.brd_generator import BRDGenerator

logging.basicConfig(
    level=logging.WARNING,
    format="%(asctime)s [%(levelname)s] %(name)s — %(message)s",
)
console = Console()


# ─── State machine ───────────────────────────────────────────────────────────

class State:
    IDLE     = "idle"       # waiting for wake phrase
    PLANNING = "planning"   # active conversation
    CLOSING  = "closing"    # generating BRD, shutting down


# ─── Wake phrase detection ───────────────────────────────────────────────────

WAKE_PATTERN = re.compile(
    r"friday[,.]?\s+planning\s+mode\s+(?:for\s+)?(.+)",
    re.IGNORECASE,
)

CONCLUDE_PATTERNS = [
    r"friday[,.]?\s+conclude",
    r"friday[,.]?\s+generate\s+brd",
    r"friday[,.]?\s+finish\s+planning",
    r"friday[,.]?\s+create\s+(?:the\s+)?brd",
    r"friday[,.]?\s+we('re|\s+are)\s+done",
    r"generate\s+brd",
    r"conclude\s+and\s+generate",
]

def is_wake_phrase(text: str) -> tuple[bool, str]:
    """Returns (matched, project_name)."""
    m = WAKE_PATTERN.search(text)
    if m:
        name = m.group(1).strip().strip(".,!?")
        name = re.sub(r"\s+", "_", name)  # spaces → underscores for folder name
        return True, name
    return False, ""

def is_conclude_phrase(text: str) -> bool:
    for pattern in CONCLUDE_PATTERNS:
        if re.search(pattern, text, re.IGNORECASE):
            return True
    return False


# ─── Project folder ──────────────────────────────────────────────────────────

def get_project_dir(name: str) -> Path:
    safe_name = re.sub(r"[^\w\-]", "_", name)
    d = PROJECTS_DIR / safe_name
    d.mkdir(parents=True, exist_ok=True)
    return d


# ─── Main loop ───────────────────────────────────────────────────────────────

def run() -> None:
    state = State.IDLE
    transcript: Transcript | None = None
    agent: PlannerAgent | None = None
    brd_gen: BRDGenerator | None = None
    project_name: str = ""

    console.print(Panel.fit(
        "[bold purple]F R I D A Y[/]  [dim]Project Planner[/]\n"
        "[dim]Say:[/] [bold]'Friday, planning mode for [Project Name]'[/] [dim]to start[/]",
        border_style="purple",
    ))
    console.print()

    speak("Hello! I'm Friday, your project planning assistant. "
          "Say 'Friday, planning mode for' followed by your project name to begin.")

    while True:
        try:
            if state == State.IDLE:
                _idle_listen(state_ref := [state])
                # state_ref may be mutated inside — check result below
                text = listen_and_transcribe(_status_print)
                if not text:
                    continue

                console.print(f"[dim]Heard:[/] {text}")

                matched, name = is_wake_phrase(text)
                if matched:
                    project_name = name
                    project_dir  = get_project_dir(name)
                    transcript   = Transcript(project_dir)
                    agent        = PlannerAgent(name, transcript)
                    brd_gen      = BRDGenerator(project_dir)
                    state        = State.PLANNING

                    display_name = name.replace("_", " ").title()
                    console.print(Panel(
                        f"[bold green]Planning session started[/]\n"
                        f"Project: [bold]{display_name}[/]\n"
                        f"Folder:  [dim]{project_dir}[/]",
                        border_style="green",
                    ))

                    greeting = (
                        f"Great! Let's plan the {display_name} project. "
                        f"To start, could you give me a brief description of what this project aims to achieve?"
                    )
                    transcript.add("Friday", greeting)
                    console.print(f"[bold green]Friday:[/] {greeting}")
                    speak(greeting) 

            elif state == State.PLANNING:
                text = listen_and_transcribe(_status_print)
                if not text:
                    continue

                console.print(f"[bold cyan]You:[/] {text}")
                transcript.add("User", text)

                if is_conclude_phrase(text):
                    state = State.CLOSING
                    msg = ("Understood! I have everything I need. "
                           "Give me a moment to analyse our conversation and generate your BRD.")
                    transcript.add("Friday", msg)
                    console.print(f"[bold green]Friday:[/] {msg}")
                    speak(msg)
                    continue

                # Normal planning exchange
                console.print("[dim]Friday is thinking…[/]", end="\r")
                reply = agent.respond(text)

                transcript.add("Friday", reply)
                console.print(f"[bold green]Friday:[/] {reply}")
                speak(reply)

            elif state == State.CLOSING:
                doc_path = brd_gen.generate(transcript, project_name)

                done_msg = (
                    f"Your BRD is ready! I've saved it as {doc_path.name} "
                    f"in the {project_name.replace('_', ' ')} project folder. "
                    f"The document includes all functional and non-functional requirements, "
                    f"stakeholders, objectives, and success criteria we discussed."
                )
                transcript.add("Friday", done_msg)
                console.print()
                console.print(Panel(
                    f"[bold green]✓ BRD Generated[/]\n"
                    f"[bold]{doc_path}[/]",
                    border_style="green",
                ))
                speak(done_msg)

                # Ask if they want to start another session
                speak("Would you like to start another planning session, or shall I exit?")
                text = listen_and_transcribe()
                if text and re.search(r"\b(another|new|yes|sure)\b", text, re.I):
                    state = State.IDLE
                    speak("Ready for a new session. Say 'Friday, planning mode for' followed by the project name.")
                else:
                    speak("Goodbye! Your project documentation is saved and ready.")
                    console.print("[bold]Session complete. Goodbye![/]")
                    sys.exit(0)

        except KeyboardInterrupt:
            console.print("\n[yellow]Session interrupted by user.[/]")
            if transcript and len(transcript) > 0:
                console.print(f"[dim]Transcript saved to {transcript._path}[/]")
            speak("Session interrupted. Your transcript has been saved.")
            sys.exit(0)

        except Exception as e:
            console.print(f"[red]Error:[/] {e}")
            logging.exception("Unexpected error in main loop")
            time.sleep(1)


def _idle_listen(state_ref):
    """No-op used as a placeholder — idle state just calls listen_and_transcribe."""
    pass


def _status_print(status: str) -> None:
    if status == "listening":
        console.print("[dim]● recording…[/]", end="\r")


if __name__ == "__main__":
    run()
