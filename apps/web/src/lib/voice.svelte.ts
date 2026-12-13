// Read answers aloud (POST /v1/voice/tts) and record the mic for transcription
// (POST /v1/voice/transcribe). Both are opt-in, per click.
import { api } from './api';
import { plainText } from './markdown';

export const speech = $state({ key: '' as string, phase: 'idle' as 'idle' | 'loading' | 'playing', started: 0 });
let audio: HTMLAudioElement | null = null;

export function stopSpeaking() {
  if (audio) {
    audio.pause();
    URL.revokeObjectURL(audio.src);
    audio = null;
  }
  speech.key = '';
  speech.phase = 'idle';
}

export async function speak(key: string, text: string) {
  if (speech.key === key) return stopSpeaking();
  stopSpeaking();
  const clean = plainText(text).slice(0, 4000);
  if (!clean) return;
  speech.key = key;
  speech.phase = 'loading';
  try {
    const r = await fetch('/v1/voice/tts', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ text: clean }),
    });
    if (!r.ok) throw new Error(`HTTP ${r.status}`);
    const blob = await r.blob();
    if (speech.key !== key) return; // cancelled while loading
    audio = new Audio(URL.createObjectURL(blob));
    audio.onended = stopSpeaking;
    speech.phase = 'playing';
    speech.started = Date.now();
    await audio.play();
  } catch (e) {
    console.warn('speak failed', e);
    stopSpeaking();
  }
}

export const mic = $state({ recording: false, transcribing: false });
let recorder: MediaRecorder | null = null;

/** Toggle recording. Resolves with the transcript when recording stops (or '' if nothing was heard). */
export async function toggleMic(onText: (text: string) => void, onError: (msg: string) => void) {
  if (recorder) {
    recorder.stop();
    return;
  }
  let stream: MediaStream;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: true });
  } catch {
    onError('Microphone access was blocked — allow it in the browser to speak to Friday.');
    return;
  }
  const mime = MediaRecorder.isTypeSupported('audio/webm;codecs=opus')
    ? 'audio/webm;codecs=opus'
    : MediaRecorder.isTypeSupported('audio/mp4') ? 'audio/mp4' : '';
  const rec = new MediaRecorder(stream, mime ? { mimeType: mime } : undefined);
  const chunks: Blob[] = [];
  rec.ondataavailable = (e) => e.data.size && chunks.push(e.data);
  rec.onstop = async () => {
    stream.getTracks().forEach((t) => t.stop());
    const type = rec.mimeType || 'audio/webm';
    recorder = null;
    mic.recording = false;
    const blob = new Blob(chunks, { type });
    if (blob.size < 2000) return;
    mic.transcribing = true;
    try {
      const form = new FormData();
      form.append('audio', blob, 'audio.' + (type.includes('mp4') ? 'mp4' : 'webm'));
      const d = await api<{ text?: string }>('/v1/voice/transcribe', { method: 'POST', body: form });
      if (d.text) onText(d.text);
      else onError('I didn’t catch that — try again?');
    } catch (e) {
      onError('Transcription failed: ' + (e as Error).message);
    } finally {
      mic.transcribing = false;
    }
  };
  recorder = rec;
  rec.start();
  mic.recording = true;
}
