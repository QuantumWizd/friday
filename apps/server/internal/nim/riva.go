package nim

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"

	rivapb "github.com/raghulr/voice-research-assistant/internal/nim/rivapb"
)

// NVIDIA-hosted speech models are Riva gRPC services behind NVCF; the model is
// picked per call by the "function-id" metadata (shown on each model's
// build.nvidia.com page under "API"). Function IDs change when NVIDIA
// redeploys a model, so both are configurable.
const (
	DefaultSpeechServer = "grpc.nvcf.nvidia.com:443"
	// parakeet-1.1b-en-US-asr-streaming (streaming only)
	DefaultASRFunctionID = "1598d209-5e27-4d3c-8079-4751568b1081"
	// magpie-tts-multilingual
	DefaultTTSFunctionID = "877104f7-e885-42b9-8de8-f6e4c6303969"
)

type SpeechConfig struct {
	Server        string
	ASRFunctionID string
	ASROffline    bool // true for offline-only models (e.g. whisper); false for streaming models (parakeet)
	TTSFunctionID string
	Language      string // BCP-47, e.g. "en-US"
	Voice         string // e.g. "Magpie-Multilingual.EN-US.Aria"; "" = model default
	TTSSampleRate int
}

// Speech wraps Riva ASR (speech→text) and TTS (text→speech).
type Speech struct {
	cfg     SpeechConfig
	apiKey  string
	conn    *grpc.ClientConn
	asr     rivapb.RivaSpeechRecognitionClient
	tts     rivapb.RivaSpeechSynthesisClient
	archive *Archive
}

func NewSpeech(apiKey string, cfg SpeechConfig, archive *Archive) (*Speech, error) {
	if cfg.Server == "" {
		cfg.Server = DefaultSpeechServer
	}
	if cfg.ASRFunctionID == "" {
		cfg.ASRFunctionID = DefaultASRFunctionID
	}
	if cfg.TTSFunctionID == "" {
		cfg.TTSFunctionID = DefaultTTSFunctionID
	}
	if cfg.Language == "" {
		cfg.Language = "en-US"
	}
	if cfg.TTSSampleRate == 0 {
		cfg.TTSSampleRate = 22050
	}
	conn, err := grpc.NewClient(cfg.Server, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{MinVersion: tls.VersionTLS12})))
	if err != nil {
		return nil, fmt.Errorf("riva: dial %s: %w", cfg.Server, err)
	}
	return &Speech{
		cfg:     cfg,
		apiKey:  apiKey,
		conn:    conn,
		asr:     rivapb.NewRivaSpeechRecognitionClient(conn),
		tts:     rivapb.NewRivaSpeechSynthesisClient(conn),
		archive: archive,
	}, nil
}

func (s *Speech) Close() error { return s.conn.Close() }

func (s *Speech) withAuth(ctx context.Context, functionID string) context.Context {
	return metadata.AppendToOutgoingContext(ctx,
		"function-id", functionID,
		"authorization", "Bearer "+s.apiKey,
	)
}

// SupportsAudio reports whether Riva can decode this container. Browsers'
// MediaRecorder produces webm, which Riva does not accept.
func SupportsAudio(filename string) bool {
	f := strings.ToLower(filename)
	return strings.HasSuffix(f, ".wav") || strings.HasSuffix(f, ".ogg") ||
		strings.HasSuffix(f, ".opus") || strings.HasSuffix(f, ".flac")
}

// Transcribe converts WAV / OGG-Opus / FLAC audio to text. The input audio and
// transcript are archived as an "asr" call.
func (s *Speech) Transcribe(ctx context.Context, audio []byte, filename string) (string, error) {
	cfg, payload, err := s.recognitionConfig(audio, filename)
	if err != nil {
		return "", err
	}
	start := time.Now()
	actx := s.withAuth(ctx, s.cfg.ASRFunctionID)
	var text string
	if s.cfg.ASROffline {
		text, err = s.recognizeOffline(actx, cfg, payload)
	} else {
		text, err = s.recognizeStreaming(actx, cfg, payload)
	}

	reqJSON, _ := json.Marshal(map[string]any{
		"function_id": s.cfg.ASRFunctionID, "language": cfg.LanguageCode,
		"encoding": cfg.Encoding.String(), "sample_rate_hz": cfg.SampleRateHertz, "filename": filename,
	})
	respJSON, _ := json.Marshal(map[string]string{"transcript": text})
	s.archive.Record(ctx, Call{
		Kind: "asr", Model: "riva-asr:" + s.cfg.ASRFunctionID, Endpoint: s.cfg.Server,
		Latency: time.Since(start), Request: reqJSON, Response: respJSON,
		Media: audio, MediaType: mimeFor(filename), Err: err,
	})
	return text, err
}

