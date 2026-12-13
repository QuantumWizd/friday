package webrtc

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	pionopus "github.com/pion/opus"
	pionwebrtc "github.com/pion/webrtc/v3"
	"go.uber.org/zap"

	"github.com/raghulr/voice-research-assistant/internal/insights"
	"github.com/raghulr/voice-research-assistant/internal/memory"
	"github.com/raghulr/voice-research-assistant/internal/orchestrator"
	"github.com/raghulr/voice-research-assistant/internal/planning"
	"github.com/raghulr/voice-research-assistant/internal/storage"
	"github.com/raghulr/voice-research-assistant/internal/voice"
)

// PeerFactory creates Peers (one per browser connection) with shared deps.
type PeerFactory struct {
	stt          *voice.STT
	tts          *voice.TTS
	orchestrator *orchestrator.Orchestrator
	memory       *memory.Memory
	storage      *storage.Storage
	planning     *planning.Manager
	insights     *insights.Engine // may be nil until SetInsightsEngine is called
	logger       *zap.Logger
}

// SetInsightsEngine wires the proactive-insights engine in after construction,
// mirroring VoiceHandler.SetIntegrationHandler — main.go builds the engine
// after the peer factory since it depends on the integration clients.
func (f *PeerFactory) SetInsightsEngine(eng *insights.Engine) {
	f.insights = eng
}

func NewPeerFactory(
	stt *voice.STT,
	tts *voice.TTS,
	orch *orchestrator.Orchestrator,
	mem *memory.Memory,
	store *storage.Storage,
	planningMgr *planning.Manager,
	logger *zap.Logger,
) *PeerFactory {
	return &PeerFactory{stt: stt, tts: tts, orchestrator: orch, memory: mem, storage: store, planning: planningMgr, logger: logger}
}

// Peer wraps one RTCPeerConnection and manages its full audio lifecycle.
type Peer struct {
	pc        *pionwebrtc.PeerConnection
	dc        *pionwebrtc.DataChannel // "tts-audio" — server→browser MP3 chunks
	dcReady   chan struct{}            // closed when DataChannel is open for sending
	sessionID uuid.UUID

	sigConn *websocket.Conn
	sigMu   sync.Mutex // gorilla websocket is not concurrent-safe for writes

	mu            sync.Mutex
	audioBuffer   [][]byte // accumulated raw Opus payloads (not RTP, just payload bytes)
	vad           *VAD
	processingMu  sync.Mutex // prevents overlapping transcription runs
	cancelProcess context.CancelFunc

	turnsMu     sync.Mutex
	recentTurns []chatTurn // last few Q&A pairs, for follow-up context ("explain more")

	stt          *voice.STT
	tts          *voice.TTS
	orchestrator *orchestrator.Orchestrator
	memory       *memory.Memory
	storage      *storage.Storage
	planning     *planning.Manager
	insights     *insights.Engine
	logger       *zap.Logger

	ctx    context.Context
	cancel context.CancelFunc
}

