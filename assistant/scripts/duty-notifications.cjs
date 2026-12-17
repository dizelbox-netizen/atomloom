// Время создания задачи приходит в UTC без зоны, время сообщений — с зоной.
function epoch(value) {
  if (!value) return NaN;
  return Date.parse(/T\d\d:\d\d(:\d\d(\.\d+)?)?$/.test(value) ? value + "Z" : value);
}

function ready(thread) {
  return ["active", "waiting_owner"].includes(thread.status) &&
    thread.draft && thread.review_verdict === "ok" && thread.reviewed_at &&
    (!thread.sent_at || epoch(thread.drafted_at) > epoch(thread.sent_at)) &&
    (!thread.drafted_at || epoch(thread.drafted_at) >= epoch(thread.last_at));
}

// Сравниваем с отметкой последнего уведомления именно событие, которое
// показали владельцу. Новый черновик может появиться без сообщения в треде.
function changes(threads, instanceStart) {
  const changed = [];
  for (const t of threads) {
    const since = epoch(t.notified_at || instanceStart);
    if (!Number.isFinite(since)) continue;
    const human = String(t.last_is_bot).toLowerCase() !== "true" &&
      !/🤖 Ответ подготовлен ИИ-ассистентом/.test(t.messages?.at(-1)?.text || "");
    const message = human && ["active", "waiting_owner", "preparing"].includes(t.status)
      ? epoch(t.last_at) : NaN;
    const review = t.status === "review" && t.draft ? epoch(t.review_requested_at) : NaN;
    const verdict = ready(t) ? epoch(t.reviewed_at) : NaN;
    const at = Math.max(...[message, review, verdict].filter(Number.isFinite));
    if (at > since) changed.push({ ...t, event_at: new Date(at).toISOString() });
  }
  return changed;
}

module.exports = { changes, ready };
