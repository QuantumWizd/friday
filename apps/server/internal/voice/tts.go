package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	openai "github.com/sashabaranov/go-openai"

	"github.com/raghulr/voice-research-assistant/internal/nim"
)

// TTS converts text to speech.
//
// Provider priority (first configured wins):
//  1. Kokoro     — set KOKORO_URL          → free, local, natural female voice (af_bella)
//  2. NVIDIA     — set NVIDIA_API_KEY      → free (build.nvidia.com), Magpie TTS, WAV output
//  3. ElevenLabs — set ELEVENLABS_API_KEY  → cloud, very natural voice
//  4. OpenAI     — set LLM_API_KEY         → cloud, paid fallback
type TTS struct {
	kokoroURL       string
	kokoroVoice     string
	nvidia          *nim.Speech
	elevenLabsKey   string
	elevenLabsVoice string
	openai          *openai.Client
}

// SetNVIDIA enables NVIDIA Riva (Magpie) TTS.
func (t *TTS) SetNVIDIA(sp *nim.Speech) { t.nvidia = sp }

func NewTTS(openAIKey string) *TTS {
	t := &TTS{}

	// Collect all configured providers — Speak() tries them in order with fallback.
	if url := os.Getenv("KOKORO_URL"); url != "" {
		t.kokoroURL = strings.TrimSuffix(url, "/")
		t.kokoroVoice = os.Getenv("KOKORO_VOICE")
		if t.kokoroVoice == "" {
			t.kokoroVoice = "af_bella"
		}
	}

	if key := os.Getenv("ELEVENLABS_API_KEY"); key != "" {
		t.elevenLabsKey = key
		t.elevenLabsVoice = os.Getenv("ELEVENLABS_VOICE_ID")
		if t.elevenLabsVoice == "" {
			t.elevenLabsVoice = "EXAVITQu4vr4xnSDxMaL"
		}
	}

	if openAIKey != "" {
		t.openai = openai.NewClient(openAIKey)
	}
	return t
}

// Provider returns the highest-priority configured TTS backend.
func (t *TTS) Provider() string {
	switch {
	case t.kokoroURL != "":
		return "kokoro"
	case t.nvidia != nil:
		return "nvidia-riva"
	case t.elevenLabsKey != "":
		return "elevenlabs"
	case t.openai != nil:
		return "openai"
	default:
		return "macos-say"
	}
}

// Speak converts text to audio bytes, trying providers in priority order.
// Falls back to the built-in macOS say command if all cloud providers fail.
func (t *TTS) Speak(ctx context.Context, text string) ([]byte, error) {
	text = StripMarkdown(text)
	if text == "" {
		return nil, nil
	}

	if t.kokoroURL != "" {
		if data, err := t.speakKokoro(ctx, text); err == nil {
			return data, nil
		} else {
			log.Printf("tts: kokoro failed, falling back: %v", err)
		}
	}

	if t.nvidia != nil {
		ctx2, cancel := context.WithTimeout(ctx, 15*time.Second)
		data, err := t.nvidia.Synthesize(ctx2, text)
		cancel()
		if err == nil {
			return data, nil
		}
		log.Printf("tts: nvidia failed, falling back: %v", err)
	}

	if t.elevenLabsKey != "" {
		if data, err := t.speakElevenLabs(ctx, text); err == nil {
			return data, nil
		} else {
			log.Printf("tts: elevenlabs failed, falling back: %v", err)
		}
	}

	if t.openai != nil {
		if data, err := t.speakOpenAI(ctx, text); err == nil {
			return data, nil
		} else {
			log.Printf("tts: openai failed, falling back to macos say: %v", err)
		}
	}

	// macOS built-in say command — always available, zero cost, but only
	// works when the process is actually running on macOS. On a Linux
	// container (Docker/Railway) with no other provider configured, this
	// will fail outright — see speakMacOS.
	return speakMacOS(ctx, text)
}

// speakMacOS uses the built-in macOS say command + afconvert to produce WAV audio.
// This is the final fallback — no API key or internet required.
func speakMacOS(ctx context.Context, text string) ([]byte, error) {
	dir := os.TempDir()
	aiff := filepath.Join(dir, "friday-tts.aiff")
	wav  := filepath.Join(dir, "friday-tts.wav")
	defer os.Remove(aiff)
	defer os.Remove(wav)

	// Generate speech with a natural-sounding voice (Samantha is default on macOS)
	sayCmd := exec.CommandContext(ctx, "say", "-v", "Samantha", "-o", aiff, text)
	if out, err := sayCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("say: %w — %s", err, out)
	}

	// Convert AIFF → WAV (16-bit signed, 22050 Hz) — afconvert is built into macOS
	cvtCmd := exec.CommandContext(ctx, "afconvert", "-f", "WAVE", "-d", "LEI16@22050", aiff, wav)
	if out, err := cvtCmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("afconvert: %w — %s", err, out)
	}

	return os.ReadFile(wav)
}

