"use strict";

const run = document.getElementById("property-run");
const statusText = document.getElementById("property-status");
const result = document.getElementById("property-result");
const rows = document.getElementById("property-rows");
const json = document.getElementById("property-json");

const progress = document.getElementById("property-progress");
const completedLabels = new Map([
  ["published", "Городской API ответил, данные проверены."],
  ["changes", "Новые данные сравнены с предыдущим реестром."],
]);

async function readRun(reply) {
  const reader = reply.body.getReader();
  const decoder = new TextDecoder();
  let pending = "";
  let terminal;
  const seen = new Set();
  let accepted = false;
  try {
    while (true) {
      const {value, done} = await reader.read();
      if (done) break;
      pending += decoder.decode(value, {stream: true});
      if (pending.length > (1 << 20) + 4096) throw new Error("reply too large");
      let end;
      while ((end = pending.indexOf("\n")) !== -1) {
        const entry = JSON.parse(pending.slice(0, end));
        pending = pending.slice(end + 1);
        if (terminal) throw new Error("unexpected event after terminal");
        if (entry.type === "result" || entry.type === "error") {
          terminal = entry;
        } else if (entry.type === "accepted" && !accepted && seen.size === 0) {
          accepted = true;
          statusText.textContent = "Studio приняла запуск. Жду подтверждения чтения городского API.";
        } else if (entry.type === "completed" && completedLabels.has(entry.id) && !seen.has(entry.id)) {
          seen.add(entry.id);
          const item = document.createElement("li");
          item.textContent = completedLabels.get(entry.id);
          progress.append(item);
          progress.hidden = false;
        } else {
          throw new Error("unknown event");
        }
      }
    }
    if (pending || !terminal) throw new Error("missing terminal");
    return terminal;
  } finally {
    reader.releaseLock();
  }
}

const helpByDiagnostic = new Map([
  ["timeout", "Соединение установлено, но городской API слишком долго не отвечал."],
  ["connect_timeout", "Не удалось вовремя установить соединение с городским API."],
  ["connect", "Не удалось установить соединение с городским API."],
  ["http_status", "Городской API вернул ошибку HTTP."],
  ["response_format", "Городской API прислал неожиданный формат вместо JSON."],
  ["response_read", "Не удалось дочитать ответ городского API."],
  ["api_rejected", "Сервис ArcGIS отклонил запрос к городскому слою."],
  ["invalid_records", "Ответ API не соответствует схеме записей."],
  ["incomplete", "Источник не подтвердил полноту списка. Отсутствие объектов не засчитано."],
  ["compare", "Данные получены, но сравнение с предыдущей версией не завершилось."],
  ["registry_read", "Не удалось прочитать предыдущий локальный реестр."],
  ["registry_write", "Данные обработаны, но запись локального реестра не удалась."],
]);

run.disabled = false;
run.addEventListener("click", async () => {
  run.disabled = true;
  result.hidden = true;
  progress.replaceChildren();
  progress.hidden = true;
  statusText.textContent = "Передаю запрос локальной Studio…";
  const controller = new AbortController();
  const deadline = setTimeout(() => controller.abort(), 31000);
  try {
    const reply = await fetch("/api/public-property", {
      method: "POST",
      mode: "same-origin", referrerPolicy: "same-origin",
      headers: {"Content-Type": "application/json", "Accept": "application/x-ndjson"},
      signal: controller.signal,
      body: JSON.stringify({op: "refresh"}),
    });
    const isStream = reply.headers.get("Content-Type")?.startsWith("application/x-ndjson");
    const event = isStream ? await readRun(reply) : await reply.json();
    if (!reply.ok || event.type === "error") {
      const code = isStream ? event.code : (typeof event.error === "string" ? event.error : event.error?.code);
      const diagnostic = isStream ? event.diagnostic : event.error?.node;
      const reason = helpByDiagnostic.get(diagnostic) ?? (code === "conflict" ? "Реестр занят другим запуском." :
        code === "limit" ? "Источник или реестр превысил безопасный лимит." :
        code === "canceled" ? "Запуск был прерван." :
        code === "authority_denied" ? "Safari или другой браузер не передал адрес локальной Studio. Запрос к источнику не отправлен." :
        code === "policy_denied" ? "Локальная Studio не разрешила этот запуск." :
        "Не удалось получить полный проверенный результат.");
      statusText.textContent = reason + " Реестр этим запуском не обновлён.";
      return;
    }
    const body = isStream ? event.result : event;
    const {listings, changes} = body;
    if (!Array.isArray(listings) || !Array.isArray(changes)) throw new Error("unexpected response");
    statusText.textContent = "Реестр обновлён. Объектов: " + listings.length + " · " + changeSummary(changes) + ".";
    renderListings(rows, listings);
    json.textContent = JSON.stringify(body, null, 2);
    result.hidden = false;
  } catch {
    statusText.textContent = controller.signal.aborted ?
      "Studio не вернула итог за 31 секунду. Проверь «Показать сохранённое» перед повтором." :
      "Ответ потерян; не удалось подтвердить, обновился ли реестр.";
  } finally {
    clearTimeout(deadline);
    run.disabled = false;
  }
});