// New creates a configured RTCPeerConnection for a session.
func (f *PeerFactory) New(sessionID uuid.UUID, sigConn *websocket.Conn) (*Peer, error) {
	ctx, cancel := context.WithCancel(context.Background())

	// pion WebRTC configuration. STUN is required once this runs anywhere
	// other than localhost — without it, browsers behind NAT (basically
	// everyone: home wifi, mobile data, corporate networks) can't negotiate
	// a direct connection at all, and silently fall back to the much
	// slower, non-streaming HTTP recording path instead.
	config := pionwebrtc.Configuration{
		ICEServers: []pionwebrtc.ICEServer{
			{URLs: []string{"stun:stun.l.google.com:19302"}},
			{URLs: []string{"stun:stun1.l.google.com:19302"}},
		},
	}
	api := pionwebrtc.NewAPI()
	pc, err := api.NewPeerConnection(config)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("new peer connection: %w", err)
	}

	p := &Peer{
		pc:           pc,
		dcReady:      make(chan struct{}),
		sessionID:    sessionID,
		sigConn:      sigConn,
		vad:          NewVAD(0, 0),
		stt:          f.stt,
		tts:          f.tts,
		orchestrator: f.orchestrator,
		memory:       f.memory,
		storage:      f.storage,
		planning:     f.planning,
		insights:     f.insights,
		logger:       f.logger,
		ctx:          ctx,
		cancel:       cancel,
	}

	// Receive the browser's microphone audio track.
	pc.OnTrack(p.onAudioTrack)

	// The browser creates a DataChannel named "tts-audio". We receive it here
	// and store a reference so we can send MP3 chunks back.
	pc.OnDataChannel(func(dc *pionwebrtc.DataChannel) {
		if dc.Label() != "tts-audio" {
			return
		}
		p.dc = dc
		dc.OnOpen(func() {
			f.logger.Info("webrtc: tts-audio DataChannel open", zap.String("session", sessionID.String()))
			close(p.dcReady)
			go p.speakProactiveGreeting(ctx)
		})
	})

	pc.OnConnectionStateChange(func(state pionwebrtc.PeerConnectionState) {
		f.logger.Info("webrtc: connection state", zap.String("state", state.String()), zap.String("session", sessionID.String()))
		if state == pionwebrtc.PeerConnectionStateFailed || state == pionwebrtc.PeerConnectionStateClosed {
			cancel()
		}
	})

	return p, nil
}

// onAudioTrack is called when the browser's mic track arrives.
func (p *Peer) onAudioTrack(track *pionwebrtc.TrackRemote, _ *pionwebrtc.RTPReceiver) {
	p.logger.Info("webrtc: audio track received",
		zap.String("codec", track.Codec().MimeType),
		zap.String("session", p.sessionID.String()))
	go p.readLoop(track)
}

// readLoop reads RTP packets, decodes Opus → PCM for VAD, and triggers
// transcription when end-of-speech is detected.
func (p *Peer) readLoop(track *pionwebrtc.TrackRemote) {
	dec := pionopus.NewDecoder()
	// Output buffer: 960 int16 samples × 2 bytes = 1920 bytes (20ms @ 48kHz mono)
	pcmBytes := make([]byte, 1920)

	for {
		select {
		case <-p.ctx.Done():
			return
		default:
		}

		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}

		payload := pkt.Payload
		if len(payload) == 0 {
			continue
		}

		// Decode Opus to raw PCM bytes for energy-based VAD.
		_, _, err = dec.Decode(payload, pcmBytes)
		if err != nil {
			continue
		}

		// Convert raw bytes to int16 samples for RMS calculation.
		samples := make([]int16, len(pcmBytes)/2)
		for i := range samples {
			samples[i] = int16(binary.LittleEndian.Uint16(pcmBytes[i*2 : i*2+2]))
		}
		rms := RMSFromPCM(samples)

		p.mu.Lock()
		if p.vad.HasSpeech() || rms >= 0.005 {
			// Only buffer payloads once speech has started.
			p.audioBuffer = append(p.audioBuffer, payload)
		}
		eos := p.vad.Feed(rms)
		p.mu.Unlock()

		if eos {
			p.mu.Lock()
			buf := make([][]byte, len(p.audioBuffer))
			copy(buf, p.audioBuffer)
			p.audioBuffer = nil
			p.vad.Reset()
			p.mu.Unlock()

			if len(buf) > 10 { // ignore very short clips (< ~200ms)
				if p.processingMu.TryLock() {
					processCtx, cancelProcess := context.WithCancel(p.ctx)
					p.cancelProcess = cancelProcess
					go func() {
						defer p.processingMu.Unlock()
						defer cancelProcess()
						p.triggerTranscription(processCtx, buf)
					}()
				} else {
					p.logger.Info("webrtc: already processing, dropping utterance")
				}
			}
		}
	}
}

