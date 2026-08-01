package voice

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	openai "github.com/sashabaranov/go-openai"
)

// STT transcribes audio to text using Groq's Whisper API.
// Groq is OpenAI-API-compatible, so we reuse the go-openai client
// with a custom base URL.
type STT struct {
	client *openai.Client
}

const groqBaseURL = "https://api.groq.com/openai/v1"
const groqWhisperModel = "whisper-large-v3-turbo"

func NewSTT(groqAPIKey string) *STT {
	cfg := openai.DefaultConfig(groqAPIKey)
	cfg.BaseURL = groqBaseURL
	return &STT{client: openai.NewClientWithConfig(cfg)}
}

// whisperHallucinations is a set of phrases Whisper emits for silent / near-silent audio.
// They are not real speech and should be treated as empty input.
var whisperHallucinations = []string{
	"thank you",
	"thanks for watching",
	"thanks for listening",
	"you",
	"bye",
	"bye.",
	".",
	"",
}

// Transcribe sends an audio file to Groq Whisper and returns the transcript.
// filename should include the extension (e.g. "audio.webm", "audio.mp3", "audio.wav").
func (s *STT) Transcribe(ctx context.Context, audio io.Reader, filename string) (string, error) {
	tmp, err := os.CreateTemp("", "voice-*."+ext(filename))
	if err != nil {
		return "", fmt.Errorf("stt temp file: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	n, err := io.Copy(tmp, audio)
	if err != nil {
		return "", fmt.Errorf("stt write temp: %w", err)
	}
	tmp.Close()

	// Reject suspiciously small files — likely silence (< 4 KB)
	if n < 4096 {
		return "", fmt.Errorf("audio too short or silent (got %d bytes)", n)
	}

	req := openai.AudioRequest{
		Model:    groqWhisperModel,
		FilePath: tmp.Name(),
	}
	resp, err := s.client.CreateTranscription(ctx, req)
	if err != nil {
		return "", fmt.Errorf("groq whisper transcription: %w", err)
	}

	text := strings.TrimSpace(resp.Text)
	// Filter known Whisper hallucinations for silence
	lower := strings.ToLower(strings.Trim(text, " .,!?"))
	for _, phantom := range whisperHallucinations {
		if lower == phantom {
			return "", fmt.Errorf("no speech detected (whisper phantom: %q)", text)
		}
	}
	return text, nil
}

func ext(filename string) string {
	for i := len(filename) - 1; i >= 0; i-- {
		if filename[i] == '.' {
			return filename[i+1:]
		}
	}
	return "webm"
}