function changeSummary(changes) {
  const added = changes.filter((row) => row.before === null).length;
  const removed = changes.filter((row) => row.after === null).length;
  return "новых: " + added + " · изменились: " + (changes.length - added - removed) +
    " · исчезли из выдачи: " + removed;
}

function renderListings(target, listings) {
  target.replaceChildren();
  for (const entry of listings.slice(0, 100)) {
    const item = document.createElement("li");
    item.textContent = [entry.address, entry.neighborhood, entry.occupancy].filter(Boolean).join(" · ");
    target.append(item);
  }
  if (listings.length > 100 || listings.length === 0) {
    const item = document.createElement("li");
    item.textContent = listings.length === 0 ? "Нет объектов." : "Показаны первые 100. Остальные есть в JSON ниже.";
    target.append(item);
  }
}

const savedButton = document.getElementById("property-read-saved");
const savedStatus = document.getElementById("property-saved-status");
const savedResult = document.getElementById("property-saved-result");
const lastRun = document.getElementById("property-last-run");
savedButton.disabled = false;
savedButton.addEventListener("click", async () => {
  savedButton.disabled = true;
  savedResult.hidden = true;
  lastRun.hidden = true;
  savedStatus.textContent = "Открываю локальный реестр…";
  try {
    const response = await fetch("/api/public-property", {
      method: "POST", mode: "same-origin", referrerPolicy: "same-origin", headers: {"Content-Type": "application/json"},
      body: JSON.stringify({op: "saved"}),
    });
    const view = await response.json();
    if (response.status === 403) {
      savedStatus.textContent = "Браузер не передал адрес локальной Studio. Реестр не читался.";
      return;
    }
    if (!response.ok || typeof view.found !== "boolean") throw new Error("could not read");
    const receipt = view.last_run;
    if (receipt) {
      const when = new Date(receipt.finished_at).toLocaleString("ru-RU");
      const verdict = receipt.outcome === "saved" ? "Реестр сохранён." :
        helpByDiagnostic.get(receipt.diagnostic) ?? "Реестр не обновился.";
      lastRun.textContent = "Последний запуск из Studio: " + when + " · " +
        (receipt.elapsed_ms / 1000).toFixed(1) + " с. " + verdict;
      lastRun.hidden = false;
    }
    if (!view.found) {
      savedStatus.textContent = "Сохранённого реестра пока нет. Он появится после первого успешного запуска.";
      return;
    }
    const {listings, history} = view.saved;
    if (!Array.isArray(listings) || !Array.isArray(history)) throw new Error("unexpected registry");
    savedStatus.textContent = "В сохранённом реестре объектов: " + listings.length + ". Запрос к источнику не выполнялся.";
    renderListings(document.getElementById("property-saved-rows"), listings);
    const log = document.getElementById("property-saved-history");
    log.replaceChildren();
    for (const batch of [...history].reverse()) {
      const item = document.createElement("li");
      const date = new Date(batch.observed_at);
      const label = Number.isNaN(date.valueOf()) ? "Дата неизвестна" : date.toLocaleString("ru-RU");
      item.textContent = label + " · " + changeSummary(batch.changes);
      log.append(item);
    }
    if (history.length === 0) {
      const item = document.createElement("li");
      item.textContent = "Изменений пока не было.";
      log.append(item);
    }
    document.getElementById("property-saved-json").textContent = JSON.stringify(view.saved, null, 2);
    savedResult.hidden = false;
  } catch {
    savedStatus.textContent = "Не удалось прочитать сохранённый реестр. Новый запуск не выполнялся.";
  } finally {
    savedButton.disabled = false;
  }
});