// ── Kokoro ────────────────────────────────────────────────────────────────────

// speakKokoro calls the local Kokoro FastAPI server (OpenAI-compatible endpoint).
// Uses af_bella voice by default — a natural, warm female voice.
func (t *TTS) speakKokoro(ctx context.Context, text string) ([]byte, error) {
	body, _ := json.Marshal(map[string]interface{}{
		"model":           "kokoro",
		"input":           text,
		"voice":           t.kokoroVoice,
		"response_format": "mp3",
	})

	// Short timeout deliberately — Kokoro is a self-hosted sibling container
	// that typically doesn't exist outside local/docker-compose setups (e.g.
	// not on a single-service Railway deploy), so a bad/stale KOKORO_URL
	// should fail fast and fall through to the next provider, not eat up to
	// a minute of a real user's turn.
	ctx2, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx2, "POST", t.kokoroURL+"/v1/audio/speech", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("kokoro request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("kokoro: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("kokoro error %d: %s", resp.StatusCode, string(b))
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("kokoro read: %w", err)
	}
	return data, nil
}

// ── ElevenLabs ────────────────────────────────────────────────────────────────

// speakElevenLabs calls ElevenLabs Turbo v2.5 — ~300ms to first audio.
// Free tier: 10,000 chars/month. Sign up at elevenlabs.io.
func (t *TTS) speakElevenLabs(ctx context.Context, text string) ([]byte, error) {
	body, _ := json.Marshal(map[string]interface{}{
		"text":     text,
		"model_id": "eleven_turbo_v2_5", // fastest model, lowest latency
		"voice_settings": map[string]float64{
			"stability":        0.45,
			"similarity_boost": 0.75,
			"style":            0.20,
		},
	})

	ctx2, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	url := fmt.Sprintf("https://api.elevenlabs.io/v1/text-to-speech/%s", t.elevenLabsVoice)
	req, err := http.NewRequestWithContext(ctx2, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("elevenlabs request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("xi-api-key", t.elevenLabsKey)
	req.Header.Set("Accept", "audio/mpeg")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("elevenlabs error %d: %s", resp.StatusCode, string(b))
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("elevenlabs read: %w", err)
	}
	return data, nil
}

// ── OpenAI ────────────────────────────────────────────────────────────────────

func (t *TTS) speakOpenAI(ctx context.Context, text string) ([]byte, error) {
	resp, err := t.openai.CreateSpeech(ctx, openai.CreateSpeechRequest{
		Model:          openai.TTSModel1,
		Input:          text,
		Voice:          openai.VoiceNova,
		ResponseFormat: openai.SpeechResponseFormatMp3,
	})
	if err != nil {
		return nil, fmt.Errorf("openai tts: %w", err)
	}
	defer resp.Close()

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, resp); err != nil {
		return nil, fmt.Errorf("openai tts read: %w", err)
	}
	return buf.Bytes(), nil
}

// ── Markdown stripping ────────────────────────────────────────────────────────

var (
	reMarkdownBold    = regexp.MustCompile(`\*\*(.+?)\*\*`)
	reMarkdownItalic  = regexp.MustCompile(`\*(.+?)\*`)
	reMarkdownHeader  = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	reMarkdownCode    = regexp.MustCompile("`{1,3}[^`]*`{1,3}")
	reMarkdownLink    = regexp.MustCompile(`\[([^\]]+)\]\([^\)]+\)`)
	reMarkdownBullet  = regexp.MustCompile(`(?m)^\s*[-*+]\s+`)
	reMarkdownNumList = regexp.MustCompile(`(?m)^\s*\d+\.\s+`)
	reMarkdownHRule   = regexp.MustCompile(`(?m)^[-*_]{3,}\s*$`)
	reMultiSpace      = regexp.MustCompile(`  +`)
	reMultiNewline    = regexp.MustCompile(`\n{3,}`)
)

// StripMarkdown removes markdown formatting so TTS speaks clean plain text.
// "**Global warming** is — Learn more at [link](url)" becomes
// "Global warming is — Learn more at link"
func StripMarkdown(s string) string {
	s = reMarkdownBold.ReplaceAllString(s, "$1")
	s = reMarkdownItalic.ReplaceAllString(s, "$1")
	s = reMarkdownHeader.ReplaceAllString(s, "")
	s = reMarkdownCode.ReplaceAllString(s, "")
	s = reMarkdownLink.ReplaceAllString(s, "$1")
	s = reMarkdownBullet.ReplaceAllString(s, "")
	s = reMarkdownNumList.ReplaceAllString(s, "")
	s = reMarkdownHRule.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "---", "")
	s = reMultiSpace.ReplaceAllString(s, " ")
	s = reMultiNewline.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
