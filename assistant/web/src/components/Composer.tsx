import { useEffect, useRef, useState } from "react";
import { addNote, createSkill, createTask, runTask, uploadFiles } from "../api";
import type { TaskRunner, TaskStatus } from "../types";
import { browserName, useSpeech } from "../hooks/useSpeech";
import { useDraft } from "../hooks/useDraft";
import { isBareConsent } from "../voiceConsent";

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

function PlusIcon({ className }: { className?: string }) {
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
      {/* плюс — как кнопка прикрепления в ChatGPT (вместо скрепки) */}
      <path d="M12 5v14" />
      <path d="M5 12h14" />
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
  const draftKey = taskId ? `assistant.draft.task.${taskId}` : "assistant.draft.new";
  const [text, setText] = useDraft(draftKey);
  const [files, setFiles] = useState<File[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [noteOk, setNoteOk] = useState<string | null>(null);
  // assistant-002 (13.11): тип сообщения владельца — определяет, как
  // ассистент его обработает (статус/объём/решение/отмена/обсуждение)
  const [noteKind, setNoteKind] = useState("auto");
  const [sentOk, setSentOk] = useState<string | null>(null);
  // T227: галочка «отправить результат на e-mail» (по умолчанию выключена)
  const [emailResult, setEmailResult] = useState(false);
  // T479: «Распараллелить» — советник разбивает задачу на этапы-флоу
  const [parallelize, setParallelize] = useState(false);
  // Типизированная задача (скил) v2 (T015): отдельная группа с контекстом и
  // опытом; включаемость (enabled) и тип запуска — вручную или по расписанию
  // (свободный формат, валидирует ИИ-агент) с опциональной длительностью.
  const [skillMode, setSkillMode] = useState(false);
  const [taskRunner, setTaskRunner] = useState<TaskRunner>("any");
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
  // T282: авто-отправка голосового текста после паузы — можно выключить;
  // состояние переживает перезагрузку страницы
  const [autoSend, setAutoSend] = useState(() => {
    try { return localStorage.getItem("assistant-voice-autosend") !== "0"; }
    catch { return false; }
  });
  // сколько секунд осталось до авто-отправки (для показа рядом с волной)
  const [autoIn, setAutoIn] = useState<number | null>(null);
  const dropRef = useRef<HTMLDivElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const taRef = useRef<HTMLTextAreaElement>(null);
  const submitting = useRef(false);
  const currentDraftKey = useRef(draftKey);
  currentDraftKey.current = draftKey;

  const onSpeak = (t: string) => {
    setText((prev) => (prev ? prev + " " + t : t));
    setLastFeedAt(Date.now());
  };
  const { listening, toggle, stop, error: speechError } = useSpeech(onSpeak, () => {
    // T282: любое распознанное звучание (даже недоговорённое) — это активность:
    // раньше учитывались только «финалы», и пауза между ними срывала диктовку
    setLastFeedAt(Date.now());
  });
  const stopSpeech = useRef(stop);
  stopSpeech.current = stop;
  const AUTOSEND_MS = 30_000; // пауза после последнего слова до авто-отправки

  /** Включение записи (T282, фикс №2): обязаны сбросить таймер авто-отправки.
   *  Раньше lastFeedAt оставался от прошлого ввода — если в поле уже был текст
   *  и с него прошло >30 с, авто-отправка срабатывала в первую же секунду
   *  записи: «я только начал говорить, а текст уже уехал». */
  const toggleMic = () => {
    if (!listening) setLastFeedAt(Date.now());
    toggle();
  };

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
  // Ждём статусы, которые сервер возобновляет уточнением (main.py note_task:
  // done/blocked/dropped/waits_owner/review); waits_owner был пропущен —
  // уточнение владельца к ждущей ответа задаче не возвращало её в работу
  // (17.11); dropped тоже был пропущен — уточнения на отменённой задаче
  // не возобновляли её (инцидент 03.12, T2866: «Продолжай» после отмены).
  const canResume = isComment &&
    (taskStatus === "done" || taskStatus === "blocked" ||
     taskStatus === "dropped" ||
     taskStatus === "waits_owner" || taskStatus === "review");

  useEffect(() => {
    stopSpeech.current();
    setFiles([]);
    setNoteKind("auto");
    setError(null);
    setNoteOk(null);
    setSentOk(null);
  }, [draftKey]);

  const submit = async (resume = false) => {
    if (submitting.current) return;
    if (!text.trim() && files.length === 0) return;
    // assistant-002: отмена — необратимое действие, подтверждаем явно
    if (isComment && noteKind === "cancel" &&
        !window.confirm(`Отменить задачу ${taskId}? Решатель будет остановлен.`)) {
      return;
    }
    submitting.current = true;
    const submittedText = text;
    const submittedFiles = files;
    const isCurrent = () => currentDraftKey.current === draftKey;
    const clearSubmitted = () => {
      try {
        if (localStorage.getItem(draftKey) === submittedText)
          localStorage.removeItem(draftKey);
      } catch { /* Текст в памяти сохраняется и без localStorage. */ }
      if (!isCurrent()) return;
      setText((prev) => prev === submittedText ? "" : prev);
      setFiles((prev) => prev.filter((file) => !submittedFiles.includes(file)));
    };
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
        const noteText = text.trim();
        // Оптимистичное уточнение (T442, третий раунд): сообщение появляется
        // в чате мгновенно («отправляется…»), сервер подтверждает фоном —
        // при лагах UI владелец не ждёт ответа POST, чтобы увидеть текст.
        // При ошибке task:note-optimistic-failed убирает его из чата.
        window.dispatchEvent(new CustomEvent("task:note-optimistic", { detail: { id: taskId, text: noteText } }));
        try {
          const updated = await addNote(taskId!, noteText, resume, rels, noteKind);
          clearSubmitted();
          if (isCurrent()) setNoteKind("auto");
          // баг 23.10: сообщение «стиралось, но не появлялось» — панель чата
          // ждала WS-события task:status и перечитывала задачу с задержкой.
          // Сигнализируем панели напрямую: она сразу перечитает задачу и
          // покажет заметку мгновенно (WS остаётся фолбэком).
          window.dispatchEvent(new CustomEvent("task:note-sent", { detail: { id: taskId } }));
          if (isCurrent()) setNoteOk(
            resume && updated.status === "open"
              ? "✓ Сообщение добавлено. Задача возвращена в очередь."
              : "✓ Сообщение добавлено к задаче."
          );
        } catch (noteErr) {
          window.dispatchEvent(new CustomEvent("task:note-optimistic-failed", { detail: { id: taskId, text: noteText } }));
          throw noteErr;
        }
        return;
      }
      const rels = files.length ? await uploadFiles(files) : [];
      if (skillMode) {
        // Скил v3 (T030): создаём ШАБЛОН (skill.md), не задачу. Задачи
        // порождаются при запусках: вручную (▶ Запустить) или по расписанию.
        const sk = await createSkill({
          name: skillName.trim() || undefined,
          text: text.trim(),
          runner: taskRunner,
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
        clearSubmitted();
        if (!isCurrent()) return;
        setSkillMode(false);
        setTaskRunner("any");
        setSkillName("");
        setRunMode("manual");
        setSkillEnabled(true);
        setScheduleText("");
        setSkillDurationMin("");
        setSkillUntil("");
        setSkillIntervalMin("");
        setSentOk(
          `✓ Скил-шаблон «${sk.name}» создан — редактируйте и запускайте в панели слева.`
        );
        return;
      }
      const task = await createTask({
        text: text.trim(),
        attachments: rels,
        source: "web",
        email_result: emailResult || undefined,
        parallelize: parallelize || undefined,
        runner: taskRunner,
      });
      let launchError = "";
      if (task.duplicate_of) {
        if (isCurrent()) onCreated?.(task.duplicate_of);
      } else {
        // новая задача всегда открывается как выбранная
        if (isCurrent()) onCreated?.(task.id);
        if (task.status === "scheduled") {
          // Задача уже сохранена, её запустит планировщик.
        } else if (parallelize) {
          // T479: сервер сам планирует флоу этапов — родителя в очередь не отдаём
        } else if (task.status !== "done" && !(task.children || []).length) {
          // большие задачи сервер уже разбил на подзадачи и запустил их
          try { await runTask(task.id); } catch {
            launchError = `Задача ${task.id} сохранена. Запуск не подтверждён; проверьте её статус перед повторным запуском.`;
          }
        }
      }
      clearSubmitted();
      if (!isCurrent()) return;
      setSkillMode(false);
      setTaskRunner("any");
      setSkillName("");
      setRunMode("manual");
      setSkillEnabled(true);
      setScheduleText("");
      setSkillDurationMin("");
      setSkillUntil("");
      setSkillIntervalMin("");
      setParallelize(false);
      if (launchError) setError(launchError);
      else setSentOk(task.duplicate_of ? "✓ Открыта существующая задача."
        : task.status === "scheduled" ? "✓ Задача сохранена и ждёт запуска по расписанию."
        : "✓ Задача сохранена.");
    } catch (e) {
      if (isCurrent()) setError(e instanceof Error ? e.message : "Не удалось отправить. Текст сохранён в черновике.");
    } finally {
      submitting.current = false;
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

  // голос: 30 с без активности (реальный звук с микрофона или результаты
  // распознавателя — что раньше) — текст отправляется автоматически, если
  // авто-отправка включена (T282: активность теперь и по Web Audio, поэтому
  // рваная выдача Chrome больше не выглядит как тишина)
  useEffect(() => {
    if (!listening) {
      setAutoIn(null);
      return;
    }
    const resumeMode = Boolean(isComment && canResume);
    const t = window.setInterval(() => {
      const left = AUTOSEND_MS - (Date.now() - lastFeedAt);
      const has = Boolean(text.trim() || files.length);
      if (!autoSend) {
        setAutoIn(null);
        return;
      }
      const bare = has && isBareConsent(text);
      setAutoIn(has && !bare ? Math.max(0, Math.ceil(left / 1000)) : null);
      if (left <= 0 && has && !bare) {
        stop(); // выключаем запись — текст уже набран
        void submit(resumeMode);
      }
    }, 1_000);
    return () => window.clearInterval(t);
  }, [listening, lastFeedAt, text.trim(), files.length, isComment, canResume, autoSend]);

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
        <div className="mb-2 flex items-center gap-2 flex-wrap text-[0.75rem] text-muted">
          <span>
            ✏️ Сообщение по задаче{" "}
            <span className="text-accent-2 font-medium">{taskId}</span> — тип
            определяет, как ассистент его обработает.
          </span>
          {/* assistant-002: тип сообщения — статус/объём/решение/отмена/
              обсуждение обрабатываются иначе, чем уточнение */}
          <select
            value={noteKind}
            onChange={(e) => setNoteKind(e.target.value)}
            className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-[0.75rem] text-text outline-none focus:border-accent"
            title="Тип сообщения: вопрос о статусе отвечает из фактов, отмена останавливает задачу, обсуждение не перезапускает решателя"
          >
            <option value="auto">Определить по сообщению</option>
            <option value="clarify">Уточнение</option>
            <option value="status">❓ Статус</option>
            <option value="decision">✅ Решение</option>
            <option value="scope">📐 Изменить объём</option>
            <option value="chat">💬 Обсуждение</option>
            <option value="cancel">🛑 Отмена</option>
          </select>
          {noteKind === "status" && (
            <span>Ответ о текущем состоянии задачи; работа не запускается заново.</span>
          )}
          {noteKind === "chat" && (
            <span>обсуждение: задача не возобновляется, решатель не трогается</span>
          )}
          {noteKind === "cancel" && (
            <span className="text-bad">
              задача будет отменена (dropped), решатель остановлен
            </span>
          )}
          {canResume && !["status", "chat", "cancel"].includes(noteKind) && (
            <span className="text-warn">
              Задача {taskStatus === "done" ? "решена"
                : taskStatus === "waits_owner" ? "ждёт вашего ответа"
                : taskStatus === "review" ? "на ревью"
                : "заблокирована"}
              {noteKind === "auto"
                ? ". Новые требования вернут её в очередь. Вопрос о статусе и обсуждение её не возобновляют."
                : ". Сообщение вернёт её в очередь."}
            </span>
          )}
        </div>
      )}

      {/* T282: живой статус диктовки — понятно, что запись идёт и когда
          (и почему) текст уедет сам; переключатель авто-отправки рядом */}
      {listening && (
        <div className="mb-2 flex items-center gap-2 flex-wrap text-[0.75rem] text-muted">
          <span className="text-bad font-medium">🎤 идёт запись</span>
          {isBareConsent(text) && (
            <span className="text-warn">
              · короткое согласие («да») само не уйдет — отправьте кнопкой,
              чтобы адресат операции был виден
            </span>
          )}
          {autoSend ? (
            autoIn !== null && (text.trim() || files.length) ? (
              <span>
                · авто-отправка через{" "}
                <span className="text-accent-2 font-semibold">{autoIn} с</span>
                {isComment
                  ? ` — уточнение в задачу ${taskId}${canResume ? " (возобновит решённую)" : ""}`
                  : " — новая задача"}
              </span>
            ) : (
              <span>
                · авто-отправка через {AUTOSEND_MS / 1000} с тишины
              </span>
            )
          ) : (
            <span>· авто-отправка выключена — отправляйте сами</span>
          )}
          <button
            type="button"
            className="underline hover:text-text"
            onClick={() => {
              const next = !autoSend;
              setAutoSend(next);
              try { localStorage.setItem("assistant-voice-autosend", next ? "1" : "0"); }
              catch { /* Настройка продолжит действовать в этой вкладке. */ }
              setLastFeedAt(Date.now());
            }}
          >
            {autoSend ? "выключить" : "включить"}
          </button>
        </div>
      )}

      {/* T621: ошибка голосового ввода — раньше терминальные ошибки
          распознавателя гасили запись молча, и кнопка выглядела «мёртвой» */}
      {speechError && (
        <div className="mb-2 text-xs text-bad">⚠ {speechError}</div>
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
                📄 {f.name}{" "}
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
            title="Типизированная задача: скил с контекстом и накоплением опыта"
          >
            🧩 Скил
          </ModeChip>
          <label className="flex items-center gap-1.5 text-xs text-muted">
            <span>Кто может взять:</span>
            <select
              value={taskRunner}
              onChange={(e) => setTaskRunner(e.target.value as TaskRunner)}
              className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs text-text outline-none focus:border-accent"
              title="Ограничить, какие агенты могут взять задачу из очереди"
            >
              <option value="any">Любой</option>
              <option value="claude">Claude</option>
              <option value="codex">Codex</option>
              <option value="opencode">OpenCode</option>
            </select>
          </label>
          <label
            className={`flex items-center gap-1 text-xs cursor-pointer ${emailResult ? "text-accent-2" : "text-muted"}`}
            title="После завершения задачи отправить полный результат (со всеми файлами) письмом на аккаунты с галочкой «отправлять»"
          >
            <input type="checkbox" checked={emailResult}
                   onChange={(e) => setEmailResult(e.target.checked)} />
            ✉ результат на e-mail
          </label>
          <label
            className={`flex items-center gap-1 text-xs cursor-pointer ${parallelize ? "text-accent-2" : "text-muted"}`}
            title="Советник проанализирует промт, составит план и создаст флоу этапов: независимые пойдут параллельно, зависящие — последовательно"
          >
            <input type="checkbox" checked={parallelize}
                   onChange={(e) => setParallelize(e.target.checked)} />
            ⚡ распараллелить
          </label>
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
                title="Сколько должен выполняться скил в минутах от создания (0 — бессрочно)"
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-36"
              />
              <input
                value={skillUntil}
                onChange={(e) => setSkillUntil(e.target.value)}
                placeholder="до ГГГГ-ММ-ДД ЧЧ:ММ"
                title="«До скольки времени»: дата/время окончания работы скила (пусто — бессрочно)"
                className="px-2 py-1 rounded-md bg-panel-2 border border-edge text-xs outline-none focus:border-accent w-48"
              />
              <input
                value={skillName}
                onChange={(e) => setSkillName(e.target.value)}
                placeholder='имя скила, напр. "oms-duty" (пусто — из текста)'
                title="Имя скила: группы типизированных задач с общим опытом"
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
          className="shrink-0 h-11 w-11 rounded-xl bg-panel-2 border border-edge flex items-center justify-center hover:bg-accent/10 hover:text-accent-2"
        >
          <PlusIcon className="w-5 h-5" />
        </button>
        {/* T426 (уточнение владельца): поле, кнопка «+» и «Отправить» — одной
          высоты 44px. py-1 (4+4) + кнопка микрофона h-9 (36px) = ровно 44;
          min-h задаёт только пол, а старый py-2.5 делал поле 56px. */}
      <div className="composer-field min-w-0 min-h-[44px] flex-1 flex items-center gap-2 rounded-xl border border-edge bg-panel-2/60 px-3.5 py-1 shadow-raise transition-colors focus-within:border-accent">
          <textarea
            ref={taRef}
            value={text}
            onChange={onChange}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing && e.keyCode !== 229) {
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
                  ? taskStatus === "done"
                    ? "Что уточнить или изменить?"
                    : "Ответить агенту…"
                  : taskStatus === "in_progress"
                    ? "Добавить уточнение…"
                    : "Комментарий или уточнение по этой задаче…"
                : "О чём напомнить или что решить?"
            }
            className="min-w-0 w-full flex-1 resize-none border-0 bg-transparent p-0 outline-none text-[0.9375rem] leading-snug placeholder:text-muted text-left align-top"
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
              onClick={toggleMic}
              title={
                listening
                  ? "Остановить запись (авто-отправка после 30 с тишины, если включена)"
                  : `Голосовой ввод (${browserName()})`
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
            className="shrink-0 h-11 px-3.5 rounded-xl text-sm font-medium bg-accent
              text-white hover:bg-accent-2 disabled:opacity-40 disabled:cursor-not-allowed"
          >
            {busy ? "…" : "Отправить"}
          </button>
        ) : (
          <button
            type="submit"
            disabled={busy || (!text.trim() && files.length === 0)}
            className="shrink-0 h-11 px-4 rounded-xl bg-accent text-white font-medium hover:bg-accent-2 disabled:opacity-40 disabled:cursor-not-allowed"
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
          Можно 🎤 голосом, 📄 файлами (pdf, xlsx, картинки…) и 🧩 скилом
          (вручную или по расписанию)
        </div>
      )}
    </div>
  );
}
