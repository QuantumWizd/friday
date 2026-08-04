"""
voice_input.py — microphone capture + Groq Whisper transcription.

Records until the user stops speaking (silence detection), then
sends the audio to Groq's Whisper API for transcription.
"""

import io
import time
import tempfile
import numpy as np
import sounddevice as sd
from scipy.io import wavfile
from groq import Groq
from tenacity import retry, stop_after_attempt, wait_exponential, retry_if_exception_type

from .config import (
    GROQ_API_KEY, WHISPER_MODEL,
    SAMPLE_RATE, CHANNELS, CHUNK_DURATION,
    SILENCE_THRESHOLD, SILENCE_SECONDS, MAX_RECORD_SEC,
    MAX_RETRIES, RETRY_WAIT_MIN, RETRY_WAIT_MAX,
)

_client = Groq(api_key=GROQ_API_KEY)


def record_until_silence(status_callback=None) -> np.ndarray | None:
    """
    Record from the microphone until SILENCE_SECONDS of silence is detected
    or MAX_RECORD_SEC is reached.

    Returns a float32 numpy array (16kHz mono) or None if no speech detected.
    """
    chunk_samples = int(SAMPLE_RATE * CHUNK_DURATION)
    silence_chunks = int(SILENCE_SECONDS / CHUNK_DURATION)
    max_chunks = int(MAX_RECORD_SEC / CHUNK_DURATION)

    frames: list[np.ndarray] = []
    silent_count = 0
    speech_started = False

    with sd.InputStream(
        samplerate=SAMPLE_RATE,
        channels=CHANNELS,
        dtype="float32",
        blocksize=chunk_samples,
    ) as stream:
        for _ in range(max_chunks):
            chunk, _ = stream.read(chunk_samples)
            chunk = chunk.flatten()
            rms = float(np.sqrt(np.mean(chunk ** 2)))

            if rms > SILENCE_THRESHOLD:
                speech_started = True
                silent_count = 0
                frames.append(chunk)
                if status_callback:
                    status_callback("listening")
            elif speech_started:
                frames.append(chunk)
                silent_count += 1
                if silent_count >= silence_chunks:
                    break
            # Before speech starts: keep a 0.3s rolling pre-buffer
            else:
                frames = frames[-(int(0.3 / CHUNK_DURATION)):]
                frames.append(chunk)

    if not speech_started or len(frames) < 3:
        return None

    return np.concatenate(frames)


@retry(
    stop=stop_after_attempt(MAX_RETRIES),
    wait=wait_exponential(min=RETRY_WAIT_MIN, max=RETRY_WAIT_MAX),
    retry=retry_if_exception_type(Exception),
    reraise=True,
)
def transcribe(audio: np.ndarray) -> str:
    """
    Send audio to Groq Whisper and return the transcript text.
    """
    # Convert float32 → int16 PCM for WAV encoding
    pcm = (audio * 32767).astype(np.int16)

    buf = io.BytesIO()
    wavfile.write(buf, SAMPLE_RATE, pcm)
    buf.seek(0)
    buf.name = "audio.wav"   # groq SDK reads the .name attribute

    result = _client.audio.transcriptions.create(
        model=WHISPER_MODEL,
        file=buf,
        response_format="text",
        language="en",
    )
    text = str(result).strip()

    # Filter out Whisper hallucinations on silence
    PHANTOM = {"thank you", "thanks", "bye", "goodbye", "you", "."}
    if text.lower().replace(".", "").strip() in PHANTOM:
        return ""
    return text


def listen_and_transcribe(status_callback=None) -> str:
    """
    High-level function: record → transcribe → return text.
    Returns empty string if no speech or transcription fails.
    """
    audio = record_until_silence(status_callback)
    if audio is None:
        return ""
    try:
        return transcribe(audio)
    except Exception as e:
        print(f"[STT error] {e}")
        return ""