func (s *Speech) recognitionConfig(audio []byte, filename string) (*rivapb.RecognitionConfig, []byte, error) {
	cfg := &rivapb.RecognitionConfig{
		LanguageCode:               s.cfg.Language,
		MaxAlternatives:            1,
		EnableAutomaticPunctuation: true,
		AudioChannelCount:          1,
	}
	f := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(f, ".wav"):
		rate, pcm, err := parseWAV(audio)
		if err != nil {
			return nil, nil, err
		}
		cfg.Encoding, cfg.SampleRateHertz = rivapb.AudioEncoding_LINEAR_PCM, int32(rate)
		return cfg, pcm, nil
	case strings.HasSuffix(f, ".ogg"), strings.HasSuffix(f, ".opus"):
		cfg.Encoding, cfg.SampleRateHertz = rivapb.AudioEncoding_OGGOPUS, 48000
		return cfg, audio, nil
	case strings.HasSuffix(f, ".flac"):
		cfg.Encoding = rivapb.AudioEncoding_FLAC
		return cfg, audio, nil
	default:
		return nil, nil, fmt.Errorf("riva: unsupported audio format %q (need wav/ogg/opus/flac)", filename)
	}
}

func (s *Speech) recognizeOffline(ctx context.Context, cfg *rivapb.RecognitionConfig, audio []byte) (string, error) {
	resp, err := s.asr.Recognize(ctx, &rivapb.RecognizeRequest{Config: cfg, Audio: audio})
	if err != nil {
		return "", fmt.Errorf("riva recognize: %w", err)
	}
	var parts []string
	for _, r := range resp.GetResults() {
		if alts := r.GetAlternatives(); len(alts) > 0 {
			parts = append(parts, strings.TrimSpace(alts[0].GetTranscript()))
		}
	}
	return strings.TrimSpace(strings.Join(parts, " ")), nil
}

func (s *Speech) recognizeStreaming(ctx context.Context, cfg *rivapb.RecognitionConfig, audio []byte) (string, error) {
	stream, err := s.asr.StreamingRecognize(ctx)
	if err != nil {
		return "", fmt.Errorf("riva streaming: %w", err)
	}
	if err := stream.Send(&rivapb.StreamingRecognizeRequest{
		StreamingRequest: &rivapb.StreamingRecognizeRequest_StreamingConfig{
			StreamingConfig: &rivapb.StreamingRecognitionConfig{Config: cfg, InterimResults: false},
		},
	}); err != nil {
		return "", fmt.Errorf("riva streaming config: %w", err)
	}
	const chunk = 16 << 10
	for off := 0; off < len(audio); off += chunk {
		end := min(off+chunk, len(audio))
		if err := stream.Send(&rivapb.StreamingRecognizeRequest{
			StreamingRequest: &rivapb.StreamingRecognizeRequest_AudioContent{AudioContent: audio[off:end]},
		}); err != nil {
			return "", fmt.Errorf("riva streaming send: %w", err)
		}
	}
	if err := stream.CloseSend(); err != nil {
		return "", fmt.Errorf("riva streaming close: %w", err)
	}

	var parts []string
	for {
		resp, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("riva streaming recv: %w", err)
		}
		for _, r := range resp.GetResults() {
			if r.GetIsFinal() && len(r.GetAlternatives()) > 0 {
				parts = append(parts, strings.TrimSpace(r.GetAlternatives()[0].GetTranscript()))
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, " ")), nil
}