// triggerTranscription writes Opus payloads to a temp OGG file, calls Groq STT,
// runs the research pipeline, and streams TTS back over the DataChannel.
func (p *Peer) triggerTranscription(ctx context.Context, opusPayloads [][]byte) {
	// Write OGG/Opus file that Groq Whisper accepts.
	oggData, err := writeOGGOpus(opusPayloads, 48000, 1)
	if err != nil {
		p.logger.Error("webrtc: failed to write OGG", zap.Error(err))
		return
	}

	// Transcribe via Groq Whisper — pass an io.Reader so no temp file needed.
	transcript, err := p.stt.Transcribe(ctx, bytes.NewReader(oggData), "audio.ogg")
	if err != nil {
		p.logger.Warn("webrtc: STT failed", zap.Error(err))
		return
	}
	transcript = strings.TrimSpace(transcript)
	if transcript == "" || len(transcript) < 3 {
		return
	}

	p.logger.Info("webrtc: transcribed", zap.String("text", transcript), zap.String("session", p.sessionID.String()))

	// Signal browser: show transcript + switch to "thinking" state.
	p.sendSig(signalingMsg{Type: "transcript", Text: transcript})

	// Project-planning mode (friday-planner BRD workflow) takes priority over
	// the research pipeline — see internal/planning and voice_handlers.go's Turn().
	if p.handlePlanningTurn(ctx, transcript) {
		return
	}

	// Run the research/agent pipeline (same logic as existing voice_handlers.go Turn()).
	// Recent turns are passed separately from semantic memory so the LLM always
	// prioritizes the immediate conversation, even when semantic memory search
	// finds nothing (or something irrelevant) for a vague follow-up like
	// "explain more" (no keyword overlap with the earlier question).
	history := p.recentHistoryText()
	memEntries, _ := p.memory.Search(ctx, transcript, 3)
	answer, err := p.orchestrator.AgentAnswer(ctx, transcript, history, memEntries)
	if err != nil {
		// Speak the failure instead of just sending answer_done silently —
		// otherwise the browser goes from "thinking" straight back to
		// "sleeping" with zero indication anything went wrong.
		p.logger.Warn("webrtc: agent answer failed", zap.Error(err))
		p.speakAndFinish(ctx, "Sorry, I hit a snag reaching my brain just now — give it a moment and try again.")
		return
	}
	p.appendRecentTurn(transcript, answer)

	p.speakAndFinish(ctx, answer)
}

// handlePlanningTurn routes transcript through project-planning mode (start /
// conversation / conclude) if applicable. Returns true if it handled the turn,
// meaning triggerTranscription should not also run the research pipeline.
func (p *Peer) handlePlanningTurn(ctx context.Context, transcript string) bool {
	if project, ok := p.planning.Project(p.sessionID); ok {
		if planning.IsConclude(transcript) {
			p.concludePlanning(ctx, project)
		} else {
			p.continuePlanning(ctx, project, transcript)
		}
		return true
	}
	if planning.IsStart(transcript) {
		p.startPlanning(ctx, transcript)
		return true
	}
	return false
}

// startPlanning enters planning mode for a named project and greets the user.
func (p *Peer) startPlanning(ctx context.Context, transcript string) {
	projectName := planning.ExtractProjectName(transcript)
	if projectName == "" {
		projectName = "Unnamed_Project"
	}
	p.planning.Start(p.sessionID, projectName)

	greeting := fmt.Sprintf(
		"Planning mode activated for %s. Let's build your Business Requirements Document. "+
			"To start — could you give me a brief overview of what this project aims to achieve?",
		strings.ReplaceAll(projectName, "_", " "),
	)
	p.planning.AppendTurn(p.sessionID, transcript, greeting)
	p.planning.SaveTurn(projectName, transcript, greeting)
	p.speakAndFinish(ctx, greeting)
}

// continuePlanning asks the planning-mode LLM for the next question/response.
func (p *Peer) continuePlanning(ctx context.Context, project, transcript string) {
	answer, err := p.orchestrator.PlainAnswer(ctx, planning.SystemPrompt, p.planning.ChatHistory(p.sessionID), transcript)
	if err != nil {
		p.logger.Warn("webrtc: planning response failed", zap.Error(err))
		p.sendSig(signalingMsg{Type: "answer_done"})
		return
	}
	p.planning.AppendTurn(p.sessionID, transcript, answer)
	p.planning.SaveTurn(project, transcript, answer)
	p.speakAndFinish(ctx, answer)
}

