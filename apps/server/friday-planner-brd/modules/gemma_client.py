"""
gemma_client.py — shared OpenAI-compatible client for the local Gemma model
(via LM Studio / llama.cpp), used for both the planning conversation and BRD
extraction. Whisper transcription still goes through Groq's cloud API
separately (see voice_input.py) — LM Studio doesn't do speech-to-text.
"""

from openai import OpenAI

from .config import GEMMA_BASE_URL, GEMMA_API_KEY


def get_gemma_client() -> OpenAI:
    return OpenAI(base_url=GEMMA_BASE_URL, api_key=GEMMA_API_KEY)


def extract_content(response) -> str:
    """
    Returns the assistant's reply text from a chat completion response.
    Gemma is a "thinking" model that sometimes leaves `content` empty and
    puts the real answer in `reasoning_content` instead — fall back to that.
    """
    message = response.choices[0].message
    content = (message.content or "").strip()
    if content:
        return content

    reasoning = getattr(message, "reasoning_content", None)
    if reasoning is None and message.model_extra:
        reasoning = message.model_extra.get("reasoning_content")
    return (reasoning or "").strip()
