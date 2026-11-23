import { useCallback, useEffect, useRef, useState } from "react";
import { inboxUrl, setVoice as saveVoiceSettings, synthesizeSpeech } from "../api";
import { loadStressDictionary, normalizeRussianSpeech } from "../speechRu";

type SpeechState = "idle" | "preparing" | "speaking" | "paused" | "error" | "unsupported";

// Живые голоса: нейросинтез edge-tts на машине сервера (T348) плюс запасной
// браузерный синтез (Милена) на случай, когда серверный синтез недоступен.
const VOICE_ID_DM = "ru-RU-DmitryNeural";
const VOICE_ID_SV = "ru-RU-SvetlanaNeural";
export const VOICE_ID_BROWSER = "browser";
const VOICE_LABEL_DM = "Дмитрий · живой голос";
const VOICE_LABEL_SV = "Светлана · живой голос";
const VOICE_LABEL_BROWSER = "Браузерный (Милена)";
// T684: константы экспортируются — селектор нейроголоса диагностики
// (DiagnosticsPanel) использует тот же список, ключ localStorage и поведение,
// что и селектор озвучки чата задачи.
export const NEURAL_VOICES = [
  { id: VOICE_ID_DM, label: VOICE_LABEL_DM },
  { id: VOICE_ID_SV, label: VOICE_LABEL_SV },
  { id: VOICE_ID_BROWSER, label: VOICE_LABEL_BROWSER },
];

export const VOICE_STORAGE_KEY = "assistant.taskSpeech.neuralVoice";
export const DEFAULT_VOICE = VOICE_ID_DM;

/** Убирает знаки ударения (U+0301): браузерный запасной голос читает их буквально. */
const stripStress = (text: string): string => text.replace(/\u0301/g, "");

// Потоковое озвучивание (T348): текст делится на фразы, синтез идёт на лету —
// воспроизведение стартует с первого готового фрагмента, следующие готовятся
// в фоне, пока звучит текущий (ждать генерации одного большого файла не нужно).
const STREAM_CHUNK_MAX = 400;

/** Текущий выбранный голос (обновляется селектором в полном режиме). */
function readSavedVoice(): string {
  try {
    const saved = window.localStorage.getItem(VOICE_STORAGE_KEY);
    if (saved && NEURAL_VOICES.some((option) => option.id === saved)) return saved;
  } catch {
    /* без localStorage — голос по умолчанию */
  }
  return DEFAULT_VOICE;
}

// Только один аудиопоток: новое озвучивание останавливает предыдущее.
let currentAudio: HTMLAudioElement | null = null;

