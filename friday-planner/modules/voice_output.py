"""
voice_output.py — Text-to-speech using macOS say command (primary)
with pyttsx3 as fallback for non-Mac systems.
"""

import subprocess
import sys
import threading

# Try to import pyttsx3 for fallback
_pyttsx3_engine = None
try:
    import pyttsx3
    _pyttsx3_engine = pyttsx3.init()
    _pyttsx3_engine.setProperty("rate", 175)
    _pyttsx3_engine.setProperty("volume", 0.95)
except Exception:
    pass

_speak_lock = threading.Lock()
_current_proc: subprocess.Popen | None = None


def speak(text: str, voice: str = "Samantha") -> None:
    """
    Speak text aloud.  Uses macOS `say` on Mac, pyttsx3 elsewhere.
    Thread-safe: waits for any previous speech to finish.
    """
    if not text.strip():
        return

    # Strip markdown that would sound bad when spoken
    text = _strip_markdown(text)

    with _speak_lock:
        _speak(text, voice)


def stop() -> None:
    """Stop any currently playing speech immediately."""
    global _current_proc
    if _current_proc and _current_proc.poll() is None:
        _current_proc.terminate()
        _current_proc = None


def _speak(text: str, voice: str) -> None:
    global _current_proc

    if sys.platform == "darwin":
        # macOS say — excellent quality, built-in, zero cost
        try:
            _current_proc = subprocess.Popen(
                ["say", "-v", voice, text],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
            )
            _current_proc.wait()
            return
        except FileNotFoundError:
            pass  # fall through to pyttsx3

    # pyttsx3 fallback (Windows / Linux)
    if _pyttsx3_engine:
        try:
            _pyttsx3_engine.say(text)
            _pyttsx3_engine.runAndWait()
            return
        except Exception as e:
            print(f"[TTS error] {e}")

    # Last resort: just print
    print(f"[Friday] {text}")


def _strip_markdown(text: str) -> str:
    import re
    text = re.sub(r"\*\*(.+?)\*\*", r"\1", text)
    text = re.sub(r"\*(.+?)\*", r"\1", text)
    text = re.sub(r"^#{1,6}\s+", "", text, flags=re.MULTILINE)
    text = re.sub(r"`{1,3}[^`]*`{1,3}", "", text)
    text = re.sub(r"\[([^\]]+)\]\([^\)]+\)", r"\1", text)
    text = re.sub(r"^\s*[-*+]\s+", "", text, flags=re.MULTILINE)
    text = re.sub(r"^\s*\d+\.\s+", "", text, flags=re.MULTILINE)
    return text.strip()
