/** Протоколы встреч (промпт 10/30, T1511): импорт стенограммы, черновик
 *  протокола рядом со стенограммой, подтверждение/правка пунктов, утверждение
 *  и создание задач только из подтверждённых поручений. Аудио не
 *  распознаётся — STT недоступен, форма принимает только текст. */
import { useCallback, useEffect, useState } from "react";
import {
  approveMeetingMinutes,
  createMeetingActions,
  getMeeting,
  importMeeting,
  listMeetings,
  meetingMinutesMdUrl,
  updateMeetingMinutes,
  type MeetingFinding,
  type MeetingRecord,
  type MeetingSummary,
} from "../api";
import { fmtMskShort } from "../utils";

const KIND_LABEL: Record<MeetingFinding["kind"], string> = {
  agenda: "повестка",
  decision: "решение",
  action: "поручение",
  open_question: "вопрос",
};

const KIND_ICON: Record<MeetingFinding["kind"], string> = {
  agenda: "📋",
  decision: "✅",
  action: "🎯",
  open_question: "❓",
};

const VERIF_LABEL: Record<MeetingFinding["verification"], string> = {
  pending: "ждёт подтверждения",
  confirmed: "подтверждено",
  edited: "исправлено",
  rejected: "отклонено",
};

function verificationBadge(v: MeetingFinding["verification"]) {
  const cls: Record<MeetingFinding["verification"], string> = {
    pending: "text-amber-300",
    confirmed: "text-emerald-300",
    edited: "text-emerald-300",
    rejected: "text-muted line-through",
  };
  return <span className={`text-[0.7rem] ${cls[v]}`}>{VERIF_LABEL[v]}</span>;
}