/** Убирает Markdown-разметку перед передачей текста в синтез речи. */
export function plainSpeechText(markdown: string): string {
  return markdown
    .replace(/\r\n?/g, "\n")
    .replace(/```mermaid[\s\S]*?```/gi, " ")
    .replace(/```[^\n]*\n?([\s\S]*?)```/g, "$1")
    .replace(/!\[([^\]]*)\]\([^)]+\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/https?:\/\/\S+/g, " ")
    .replace(/:::details\s+([^\n]+)/g, "$1")
    .replace(/:::(?:info|tip|ok|warn|danger)\s*/gi, "")
    .replace(/:::/g, "")
    .replace(/^#{1,6}\s*(.+)$/gm, "$1.")
    .replace(/^\s*[-*+]\s+/gm, "")
    .replace(/^\s*\d+[.)]\s+/gm, "")
    .replace(/^\s*>\s?/gm, "")
    .replace(/^\s*\|?[\s:|-]+\|?\s*$/gm, "")
    .replace(/^\s*\|(.+)\|\s*$/gm, (_row, cells: string) =>
      `${cells.split("|").map((cell) => cell.trim()).filter(Boolean).join(", ")}.`,
    )
    .replace(/\|/g, ", ")
    .replace(/[*_`]/g, "")
    // «~» перед цифрой — знак «примерно», его озвучим (убираем только разметку)
    .replace(/~(?! ?\d)/g, "")
    .replace(/[ \t]*\n+[ \t]*/g, ". ")
    .replace(/([.!?…])(?:\s*\.\s*)+/g, "$1 ")
    .replace(/\s+/g, " ")
    .trim();
}

/** Делит длинный текст на части, чтобы озвучка шла потоком, а не одним файлом. */
export function speechChunks(text: string, maxLength = 220): string[] {
  const chunks: string[] = [];
  let current = "";
  const sentences: string[] = [];
  let sentenceStart = 0;
  for (let i = 0; i < text.length; i += 1) {
    if (!".!?…".includes(text[i])) continue;
    if (text[i] === "." && /\d/.test(text[i - 1] ?? "")) continue;
    let end = i + 1;
    while (end < text.length && ".!?…".includes(text[end])) end += 1;
    if (end < text.length && !/\s/.test(text[end])) continue;
    const sentence = text.slice(sentenceStart, end).trim();
    if (sentence) sentences.push(sentence);
    sentenceStart = end;
    i = end - 1;
  }
  const remainder = text.slice(sentenceStart).trim();
  if (remainder) sentences.push(remainder);
  for (const sentence of sentences) {
    const trimmed = sentence.trim();
    const parts = trimmed.length > maxLength ? trimmed.split(/\s+/) : [trimmed];
    for (const part of parts) {
      const next = current ? `${current} ${part}` : part;
      if (current && next.length > maxLength) {
        chunks.push(current);
        current = part;
      } else {
        current = next;
      }
    }
  }
  if (current) chunks.push(current);
  return chunks;
}

/** Голоса браузера (запасной режим): русские первыми, «качественные» выше. */
function rankedVoices(voices: SpeechSynthesisVoice[]): SpeechSynthesisVoice[] {
  const quality = /natural|enhanced|neural|premium|siri/i;
  const provider = /google|microsoft|yandex|azure|amazon/i;
  return [...voices].sort(
    (a, b) => voiceScore(b, quality, provider) - voiceScore(a, quality, provider),
  );
}

function voiceScore(
  voice: SpeechSynthesisVoice,
  quality: RegExp,
  provider: RegExp,
): number {
  const lang = voice.lang.toLowerCase().replace(/_/g, "-");
  const name = voice.name.toLowerCase();
  return (/^ru(?:-|$)/.test(lang) ? 1000 : 0)
    + (lang === "ru-ru" ? 20 : 0)
    + (quality.test(name) ? 100 : 0)
    + (provider.test(name) ? 15 : 0)
    + (voice.localService ? 2 : 0)
    + (voice.default ? 1 : 0)
    - (/robot|compact|basic/i.test(name) ? 30 : 0);
}

// T684 (уточнение «выбрал Дмитрия — говорит женский голос»): браузерный
// запасной голос подбирает РОД выбранного нейроголоса — для мужского
// (Дмитрий) первым ищем мужской русский голос браузера; на машинах без
// мужских русских (как у владельца) остаётся лучший русский — женский.
const MALE_RU_VOICE_RE = /yuri|yuriy|yuri\b|maxim|dmitry|dmitriy|pavel|aleksandr|alexander|artemiy|ivan|filipp/i;

function pickBrowserVoice(preferMale: boolean): SpeechSynthesisVoice | undefined {
  const ru = rankedVoices(window.speechSynthesis.getVoices())
    .filter((item) => /^ru(?:[-_]|$)/i.test(item.lang));
  if (preferMale) {
    const male = ru.find((item) => MALE_RU_VOICE_RE.test(item.name));
    if (male) return male;
  }
  return ru[0];
}

/** Кнопки озвучивания итогов, этапов и ленты исполнения задачи.
 *  Рядом с «прослушать» — кнопка «копировать»: кладёт в буфер исходный
 *  markdown-текст блока, при вставке форматирование сохраняется (T472). */
export default function TaskResultSpeech({
  text,
  label = "Прослушать",
  compact = false,
}: {
  text: string;
  label?: string;
  /** Компактный режим для блоков: только кнопка со значком динамика справа вверху блока. */
  compact?: boolean;
}) {
  const [state, setState] = useState<SpeechState>("idle");
  const [voice, setVoice] = useState<string>(DEFAULT_VOICE);
  const [note, setNote] = useState("");
  const [copied, setCopied] = useState(false);
  const audioRef = useRef<HTMLAudioElement | null>(null);
  const utteranceRef = useRef<SpeechSynthesisUtterance | null>(null);
  const chunksRef = useRef<string[]>([]);
  const nextChunkRef = useRef(0);
  // Род выбранного нейроголоса для запасного браузерного голоса (T684).
  const fallbackMaleRef = useRef(false);
  const streamTokenRef = useRef(0);
  // Защита от «клина» браузерного синтеза (T478): keepalive-таймер и
  // watchdog старта utterance — Chrome после cancel() может молча не начать
  // говорить, и без них состояние навсегда остаётся «speaking» без звука.
  const keepaliveRef = useRef<number | null>(null);
  const utterWatchRef = useRef<number | null>(null);

  useEffect(() => {
    try {
      const saved = window.localStorage.getItem(VOICE_STORAGE_KEY);
      if (saved && NEURAL_VOICES.some((option) => option.id === saved)) setVoice(saved);
    } catch {
      /* без localStorage (приватный режим) — голос по умолчанию */
    }
  }, []);

  const stopAll = useCallback(() => {
    // Каждый останов/новый запуск обесценивает текущий поток: фоновые
    // синтезы и колбэки прошлого запуска не трогают новое состояние.
    streamTokenRef.current += 1;
    const audio = audioRef.current;
    if (audio) {
      audio.onended = null;
      audio.onerror = null;
      audio.pause();
      audio.removeAttribute("src");
      if (currentAudio === audio) currentAudio = null;
      audioRef.current = null;
    }
    if (typeof window !== "undefined" && "speechSynthesis" in window) {
      window.speechSynthesis.cancel();
    }
    const utterance = utteranceRef.current;
    if (utterance) {
      utterance.onend = null;
      utterance.onerror = null;
      utteranceRef.current = null;
    }
    if (keepaliveRef.current !== null) {
      clearInterval(keepaliveRef.current);
      keepaliveRef.current = null;
    }
    if (utterWatchRef.current !== null) {
      clearTimeout(utterWatchRef.current);
      utterWatchRef.current = null;
    }
    chunksRef.current = [];
    nextChunkRef.current = 0;
  }, []);

  useEffect(() => {
    return () => stopAll();
  }, [stopAll]);

  const speakNext = useCallback(() => {
    const chunk = chunksRef.current[nextChunkRef.current];
    nextChunkRef.current += 1;
    if (!chunk) {
      utteranceRef.current = null;
      setState("idle");
      return;
    }
    const synthesis = window.speechSynthesis;
    const utterance = new SpeechSynthesisUtterance(chunk);
    utterance.lang = "ru-RU";
    utterance.rate = 0.93;
    const ruVoice = pickBrowserVoice(fallbackMaleRef.current);
    if (ruVoice) utterance.voice = ruVoice;
    utterance.onstart = () => {
      if (utterWatchRef.current !== null) {
        clearTimeout(utterWatchRef.current);
        utterWatchRef.current = null;
      }
      setState("speaking");
    };
    utterance.onend = speakNext;
    utterance.onerror = () => {
      utteranceRef.current = null;
      setState("error");
    };
    utteranceRef.current = utterance;
    synthesis.speak(utterance);
    // Chrome-грабля: после cancel() синтез клинится и speak молча не
    // стартует (T478: «второй клик — ничего не происходит»). Watchdog:
    // не начали говорить за 4 с и движок пуст — один ретрай (cancel +
    // повторный speak той же фразы), и лишь после повторного провала —
    // честная ошибка вместо вечного «speaking» без звука.
    let utterRetried = false;
    const armUtterWatch = () => {
      if (utterWatchRef.current !== null) clearTimeout(utterWatchRef.current);
      utterWatchRef.current = window.setTimeout(() => {
        utterWatchRef.current = null;
        if (utteranceRef.current !== utterance || synthesis.speaking || synthesis.pending) return;
        if (!utterRetried) {
          utterRetried = true;
          synthesis.cancel();
          synthesis.speak(utterance);
          armUtterWatch();
          return;
        }
        utteranceRef.current = null;
        synthesis.cancel();
        setState("error");
      }, 4000);
    };
    armUtterWatch();
    // Ещё одна грабля Chrome: длинная речь сама встаёт на паузу —
    // периодический resume() держит поток живым до конца озвучки.
    if (keepaliveRef.current !== null) clearInterval(keepaliveRef.current);
    keepaliveRef.current = window.setInterval(() => {
      if (synthesis.speaking) {
        synthesis.pause();
        synthesis.resume();
      }
    }, 10000);
  }, []);

  const startBrowser = useCallback((speechText: string, preferMale = false) => {
    fallbackMaleRef.current = preferMale;
    if (typeof window === "undefined" || !("speechSynthesis" in window)) {
      setState("unsupported");
      return;
    }
    stopAll();
    chunksRef.current = speechChunks(speechText);
    nextChunkRef.current = 0;
    setState("speaking");
    speakNext();
  }, [speakNext, stopAll]);

  // Поток: фразы синтезируются на машине ассистента по одной, звучит первый
  // готовый фрагмент, следующий подготавливается в фоне — прослушивание
  // начинается сразу, не дожидаясь озвучки всего текста (T348).
  const runStream = useCallback(async (speechText: string, selectedVoice: string, token: number) => {
    const chunks = speechChunks(speechText, STREAM_CHUNK_MAX);
    const inflight = new Map<number, Promise<string>>();
    const ensure = (i: number): Promise<string> => {
      const pending = inflight.get(i);
      if (pending) return pending;
      const job = synthesizeSpeech(chunks[i], selectedVoice)
        .finally(() => inflight.delete(i));
      inflight.set(i, job);
      return job;
    };
    for (let i = 0; i < chunks.length; i += 1) {
      if (token !== streamTokenRef.current) return;
      const current = ensure(i);
      // Следующий фрагмент синтезируется, пока звучит текущий.
      if (i + 1 < chunks.length) void ensure(i + 1).catch(() => {});
      let file: string;
      try {
        // T478: серверный таймаут 20 с + клиентский потолок 45 с —
        // зависший синтез не может замолчить озвучку дольше минуты.
        file = await Promise.race([
          current,
          new Promise<never>((_, reject) =>
            window.setTimeout(() => reject(new Error("tts timeout")), 45000),
          ),
        ]);
      } catch {
        if (token !== streamTokenRef.current) return;
        // Нейроголос недоступен (сеть, синтезатор или ступор) — не молчим
        // и не начинаем текст заново: дочитываем ТОЛЬКО остаток голосом
        // браузера (без знаков ударения — браузер читает мету буквально).
        setNote("Живой голос недоступен (лимит синтеза) — дочитываю голосом браузера");
        startBrowser(stripStress(chunks.slice(i).join(" ")), selectedVoice !== VOICE_ID_SV);
        return;
      }
      if (token !== streamTokenRef.current) return;
      setState("speaking");
      setNote("");
      // T478 v3: у фрагмента два разных исхода. «Прозвучал» (onended,
      // либо ошибка ПОСЛЕ старта, либо пропавший onended — watchdog конца)
      // — идём к следующему. «Не прозвучал» (битый/пустой mp3, отказ play(),
      // нет старта за 10 с) — остаток текста дочитывает браузерный голос:
      // тихий пропуск ломал озвучку целиком без единой ошибки в UI.
      const played = await new Promise<boolean>((resolve) => {
        const audio = new Audio(inboxUrl(file));
        if (currentAudio) currentAudio.pause();
        currentAudio = audio;
        audioRef.current = audio;
        let finished = false;
        let started = false;
        let startWatch = 0;
        let endWatch = 0;
        const cleanup = () => {
          clearTimeout(startWatch);
          clearTimeout(endWatch);
          audio.onended = null;
          audio.onerror = null;
          audio.onplaying = null;
        };
        const finish = (ok: boolean) => {
          if (finished) return;
          finished = true;
          cleanup();
          audio.pause();
          if (currentAudio === audio) currentAudio = null;
          if (audioRef.current === audio) audioRef.current = null;
          resolve(ok);
        };
        audio.onended = () => finish(true);
        audio.onerror = () => finish(started);
        audio.onplaying = () => {
          started = true;
          clearTimeout(startWatch);
          // Watchdog КОНЦА фрагмента: пропавший onended (зависший элемент
          // воспроизведения) больше не останавливает поток навсегда.
          // Граница — по длительности файла; без метаданных — 60 с, потолок 120 с.
          clearTimeout(endWatch);
          const dur = Number.isFinite(audio.duration) ? audio.duration : 0;
          const limit = dur > 0 ? dur * 1500 + 5000 : 60000;
          endWatch = window.setTimeout(() => finish(true), Math.min(120000, limit));
        };
        // T478: фрагмент не начал звучать за 10 с (битый файл, ступор
        // браузера) — это провал нейроголоса, а не «конец фрагмента».
        startWatch = window.setTimeout(() => {
          if (!started) finish(false);
        }, 10000);
        audio.play().catch(() => finish(false));
      });
      if (token !== streamTokenRef.current) return;
      if (!played) {
        setNote("Живой голос недоступен (лимит синтеза) — дочитываю голосом браузера");
        startBrowser(stripStress(chunks.slice(i).join(" ")), selectedVoice !== VOICE_ID_SV);
        return;
      }
    }
    if (token !== streamTokenRef.current) return;
    setState("idle");
    setNote("");
  }, [startBrowser]);

  const start = useCallback(async () => {
    const selectedVoice = compact ? readSavedVoice() : voice;
    const cleaned = plainSpeechText(text);
    if (!cleaned.trim()) return;
    stopAll();
    const token = streamTokenRef.current;
    setState("preparing");
    setNote("Подготавливаю озвучку…");
    // Словарь 3,8 МБ нужен только озвучке, а не каждому открытию карточки.
    if (selectedVoice !== VOICE_ID_BROWSER) await loadStressDictionary();
    if (token !== streamTokenRef.current) return;
    // Нормализация для синтеза (T348): «~1-2 с» → «примерно одну-две секунды»,
    // слэши → «или», ё и ударения. Знаки ударения — только нейроголосу:
    // браузерный запасной голос может прочесть мету буквально.
    const speechText = normalizeRussianSpeech(cleaned, {
      stress: selectedVoice !== VOICE_ID_BROWSER,
    });
    if (!speechText) { setState("idle"); return; }
    setNote("");
    if (selectedVoice === VOICE_ID_BROWSER) {
      startBrowser(speechText);
      return;
    }
    setNote("Озвучиваю на лету нейроголосом…");
    await runStream(speechText, selectedVoice, token);
  }, [compact, runStream, startBrowser, stopAll, text, voice]);

  const pauseOrResume = useCallback(() => {
    const audio = audioRef.current;
    if (audio) {
      if (state === "paused") {
        void audio.play();
        setState("speaking");
      } else {
        audio.pause();
        setState("paused");
      }
      return;
    }
    if (state === "paused") {
      window.speechSynthesis.resume();
      setState("speaking");
    } else {
      window.speechSynthesis.pause();
      setState("paused");
    }
  }, [state]);

  const stop = useCallback(() => {
    stopAll();
    setState("idle");
    setNote("");
  }, [stopAll]);

  // Копирование блока (T472): в буфер уходит исходный markdown-текст —
  // при вставке в чат/документ сохраняются заголовки, таблицы и списки.
  const copyText = useCallback(async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1200);
    } catch { /* буфер может быть недоступен — не мешаем */ }
  }, [text]);

  const busy = state === "preparing" || state === "speaking" || state === "paused";
  const voiceTitle = voice === VOICE_ID_BROWSER
    ? "Синтез браузера (Милена): без сети, но механический"
    : "Живой нейроголос синтезируется на машине ассистента (edge-tts), потоково";
  // Компактный режим (блоки): только кнопка со значком, без селектора и
  // подписей — голос берём тот, что выбран в полном селекторе (localStorage).
  const buttonClass = compact
    ? "px-1.5 py-0.5 rounded-md bg-transparent border border-edge text-[0.75rem] text-muted hover:text-text hover:bg-panel-2"
    : "px-2 py-1 rounded-md bg-panel-2 border border-edge text-[0.75rem] text-text hover:bg-accent/10 hover:text-accent-2";
  const controlClass = compact
    ? "px-1.5 py-0.5 rounded-md bg-transparent border border-edge text-[0.6875rem] text-muted hover:text-text"
    : "px-2 py-1 rounded-md bg-panel-2 border border-edge text-[0.75rem] text-muted hover:text-text";
  return (
    <div className="flex items-center gap-1.5 shrink-0">
      <button
        type="button"
        onClick={copyText}
        className={controlClass}
        aria-label="Копировать"
        title={copied ? "Скопировано" : "Скопировать блок с форматированием (markdown)" }
      >
        {copied ? "✓" : "⧉" }
      </button>
      {!compact && (
      <select
        value={voice}
        onChange={(event) => {
          const next = event.target.value;
          setVoice(next);
          // T677: выбранный голос чата — он же голос системного уведомления
          // «Требуется ручное действие»; серверу шлём только нейроголос.
          if (next !== VOICE_ID_BROWSER) void saveVoiceSettings({ neural: next }).catch(() => {});
          try {
            window.localStorage.setItem(VOICE_STORAGE_KEY, next);
          } catch {
            /* без localStorage — выбор живёт до перезагрузки */
          }
        }}
        className="max-w-44 rounded-md border border-edge bg-panel-2 px-1.5 py-1 text-[0.6875rem] text-muted"
        aria-label="Выбрать голос для озвучивания"
        title={voiceTitle}
        disabled={busy}
      >
        {NEURAL_VOICES.map((option) => (
          <option key={option.id} value={option.id}>
            {option.label}
          </option>
        ))}
      </select>
      )}
      {state === "preparing" ? (
        <>
          <span className="text-[0.6875rem] text-muted animate-pulse" role="status" title={note || "Готовлю аудио…"}>
            ⏳{compact ? "" : ` ${note || "Готовлю аудио…"}`}
          </span>
          {/* T478: подготовка тоже останавливаема — зависший синтез можно
              снять кнопкой и нажать «прослушать» заново. */}
          <button
            type="button"
            onClick={stop}
            className={controlClass}
            aria-label="Остановить озвучивание"
          >
            {compact ? "■" : "■ Стоп"}
          </button>
        </>
      ) : state === "speaking" || state === "paused" ? (
        <>
          <button
            type="button"
            onClick={pauseOrResume}
            className={controlClass}
            aria-label={state === "paused" ? "Продолжить озвучивание" : "Поставить озвучивание на паузу"}
          >
            {state === "paused" ? (compact ? "▶" : "▶ Продолжить") : (compact ? "⏸" : "⏸ Пауза")}
          </button>
          <button
            type="button"
            onClick={stop}
            className={controlClass}
            aria-label="Остановить озвучивание"
          >
            {compact ? "■" : "■ Стоп"}
          </button>
        </>
      ) : (
        <button
          type="button"
          onClick={start}
          className={buttonClass}
          aria-label={label}
          title={voiceTitle}
        >
          {compact ? "🔊" : `🔊 ${label}`}
        </button>
      )}
      {(state === "error" || state === "unsupported") && (
        <span className="text-[0.6875rem] text-muted" role="status" title={
          state === "unsupported"
            ? "Озвучивание не поддерживается браузером"
            : "Не удалось озвучить"}>
          ⚠
        </span>
      )}
      {note && state !== "preparing" && !compact && (
        <span className="text-[0.6875rem] text-muted" role="status">
          {note}
        </span>
      )}
    </div>
  );
}