// concludePlanning exits planning mode and triggers BRD generation in the background.
func (p *Peer) concludePlanning(ctx context.Context, project string) {
	_, turns := p.planning.Conclude(p.sessionID)
	transcript := planning.BuildTranscriptJSON(turns)
	p.planning.SaveTranscript(project, transcript)
	p.planning.GenerateBRD(p.sessionID, project, turns)

	msg := fmt.Sprintf(
		"Planning session concluded for %s. I'm generating your BRD document now — "+
			"it'll be saved to the database in a minute, downloadable from the planning BRDs list. "+
			"All conversation data has been saved to the database for model training.",
		strings.ReplaceAll(project, "_", " "),
	)
	p.speakAndFinish(ctx, msg)
}

// speakAndFinish streams TTS for text and signals the browser that the turn is done.
func (p *Peer) speakAndFinish(ctx context.Context, text string) {
	// Send the answer text before audio so the UI can caption it — the browser
	// otherwise has zero visual feedback on what Friday actually said (or, for
	// the transcript, what it thought it heard), which makes a misheard word
	// invisible until the response sounds nonsensical.
	p.sendSig(signalingMsg{Type: "answer_text", Text: text})
	if err := p.streamTTS(ctx, text); err != nil {
		p.logger.Warn("webrtc: streamTTS failed", zap.Error(err))
	}
	p.sendSig(signalingMsg{Type: "answer_done"})
}

// speakProactiveGreeting speaks a greeting as soon as the browser connects,
// volunteering the top proactive insight (an OpenProject task due today, a
// gaming streak reminder, etc.) if one applies right now — instead of only
// ever reacting to something the user says first. Runs on its own goroutine
// off dc.OnOpen so it never blocks WebRTC negotiation.
func (p *Peer) speakProactiveGreeting(ctx context.Context) {
	now := time.Now()
	greeting, err := p.orchestrator.Greet(ctx, now.Hour(), now.Weekday().String())
	if err != nil || greeting == "" {
		greeting = "Hello! I'm ready to help you."
	}
	if p.insights != nil {
		if top := p.insights.TopInsight(ctx); top != nil {
			greeting += " Also — " + top.Message
		}
	}
	p.speakAndFinish(ctx, greeting)
}

// chatTurn is one completed exchange, kept for short-term follow-up context.
type chatTurn struct {
	Question string
	Answer   string
}

// appendRecentTurn stores a completed Q+A pair for this session (capped at 5 turns).
func (p *Peer) appendRecentTurn(question, answer string) {
	const cap = 5
	p.turnsMu.Lock()
	defer p.turnsMu.Unlock()
	p.recentTurns = append(p.recentTurns, chatTurn{Question: question, Answer: answer})
	if len(p.recentTurns) > cap {
		p.recentTurns = p.recentTurns[len(p.recentTurns)-cap:]
	}
}

// recentContext returns the last few turns as a memory.Entry so the LLM can
// resolve follow-up references like "explain this more" or "give an example".
func (p *Peer) recentHistoryText() string {
	const maxRecent = 3
	p.turnsMu.Lock()
	turns := append([]chatTurn(nil), p.recentTurns...)
	p.turnsMu.Unlock()

	if len(turns) == 0 {
		return ""
	}
	start := len(turns) - maxRecent
	if start < 0 {
		start = 0
	}
	var sb strings.Builder
	sb.WriteString("Recent conversation history (most recent last):\n")
	for _, t := range turns[start:] {
		sb.WriteString("User: ")
		sb.WriteString(t.Question)
		sb.WriteString("\nFriday: ")
		sb.WriteString(t.Answer)
		sb.WriteString("\n\n")
	}
	return strings.TrimSpace(sb.String())
}

