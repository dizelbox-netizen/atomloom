import { synthesizeSpeech } from "./api";

export const VOICE_ID_BROWSER = "browser";
export const DEFAULT_VOICE = "piper-denis";
export const VOICE_STORAGE_KEY = "assistant.taskSpeech.neuralVoice";
export const NEURAL_VOICES = [
  { id: DEFAULT_VOICE, label: "Денис · диктор" },
  { id: "piper-dmitri", label: "Дмитрий · локально" },
  { id: "piper-irina", label: "Ирина · локально" },
  { id: "ru-RU-DmitryNeural", label: "Дмитрий · Microsoft" },
  { id: "ru-RU-SvetlanaNeural", label: "Светлана · Microsoft" },
  { id: VOICE_ID_BROWSER, label: "Голос браузера" },
];
const settingsChanged = "assistant-speech-change";
const inMemory = new Map<string, string>();
export function readSpeechSetting(key: string, fallback = "") {
  try { return localStorage.getItem(key) ?? fallback; }
  catch { return inMemory.get(key) ?? fallback; }
}
export function saveSpeechSetting(key: string, value: string) {
  try { localStorage.setItem(key, value); } catch { inMemory.set(key, value); }
  window.dispatchEvent(new Event(settingsChanged));
}
export function listenSpeechSettings(update: () => void) {
  window.addEventListener("storage", update);
  window.addEventListener(settingsChanged, update);
  return () => {
    window.removeEventListener("storage", update);
    window.removeEventListener(settingsChanged, update);
  };
}
export function readSavedVoice(fallback = DEFAULT_VOICE) {
  const saved = readSpeechSetting(VOICE_STORAGE_KEY);
  return NEURAL_VOICES.find(v => v.id === saved)?.id ?? fallback;
}

export type Phase = "idle" | "preparing" | "speaking" | "paused" | "error";
type Status = (phase: Phase, index: number, message?: string) => void;

async function browserVoice(signal: AbortSignal) {
  const synth = window.speechSynthesis;
  if (!synth || !window.SpeechSynthesisUtterance) throw new Error("В браузере нет синтеза речи");
  const available = () => synth.getVoices().filter(v => /^ru(?:[-_]|$)/i.test(v.lang));
  let voices = available();
  if (!voices.length && synth.addEventListener) {
    await new Promise<void>(resolve => {
      const finish = () => {
        clearTimeout(timer);
        signal.removeEventListener("abort", finish);
        synth.removeEventListener("voiceschanged", finish);
        resolve();
      };
      const timer = window.setTimeout(finish, 1800);
      synth.addEventListener("voiceschanged", finish);
      signal.addEventListener("abort", finish);
    });
    voices = available();
  }
  const score = (v: SpeechSynthesisVoice) =>
    (v.localService ? 30 : 0) + (/premium|enhanced|natural|neural/i.test(v.name) ? 10 : 0) + (v.default ? 1 : 0);
  const voice = voices.sort((a, b) => score(b) - score(a) || a.name.localeCompare(b.name))[0];
  if (!voice) throw new Error("Нет русского голоса браузера. Выберите локальный голос");
  return voice;
}

export class SpeechPlayer {
  private static active?: SpeechPlayer;
  private controller = new AbortController();
  private audio?: HTMLAudioElement;
  private utterance?: SpeechSynthesisUtterance;
  private paused = false;
  private position = 0;
  private wake?: () => void;

  constructor(private update: Status) {}

  activate() {
    SpeechPlayer.active?.stop();
    SpeechPlayer.active = this;
  }

  get cancelled() { return this.controller.signal.aborted; }

  stop(silent = false) {
    this.controller.abort();
    if (SpeechPlayer.active === this) SpeechPlayer.active = undefined;
    if (!silent) this.update("idle", 0);
  }

  toggle() {
    if (this.cancelled || (!this.audio && !this.utterance)) return;
    this.paused = !this.paused;
    if (this.audio) {
      if (this.paused) this.audio.pause();
      else void this.audio.play().catch(() => this.audio?.onerror?.(new Event("error")));
    } else if (this.paused) window.speechSynthesis.pause();
    else window.speechSynthesis.resume();
    this.update(this.paused ? "paused" : "speaking", this.position);
    this.wake?.();
  }

