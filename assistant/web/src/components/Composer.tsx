import { useEffect, useRef, useState } from "react";
import { addNote, createSkill, createTask, runTask, uploadFiles } from "../api";
import type { TaskStatus } from "../types";
import { useSpeech } from "../hooks/useSpeech";

function ModeChip({
  active,
  onClick,
  title,
  children,
}: {
  active: boolean;
  onClick: () => void;
  title?: string;
  children: React.ReactNode;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      title={title}
      className={`px-2.5 py-1 rounded-lg text-xs border transition-colors ${
        active
          ? "border-accent bg-accent/15 text-accent-2"
          : "border-edge bg-panel text-muted hover:text-text"
      }`}
    >
      {children}
    </button>
  );
}

function MicIcon({ className }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
    >
      {/* микрофон */}
      <rect x="9" y="2" width="6" height="12" rx="3" />
      <path d="M5 10a7 7 0 0 0 14 0" />
      <line x1="12" y1="19" x2="12" y2="22" />
    </svg>
  );
}

export default function Composer({
  onCreated,
  taskId,
  taskStatus,
}: {
  /** Вызывается после создания задачи (при постановке) — открывает её в UI. */
  onCreated?: (id: string) => void;
  /** Когда задана — композер работает как блок уточнений/комментариев
   *  для ЭТОЙ задачи (поле ввода под блоком решения). */
  taskId?: string;
  taskStatus?: TaskStatus;
}) {
  const [text, setText] = useState("");
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [noteOk, setNoteOk] = useState<string | null>(null);
  const [sentOk, setSentOk] = useState<string | null>(null);
  // Типизированная задача (навык) v2 (T015): отдельная группа с контекстом и
  // опытом; включаемость (enabled) и тип запуска — вручную или по расписанию
  // (свободный формат, валидирует ИИ-агент) с опциональной длительностью.
  const [skillMode, setSkillMode] = useState(false);
  const [skillName, setSkillName] = useState("");
  const [skillEnabled, setSkillEnabled] = useState(true);
  const [runMode, setRunMode] = useState<"manual" | "schedule">("manual");
  const [scheduleText, setScheduleText] = useState("");
  // срок действия и фоновый интервал (T049)
  const [skillDurationMin, setSkillDurationMin] = useState("");
  const [skillUntil, setSkillUntil] = useState("");
  const [skillIntervalMin, setSkillIntervalMin] = useState("");
  // момент последнего ввода (клавиатура или распознанная речь) — для авто-отправки
  const [lastFeedAt, setLastFeedAt] = useState(() => Date.now());
  const dropRef = useRef<HTMLDivElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const taRef = useRef<HTMLTextAreaElement>(null);

  const onSpeak = (t: string) => {
    setText((prev) => (prev ? prev + " " + t : t));
    setLastFeedAt(Date.now());
  };
  const { listening, toggle, stop } = useSpeech(onSpeak);

  const onChange = (e: React.ChangeEvent<HTMLTextAreaElement>) => {
    setText(e.target.value);
    setLastFeedAt(Date.now());
  };

  // авторост поля ввода: при вводе/голосе текст растёт до ~половины экрана;
  // после отправки (text пустой) поле возвращается к исходной высоте
  useEffect(() => {
    const el = taRef.current;
    if (!el) return;
    if (!text) {
      // полностью убираем инлайн-высоту — поле возвращается к rows=1
      el.style.height = "";
      el.style.overflowY = "hidden";
      return;
    }
    el.style.height = "auto";
    const max = Math.round(window.innerHeight * 0.5);
    el.style.height = Math.min(el.scrollHeight, max) + "px";
    el.style.overflowY = el.scrollHeight > max ? "auto" : "hidden";
  }, [text]);

  const addFiles = (list: FileList | File[]) => {
    setFiles((prev) => [...prev, ...Array.from(list)].slice(0, 8));
  };

  const isComment = Boolean(taskId);
  const canResume = isComment &&
    (taskStatus === "done" || taskStatus === "blocked");

  const submit = async (resume = false) => {
    if (busy) return;
    if (!text.trim() && files.length === 0) return;
    // сообщение уходит в чат — голосовую запись выключаем: волна и активный
    // микрофон гаснут автоматически (иначе запись продолжала бы «слушать»)
    stop();
    setBusy(true);
    setError(null);
    setNoteOk(null);
    setSentOk(null);
    try {
      if (isComment) {
        // поле ввода под блоком решения — уточнение по текущей задаче
        const rels = files.length ? await uploadFiles(files) : [];
        const updated = await addNote(taskId!, text.trim(), resume, rels);
        setText("");
        setFiles([]);
        // баг 23.10: сообщение «стиралось, но не появлялось» — панель чата
        // ждала WS-события task:status и перечитывала задачу с задержкой.
        // Сигнализируем панели напрямую: она сразу перечитает задачу и
        // покажет заметку мгновенно (WS остаётся фолбэком).
        window.dispatchEvent(new CustomEvent("task:note-sent", { detail: { id: taskId } }));
        setNoteOk(
          resume && updated.status === "open"
            ? "✓ Уточнение добавлено — задача снова в работе."
            : "✓ Уточнение добавлено к задаче."
        );
        return;
      }
      const rels = files.length ? await uploadFiles(files) : [];
      if (skillMode) {
        // Навык v3 (T030): создаём ШАБЛОН (skill.md), не задачу. Задачи
        // порождаются при запусках: вручную (▶ Запустить) или по расписанию.
        const sk = await createSkill({
          name: skillName.trim() || undefined,
          text: text.trim(),
          enabled: skillEnabled,
          run_mode: runMode,
          schedule_text:
            runMode === "schedule" ? scheduleText.trim() : undefined,
          update_interval_min:
            runMode === "schedule" && skillIntervalMin
              ? Number(skillIntervalMin)
              : 0,
          duration_min: skillDurationMin ? Number(skillDurationMin) : 0,
          until: skillUntil || "",
        });
        setText("");
        setFiles([]);
        setSkillMode(false);
        setSkillName("");
        setRunMode("manual");
        setSkillEnabled(true);
        setScheduleText("");
        setSkillDurationMin("");
        setSkillUntil("");
        setSkillIntervalMin("");
        setSentOk(
          `✓ Навык-шаблон «${sk.name}» создан — редактируйте и запускайте в панели слева.`
        );
        return;
      }
      const task = await createTask({
        text: text.trim(),
        attachments: rels,
        source: "web",
      });
      if (task.duplicate_of) {
        setError(`Это уже есть в задаче ${task.duplicate_of} — не дублирую.`);
        onCreated?.(task.duplicate_of);
      } else {
        // новая задача всегда открывается как выбранная
        onCreated?.(task.id);
        if (task.status === "scheduled") {
          setError(`Расписание создано: запуск планировщиком по расписанию.`);
        } else if (task.status !== "done" && !(task.children || []).length) {
          // большие задачи сервер уже разбил на подзадачи и запустил их
          await runTask(task.id);
        }
      }
      setText("");
      setFiles([]);
      setSkillMode(false);
      setSkillName("");
      setRunMode("manual");
      setSkillEnabled(true);
      setScheduleText("");
      setSkillDurationMin("");
      setSkillUntil("");
      setSkillIntervalMin("");
      setSentOk("✓ Задача поставлена — открыта справа в списке.");
    } catch (e) {
      setError(e instanceof Error ? e.message : "Ошибка при создании");
    } finally {
      setBusy(false);
    }
  };

  /** Единая точка отправки: и Enter, и кнопка идут через неё. */
  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (busy) return;
    if (isComment) void submit(canResume);
    else void submit(false);
  };

  // голос: 15 с без новых слов — текст отправляется автоматически
  // (для решённой/заблокированной задачи — с возобновлением)
  useEffect(() => {
    if (!listening) return;
    const resumeMode = Boolean(isComment && canResume);
    const t = window.setInterval(() => {
      if (Date.now() - lastFeedAt >= 15_000) {
        if (text.trim() || files.length) {
          stop(); // выключаем запись — текст уже набран
          void submit(resumeMode);
        }
      }
    }, 1_000);
    return () => window.clearInterval(t);
  }, [listening, lastFeedAt, text.trim(), files.length, isComment, canResume]);

  return (
    <div
      ref={dropRef}
      className="border-t border-edge bg-panel p-3"
      onDragOver={(e) => e.preventDefault()}
      onDrop={(e) => {
        e.preventDefault();
        addFiles(e.dataTransfer.files);
      }}
    >
      {isComment && (
        <div className="mb-2 flex items-center gap-2 flex-wrap text-[11px] text-muted">
          <span>
            ✏️ Уточнение по задаче{" "}
            <span className="text-accent-2 font-medium">{taskId}</span> — попадает
            в её решение как комментарий.
          </span>
          {canResume && (
            <span className="text-warn">
              Задача {taskStatus === "done" ? "решена" : "заблокирована"}
              {" "}— «Отправить и возобновить» вернёт её в работу.
            </span>
          )}
        </div>
      )}

      {files.length > 0 && (
        <div className="mb-2">
          <div className="text-xs text-muted mb-1">
            Прикреплено файлов: {files.length}
          </div>
          <div className="flex flex-wrap gap-2">
            {files.map((f, i) => (
              <span
                key={i}
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs"
              >
                📎 {f.name}{" "}
                <span className="text-muted">({(f.size / 1024).toFixed(0)} КБ)</span>
                <button
                  className="ml-2 text-bad"
                  onClick={() => setFiles(files.filter((_, j) => j !== i))}
                >
                  ×
                </button>
              </span>
            ))}
          </div>
        </div>
      )}

      {!isComment && (
        <div className="mb-2 flex flex-wrap items-center gap-2">
          <ModeChip
            active={skillMode}
            onClick={() => setSkillMode((v) => !v)}
            title="Типизированная задача: навык с контекстом и накоплением опыта"
          >
            🧩 Навык
          </ModeChip>
          {skillMode && (
            <>
              <label className="flex items-center gap-1 text-xs text-muted">
                <input
                  type="checkbox"
                  checked={skillEnabled}
                  onChange={(e) => setSkillEnabled(e.target.checked)}
                  className="accent-accent"
                />
                включён
              </label>
              <select
                value={runMode}
                onChange={(e) =>
                  setRunMode(e.target.value as "manual" | "schedule")
                }
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent"
              >
                <option value="manual">Вручную</option>
                <option value="schedule">⏰ По расписанию</option>
              </select>
              {runMode === "schedule" && (
                <input
                  value={scheduleText}
                  onChange={(e) => setScheduleText(e.target.value)}
                  placeholder='напр. "каждый день в 10:00" или cron "0 10 * * *"'
                  title="Расписание в свободной форме — при срабатывании ИИ-агент его валидирует"
                  className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-72"
                />
              )}
              {runMode === "schedule" && (
                <input
                  type="number"
                  min={1}
                  value={skillIntervalMin}
                  onChange={(e) => setSkillIntervalMin(e.target.value)}
                  placeholder="интервал, мин"
                  title="Интервал обновления фонового процесса (если без cron): запуск каждые N минут"
                  className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-32"
                />
              )}
              <input
                type="number"
                min={0}
                value={skillDurationMin}
                onChange={(e) => setSkillDurationMin(e.target.value)}
                placeholder="длится, мин (0 — ∞)"
                title="Сколько должен выполняться навык в минутах от создания (0 — бессрочно)"
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-36"
              />
              <input
                value={skillUntil}
                onChange={(e) => setSkillUntil(e.target.value)}
                placeholder="до ГГГГ-ММ-ДД ЧЧ:ММ"
                title="«До скольки времени»: дата/время окончания работы навыка (пусто — бессрочно)"
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-48"
              />
              <input
                value={skillName}
                onChange={(e) => setSkillName(e.target.value)}
                placeholder='имя навыка, напр. "oms-duty" (пусто — из текста)'
                title="Имя навыка: группы типизированных задач с общим опытом"
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-52"
              />
            </>
          )}
        </div>
      )}

      <input
        ref={fileRef}
        type="file"
        multiple
        className="hidden"
        onChange={(e) => {
          if (e.target.files) addFiles(e.target.files);
          e.target.value = "";
        }}
      />
      <form onSubmit={handleSubmit} className="flex items-end gap-2">
        <button
          type="button"
          onClick={() => fileRef.current?.click()}
          title="Прикрепить файлы"
          className="shrink-0 h-[52px] px-2.5 rounded-xl bg-panel-2 border border-edge text-lg hover:bg-accent/10 hover:text-accent-2"
        >
          📎
        </button>
        <div className="flex-1 flex items-start gap-2 rounded-xl bg-surface border border-edge focus-within:border-accent px-3 py-2">
          <textarea
            ref={taRef}
            value={text}
            onChange={onChange}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey) {
                e.preventDefault();
                // Enter вызывает submit() напрямую: requestSubmit() по спецификации
                // молча ничего не делает, если дефолтная кнопка формы disabled
                // (busy / гонка состояния) — выглядело как «нажал, а не ушло».
                void submit(isComment ? canResume : false);
              }
            }}
            rows={1}
            placeholder={
              isComment
                ? canResume
                  ? "Что изменить в задаче?"
                  : "Комментарий или уточнение по этой задаче…"
                : "О чём напомнить или что решить?"
            }
            className="flex-1 bg-transparent resize-none outline-none text-[15px] leading-snug placeholder:text-muted text-left align-top"
          />
          <div className="shrink-0 flex items-center gap-2">
            {listening && (
              <div className="mic-wave" aria-hidden="true">
                <span className="mic-wave__bar" />
                <span className="mic-wave__bar" />
                <span className="mic-wave__bar" />
                <span className="mic-wave__bar" />
                <span className="mic-wave__bar" />
              </div>
            )}
            <button
              type="button"
              onClick={toggle}
              title={
                listening
                  ? "Остановить запись (авточерез 30 с тишины)"
                  : "Голосовой ввод (Chrome)"
              }
              className={`relative shrink-0 w-9 h-9 rounded-full flex items-center justify-center transition-colors ${
                listening
                  ? "mic-recording-ring bg-bad text-white"
                  : "bg-panel-2 text-muted hover:text-accent-2 hover:bg-accent/10"
              }`}
            >
              <MicIcon className="w-4 h-4" />
            </button>
          </div>
        </div>

        {isComment ? (
          <button
            type="submit"
            disabled={busy || !text.trim()}
            title="Отправить уточнение к задаче"
            className="shrink-0 h-[52px] px-3.5 rounded-xl text-sm font-medium bg-accent
              text-white hover:bg-accent-2 disabled:opacity-40 disabled:cursor-not-allowed"
          >
            {busy ? "…" : "Отправить"}
          </button>
        ) : (
          <button
            type="submit"
            disabled={busy || (!text.trim() && files.length === 0)}
            className="shrink-0 px-4 h-[52px] rounded-xl bg-accent text-white font-medium hover:bg-accent-2 disabled:opacity-40 disabled:cursor-not-allowed"
          >
            {busy ? "…" : "Отправить"}
          </button>
        )}
      </form>

      {noteOk && <div className="mt-2 text-sm text-ok">{noteOk}</div>}
      {sentOk && <div className="mt-2 text-sm text-ok">{sentOk}</div>}
      {error && <div className="mt-2 text-sm text-warn">{error}</div>}
      {!isComment && (
        <div className="mt-1.5 text-xs text-muted">
          Можно 🎤 голосом, 📎 файлами (pdf, xlsx, картинки…) и 🧩 навыком
          (вручную или по расписанию)
        </div>
      )}
    </div>
  );
}
