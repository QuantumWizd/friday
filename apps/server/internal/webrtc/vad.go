package webrtc

import "math"

// VAD is an energy-based Voice Activity Detector.
// Feed it the RMS of each decoded PCM buffer. After speech is detected,
// N consecutive silence frames trigger end-of-speech.
type VAD struct {
	silenceThreshold float64
	silenceLimit     int

	speechDetected bool
	silenceFrames  int
}

// NewVAD creates a VAD. Zero values use sensible defaults:
// threshold=0.005, silenceFrames=30 (30×20ms = 600ms silence → trigger).
func NewVAD(threshold float64, silenceFrames int) *VAD {
	if threshold == 0 {
		threshold = 0.005
	}
	if silenceFrames == 0 {
		silenceFrames = 30
	}
	return &VAD{silenceThreshold: threshold, silenceLimit: silenceFrames}
}

// RMSFromPCM computes the root-mean-square amplitude of int16 PCM samples.
func RMSFromPCM(samples []int16) float64 {
	if len(samples) == 0 {
		return 0
	}
	var sum float64
	for _, s := range samples {
		f := float64(s) / 32768.0
		sum += f * f
	}
	return math.Sqrt(sum / float64(len(samples)))
}

// Feed processes one audio frame's RMS level.
// Returns true exactly once when end-of-speech is detected.
// The caller must call Reset() before reusing for the next utterance.
func (v *VAD) Feed(rms float64) bool {
	if rms >= v.silenceThreshold {
		v.speechDetected = true
		v.silenceFrames = 0
		return false
	}
	if v.speechDetected {
		v.silenceFrames++
		if v.silenceFrames >= v.silenceLimit {
			return true
		}
	}
	return false
}

// Reset clears state so the VAD is ready for the next utterance.
func (v *VAD) Reset() {
	v.speechDetected = false
	v.silenceFrames = 0
}

// HasSpeech returns true if any above-threshold audio has been seen since the last Reset.
func (v *VAD) HasSpeech() bool {
	return v.speechDetected
}
