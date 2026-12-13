// Package riva_speech holds Go bindings for NVIDIA Riva's ASR/TTS gRPC API,
// generated from github.com/nvidia-riva/common (riva/proto, MIT licensed) at
// commit 268890b7. To regenerate, from a checkout of that repo:
//
//	M=github.com/raghulr/voice-research-assistant/internal/nim/rivapb
//	protoc -I . \
//	  --go_out=OUT --go_opt=paths=source_relative \
//	  --go-grpc_out=OUT --go-grpc_opt=paths=source_relative \
//	  --go_opt=Mriva/proto/riva_asr.proto=$M ... (one M flag per file, for both plugins) \
//	  riva/proto/riva_{asr,tts,audio,common}.proto
//
// then move OUT/riva/proto/*.go here.
package riva_speech