  private async request(text: string, voice: string) {
    const signal = this.controller.signal;
    const request = new AbortController();
    const online = voice.startsWith("ru-RU-");
    const timeout = window.setTimeout(() => request.abort(), online ? 20000 : 70000);
    const cancel = () => request.abort();
    signal.addEventListener("abort", cancel);
    try {
      return await synthesizeSpeech(text, voice, request.signal);
    } catch (e) {
      if (request.signal.aborted) throw new Error(
        online ? "Сервис Microsoft не ответил вовремя" : "Синтез занял слишком много времени", { cause: e });
      throw e;
    } finally {
      clearTimeout(timeout);
      signal.removeEventListener("abort", cancel);
    }
  }

  async run(chunks: string[], voice: string, speed: number, start: number) {
    try {
      const browser = voice === VOICE_ID_BROWSER ? await browserVoice(this.controller.signal) : null;
      // Максимум один фрагмент впереди. Готовый ответ ждёт своей очереди,
      // даже если успел загрузиться раньше окончания предыдущей фразы.
      const prepare = (i: number) => this.request(chunks[i], voice)
        .then(audio => ({ audio }), (error: Error) => ({ error }));
      let pending = !browser && !this.cancelled ? prepare(start) : null;
      for (let i = start; i < chunks.length && !this.cancelled; i++) {
        this.position = i;
        this.update("preparing", i);
        if (browser) {
          await this.speak(chunks[i], browser, speed);
        } else if (pending) {
          const result = await pending;
          if (this.cancelled) return;
          if ("error" in result) throw result.error;
          pending = i + 1 < chunks.length ? prepare(i + 1) : null;
          await this.play(result.audio, speed);
        }
      }
      if (!this.cancelled) this.stop();
    } catch (e) {
      if (this.cancelled) return;
      this.stop(true);
      this.update("error", this.position, e instanceof Error ? e.message : "Не удалось воспроизвести фрагмент");
    }
  }

  private play(blob: Blob, speed: number) {
    const url = URL.createObjectURL(blob);
    return new Promise<void>((resolve, reject) => {
      const audio = this.audio = new Audio(url);
      audio.playbackRate = speed;
      const signal = this.controller.signal;
      let timer = 0, done = false;
      const cancel = () => finish(true);
      const finish = (ok: boolean) => {
        if (done) return;
        done = true;
        clearTimeout(timer);
        signal.removeEventListener("abort", cancel);
        this.wake = this.audio = undefined;
        audio.onended = audio.onerror = audio.onplaying = audio.ontimeupdate = null;
        audio.pause();
        audio.removeAttribute("src");
        if (ok) resolve();
        else reject(new Error("Воспроизведение прервалось"));
      };
      const reset = () => {
        clearTimeout(timer);
        if (!this.paused) timer = window.setTimeout(() => finish(false), 15000);
      };
      this.wake = reset;
      signal.addEventListener("abort", cancel);
      audio.onplaying = () => {
        if (!this.paused) this.update("speaking", this.position);
        reset();
      };
      audio.ontimeupdate = reset;
      audio.onended = () => finish(true);
      audio.onerror = () => finish(false);
      reset();
      audio.play().catch(() => finish(false));
    }).finally(() => URL.revokeObjectURL(url));
  }

  private speak(text: string, voice: SpeechSynthesisVoice, speed: number) {
    return new Promise<void>((resolve, reject) => {
      const synth = window.speechSynthesis;
      const signal = this.controller.signal;
      const u = this.utterance = new SpeechSynthesisUtterance(text.replace(/\u0301/g, ""));
      u.lang = voice.lang;
      u.voice = voice;
      u.rate = speed;
      let timer = 0;
      const cancel = () => { finish(true); synth.cancel(); };
      const finish = (ok: boolean) => {
        clearTimeout(timer);
        signal.removeEventListener("abort", cancel);
        this.wake = this.utterance = undefined;
        u.onstart = u.onend = u.onerror = u.onboundary = null;
        if (ok) resolve();
        else { synth.cancel(); reject(new Error("Голос браузера прервался")); }
      };
      const reset = () => {
        clearTimeout(timer);
        if (!this.paused) timer = window.setTimeout(() => finish(false), 75000);
      };
      this.wake = reset;
      signal.addEventListener("abort", cancel);
      u.onstart = () => {
        if (!this.paused) this.update("speaking", this.position);
        reset();
      };
      u.onboundary = reset;
      u.onend = () => finish(true);
      u.onerror = () => finish(false);
      timer = window.setTimeout(() => finish(false), 6000);
      synth.speak(u);
    });
  }
}