// streamTTS splits answer into sentences, TTS-encodes each, and sends MP3 bytes
// over the DataChannel so the browser can play them sequentially.
func (p *Peer) streamTTS(ctx context.Context, text string) error {
	// Wait for DataChannel to be open before sending.
	select {
	case <-p.dcReady:
	case <-ctx.Done():
		return ctx.Err()
	}

	sentences := splitSentences(voice.StripMarkdown(text), 40)
	p.logger.Info("webrtc: streaming tts", zap.Int("sentences", len(sentences)))

	for _, sentence := range sentences {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sentence = strings.TrimSpace(sentence)
		if sentence == "" {
			continue
		}
		mp3, err := p.tts.Speak(ctx, sentence)
		if err != nil {
			p.logger.Warn("webrtc: tts sentence failed", zap.String("sentence", sentence), zap.Error(err))
			continue
		}
		if len(mp3) == 0 {
			continue
		}
		if err := p.dc.Send(mp3); err != nil {
			return fmt.Errorf("datachannel send: %w", err)
		}
	}
	return nil
}

// splitSentences splits text on sentence boundaries, grouping short fragments
// (< minLen chars) with the next sentence to avoid calling TTS for tiny strings.
func splitSentences(text string, minLen int) []string {
	re := regexp.MustCompile(`[.!?]["']?(?:\s+|\n|$)`)
	indices := re.FindAllStringIndex(text, -1)
	if len(indices) == 0 {
		return []string{text}
	}

	var parts []string
	prev := 0
	for _, idx := range indices {
		end := idx[1]
		part := strings.TrimSpace(text[prev:end])
		if part != "" {
			parts = append(parts, part)
		}
		prev = end
	}
	if prev < len(text) {
		tail := strings.TrimSpace(text[prev:])
		if tail != "" {
			parts = append(parts, tail)
		}
	}

	// Merge fragments shorter than minLen into the next part.
	var result []string
	carry := ""
	for _, p := range parts {
		combined := carry + " " + p
		combined = strings.TrimSpace(combined)
		if len(combined) < minLen && len(result) == 0 {
			carry = combined
		} else {
			result = append(result, combined)
			carry = ""
		}
	}
	if carry != "" {
		if len(result) > 0 {
			result[len(result)-1] += " " + carry
		} else {
			result = append(result, carry)
		}
	}
	if len(result) == 0 {
		return []string{text}
	}
	return result
}

// sendSig writes a signaling message to the WebSocket (thread-safe).
func (p *Peer) sendSig(msg signalingMsg) {
	data, err := marshalSig(msg)
	if err != nil {
		return
	}
	p.sigMu.Lock()
	defer p.sigMu.Unlock()
	_ = p.sigConn.WriteMessage(websocket.TextMessage, data)
}

// Close tears down the peer connection.
func (p *Peer) Close() error {
	p.cancel()
	if p.cancelProcess != nil {
		p.cancelProcess()
	}
	return p.pc.Close()
}

// ─── OGG/Opus container writer ───────────────────────────────────────────────
//
// Groq Whisper accepts OGG/Opus. We build a minimal valid OGG container from
// raw Opus RTP payloads delivered by pion. No external library required.

var oggCRCTable [256]uint32

