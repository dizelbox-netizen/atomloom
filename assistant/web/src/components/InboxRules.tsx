import { useState } from "react";
import { applyRule, explainInbox, inboxAction, previewRule, type InboxRule, type InboxTrigger, type InboxPreview, type InboxTarget } from "../api";

export function RuleExplanation({ id, scope }: { id: string; scope: string }) {
  const [text, setText] = useState<string[]>([]);
  return <details className="mt-3 text-xs text-muted" onToggle={e => {
    if (e.currentTarget.open) void explainInbox(id, scope).then(({rows}) =>
      setText(rows.length ? rows.map(r => "«" + r.value + "» · " + r.reason) : ["Правил пока нет."])
    ).catch(() => setText(["Не удалось проверить правила."]));
  }}>
    <summary className="cursor-pointer text-accent-2">Какие правила сработали?</summary>
    {text.map((line, i) => <p key={i} className="mt-1">{line}</p>)}
  </details>;
}

export function RulePreview({ rule, scope, reload, readOnly }: {
  rule: (Omit<InboxRule, "id"> & {id?: string}) | InboxTrigger; scope: string; reload: () => void; readOnly: boolean;
}) {
  const [preview, setPreview] = useState<InboxPreview>();
  const [undo, setUndo] = useState<InboxTarget[]>([]);
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState("");
  async function run(method: "preview" | "apply" | "undo") {
    setBusy(true);
    setNote("");
    const saved: InboxTarget[] = [];
    let done = 0, skipped = 0, failed = 0;
    try {
      if (method === "preview") {
        setPreview(undefined);
        setPreview(await previewRule(rule, scope));
        return;
      }
      if (method === "undo") {
        for (const target of undo) {
          const r = await inboxAction(target.id, "undo", {expected_version: target.version});
          if (r.repeated) skipped++; else done++;
        }
        setNote("Возвращено из архива · " + done + ". Пропущено · " + skipped + ". Статус прочтения в почте сохранён.");
      } else if (rule.id && preview) {
        const targets = preview.targets;
        for (let i = 0; i < targets.length; i += 100) {
          const r = await applyRule({...rule, id: rule.id}, scope, targets.slice(i, i+100));
          saved.push(...r.reversible);
          done += r.applied; skipped += r.skipped; failed += r.read_failed;
          setNote("Обработано " + (done + skipped) + " из " + targets.length);
        }
        setNote("Применено · " + done + ". Изменились или недоступны · " + skipped + (failed ? ". Не удалось отметить прочитанными · " + failed : ""));
      }
    } catch (e) {
      setNote("Обработано · " + done + ". " + String(e));
    } finally {
      if (method !== "preview") {
        setPreview(undefined);
        setUndo(method === "undo" ? undo.slice(done + skipped) : saved);
        reload();
      }
      setBusy(false);
    }
  }
  return <div className="rule-preview min-w-0 space-y-1 text-left text-xs">
    <button className="text-accent-2 hover:underline" disabled={busy || ("groups" in rule ? rule.groups.some(g=>g.some(c=>!c.value.trim())) : !rule.value.trim())} onClick={() => void run("preview")}>
      {busy ? "Проверяю…" : "Проверить на истории"}
    </button>
    {preview && <div className="my-2 rounded-lg border border-edge bg-panel p-3">
      <b>Совпало {preview.matches} · доступно для обработки {preview.targets.length}</b>
      <p>Область · {scope === "work" ? "Работа" : scope === "personal" ? "Личное" : "Все области"}. Архив, отложенные и разобранные останутся без изменений.</p>
      {preview.examples.map((e,i) => <p key={i} className="my-1 max-w-sm break-words">{e.eligible ? "✓ " : "· "}{e.title}</p>)}
      {!rule.id ? <p>Сохраните правило, чтобы применить его к истории.</p> : rule.enabled === false ? <p>Отключённое правило нельзя применить.</p> :
        preview.targets.length > 0 && <details><summary className="cursor-pointer text-accent-2">Применить к истории…</summary>
          {rule.action !== "archive" && <p>Письма будут отмечены прочитанными в почте. Локальная отмена этот флаг не меняет.</p>}
          <button disabled={busy || readOnly} className="my-2 rounded-lg border border-accent px-3 py-2" onClick={() => void run("apply")}>
            Подтверждаю обработку · {preview.targets.length}
          </button>
        </details>}
    </div>}
    {note && <p role="status">{note}</p>}
    {!!undo.length && <button disabled={busy || readOnly} className="text-accent-2" onClick={() => void run("undo")}>Отменить архивацию · {undo.length}</button>}
  </div>;
}
