import { useEffect, useState } from "react";
import Page from "./ui/Page";
import {
  getCloneStatus,
  type CloneStatusBoard,
  type CloneChatRow,
  type CloneTaskRow,
} from "../api";
import { fmtMskShort } from "../utils";

/** Табло «Мой клон» (уточнение владельца 18.11: «запустим скелет в отдельной
 *  вкладке — надо отображать текущее положение дел: что кому отвечено, какая
 *  задача в работе, что вообще происходит»). Данные — read-only из
 *  state/skills/мой-клон/status.json через GET /api/clone/status;
 *  панель ничего не отправляет. */
export default function CloneStatusPanel({ onClose }: { onClose: () => void }) {
  const [board, setBoard] = useState<CloneStatusBoard | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    getCloneStatus()
      .then((res) => {
        if (res.ok && res.board) setBoard(res.board);
        else setError(res.reason || "Табло пока не собрано");
      })
      .catch((e) => setError(String((e as Error)?.message || e).slice(0, 200)));
  }, []);

  const s = board?.summary ?? {};
  const chats = board?.chats ?? [];
  const tasks = board?.tasks ?? [];

  const stateLabel: Record<string, string> = {
    waits_owner: "Ждёт вашего ответа",
    answered: "Отвечено клоном",
  };

  return (
    <Page
      icon="🗂"
      title="Дела"
      subtitle="Табло «Мой клон»: что кому отвечено, какая задача в работе"
      onClose={onClose}
    >
      <div className="p-4 space-y-4">
        {error && (
          <div className="rounded-lg border border-amber-400/30 bg-amber-500/15 p-3 text-sm text-amber-200">
            {error}
          </div>
        )}
        {board && (
          <>
            <section className="grid grid-cols-2 md:grid-cols-4 gap-2">
              {[
                ["Тредов на контроле", s.chats_total],
                ["Ждут вашего ответа", s.chats_waits_owner],
                ["Отвечено клоном", s.chats_answered],
                ["Открытых задач", s.tasks_open],
              ].map(([label, value]) => (
                <div key={String(label)} className="rounded-xl border border-edge bg-panel-2/50 p-3">
                  <div className="text-xs text-muted">{label}</div>
                  <div className="text-lg font-semibold">{String(value ?? "—")}</div>
                </div>
              ))}
            </section>

            <p className="text-xs text-muted">
              Снимок: {board.generated_at ? fmtMskShort(board.generated_at) : "—"}
              {s.jit_live ? " · JIT: живые данные" : s.jit_error ? ` · JIT: ${s.jit_error}` : ""}
            </p>

            <section aria-label="Треды чатзона" className="space-y-2">
              <h3 className="text-sm font-semibold">Треды Чатзона</h3>
              {chats.map((c: CloneChatRow) => (
                <div key={c.thread_id} className="rounded-xl border border-edge bg-panel-2/50 p-3">
                  <div className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="font-medium">{c.channel}</span>
                    <span
                      className={
                        c.state === "answered"
                          ? "rounded-full bg-emerald-500/15 px-2 py-0.5 text-xs text-emerald-300"
                          : "rounded-full bg-amber-500/15 px-2 py-0.5 text-xs text-amber-300"
                      }
                    >
                      {stateLabel[c.state] ?? c.state}
                    </span>
                    <span className="text-xs text-muted">{fmtMskShort(c.last_at)}</span>
                    {c.thread_url && (
                      <a
                        className="ml-auto text-xs text-sky-400 underline"
                        href={c.thread_url}
                        target="_blank"
                        rel="noreferrer"
                      >
                        открыть тред
                      </a>
                    )}
                  </div>
                  {c.last_text && (
                    <p className="mt-1 line-clamp-2 text-sm text-muted">
                      {c.last_text.slice(0, 200)}
                    </p>
                  )}
                  {c.context_error && (
                    <p className="mt-1 text-xs text-amber-300">Контекст неполный: {c.context_error}</p>
                  )}
                </div>
              ))}
              {chats.length === 0 && <p className="text-sm text-muted">Тредов в снимке нет.</p>}
            </section>

            <section aria-label="Задачи JIT" className="space-y-2">
              <h3 className="text-sm font-semibold">Задачи JIT</h3>
              {tasks.map((t: CloneTaskRow) => (
                <div key={String(t.key)} className="rounded-xl border border-edge bg-panel-2/50 p-3">
                  <div className="flex flex-wrap items-center gap-2 text-sm">
                    <span className="font-medium">{String(t.key)}</span>
                    <span className="rounded-full bg-sky-500/15 px-2 py-0.5 text-xs text-sky-300">
                      {String(t.status)}
                    </span>
                    {t.action ? <span className="text-xs text-muted">{String(t.action)}</span> : null}
                    {t.url && (
                      <a
                        className="ml-auto text-xs text-sky-400 underline"
                        href={String(t.url)}
                        target="_blank"
                        rel="noreferrer"
                      >
                        открыть в JIT
                      </a>
                    )}
                  </div>
                  <p className="mt-1 text-sm text-muted">{String(t.summary ?? "")}</p>
                </div>
              ))}
              {tasks.length === 0 && <p className="text-sm text-muted">Задач в снимке нет.</p>}
            </section>
          </>
        )}
      </div>
    </Page>
  );
}
