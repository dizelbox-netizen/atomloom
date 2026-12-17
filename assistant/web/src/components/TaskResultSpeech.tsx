import { useEffect, useRef, useState } from "react";
import { Icon } from "../ui/Icon";
import { useSpeechVoices } from "../hooks/useSpeechVoices";
import { setVoice as saveVoiceSettings } from "../api";
import { loadStressDictionary, normalizeRussianSpeech } from "../speechRu";
import {
  DEFAULT_VOICE, listenSpeechSettings, NEURAL_VOICES, readSavedVoice, readSpeechSetting, saveSpeechSetting,
  SpeechPlayer, VOICE_ID_BROWSER, VOICE_STORAGE_KEY, type Phase,
} from "../speechPlayer";

export { DEFAULT_VOICE, NEURAL_VOICES, VOICE_ID_BROWSER, VOICE_STORAGE_KEY } from "../speechPlayer";

const RATE_KEY = "assistant.taskSpeech.rate";
const DICT_KEY = "assistant.taskSpeech.dictionary";
const rates = [0.8, 0.9, 1, 1.1, 1.25, 1.5];

/** Убирает Markdown-разметку перед передачей текста в синтез речи. */
export function plainSpeechText(markdown: string): string {
  return markdown
    .replace(/\r\n?/g, "\n")
    .replace(/```mermaid[\s\S]*?```/gi, " ")
    .replace(/```[\s\S]*?```/g, " ")
    .replace(/!\[([^\]]*)\]\([^)]+\)/g, "$1")
    .replace(/\[([^\]]+)\]\([^)]+\)/g, "$1")
    .replace(/https?:\/\/\S+/g, " ")
    .replace(/:::details\s+([^\n]+)/g, "$1")
    .replace(/:::(?:info|tip|ok|warn|danger)\s*/gi, "")
    .replace(/:::/g, "")
    .replace(/^#{1,6}\s*(.+)$/gm, "$1.")
    .replace(/^\s*[-*+]\s+/gm, "")
    .replace(/^[ \t]*\d{1,3}[.)][ \t]+/gm, "")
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
export function speechChunks(text: string, maxLength = 220, initialLength = maxLength): string[] {
  maxLength = Math.max(1, Math.trunc(maxLength) || 220);
  const chunks: string[] = [];
  let limit = Math.min(maxLength, Math.max(1, Math.trunc(initialLength) || maxLength));
  let current = "";
  const sentences: string[] = [];
  let sentenceStart = 0;
  for (let i = 0; i < text.length; i += 1) {
    if (!".!?…".includes(text[i])) continue;
    if (text[i] === "." && /\d/.test(text[i + 1] ?? "")) continue;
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
    const parts = trimmed.length > limit ? trimmed.split(/\s+/).flatMap(word => {
      const slices = [];
      for (let i = 0; i < word.length; i += maxLength) slices.push(word.slice(i, i + maxLength));
      return slices;
    }) : [trimmed];
    for (const part of parts) {
      const next = current ? `${current} ${part}` : part;
      if (current && next.length > limit) {
        limit = maxLength;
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

type Reading = { chunks: string[]; voice: string; text: string; dictionary: string; preview: boolean };
const readRate = () => rates.find(v => v === Number(readSpeechSetting(RATE_KEY))) ?? 1;

export default function TaskResultSpeech({ text, label = "Прослушать", compact = false, hideCopy = false }: {
  text: string; label?: string; compact?: boolean; hideCopy?: boolean;
}) {
  const [voice, setVoice] = useState(() => readSavedVoice());
  const [slow, setSlow] = useState(false);
  const [rate, setRate] = useState(readRate);
  const [dictionary, setDictionary] = useState(() => readSpeechSetting(DICT_KEY));
  const [editing, setEditing] = useState(false);
  const [sample, setSample] = useState("Договор создан. В каталоге 22 задачи. Проверка заняла 2,5 секунды.");
  const [phase, setPhase] = useState<Phase>("idle");
  const [index, setIndex] = useState(0);
  const [message, setMessage] = useState("");
  const [copied, setCopied] = useState(false);
  const player = useRef<SpeechPlayer>();
  const [previous, setReading] = useState<Reading>();
  const timer = useRef<number>();
  const busy = phase !== "idle" && phase !== "error";
  const voices = useSpeechVoices(!compact || busy || phase === "error");
  const preferredLocal = voices.find(v => v.id.startsWith("piper-"))?.id ?? DEFAULT_VOICE;
  const online = voice.startsWith("ru-RU-");
  const local = voices.find(v => v.id === (voice === "ru-RU-SvetlanaNeural" ? "piper-irina" : DEFAULT_VOICE))
    ?? voices.find(v => v.id.startsWith("piper-"));
  useEffect(() => {
    setSlow(false);
    if (!online || phase !== "preparing" || !previous) return;
    const delay = window.setTimeout(() => setSlow(true), 3000);
    return () => clearTimeout(delay);
  }, [phase, index, online, previous]);
  useEffect(() => () => {
    player.current?.stop(true);
    clearTimeout(timer.current);
  }, []);
  useEffect(() => {
    if (compact || busy) return;
    const refresh = () => {
      setVoice(readSavedVoice(preferredLocal));
      setRate(readRate());
      setDictionary(readSpeechSetting(DICT_KEY));
    };
    if (phase === "idle") refresh();
    return listenSpeechSettings(refresh);
  }, [compact, busy, phase, preferredLocal]);
  const retry = phase === "error" && previous && !previous.preview && previous.text === text && previous.voice === voice
    && previous.dictionary === dictionary;
  const start = async (preview = false, localVoice?: string) => {
    const source = preview ? sample : text;
    const selected = localVoice ?? (retry && !preview ? voice : readSavedVoice(preferredLocal));
    const dict = readSpeechSetting(DICT_KEY);
    const saved = previous;
    const continueLocally = localVoice && saved && saved.preview === preview
      && saved.text === source && saved.dictionary === dict && saved.voice.startsWith("ru-RU-");
    const resume = continueLocally || (!preview && retry && saved?.voice === selected && saved.dictionary === dict);
    const offset = resume ? index : 0;
    const session = new SpeechPlayer((state, i, error) => {
      setPhase(state);
      setIndex(i);
      setMessage(error ?? "");
    });
    session.activate();
    player.current = session;
    setPhase("preparing");
    setIndex(offset);
    setVoice(selected);
    setMessage("");
    if (!preview) setEditing(false);
    try {
      let current = saved;
      if (continueLocally) {
        // Оставляем исходные границы фраз, чтобы точно продолжить с места сбоя.
        current = { ...saved, voice: selected };
      } else if (!resume) {
        setReading(undefined);
        const neural = selected !== VOICE_ID_BROWSER;
        if (neural) await loadStressDictionary();
        if (session.cancelled) return;
        const prepared = normalizeRussianSpeech(plainSpeechText(source), { stress: neural, dictionary: dict });
        // Меньше ждать до первой фразы. Остальные готовятся во время чтения.
        const chunks = neural ? speechChunks(prepared, 290, 120) : speechChunks(prepared, 190);
        if (!chunks.length) throw new Error("В этом блоке нет текста для чтения");
        current = { chunks, text: source, voice: selected, dictionary: dict, preview };
      }
      if (!current) throw new Error("Не удалось подготовить текст");
      setReading(current);
      await session.run(current.chunks, selected, readRate(), offset);
    } catch (e) {
      if (session.cancelled) return;
      session.stop(true);
      setPhase("error");
      setMessage(e instanceof Error ? e.message : "Не удалось подготовить текст");
    }
  };
  const copyText = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      clearTimeout(timer.current);
      timer.current = window.setTimeout(() => setCopied(false), 1200);
    } catch { /* Буфер обмена недоступен. */ }
  };
  const control = "speech-button";
  const title = NEURAL_VOICES.find(v => v.id === voice)?.label;
  const progress = previous && previous.chunks.length > 1 ? (index + 1) + " / " + previous.chunks.length : "";
  const error = phase === "error";
  const waiting = phase === "preparing" && slow && online;
  const recovery = online && previous?.voice === voice && (error || waiting) ? local : undefined;
  const localName = recovery?.label.split(" · ")[0];
  const localAction = (index ? "Продолжить локально" : "Слушать локально") + " · " + localName;
  const summary = message === "Сервис Microsoft не ответил за две попытки" ? "Microsoft не ответил" : message;
  const counter = progress && <span className="speech-count" aria-label={"Фрагмент " + progress}>{progress}</span>;
  return (
    <div className={"speech-controls" + (compact ? " is-compact" : "")}>
      <div className="speech-toolbar">
        {!hideCopy && <button type="button" onClick={copyText} className="speech-icon" aria-label="Копировать"
          title={copied ? "Скопировано" : "Копировать с форматированием"}>
          {copied ? "✓" : <Icon name="copy" size={15} />}
        </button>}
        {!compact && <>
          <select value={voice} disabled={busy} className="speech-button speech-voice"
            aria-label="Выбрать голос для озвучивания"
            title={voice === DEFAULT_VOICE ? "Дикторский голос. Работает на этом компьютере" : title}
            onChange={event => {
              const next = event.target.value;
              setVoice(next);
              if (error) setPhase("idle");
              saveSpeechSetting(VOICE_STORAGE_KEY, next);
              if (next !== VOICE_ID_BROWSER) void saveVoiceSettings({ neural: next }).catch(() => {});
            }}>
            {!voices.some(v => v.id === voice) && <option disabled value={voice}>{title} · недоступен</option>}
            {voices.map(v => <option key={v.id} value={v.id}>{v.label}</option>)}
          </select>
          <select value={rate} disabled={busy} className="speech-button speech-speed" aria-label="Скорость чтения"
            onChange={event => saveSpeechSetting(RATE_KEY, event.target.value)}>
            {rates.map(v => <option key={v} value={v}>{String(v).replace(".", ",")}×</option>)}
          </select>
        </>}
        {!busy && !retry && <button type="button" className={compact ? "speech-icon" : "speech-button speech-primary"}
          onClick={() => start()} aria-label={label} title={label + " · " + title}>
          <Icon name={compact ? "listen" : "play"} size={compact ? 16 : 14} />{!compact && label}
        </button>}
        {busy && <>
          {phase === "preparing" ? <span role="status" className="speech-loading" aria-label="Готовлю озвучивание">
            {compact ? "…" : "Готовлю…"}
          </span> :
            <button type="button" className={compact ? "speech-icon" : control} onClick={() => player.current?.toggle()}
              aria-label={phase === "paused" ? "Продолжить озвучивание" : "Поставить озвучивание на паузу"}>
              <Icon name={phase === "paused" ? "play" : "pause"} size={15} />
              {!compact && (phase === "paused" ? "Продолжить" : "Пауза")}
            </button>}
          <button type="button" className={compact ? "speech-icon" : control} aria-label="Остановить озвучивание"
            onClick={() => player.current?.stop()}><Icon name="stop" size={14} />{!compact && "Стоп"}</button>
          {!waiting && counter}
          {previous?.preview && <span className="text-xs text-muted">Проверка голоса</span>}
        </>}
        {!compact && !busy && <button type="button" className={control} aria-expanded={editing}
          onClick={() => setEditing(!editing)}>Произношение</button>}
      </div>
      {!compact && !busy && online && !error &&
        <p className="speech-privacy">Для озвучивания текст передаётся в Microsoft.</p>}
      {(error || waiting) && <div className="speech-notice" data-error={error}>
        <div className="speech-status">
          <Icon name="notice" size={15} />
          <span role="status" title={error ? message : undefined}>{error ? summary : "Жду ответа Microsoft…"}</span>
          {counter}
          {error && <button type="button" className="speech-icon" aria-label="Закрыть сообщение об озвучивании"
            onClick={() => { setPhase("idle"); setMessage(""); }}><Icon name="close" size={15} /></button>}
        </div>
        {(recovery || retry) && <div className="speech-recovery">
          {recovery && <button type="button" className="speech-button speech-primary"
            title={localAction + ". Только для этого чтения"} aria-label={localAction}
            onClick={() => start(previous?.preview ?? false, recovery.id)}>
            <Icon name="play" size={14} /><span><span className="speech-action-verb">{index ? "Продолжить " : "Слушать "}</span>локально · {localName}</span>
          </button>}
          {retry && <button type="button" className="speech-button" onClick={() => start()}
            aria-label="Повторить фрагмент" title={"Повторить фрагмент · " + title}>
            <Icon name="retry" size={14} />Повторить
          </button>}
        </div>}
      </div>}
      {editing && <div className="min-w-0 basis-full space-y-2 rounded-lg border border-edge bg-panel-2 p-2 text-xs text-muted">
        <label className="block">Словарь этого браузера. По одной замене на строку. Ударную гласную выделите заглавной буквой.
          <textarea className="mt-1 block w-full rounded-md border border-edge bg-panel p-2 text-text" rows={3}
            aria-label="Словарь произношения" disabled={busy} maxLength={4000} placeholder={"OMS = о эм эс\nкаталог = каталОг"}
            value={dictionary} onChange={event => saveSpeechSetting(DICT_KEY, event.target.value)} />
        </label>
        <p>Изменения сохраняются автоматически. Исходный текст останется прежним.</p>
        <label className="block">Пример для проверки
          <textarea className="mt-1 block w-full rounded-md border border-edge bg-panel p-2 text-text" rows={2}
            aria-label="Пример для проверки" maxLength={250} disabled={busy}
            value={sample} onChange={event => setSample(event.target.value)} />
        </label>
        <button type="button" className={control} disabled={busy || !sample.trim()}
          onClick={() => start(true)}>Проверить голос</button>
        {voice === VOICE_ID_BROWSER && <p>Голос браузера читает замены, но может игнорировать ударения.</p>}
      </div>}
    </div>
  );
}
