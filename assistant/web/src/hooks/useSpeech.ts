import { useRef, useState } from "react";

type SREvent = {
  results: ArrayLike<{
    0: { transcript: string };
    isFinal: boolean;
  }>;
};

type SR = {
  lang: string;
  continuous: boolean;
  interimResults: boolean;
  onresult: ((e: SREvent) => void) | null;
  onend: (() => void) | null;
  start(): void;
  stop(): void;
};

type SRConstructor = new () => SR;

const SILENCE_MS = 45000; // авто-выключение при длительном молчании

export function useSpeech(onFinal: (text: string) => void) {
  const [listening, setListening] = useState(false);
  const recRef = useRef<SR | null>(null);
  const timerRef = useRef<number | null>(null);
  const restartRef = useRef<number | null>(null);
  const intendedRef = useRef(false); // пользователь хочет запись (для авторестарта)
  const seenRef = useRef(-1);
  const onFinalRef = useRef(onFinal);
  onFinalRef.current = onFinal;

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

  const armTimer = () => {
    clearTimer();
    timerRef.current = window.setTimeout(() => {
      // {SILENCE_MS/1000} секунд без распознанной речи — запись выключается сама
      recRef.current?.stop();
      timerRef.current = null;
    }, SILENCE_MS);
  };

  /** Перезапуск распознавания: Chrome сам обрывает длинные голосовые сессии
   *  (~минута непрерывной речи) — без перезапуска «не успеваешь договорить».
   *  Пауза после onend обязательна, иначе Chrome откажется стартовать снова. */
  const scheduleRestart = (attempt: number) => {
    const delay = attempt === 1 ? 300 : 800;
    restartRef.current = window.setTimeout(() => {
      restartRef.current = null;
      try {
        seenRef.current = -1;
        recRef.current?.start();
        setListening(true);
        armTimer();
      } catch {
        if (attempt === 1) scheduleRestart(2);
        else {
          clearTimer();
          setListening(false);
        }
      }
    }, delay);
  };

  const stop = () => {
    intendedRef.current = false;
    clearTimer();
    clearRestart();
    recRef.current?.stop();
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
    rec.interimResults = false;
    rec.onresult = (e: SREvent) => {
      armTimer(); // речь распознана — сбрасываем счётчик тишины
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
    rec.onend = () => {
      clearTimer();
      if (intendedRef.current) {
        // браузер оборвал сессию (длительная речь) — тихо продолжаем запись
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
    } catch {
      intendedRef.current = false;
      clearTimer();
      setListening(false);
    }
  };

  return { listening, toggle, stop, supported: getCtor() !== null };
}
