import os
from pathlib import Path
from dotenv import load_dotenv

# Load .env from the project root
load_dotenv(Path(__file__).parent.parent / ".env")

GROQ_API_KEY      = os.getenv("GROQ_API_KEY", "")
PROJECTS_DIR      = Path(os.getenv("PROJECTS_DIR", "./projects")).resolve()
WHISPER_MODEL     = "whisper-large-v3-turbo"

# Reasoning LLM: local Gemma via LM Studio / llama.cpp. Whisper transcription
# above still uses Groq's cloud API — LM Studio doesn't do speech-to-text.
GEMMA_BASE_URL    = os.getenv("GEMMA_BASE_URL", "http://localhost:1234/v1")
GEMMA_API_KEY     = os.getenv("GEMMA_API_KEY", "lm-studio")
GEMMA_MODEL       = os.getenv("GEMMA_MODEL", "google/gemma-4-e4b")

# Audio settings
SAMPLE_RATE       = 16_000   # Hz — Whisper works best at 16kHz
CHANNELS          = 1
CHUNK_DURATION    = 0.1      # seconds per audio chunk
SILENCE_THRESHOLD = 0.015    # RMS below this = silence
SILENCE_SECONDS   = 1.5      # how long silence before we stop recording
MAX_RECORD_SEC    = 60       # hard cap per utterance

# LLM context — conservative default for a local model's context window.
# Raise this if your LM Studio server is configured with a larger context.
MAX_CONTEXT_TOKENS  = 8_000     # summarise older turns when history exceeds this
SUMMARIZE_THRESHOLD = 6_000

# Retry settings (network hiccups against the local LM Studio server)
MAX_RETRIES    = 4
RETRY_WAIT_MIN = 2   # seconds
RETRY_WAIT_MAX = 30

if not GROQ_API_KEY:
    raise EnvironmentError(
        "GROQ_API_KEY is not set. Copy .env.example to .env and add your key."
    )

PROJECTS_DIR.mkdir(parents=True, exist_ok=True)
