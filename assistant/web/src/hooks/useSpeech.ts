import { useRef, useState } from "react";

type SREvent = {
  results: ArrayLike<{
    0: { transcript: string };
    isFinal: boolean;
  }>;
};

type SRErrorEvent = { error: string };

type SR = {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  maxAlternatives: number;
  onresult: ((e: SREvent) => void) | null;
  onend: (() => void) | null;
  onerror: ((e: SRErrorEvent) => void) | null;
  start(): void;
  stop(): void;
};

type SRConstructor = new () => SR;

const SILENCE_MS = 45000; // полное молчание (ни звука, ни результатов) — запись выключается
const AUDIO_POLL_MS = 200; // период замера уровня микрофона
// RMS выше этого порога считаем речью (обычная речь 0.05–0.3, фоновый шум < 0.02)
const AUDIO_LEVEL_MIN = 0.02;

export function useSpeech(
  onFinal: (text: string) => void,
  onActivity?: () => void,
) {
  const [listening, setListening] = useState(false);
  const recRef = useRef<SR | null>(null);
  const timerRef = useRef<number | null>(null);
  const restartRef = useRef<number | null>(null);
  const intendedRef = useRef(false); // пользователь хочет запись (для авторестарта)
  const seenRef = useRef(-1);
  const onFinalRef = useRef(onFinal);
  onFinalRef.current = onFinal;
  // T282: активность речи. Источник №1 — реальный звук с микрофона (Web Audio):
  // Chrome отдаёт результаты распознавания рывками и сам обрывает длинные
  // сессии, поэтому «нет результатов» ≠ «человек молчит». Источник №2 — любые
  // результаты распознавателя (interim + финалы).
  const onActivityRef = useRef(onActivity);
  onActivityRef.current = onActivity;
  // живой мониторинг уровня микрофона (Web Audio), пока идёт запись
  const audioRef = useRef<{
    ctx: AudioContext;
    stream: MediaStream;
    poll: number;
  } | null>(null);

  const getCtor = (): SRConstructor | null => {
    const w = window as unknown as {
      SpeechRecognition?: SRConstructor;
      webkitSpeechRecognition?: SRConstructor;
    };
    return w.SpeechRecognition ?? w.webkitSpeechRecognition ?? null;
  };

  const clearTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  const clearRestart = () => {
    if (restartRef.current !== null) {
      window.clearTimeout(restartRef.current);
      restartRef.current = null;
    }
  };

  /** Мониторинг уровня микрофона: пока запись активна, каждые 200 мс меряем
   *  RMS сигнала. Услышали голос (даже если распознаватель молчит или
   *  перезапускается) — это активность: сбрасываем таймеры тишины. Если
   *  getUserMedia недоступен, остаётся только активность от распознавателя. */
  const startAudioWatch = () => {
    if (audioRef.current) return;
    const w = window as unknown as {
      AudioContext?: typeof AudioContext;
      webkitAudioContext?: typeof AudioContext;
    };
    const AC = w.AudioContext ?? w.webkitAudioContext;
    if (!AC || !navigator.mediaDevices?.getUserMedia) return;
    navigator.mediaDevices
      .getUserMedia({ audio: true })
      .then((stream) => {
        // запись могли уже выключить, пока получали доступ к микрофону
        if (!audioRef.current && !intendedRef.current) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        const ctx = new AC();
        const analyser = ctx.createAnalyser();
        analyser.fftSize = 1024;
        ctx.createMediaStreamSource(stream).connect(analyser);
        const buf = new Float32Array(analyser.fftSize);
        const poll = () => {
          analyser.getFloatTimeDomainData(buf);
          let sum = 0;
          for (let i = 0; i < buf.length; i++) sum += buf[i] * buf[i];
          const rms = Math.sqrt(sum / buf.length);
          if (rms > AUDIO_LEVEL_MIN) {
            armTimer(); // реальный голос — человек ещё говорит
            onActivityRef.current?.();
          }
          if (audioRef.current) audioRef.current.poll = window.setTimeout(poll, AUDIO_POLL_MS);
        };
        audioRef.current = { ctx, stream, poll: window.setTimeout(poll, AUDIO_POLL_MS) };
      })
      .catch(() => {
        /* нет доступа к отдельному потоку микрофона — работаем по распознавателю */
      });
  };

  const stopAudioWatch = () => {
    const a = audioRef.current;
    if (!a) return;
    audioRef.current = null;
    window.clearTimeout(a.poll);
    a.stream.getTracks().forEach((t) => t.stop());
    a.ctx.close().catch(() => {});
  };

  const stop = () => {
    intendedRef.current = false;
    clearTimer();
    clearRestart();
    stopAudioWatch();
    recRef.current?.stop();
  };

  const armTimer = () => {
    clearTimer();
    timerRef.current = window.setTimeout(() => {
      // SILENCE_MS ни звука с микрофона, ни результатов распознавателя —
      // пользователь ушёл: полностью выключаем запись (не рестартуем)
      timerRef.current = null;
      stop();
    }, SILENCE_MS);
  };

  /** Перезапуск распознавания: Chrome сам обрывает длинные голосовые сессии
   *  (~минута непрерывной речи) — без перезапуска «не успеваешь договорить».
   *  Пауза после onend обязательна, иначе Chrome откажется стартовать снова. */
  const scheduleRestart = (attempt: number) => {
    const delay = attempt === 1 ? 300 : attempt === 2 ? 1000 : 2500;
    restartRef.current = window.setTimeout(() => {
      restartRef.current = null;
      try {
        seenRef.current = -1;
        recRef.current?.start();
        armTimer();
      } catch {
        if (attempt < 3) scheduleRestart(attempt + 1);
        else {
          // Chrome так и не перезапустился — честно гасим запись
          intendedRef.current = false;
          clearTimer();
          stopAudioWatch();
          setListening(false);
        }
      }
    }, delay);
  };

  const toggle = () => {
    const Ctor = getCtor();
    if (!Ctor) {
      alert("Голосовой ввод поддерживается в Chrome (Web Speech API).");
      return;
    }
    if (listening) {
      stop();
      return;
    }
    intendedRef.current = true;
    const rec = new Ctor();
    rec.lang = "ru-RU";
    rec.continuous = true;
    // T282: interim-результаты обязательны — по ним видно, что человек ещё
    // говорит (иначе между «финалами» Chrome образуются дыры в десятки секунд)
    rec.interimResults = true;
    rec.maxAlternatives = 1;
    rec.onresult = (e: SREvent) => {
      // распознаватель услышал речь — сбрасываем счётчики тишины
      armTimer();
      onActivityRef.current?.();
      // обрабатываем только новые финальные фрагменты (без дублей промежуточных)
      for (let i = seenRef.current + 1; i < e.results.length; i++) {
        const seg = e.results[i];
        if (!seg) continue;
        if (seg.isFinal) {
          const t = (seg[0]?.transcript ?? "").trim();
          seenRef.current = i;
          if (t) onFinalRef.current(t);
        }
      }
    };
    // T282: ошибки распознавателя раньше не обрабатывались — сетевой сбой
    // Chrome убивал сессию молча и непредсказуемо. Теперь: потеря доступа —
    // честная остановка, остальное (no-speech/aborted/network) лечит рестарт
    // в onend.
    rec.onerror = (e: SRErrorEvent) => {
      if (e.error === "not-allowed" || e.error === "service-not-allowed") {
        intendedRef.current = false;
        clearTimer();
        stopAudioWatch();
        setListening(false);
      }
    };
    rec.onend = () => {
      clearTimer();
      if (intendedRef.current) {
        // браузер оборвал сессию (длительная речь/сетевой сбой) — продолжаем
        scheduleRestart(1);
      } else {
        setListening(false);
      }
    };
    recRef.current = rec;
    seenRef.current = -1;
    try {
      rec.start();
      setListening(true);
      armTimer();
      startAudioWatch();
    } catch {
      intendedRef.current = false;
      clearTimer();
      stopAudioWatch();
      setListening(false);
    }
  };

  return { listening, toggle, stop, supported: getCtor() !== null };
}
