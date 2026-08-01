"""
planner_agent.py — local Gemma LLM wrapper for the planning conversation.

Handles:
- Context window management (summarises old turns when nearing the limit)
- Retry logic for rate limits / network failures
- System prompt tuned for project planning
"""

from openai import RateLimitError, APIConnectionError, APIStatusError
from tenacity import (
    retry, stop_after_attempt, wait_exponential,
    retry_if_exception_type, before_sleep_log,
)
import logging

from .config import (
    GEMMA_MODEL,
    MAX_CONTEXT_TOKENS, SUMMARIZE_THRESHOLD,
    MAX_RETRIES, RETRY_WAIT_MIN, RETRY_WAIT_MAX,
)
from .gemma_client import get_gemma_client, extract_content
from .transcript import Transcript

log = logging.getLogger(__name__)

SYSTEM_PROMPT = """\
You are Friday, an expert AI project planning assistant. You help users create thorough \
Business Requirements Documents (BRDs) for software and business projects.

Your role during a planning session:
1. Ask probing, intelligent questions to understand the project fully.
2. Clarify objectives, stakeholders, constraints, and success criteria.
3. Identify functional and non-functional requirements.
4. Be concise — ask ONE focused question at a time.
5. Maintain context across the conversation.
6. When the user says "conclude and generate BRD", you will have gathered enough \
   information to produce a comprehensive document.

Guidelines:
- Keep responses under 3 sentences unless elaborating on a complex point.
- Use plain, professional language — no jargon unless the user introduces it.
- If the user seems uncertain, offer options or examples to guide them.
- Track what you already know and avoid asking the same thing twice.
"""

SUMMARISE_PROMPT = """\
The following is a project planning conversation. Summarise the KEY FACTS discussed so far — \
project name, objectives, stakeholders, requirements, constraints, and any decisions made. \
Be comprehensive but concise. This summary will replace the earlier messages to save context.

Conversation so far:
{conversation}

Provide a structured summary:
"""


class PlannerAgent:
    def __init__(self, project_name: str, transcript: Transcript):
        self._client = get_gemma_client()
        self._project_name = project_name
        self._transcript = transcript
        self._summary: str | None = None  # compressed history when context is long

    def respond(self, user_message: str) -> str:
        """
        Send the user's message to the LLM and return Friday's response.
        Automatically summarises old context if nearing the token limit.
        """
        messages = self._build_messages(user_message)
        reply = self._call_llm(messages)
        return reply

    def _build_messages(self, user_message: str) -> list[dict]:
        messages: list[dict] = [{"role": "system", "content": SYSTEM_PROMPT}]

        # If we have a compressed summary, inject it first
        if self._summary:
            messages.append({
                "role": "system",
                "content": f"[Conversation summary so far]\n{self._summary}",
            })
            # Include only the most recent turns after summarisation
            recent = self._transcript.as_context_messages()[-10:]
            messages.extend(recent)
        else:
            messages.extend(self._transcript.as_context_messages())

        # Add the new user message
        messages.append({"role": "user", "content": user_message})

        # Check if we need to summarise
        if self._transcript.token_estimate() > SUMMARIZE_THRESHOLD:
            self._compress_context()
            return self._build_messages(user_message)  # rebuild after compression

        return messages

    def _compress_context(self) -> None:
        """Summarise the full conversation transcript to save context space."""
        conv_text = self._transcript.as_text()
        prompt = SUMMARISE_PROMPT.format(conversation=conv_text)
        try:
            summary = self._call_llm([
                {"role": "system", "content": "You are a precise technical summariser."},
                {"role": "user", "content": prompt},
            ])
            self._summary = summary
            log.info("Context compressed: %.0f tokens → summary", self._transcript.token_estimate())
        except Exception as e:
            log.warning("Could not compress context: %s", e)

    @retry(
        stop=stop_after_attempt(MAX_RETRIES),
        wait=wait_exponential(min=RETRY_WAIT_MIN, max=RETRY_WAIT_MAX),
        retry=retry_if_exception_type((RateLimitError, APIConnectionError)),
        before_sleep=before_sleep_log(log, logging.WARNING),
        reraise=True,
    )
    def _call_llm(self, messages: list[dict]) -> str:
        response = self._client.chat.completions.create(
            model=GEMMA_MODEL,
            messages=messages,
            temperature=0.6,
            max_tokens=1024,
        )
        return extract_content(response)