function FindingRow({
  f, onChange,
}: {
  f: MeetingFinding;
  onChange: (patch: Partial<MeetingFinding>) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [text, setText] = useState(f.text);
  const [owner, setOwner] = useState(f.owner || "unknown");
  const [due, setDue] = useState(f.due_at || "");
  const span = f.source_span
    ? `строки ${f.source_span.line_start}–${f.source_span.line_end}`
    : "";
  return (
    <li className="rounded-lg border border-edge bg-panel-2/40 px-3 py-2">
      <div className="flex flex-wrap items-baseline gap-x-2 text-sm">
        <span aria-hidden>{KIND_LABEL[f.kind]}</span>
        <span className={f.verification === "rejected" ? "text-muted" : ""}>
          {f.verification === "edited" && f.edited_text ? f.edited_text : f.text}
        </span>
        {verificationBadge(f.verification)}
      </div>
      <div className="mt-1 flex flex-wrap items-center gap-x-3 text-[0.7rem] text-muted">
        {f.speaker && <span>🎤 {f.speaker}</span>}
        {f.timestamp && <span>⏱ {f.timestamp}</span>}
        {span && <span title={f.source_span?.excerpt}>{span}</span>}
        {f.kind === "action" && (
          <span>
            👤 {f.owner || "unknown"}
            {f.due_at ? ` · до ${f.due_at}` : " · срок не определён"}
          </span>
        )}
        {f.action_task_id && (
          <span className="text-emerald-300">задача: {f.action_task_id}</span>
        )}
      </div>
      {(
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-[0.7rem]">
          {f.verification !== "confirmed" && f.verification !== "edited" && (
            <button
              onClick={() => onChange({ verification: "confirmed" })}
              className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2"
            >
              Подтвердить
            </button>
          )}
          {f.verification !== "rejected" && (
            <button
              onClick={() => onChange({ verification: "rejected" })}
              className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2"
            >
              Отклонить
            </button>
          )}
          <button
            onClick={() => { setEditing(!editing); setText(f.verification === "edited" && f.edited_text ? f.edited_text : f.text); }}
            className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2"
          >
            {editing ? "Отмена" : "Правка"}
          </button>
          {editing && (
            <span className="flex flex-wrap items-center gap-1.5">
              <input
                value={text}
                onChange={(e) => setText(e.target.value)}
                className="rounded border border-edge bg-panel px-2 py-0.5 text-xs"
                aria-label="Текст пункта"
              />
              {f.kind === "action" && (
                <>
                  <input
                    value={owner === "unknown" ? "" : owner}
                    placeholder="исполнитель"
                    onChange={(e) => setOwner(e.target.value)}
                    className="w-28 rounded border border-edge bg-panel px-2 py-0.5 text-xs"
                    aria-label="Исполнитель"
                  />
                  <input
                    type="date"
                    value={due}
                    onChange={(e) => setDue(e.target.value)}
                    className="rounded border border-edge bg-panel px-2 py-0.5 text-xs"
                    aria-label="Срок"
                  />
                </>
              )}
              <button
                onClick={() => {
                  onChange({
                    text: text.trim() || f.text,
                    owner: f.kind === "action" ? (owner.trim() || "unknown") : undefined,
                    due_at: f.kind === "action" ? (due || null) : undefined,
                    verification: "edited",
                  });
                  setEditing(false);
                }}
                className="rounded border border-edge px-2 py-0.5 hover:bg-panel-2"
              >
                Сохранить
              </button>
            </span>
          )}
        </div>
      )}
    </li>
  );
}

export default function MeetingsPage({ onClose }: { onClose: () => void }) {
  const [meetings, setMeetings] = useState<MeetingSummary[] | null>(null);
  const [state, setState] = useState<"loading" | "ok" | "error">("loading");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [selected, setSelected] = useState<MeetingRecord | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [transcript, setTranscript] = useState("");
  const [title, setTitle] = useState("");
  const [participants, setParticipants] = useState("");
  const [occurredAt, setOccurredAt] = useState("");
  const [busy, setBusy] = useState(false);

  const reloadList = useCallback(async () => {
    setState("loading");
    setError("");
    try {
      const r = await listMeetings();
      setMeetings(r.meetings);
      setState("ok");
    } catch (e) {
      setState("error");
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);

  useEffect(() => { void reloadList(); }, [reloadList]);

  const openMeeting = useCallback(async (id: string) => {
    setDetailLoading(true);
    setError("");
    try {
      setSelected(await getMeeting(id));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setDetailLoading(false);
    }
  }, []);

  const doImport = async () => {
    if (!transcript.trim()) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const r = await importMeeting({
        transcript_text: transcript,
        title: title.trim() || undefined,
        occurred_at: occurredAt || undefined,
        participants: participants.split(",").map((p) => p.trim()).filter(Boolean),
      });
      setNotice(r.created
        ? `Встреча ${r.meeting_id} импортирована, черновик протокола готов`
        : `Встреча ${r.meeting_id} уже была импортирована — дубль не создан`);
      setTranscript("");
      setTitle("");
      setParticipants("");
      setOccurredAt("");
      await reloadList();
      await openMeeting(r.meeting_id);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const changeFindings = async (updates: Array<Partial<MeetingFinding> & { finding_id: string }>) => {
    if (!selected) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const r = await updateMeetingMinutes(selected.meeting_id, updates);
      setSelected({ ...selected, minutes: r.minutes, status: r.status });
      if (r.minutes.status === "draft" && selected.minutes.status === "approved") {
        setNotice(`Правка после утверждения: создана ревизия v${r.minutes.version} (черновик)`);
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const doApprove = async () => {
    if (!selected) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const r = await approveMeetingMinutes(selected.meeting_id);
      setSelected({ ...selected, minutes: r.minutes, status: r.changed ? "approved" : selected.status });
      setNotice(r.changed ? "Протокол утверждён" : "Протокол уже был утверждён");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const doCreateActions = async () => {
    if (!selected) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const r = await createMeetingActions(selected.meeting_id);
      setNotice(r.created_count > 0
        ? `Создано задач: ${r.created_count} (только подтверждённые поручения)`
        : "Новых задач нет: подтверждённых поручений без задачи не осталось");
      await openMeeting(selected.meeting_id);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const minutes = selected?.minutes;
  const approved = minutes?.status === "approved";

  return (
    <div className="flex h-full flex-col overflow-hidden">
      <header className="flex shrink-0 items-center justify-between border-b border-edge px-4 py-3">
        <div>
          <h2 className="text-sm font-semibold">Встречи и протоколы</h2>
          <p className="text-xs text-muted">
            Стенограмма → черновик протокола → подтверждение → задачи из поручений.
            Аудио не распознаётся (STT недоступен) — вставьте текст стенограммы.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={() => void reloadList()} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
            Обновить
          </button>
          <button onClick={onClose} className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">✕</button>
        </div>
      </header>
      <div className="min-h-0 flex-1 overflow-y-auto p-4 text-sm">
        {state === "loading" && <p className="text-muted">Загрузка…</p>}
        {state === "error" && (
          <p role="alert" className="rounded-lg border border-edge bg-panel-2 p-3 text-xs">
            Список встреч недоступен: {error}
          </p>
        )}
        {error && state !== "error" && (
          <p role="alert" className="mb-3 rounded-lg border border-edge bg-panel-2 p-3 text-xs">{error}</p>
        )}
        {notice && <p className="mb-3 rounded-lg border border-edge bg-panel-2 p-3 text-xs">{notice}</p>}

        <section aria-label="Импорт стенограммы" className="rounded-xl border border-edge bg-panel p-4">
          <h3 className="font-semibold">Импорт стенограммы</h3>
          <div className="mt-2 grid gap-2 text-xs md:grid-cols-3">
            <input value={title} onChange={(e) => setTitle(e.target.value)}
              placeholder="Название встречи"
              className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
            <input type="date" value={occurredAt} onChange={(e) => setOccurredAt(e.target.value)}
              className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
            <input value={participants} onChange={(e) => setParticipants(e.target.value)}
              placeholder="Участники через запятую"
              className="rounded-lg border border-edge bg-panel-2 px-2 py-1.5" />
          </div>
          <textarea
            value={transcript}
            onChange={(e) => setTranscript(e.target.value)}
            rows={6}
            placeholder={"[09:00] Анна: Решили: релиз в четверг.\n[09:01] Борис: подготовит план к пятнице.\n[09:02] Борис: может быть сделаем автотесты."}
            className="mt-2 w-full rounded-lg border border-edge bg-panel-2 px-2 py-1.5 font-mono text-xs"
          />
          <button
            disabled={busy || !transcript.trim()}
            onClick={() => void doImport()}
            className="mt-2 rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50"
          >
            {busy ? "Обрабатываю…" : "Импортировать и разобрать"}
          </button>
        </section>

        {meetings && meetings.length === 0 && state === "ok" && (
          <p className="mt-4 text-xs text-muted">Встреч пока нет — импортируйте первую стенограмму выше.</p>
        )}

        {meetings && meetings.length > 0 && (
          <section aria-label="Список встреч" className="mt-4">
            <h3 className="text-xs font-semibold text-muted">Встречи ({meetings.length})</h3>
            <ul className="mt-1 space-y-1">
              {meetings.map((m) => (
                <li key={m.meeting_id}>
                  <button
                    onClick={() => void openMeeting(m.meeting_id)}
                    className={`w-full rounded-lg border px-3 py-2 text-left text-xs hover:bg-panel-2 ${
                      selected?.meeting_id === m.meeting_id ? "border-accent-2" : "border-edge"}`}
                  >
                    <span className="font-medium">{m.title}</span>{" "}
                    <span className={m.minutes_status === "approved" ? "text-emerald-300" : "text-amber-300"}>
                      {m.minutes_status === "approved" ? "подтверждено" : "черновик"}
                    </span>{" "}
                    <span className="text-muted">
                      · v{m.minutes_version} · {m.findings_total} пунктов
                      {m.occurred_at ? ` · ${m.occurred_at.slice(0, 10)}` : ""} · {fmtMskShort(m.updated_at)}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        )}

        {detailLoading && <p className="mt-4 text-muted">Загружаю протокол…</p>}

        {selected && minutes && !detailLoading && (
          <section aria-label="Протокол встречи" className="mt-4 grid gap-4 lg:grid-cols-2">
            <div className="rounded-xl border border-edge bg-panel p-4">
              <div className="flex items-baseline justify-between gap-2">
                <h3 className="font-semibold">{selected.title}</h3>
                <span className={`text-xs ${approved ? "text-emerald-300" : "text-amber-300"}`}>
                  {approved ? `подтверждено (v${minutes.version})` : `черновик (v${minutes.version})`}
                </span>
              </div>
              {selected.occurred_at && (
                <p className="mt-1 text-xs text-muted">
                  {selected.occurred_at.slice(0, 10)} · {selected.timezone}
                  {selected.participants.length > 0 && ` · ${selected.participants.join(", ")}`}
                </p>
              )}
              <h4 className="mt-3 text-xs font-semibold text-muted">Стенограмма</h4>
              <pre className="mt-1 max-h-96 overflow-y-auto whitespace-pre-wrap rounded-lg bg-panel-2/40 p-2 text-[0.7rem] leading-relaxed">
                {selected.transcript}
              </pre>
            </div>
            <div className="rounded-xl border border-edge bg-panel p-4">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="font-semibold">Протокол</h3>
                {!approved && (
                  <button disabled={busy} onClick={() => void doApprove()}
                    className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
                    Утвердить протокол
                  </button>
                )}
                <button disabled={busy || !approved} onClick={() => void doCreateActions()}
                  title={approved ? "" : "Сначала утвердите протокол"}
                  className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2 disabled:opacity-50">
                  Создать задачи из поручений
                </button>
                <a href={meetingMinutesMdUrl(selected.meeting_id)} target="_blank" rel="noreferrer"
                  className="rounded-lg border border-edge px-3 py-1.5 text-xs hover:bg-panel-2">
                  Экспорт Markdown
                </a>
              </div>
              <p className="mt-1 text-xs text-muted">
                До утверждения задачи не создаются и итог никому не отправляется.
              </p>
              <ul className="mt-2 space-y-1.5">
                {minutes.findings.map((f) => (
                  <FindingRow
                    key={f.finding_id}
                    f={f}
                    onChange={(patch) => void changeFindings([{ finding_id: f.finding_id, ...patch }])}
                  />
                ))}
              </ul>
              {minutes.findings.length === 0 && (
                <p className="mt-2 text-xs text-muted">Пунктов не найдено.</p>
              )}
              {approved && (
                <p className="mt-2 text-[0.7rem] text-muted">
                  Протокол утверждён: правка пунктов создаст новую ревизию (черновик).
                </p>
              )}
            </div>
          </section>
        )}
      </div>
    </div>
  );
}