// Synthesize returns WAV audio for text. The text and audio are archived as a
// "tts" call.
func (s *Speech) Synthesize(ctx context.Context, text string) ([]byte, error) {
	req := &rivapb.SynthesizeSpeechRequest{
		Text:         text,
		LanguageCode: s.cfg.Language,
		Encoding:     rivapb.AudioEncoding_LINEAR_PCM,
		SampleRateHz: int32(s.cfg.TTSSampleRate),
		VoiceName:    s.cfg.Voice,
	}
	start := time.Now()
	resp, err := s.tts.Synthesize(s.withAuth(ctx, s.cfg.TTSFunctionID), req)
	var wav []byte
	if err == nil {
		if len(resp.GetAudio()) == 0 {
			err = fmt.Errorf("riva synthesize: empty audio")
		} else {
			wav = pcmToWAV(resp.GetAudio(), s.cfg.TTSSampleRate)
		}
	} else {
		err = fmt.Errorf("riva synthesize: %w", err)
	}

	reqJSON, _ := json.Marshal(map[string]any{
		"function_id": s.cfg.TTSFunctionID, "text": text, "language": req.LanguageCode,
		"voice": req.VoiceName, "sample_rate_hz": req.SampleRateHz,
	})
	s.archive.Record(ctx, Call{
		Kind: "tts", Model: "riva-tts:" + s.cfg.TTSFunctionID, Endpoint: s.cfg.Server,
		Latency: time.Since(start), Request: reqJSON,
		Media: wav, MediaType: "audio/wav", Err: err,
	})
	return wav, err
}

// Voices lists the voices the configured TTS function offers.
func (s *Speech) Voices(ctx context.Context) ([]string, error) {
	resp, err := s.tts.GetRivaSynthesisConfig(s.withAuth(ctx, s.cfg.TTSFunctionID), &rivapb.RivaSynthesisConfigRequest{})
	if err != nil {
		return nil, fmt.Errorf("riva synthesis config: %w", err)
	}
	// Multi-speaker models report voice_name "Magpie-Multilingual" plus
	// subvoices "EN-US.Mia:0,EN-US.Aria:11,..."; requests want the
	// "Magpie-Multilingual.EN-US.Aria" form.
	seen := map[string]bool{}
	var voices []string
	add := func(v string) {
		if v != "" && !seen[v] {
			seen[v] = true
			voices = append(voices, v)
		}
	}
	for _, m := range resp.GetModelConfig() {
		base := m.GetParameters()["voice_name"]
		subs := m.GetParameters()["subvoices"]
		if subs == "" {
			add(base)
			continue
		}
		for _, sv := range strings.Split(subs, ",") {
			name, _, _ := strings.Cut(strings.TrimSpace(sv), ":")
			add(base + "." + name)
		}
	}
	return voices, nil
}

// parseWAV returns the sample rate and raw PCM data of a 16-bit mono WAV file.
func parseWAV(b []byte) (int, []byte, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return 0, nil, fmt.Errorf("riva: not a WAV file")
	}
	rate := 0
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		body := off + 8
		switch id {
		case "fmt ":
			if body+8 <= len(b) {
				rate = int(binary.LittleEndian.Uint32(b[body+4 : body+8]))
			}
		case "data":
			end := min(body+size, len(b))
			if rate == 0 {
				return 0, nil, fmt.Errorf("riva: WAV missing fmt chunk")
			}
			return rate, b[body:end], nil
		}
		off = body + size + size%2
	}
	return 0, nil, fmt.Errorf("riva: WAV missing data chunk")
}

// pcmToWAV wraps 16-bit mono little-endian PCM in a WAV header so browsers
// (decodeAudioData) can play it.
func pcmToWAV(pcm []byte, rate int) []byte {
	var buf bytes.Buffer
	buf.Grow(44 + len(pcm))
	w := func(v any) { binary.Write(&buf, binary.LittleEndian, v) }
	buf.WriteString("RIFF")
	w(uint32(36 + len(pcm)))
	buf.WriteString("WAVEfmt ")
	w(uint32(16))       // fmt chunk size
	w(uint16(1))        // PCM
	w(uint16(1))        // mono
	w(uint32(rate))     // sample rate
	w(uint32(rate * 2)) // byte rate
	w(uint16(2))        // block align
	w(uint16(16))       // bits per sample
	buf.WriteString("data")
	w(uint32(len(pcm)))
	buf.Write(pcm)
	return buf.Bytes()
}

func mimeFor(filename string) string {
	f := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(f, ".wav"):
		return "audio/wav"
	case strings.HasSuffix(f, ".flac"):
		return "audio/flac"
	default:
		return "audio/ogg"
	}
}
