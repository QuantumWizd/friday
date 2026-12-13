package voice

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	openai "github.com/sashabaranov/go-openai"

	"github.com/raghulr/voice-research-assistant/internal/nim"
)

// STT transcribes audio to text.
//
// Provider priority:
//  1. NVIDIA Riva (SetNVIDIA) — for WAV / OGG-Opus / FLAC, which is what the
//     WebRTC path sends. Riva can't decode webm (the HTTP /turn path).
//  2. Groq Whisper — any format; also the fallback if NVIDIA fails. Groq is
//     OpenAI-API-compatible, so we reuse the go-openai client.
type STT struct {
	client *openai.Client // nil when GROQ_API_KEY is unset
	nvidia *nim.Speech
}

const groqBaseURL = "https://api.groq.com/openai/v1"
const groqWhisperModel = "whisper-large-v3-turbo"

func NewSTT(groqAPIKey string) *STT {
	if groqAPIKey == "" {
		return &STT{}
	}
	cfg := openai.DefaultConfig(groqAPIKey)
	cfg.BaseURL = groqBaseURL
	return &STT{client: openai.NewClientWithConfig(cfg)}
}

// SetNVIDIA enables NVIDIA Riva ASR as the primary provider.
func (s *STT) SetNVIDIA(sp *nim.Speech) { s.nvidia = sp }

// Provider describes the configured backends, for startup logging.
func (s *STT) Provider() string {
	switch {
	case s.nvidia != nil && s.client != nil:
		return "nvidia-riva (groq-whisper fallback / webm)"
	case s.nvidia != nil:
		return "nvidia-riva (wav/ogg only)"
	case s.client != nil:
		return "groq-whisper"
	default:
		return "none"
	}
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

// Transcribe converts an audio file to text and returns the transcript.
// filename should include the extension (e.g. "audio.webm", "audio.ogg", "audio.wav").
func (s *STT) Transcribe(ctx context.Context, audio io.Reader, filename string) (string, error) {
	data, err := io.ReadAll(audio)
	if err != nil {
		return "", fmt.Errorf("stt read audio: %w", err)
	}
	// Reject suspiciously small files — likely silence (< 4 KB)
	if len(data) < 4096 {
		return "", fmt.Errorf("audio too short or silent (got %d bytes)", len(data))
	}

	text, err := s.transcribe(ctx, data, filename)
	if err != nil {
		return "", err
	}

	text = strings.TrimSpace(text)
	// Filter known Whisper hallucinations for silence
	lower := strings.ToLower(strings.Trim(text, " .,!?"))
	for _, phantom := range whisperHallucinations {
		if lower == phantom {
			return "", fmt.Errorf("no speech detected (whisper phantom: %q)", text)
		}
	}
	return text, nil
}

// transcribe tries NVIDIA Riva when it can decode the format, falling back to
// Groq Whisper.
func (s *STT) transcribe(ctx context.Context, data []byte, filename string) (string, error) {
	if s.nvidia != nil && nim.SupportsAudio(filename) {
		text, err := s.nvidia.Transcribe(ctx, data, filename)
		if err == nil || s.client == nil {
			return text, err
		}
		log.Printf("stt: nvidia riva failed, falling back to groq: %v", err)
	}
	if s.client == nil {
		return "", fmt.Errorf("no STT provider for %q — set NVIDIA_API_KEY (wav/ogg) or GROQ_API_KEY", filename)
	}
	return s.transcribeGroq(ctx, data, filename)
}

// transcribeGroq sends audio to Groq Whisper.
func (s *STT) transcribeGroq(ctx context.Context, data []byte, filename string) (string, error) {
	tmp, err := os.CreateTemp("", "voice-*."+ext(filename))
	if err != nil {
		return "", fmt.Errorf("stt temp file: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	if _, err := tmp.Write(data); err != nil {
		return "", fmt.Errorf("stt write temp: %w", err)
	}
	tmp.Close()

	resp, err := s.client.CreateTranscription(ctx, openai.AudioRequest{
		Model:    groqWhisperModel,
		FilePath: tmp.Name(),
	})
	if err != nil {
		return "", fmt.Errorf("groq whisper transcription: %w", err)
	}
	return resp.Text, nil
}

func ext(filename string) string {
	for i := len(filename) - 1; i >= 0; i-- {
		if filename[i] == '.' {
			return filename[i+1:]
		}
	}
	return "webm"
}