func init() {
	// OGG uses CRC-32 with generator polynomial 0x04c11db7 (no reflection, no XOR-out).
	for i := uint32(0); i < 256; i++ {
		crc := i << 24
		for j := 0; j < 8; j++ {
			if crc&0x80000000 != 0 {
				crc = (crc << 1) ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
		oggCRCTable[i] = crc
	}
}

func oggCRC32(data []byte) uint32 {
	var crc uint32
	for _, b := range data {
		crc = (crc << 8) ^ oggCRCTable[((crc>>24)^uint32(b))&0xff]
	}
	return crc
}

// writeOGGOpus builds a valid OGG/Opus stream from raw Opus RTP payloads.
func writeOGGOpus(payloads [][]byte, sampleRate uint32, channels uint8) ([]byte, error) {
	if len(payloads) == 0 {
		return nil, fmt.Errorf("no audio payloads")
	}

	var buf bytes.Buffer
	serial := uint32(1)

	// --- OpusHead identification header page ---
	opusHead := buildOpusHead(channels, sampleRate)
	if err := writeOGGPage(&buf, opusHead, 0, serial, 0, 0x02); err != nil {
		return nil, err
	}

	// --- OpusTags comment header page ---
	opusTags := buildOpusTags()
	if err := writeOGGPage(&buf, opusTags, 0, serial, 1, 0x00); err != nil {
		return nil, err
	}

	// --- Audio pages ---
	// Batch payloads into pages of up to 255 segments (each segment ≤ 255 bytes).
	pageSeq := uint32(2)
	granule := int64(0)
	framesPerPage := 50 // ~1 second of audio per page at 20ms/frame

	for i := 0; i < len(payloads); i += framesPerPage {
		end := i + framesPerPage
		if end > len(payloads) {
			end = len(payloads)
		}
		chunk := payloads[i:end]

		// Combine all payloads in this page into one contiguous slice with
		// the OGG segment table describing each packet's size.
		var pagePayload []byte
		var segTable []byte
		for _, pkt := range chunk {
			// Each Opus packet → one or more 255-byte segments in the table.
			remaining := len(pkt)
			for remaining >= 255 {
				segTable = append(segTable, 255)
				remaining -= 255
			}
			segTable = append(segTable, byte(remaining))
			pagePayload = append(pagePayload, pkt...)
		}

		granule += int64(len(chunk) * 960) // 960 samples per 20ms Opus frame @ 48kHz

		flags := byte(0x00)
		isLast := end >= len(payloads)
		if isLast {
			flags = 0x04
		}

		if err := writeOGGPageSegmented(&buf, pagePayload, segTable, granule, serial, pageSeq, flags); err != nil {
			return nil, err
		}
		pageSeq++
	}

	return buf.Bytes(), nil
}

// writeOGGPage writes a single-segment OGG page (for header pages).
func writeOGGPage(w *bytes.Buffer, payload []byte, granule int64, serial, seq uint32, flags byte) error {
	// Build segment table: one entry per 255 bytes + remainder.
	var segTable []byte
	remaining := len(payload)
	for remaining >= 255 {
		segTable = append(segTable, 255)
		remaining -= 255
	}
	segTable = append(segTable, byte(remaining))
	return writeOGGPageSegmented(w, payload, segTable, granule, serial, seq, flags)
}

// writeOGGPageSegmented writes an OGG page with a pre-built segment table.
func writeOGGPageSegmented(w *bytes.Buffer, payload []byte, segTable []byte, granule int64, serial, seq uint32, flags byte) error {
	headerSize := 27 + len(segTable)
	page := make([]byte, headerSize+len(payload))

	copy(page[0:4], []byte("OggS"))
	page[4] = 0                               // stream structure version
	page[5] = flags                           // header type flags
	binary.LittleEndian.PutUint64(page[6:14], uint64(granule))
	binary.LittleEndian.PutUint32(page[14:18], serial)
	binary.LittleEndian.PutUint32(page[18:22], seq)
	// page[22:26] = 0 checksum (zeroed for CRC computation)
	page[26] = byte(len(segTable))
	copy(page[27:27+len(segTable)], segTable)
	copy(page[27+len(segTable):], payload)

	// Compute and insert CRC.
	crc := oggCRC32(page)
	binary.LittleEndian.PutUint32(page[22:26], crc)

	_, err := w.Write(page)
	return err
}

func buildOpusHead(channels uint8, inputSampleRate uint32) []byte {
	buf := make([]byte, 19)
	copy(buf[0:8], []byte("OpusHead"))
	buf[8] = 1              // version
	buf[9] = channels       // channel count
	binary.LittleEndian.PutUint16(buf[10:12], 3840) // pre-skip
	binary.LittleEndian.PutUint32(buf[12:16], inputSampleRate)
	binary.LittleEndian.PutUint16(buf[16:18], 0) // output gain
	buf[18] = 0             // channel mapping family (RTP mono/stereo)
	return buf
}

func buildOpusTags() []byte {
	vendor := "Friday"
	buf := make([]byte, 8+4+len(vendor)+4)
	copy(buf[0:8], []byte("OpusTags"))
	binary.LittleEndian.PutUint32(buf[8:12], uint32(len(vendor)))
	copy(buf[12:12+len(vendor)], vendor)
	binary.LittleEndian.PutUint32(buf[12+len(vendor):], 0) // user comment list length = 0
	return buf
}
