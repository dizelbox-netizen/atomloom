import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { loomApi } from "../api";
import type { Connector, HTTPAction, PortableFormula } from "../formulaBlocks";
import { pretty } from "../loom";
import ConnectorsPage from "./ConnectorsPage";
import gitlab from "../../../server/portable/gitlab-inspect.json";
import chat from "../../../server/portable/chatzone-inspect.json";

vi.mock("../api", () => ({ loomApi: vi.fn(), listSkills: vi.fn() }));
const api = vi.mocked(loomApi);
const url = "https://example.invalid/posts/42";
const portable: PortableFormula = {
  description: "Читает одно сообщение.", url, body: "Пример ответа",
  atom: { name: "http.get", version: "1.0.0", effect: "read", output: "string", inputs: { url: "string" } },
  document: { schema: 1, name: "read-post", inputs: { url: "string" }, steps: [
    { id: "get", use: "http.get@1.0.0", with: { url: { ref: "inputs.url" } } },
    { id: "clean", use: "text.trim@1.0.0", with: { text: { ref: "inputs.url" } } },
  ], outputs: { result: { ref: "steps.get" } } },
  sample: { url }, presentation: { steps: { get: { title: "Получить текст" } } }, expected: { result: "Пример ответа" },
};
const block: Connector = {
  name: "parse", title: "Прочитать сообщение", connector: "Портал", builtin: true, version: 1, hash: "original", rev: 0,
  document: { schema: 1, name: "parse", inputs: { text: "string" }, outputs: { request: { ref: "steps.clean4" } },
    steps: Array.from({ length: 4 }, (_, i) => ({ id: "clean" + (i + 1), use: "text.trim@1.0.0",
      with: { text: { ref: i ? "steps.clean" + i : "inputs.text" } } })) },
  presentation: {}, outputs: { request: "string" }, sample: { text: "  пример  " }, expected: { request: "пример" },
};
const reply = { mode: "replay", url, hash: "a".repeat(64), steps: ["clean", "get"], outputs: portable.expected };
const action: HTTPAction = {
  atom: portable.atom,
  post_atom: { name: "http.post_json_if", version: "1.0.0", effect: "external", output: "string",
    inputs: { url: "string", body: "object", enabled: "bool" } },
  document: { schema: 1, name: "update-item", inputs: { url: "string", body: "object", enabled: "bool" }, steps: [
    { id: "before", use: "http.get@1.0.0", with: { url: { ref: "inputs.url" } } },
    { id: "write", use: "http.post_json_if@1.0.0", depends_on: ["before"], with: {
      url: { ref: "inputs.url" }, body: { ref: "inputs.body" }, enabled: { ref: "inputs.enabled" } } },
    { id: "after", use: "http.get@1.0.0", depends_on: ["write"], with: { url: { ref: "inputs.url" } } },
    { id: "ok", use: "logic.equal_string@1.0.0", with: { a: { ref: "steps.after" }, b: { value: "готово" } } },
  ], outputs: { verified: { ref: "steps.ok" } } },
  presentation: { steps: { write: { title: "Сменить состояние" } } },
  sample: { url, body: { done: true }, enabled: true }, expected: { verified: true },
  reads: [{ step: "before", url, body: "в работе" }, { step: "after", url, body: "готово" }],
  post: { step: "write", url, body: { done: true } },
};
const actionReply = { mode: "replay", hash: "c".repeat(64), steps: action.document.steps.map(s => s.id),
  outputs: action.expected, gets: action.reads.map(({ step, url }) => ({ step, url })), post: action.post, delivery: "simulated" };
const single = { document: portable.document, presentation: portable.presentation, sample: portable.sample, expected: portable.expected,
  reads: [{ step: "get", url, body: portable.body }] };
let examples: object[] = [];
function sequenceReply(example: typeof chat | typeof gitlab) {
  return { mode: "replay", hash: "b".repeat(64), steps: example.document.steps.map(s => s.id),
    outputs: example.expected, gets: example.reads.map(({step,url}) => ({step,url})) };
}
const click = (label: string) => fireEvent.click(screen.getByText(label));
const edit = (el: HTMLElement, value: string) => fireEvent.change(el, { target: { value } });
const code = () => screen.getByLabelText(/Документ, пример и эталон/) as HTMLTextAreaElement;
const requests = () => api.mock.calls.filter(([, payload]) => !!payload);
async function open(standalone = true) {
  render(<ConnectorsPage onClose={vi.fn()}/>);
  await waitFor(() => expect(screen.getByText("Проверить на примере")).toBeEnabled());
  expect(api.mock.calls.some(([p]) => p === "/http-examples")).toBe(false);
  click("Примеры HTTP");
  await screen.findByText((examples[0] as {document:{name:string}}).document.name);
  if (standalone) click(portable.document.name);
}
beforeEach(() => {
  api.mockReset();
  examples = [single, gitlab];
  api.mockImplementation(async path => {
    if (!path) return {};
    if (path === "/blocks?in_use=true") return [block];
    if (path === "/http-examples") return examples;
    if (path === "/http-profiles") return {get:portable.atom,post:action.post_atom};
    if (path === "/catalog") return { origins:{"text.trim@1.0.0":"library","logic.equal_string@1.0.0":"library"}, operators: [], atoms: [
      { name: "text.trim", inputs: { text: "string" }, effect: "pure", version: "1.0.0", output: "string" },
      { name: "logic.equal_string", inputs: { a: "string", b: "string" }, effect: "pure", version: "1.0.0", output: "bool" },
    ] };
    if (path === "/http-replay") return reply;
    throw Error("Unexpected request " + path);
  });
});
afterEach(() => { vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers(); });

it("показывает действия только из документа и каталога, даже если коннектор назван как внешнее действие", async () => {
  await open(false);
  expect(screen.queryByText("Вернуться в редактор")).toBeNull();
  edit(screen.getByRole("searchbox", {name:"Найти систему или формулу"}), "http.get");
  expect(screen.getByText("Совпадений нет.")).toBeVisible();
  expect(screen.queryByRole("button",{name:/Прочитать сообщение/})).toBeNull();
  const effects = screen.getByLabelText("По открытой формуле");
  expect(effects).toHaveTextContent("Шагов · 4");
  expect(effects).toHaveTextContent("Только вычисления");
  expect(effects).not.toHaveTextContent("http.get");
  expect(screen.queryByText("Код исполнителя")).toBeNull();
  expect(screen.queryByText(/Как работает доступ/)).toBeNull();
  click("Исходный код");
  expect(JSON.parse(code().value).document).toEqual(block.document);
  expect(code().value).not.toContain("http.get");
  expect(screen.getByLabelText("По открытой формуле")).toHaveTextContent("Только вычисления");
  click(portable.document.name);
  expect(screen.getByLabelText("По открытой формуле")).toHaveTextContent("http.get@1.0.0");
  expect(requests()).toEqual([]);
});

it("сохраняет оба локальных черновика и незаконченный исходник при переключении", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  await open(false);
  edit(screen.getByLabelText("Название формулы"), "Моя операция");
  click(portable.document.name);
  expect(screen.getByText(/Открыта отдельная формула/)).toBeVisible();
  expect(screen.queryByText(portable.description!)).toBeNull();
  expect(screen.queryByText("Сохранить свою копию")).toBeNull();
  const row = document.getElementById("loom-step-get")!;
  click("Перейти к шагу HTTP ↓");
  expect(row).toHaveAttribute("open");
  expect(row.querySelector("summary")).toHaveFocus();
  expect(within(row).getByText(/По каталогу · Чтение/)).toHaveTextContent("Выполнить один раз");
  expect(within(row).queryByText(/Этот шаг обращается к ассистенту/)).toBeNull();
  edit(within(row).getByLabelText("Название шага"), "Загрузить запись");
  edit(screen.getByLabelText("Ответ HTTP для примера"), "Другой ответ");
  click("Исходный код");
  click("Перейти к шагу HTTP ↓");
  expect(code().value.slice(code().selectionStart, code().selectionEnd)).toContain("http.get@1.0.0");
  expect(JSON.parse(code().value).presentation.steps.get.title).toBe("Загрузить запись");
  edit(code(), "{");
  click("Вернуться в редактор");
  expect(screen.getByLabelText("Название формулы")).toHaveValue("Моя операция");
  click(portable.document.name);
  expect(code()).toHaveValue("{");
  expect(screen.getByLabelText("Ответ HTTP для примера")).toHaveValue("Другой ответ");
  expect(screen.getByText("Проверить без сети")).toBeDisabled();
  expect(window.dispatchEvent(new Event("beforeunload", { cancelable: true }))).toBe(false);
  expect(confirm).not.toHaveBeenCalled();
  click("+ Новая формула");
  expect(confirm).toHaveBeenCalledOnce();
  expect(code()).toHaveValue("{");
  expect(requests()).toEqual([]);
});

it("проверяет только через replay, принимает реальный порядок шагов и сбрасывает результат после правки", async () => {
  await open();
  click("Проверить без сети");
  expect(await screen.findByText("Ответ совпал с эталоном")).toBeVisible();
  expect(requests()).toEqual([["/http-replay", { document: portable.document, input: portable.sample, url, body: portable.body }]]);
  expect(screen.getByText("GET " + url)).toBeVisible();
  click("Порядок выполнения · 2");
  const steps = within(screen.getByLabelText("Результат проверки HTTP")).getAllByRole("listitem");
  expect(steps[0]).toHaveTextContent("clean");
  expect(steps[1]).toHaveTextContent("http.get@1.0.0");
  edit(screen.getByLabelText("Ответ HTTP для примера"), "Новый ответ");
  expect(screen.queryByText("Ответ совпал с эталоном")).toBeNull();
  const next = "https://example.invalid/posts/88";
  edit(screen.getByLabelText("Разрешённый URL для GET"), next);
  edit(screen.getByLabelText("Пример url"), next);
  api.mockResolvedValueOnce({ ...reply, url: next, outputs: { result: "Новый ответ" } });
  click("Проверить без сети");
  expect(await screen.findByText("Ответ отличается от эталона")).toBeVisible();
  expect(requests()[1]).toEqual(["/http-replay", { document: portable.document, input: { url: next }, url: next, body: "Новый ответ" }]);
});

it("не подтверждает неполный запуск, дубли шагов, подмену режима, URL или выходов", async () => {
  await open();
  for (const bad of [{ mode: "live" }, { hash: "" }, { url: url + "x" }, { steps: ["clean"] },
    { steps: ["clean", "clean"] }, { steps: ["clean", "other"] }, { outputs: { wrong: true } }]) {
    api.mockResolvedValueOnce({ ...reply, ...bad });
    click("Проверить без сети");
    expect(await screen.findByRole("alert")).toHaveTextContent("AtomLoom не подтвердил");
    expect(screen.queryByLabelText("Результат проверки HTTP")).toBeNull();
  }
});

it("при первой замене ответа, URL и исходника после проверки оставляет новое значение", async () => {
  await open();
  click("Исходный код");
  const body = screen.getByLabelText("Ответ HTTP для примера");
  const endpoint = screen.getByLabelText("Разрешённый URL для GET");
  const raw = code();
  const changed = JSON.parse(raw.value);
  changed.document.name = "first-edit";
  const another = url + "8";
  for (const [input, value] of [[body, "Новый ответ"], [endpoint, another], [raw, pretty(changed)]] as const) {
    api.mockResolvedValueOnce({ ...reply, url: input === raw ? another : url });
    click("Проверить без сети");
    await screen.findByText("Ответ совпал с эталоном");
    fireEvent.input(input, { target: { value }, inputType: "insertText", data: value });
    expect(screen.queryByText("Ответ совпал с эталоном")).toBeNull();
    expect(input).toHaveValue(value);
  }
  api.mockResolvedValueOnce({ ...reply, url: another });
  click("Проверить без сети");
  await screen.findByText("Ответ совпал с эталоном");
  expect(requests().at(-1)).toEqual(["/http-replay", { url: another, body: "Новый ответ",
    document: changed.document, input: portable.sample }]);
});

it("при незаконченном числе убирает прошлый результат и не теряет локальное поле", async () => {
  await open();
  edit(screen.getByLabelText("Имя входа"), "quantity");
  edit(screen.getByLabelText("Тип входа"), "int64");
  click("Добавить вход");
  click("Проверить без сети");
  await screen.findByText("Ответ совпал с эталоном");
  const input = screen.getByLabelText("Пример quantity");
  fireEvent.input(input, { target: { value: "-" } });
  expect(screen.queryByText("Ответ совпал с эталоном")).toBeNull();
  click("Вернуться в редактор");
  expect(input).toHaveFocus();
  expect(input).toHaveValue("-");
  expect(screen.getByText(portable.document.name).closest("button")).toHaveAttribute("aria-pressed", "true");
  click("Проверить без сети");
  expect(requests()).toHaveLength(1);
});

it("блокирует URL без HTTPS и вызов HTTP с оператором", async () => {
  await open();
  const input = screen.getByLabelText("Разрешённый URL для GET");
  for (const bad of ["http://example.invalid", "https://name@example.invalid", "https://example.invalid/#x"]) {
    edit(input, bad);
    expect(screen.getByText("Проверить без сети")).toBeDisabled();
  }
  edit(input, url);
  click("Исходный код");
  const draft = JSON.parse(code().value);
  draft.document.steps[0].control = { op: "retry" };
  edit(code(), pretty(draft));
  click("Проверить без сети");
  expect(screen.getByRole("alert")).toHaveTextContent("один прямой шаг");
  expect(requests()).toEqual([]);
});

async function downloads(buttons: string[]) {
  const blobs: Blob[] = [], names: string[] = [];
  const revoke = vi.fn();
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL(blob: Blob) { blobs.push(blob); return "blob:local"; }
    static revokeObjectURL = revoke;
  });
  vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function(this: HTMLAnchorElement) { names.push(this.download); });
  vi.useFakeTimers();
  buttons.forEach(click);
  vi.runAllTimers();
  vi.useRealTimers();
  expect(revoke).toHaveBeenCalledTimes(buttons.length);
  const contents = await Promise.all(blobs.map(blob => new Promise<string>(resolve => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result as string);
    reader.readAsText(blob);
  })));
  return { names, contents };
}

it("скачивает только документ CLI, входы и ответ отдельными файлами", async () => {
  await open();
  click("Как запустить в CLI");
  expect(screen.getByText(/atomloom run-http formula.json/)).toHaveTextContent("--replay body.txt");
  const { names, contents } = await downloads(["Скачать формулу JSON", "Скачать входные данные", "Скачать ответ HTTP"]);
  expect(names).toEqual(["formula.json", "input.json", "body.txt"]);
  expect(JSON.parse(contents[0])).toStrictEqual(portable.document);
  expect(JSON.parse(contents[1])).toStrictEqual(portable.sample);
  expect(contents[2]).toBe(portable.body);
  expect(requests()).toEqual([]);
});

it("показывает четыре чтения по порядку и открывает соответствующий HTTP-шаг в обоих видах", async () => {
  await open(false);
  click(gitlab.document.name);
  const rows = within(screen.getByLabelText("Запросы чтения по порядку")).getAllByRole("listitem");
  expect(rows).toHaveLength(4);
  gitlab.reads.forEach((r,i) => expect(rows[i]).toHaveTextContent(r.url));
  expect(gitlab.reads[1].url).toBe(gitlab.reads[3].url);
  fireEvent.click(screen.getByLabelText("Перейти к шагу HTTP before"));
  const row = document.getElementById("loom-step-before")!;
  expect(row).toHaveAttribute("open");
  expect(row.closest(".loom-stage")).toHaveAttribute("open");
  expect(await within(row).findByText("assert", { selector: "code" })).toBeVisible();
  click("Исходный код");
  fireEvent.click(screen.getByLabelText("Перейти к шагу HTTP after"));
  const source = code();
  expect(source.value.slice(source.selectionStart, source.selectionEnd)).toContain("http.get@1.0.0");
  expect(source.selectionStart).toBeGreaterThan(source.value.indexOf('"id": "after"'));
  expect(JSON.parse(source.value).document).toStrictEqual(gitlab.document);
  api.mockResolvedValueOnce(sequenceReply(gitlab));
  click("Проверить без сети");
  await screen.findByText("Ответ совпал с эталоном");
  expect(requests()).toEqual([["/http-sequence-replay", { document: gitlab.document, input: gitlab.sample, reads: gitlab.reads }]]);
});

it("сохраняет разные правки трёх вариантов и меняет только ответ выбранного запроса", async () => {
  const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
  await open(false);
  edit(screen.getByLabelText("Название формулы"), "Первая версия");
  click(portable.document.name);
  edit(screen.getByLabelText("Ответ HTTP для примера"), "Вторая версия");
  click(gitlab.document.name);
  api.mockResolvedValueOnce(sequenceReply(gitlab));
  click("Проверить без сети");
  await screen.findByText("Ответ совпал с эталоном");
  fireEvent.click(screen.getAllByText("Изменить адрес и ответ HTTP")[3]);
  const response = screen.getByLabelText("Ответ HTTP для примера · after");
  fireEvent.input(response, { target: { value: "Третья версия" } });
  expect(response).toHaveValue("Третья версия");
  expect(screen.queryByText("Ответ совпал с эталоном")).toBeNull();
  click(portable.document.name);
  expect(screen.getByLabelText("Ответ HTTP для примера")).toHaveValue("Вторая версия");
  click("Вернуться в редактор");
  expect(screen.getByLabelText("Название формулы")).toHaveValue("Первая версия");
  click(gitlab.document.name);
  expect(screen.getByLabelText("Ответ HTTP для примера · after")).toHaveValue("Третья версия");
  expect(screen.getByLabelText("Ответ HTTP для примера · before")).toHaveValue(gitlab.reads[1].body);
  expect(confirm).not.toHaveBeenCalled();
  const changed = structuredClone(gitlab.reads);
  changed[3].body = "Третья версия";
  api.mockResolvedValueOnce(sequenceReply(gitlab));
  click("Проверить без сети");
  await screen.findByText("Ответ совпал с эталоном");
  expect(requests().at(-1)).toEqual(["/http-sequence-replay", { document: gitlab.document, input: gitlab.sample, reads: changed }]);
});

it("проверяет таблицу адресов и реальный порядок чтения, не сводя одинаковые URL в один", async () => {
  await open(false);
  click(gitlab.document.name);
  const data = sequenceReply(gitlab);
  for (const bad of [{ gets: data.gets.slice(1) }, { gets: data.gets.toReversed() },
    { steps: data.steps.toReversed() }, { gets: data.gets.map((get, i) => i ? get : { ...get, url }) }]) {
    api.mockResolvedValueOnce({ ...data, ...bad });
    click("Проверить без сети");
    expect(await screen.findByText(/AtomLoom не подтвердил/)).toBeVisible();
    expect(screen.queryByLabelText("Результат проверки HTTP")).toBeNull();
  }
});

it("собирает четыре отдельных файла CLI для трёх GET и использует отредактированные значения", async () => {
  examples = [chat];
  await open(false);
  expect(screen.queryByText(portable.document.name)).toBeNull();
  click(chat.document.name);
  expect(within(screen.getByLabelText("По открытой формуле")).getAllByText("http.get@1.0.0")).toHaveLength(3);
  fireEvent.click(screen.getAllByText("Изменить адрес и ответ HTTP")[0]);
  edit(screen.getByLabelText("Разрешённый URL · me"), url);
  edit(screen.getByLabelText("Ответ HTTP для примера · me"), "Другая запись");
  const reads = structuredClone(chat.reads);
  Object.assign(reads[0], { url, body: "Другая запись" });
  click("Как запустить в CLI");
  expect(screen.getByText("atomloom run-http-sequence formula.json --input input.json --allow-gets manifest.json --replay replies.json")).toBeVisible();
  const { names, contents } = await downloads(["Скачать формулу JSON", "Скачать входные данные", "Скачать адреса GET", "Скачать ответы HTTP"]);
  expect(names).toEqual(["formula.json", "input.json", "manifest.json", "replies.json"]);
  expect(JSON.parse(contents[0])).toStrictEqual(chat.document);
  expect(JSON.parse(contents[1])).toStrictEqual(chat.sample);
  expect(JSON.parse(contents[2])).toStrictEqual({ schema: 1, gets: reads.map(({step,url}) => ({step,url})) });
  expect(JSON.parse(contents[3])).toStrictEqual({ schema: 1, replies: reads.map(({step,body}) => ({step,body})) });
  expect(requests()).toEqual([]);
});

async function openAction(example = action) {
  const {document,presentation,sample,expected,reads,post} = example;
  examples = [{document,presentation,sample,expected,reads,post}];
  await open(false);
  expect(screen.getByLabelText("По открытой формуле")).not.toHaveTextContent("http.post_json_if");
  click(action.document.name);
  expect(screen.queryByText("Сохранить свою копию")).toBeNull();
}

it("открывает условный POST в обоих редакторах и моделирует его только по данным примера", async () => {
  await openAction();
  const effects = screen.getByLabelText("По открытой формуле");
  expect(effects).toHaveTextContent("http.post_json_if@1.0.0");
  const jump = screen.getByLabelText("Перейти к шагу HTTP write");
  expect(jump).toHaveTextContent("Шаг 2");
  fireEvent.click(jump);
  const row = document.getElementById("loom-step-write")!;
  expect(row).toHaveAttribute("open");
  expect(row).toHaveTextContent(/По каталогу · Внешнее действие.*enabled/);
  expect(screen.getByText(/Данные на сайт не отправятся/)).toBeVisible();
  click("Исходный код");
  fireEvent.click(jump);
  expect(code().value.slice(code().selectionStart, code().selectionEnd)).toContain("http.post_json_if@1.0.0");
  expect(JSON.parse(code().value)).not.toHaveProperty("post");
  api.mockResolvedValueOnce(actionReply);
  click("Проверить без сети");
  expect(await screen.findByText("Результат действия подтверждён на примере")).toBeVisible();
  expect(screen.getByLabelText("Результат проверки HTTP")).toHaveTextContent("AtomLoom смоделировал POST.");
  expect(requests()).toEqual([["/http-action-replay", {
    document: action.document, input: action.sample, reads: action.reads, post: action.post,
  }]]);
  const changed = JSON.parse(code().value);
  changed.document.steps[1].use = "text.trim@1.0.0";
  edit(code(), pretty(changed));
  expect(screen.queryByLabelText("Результат проверки HTTP")).toBeNull();
  expect(effects).not.toHaveTextContent("http.post_json_if");
  expect(screen.queryByLabelText("Перейти к шагу HTTP write")).toBeNull();
  expect(screen.getByText("Нет шага POST · write")).toBeVisible();
});

it("различает пропуск записи и отрицательную проверку при совпадении с эталоном", async () => {
  const outputs = { verified: false };
  await openAction({ ...action, sample: { ...action.sample, enabled: false }, expected: outputs });
  api.mockResolvedValueOnce({ ...actionReply, delivery: "skipped", outputs });
  click("Проверить без сети");
  expect(await screen.findByText("Результат действия не подтверждён на примере")).toHaveClass("text-warn");
  expect(screen.getByLabelText("Результат проверки HTTP")).toHaveTextContent("Формула пропустила POST.");
  expect(screen.getByText("Ответ совпал с эталоном")).not.toHaveClass("text-ok");
});

it("отклоняет подмену POST, неподтверждённую доставку и неверный порядок проверки", async () => {
  await openAction();
  for (const bad of [{ delivery: "sent" }, { delivery: undefined }, { outputs: { verified: "true" } },
    { post: { ...action.post, body: {} } }, { post: { ...action.post, url: url + "x" } },
    { steps: ["before", "after", "write", "ok"] }, { steps: ["write", "before", "after", "ok"] }]) {
    api.mockResolvedValueOnce({ ...actionReply, ...bad });
    click("Проверить без сети");
    expect(await screen.findByText(/AtomLoom не подтвердил/)).toBeVisible();
    expect(screen.queryByLabelText("Результат проверки HTTP")).toBeNull();
  }
});

it("не запускает действие без ожидания записи и зависимости verified от последнего ответа", async () => {
  await openAction();
  click("Исходный код");
  const data = JSON.parse(code().value);
  delete data.document.steps[2].depends_on;
  edit(code(), pretty(data));
  click("Проверить без сети");
  expect(screen.getByRole("alert")).toHaveTextContent("должен дождаться");
  data.document.steps[2].depends_on = ["write"];
  data.document.steps[3].with.a.ref = "steps.before";
  data.document.steps[3].depends_on = ["after"];
  edit(code(), pretty(data));
  click("Проверить без сети");
  expect(screen.getByRole("alert")).toHaveTextContent("Свяжите выход verified");
  expect(requests()).toEqual([]);
});

it("защищает незавершённый JSON и выгружает только явно указанные разрешения и ответы GET", async () => {
  await openAction();
  api.mockResolvedValueOnce(actionReply);
  click("Проверить без сети");
  await screen.findByText("Ответ совпал с эталоном");
  click("Изменить адрес и тело POST");
  const body = screen.getByLabelText("Тело POST для примера");
  fireEvent.input(body, { target: { value: "{" } });
  expect(screen.queryByLabelText("Результат проверки HTTP")).toBeNull();
  click("Вернуться в редактор");
  expect(body).toHaveFocus();
  expect(body).toHaveValue("{");
  click("Проверить без сети");
  expect(requests()).toHaveLength(1);
  const post = { ...action.post, body: { done: false }, url: url + "/edit" };
  edit(body, pretty(post.body));
  edit(screen.getByLabelText("Разрешённый URL · write"), post.url);
  click("Вернуться в редактор");
  click(action.document.name);
  expect(screen.getByLabelText("Тело POST для примера")).toHaveValue(pretty(post.body));
  expect(window.dispatchEvent(new Event("beforeunload", { cancelable: true }))).toBe(false);
  click("Как запустить в CLI");
  expect(screen.getByText("atomloom run-http-action formula.json --input input.json --allow-action manifest.json --replay replies.json")).toBeVisible();
  const { names, contents } = await downloads(["Скачать формулу JSON", "Скачать входные данные", "Скачать разрешения", "Скачать ответы HTTP"]);
  expect(names).toEqual(["formula.json", "input.json", "manifest.json", "replies.json"]);
  expect(contents.map(value => JSON.parse(value))).toStrictEqual([action.document, action.sample,
    { schema: 1, gets: actionReply.gets, post },
    { schema: 1, replies: action.reads.map(({step, body}) => ({step, body})) }]);
  expect(requests()).toHaveLength(1);
});

it("открывает по ссылке именно выбранный документ и отделяет пример от версии в скиле",async()=>{
  const previous=location.href;
  history.replaceState(null,"","?page=connectors&block=parse&blockVersion=1");
  try{
    await open(false);
    click(gitlab.document.name);
    expect(location.search).toContain("example="+gitlab.document.name);
    expect(location.search).not.toContain("block=");
    expect(screen.getByText(/Пример HTTP ·/)).toHaveTextContent(gitlab.document.name);
    click(portable.document.name);
    expect(location.search).toContain("example="+portable.document.name);
    click("Вернуться в редактор");
    expect(location.search).not.toContain("example=");
    expect(location.search).toContain("block=parse");
    expect(screen.queryByText(/Пример HTTP ·/)).toBeNull();
    expect(requests()).toEqual([]);
  }finally{history.replaceState(null,"",previous);}
});

it("показывает проверенный план без тестовых ответов и отклоняет подмену при исполнении", async () => {
  await openAction();
  const before = action.reads[0].step, after = action.reads[1].step;
  const plan = { hash: actionReply.hash, outputs: { verified:"bool" }, nodes: action.document.steps.map(step => ({
    id: step.id, dependencies: step.depends_on ?? [],
    atom: step.id === "ok" ? {name:"logic.equal_string", version:"1.0.0", output:"bool", effect:"pure"} :
      step.id === "write" ? action.post_atom : action.atom,
  })) };
  const preview = {mode:"plan",inputs_checked:true,plan,requests:[
    {step:before,method:"GET",conditional:false},{step:"write",method:"POST",conditional:true},{step:after,method:"GET",conditional:false},
  ]};
  api.mockResolvedValueOnce(preview);
  click("Показать план AtomLoom");
  const view = await screen.findByLabelText("План AtomLoom");
  expect(view).toHaveTextContent("Шаг 2 · POST · write · по условию");
  expect(view).toHaveTextContent("Шаги не запускались");
  expect(requests()).toEqual([["/http-plan",{document:action.document,input:action.sample,gets:actionReply.gets,post:action.post}]]);
  api.mockResolvedValueOnce({...actionReply,hash:"d".repeat(64)});
  click("Проверить без сети");
  expect(await screen.findByRole("alert")).toHaveTextContent("План изменился");
  expect(screen.queryByLabelText("План AtomLoom")).toBeNull();
  expect(screen.queryByLabelText("Результат проверки HTTP")).toBeNull();
  api.mockResolvedValueOnce({...preview,requests:preview.requests.toReversed()});
  click("Показать план AtomLoom");
  await screen.findByText(/Полученный план не совпадает/);
  api.mockResolvedValueOnce(preview);
  click("Показать план AtomLoom");
  await screen.findByLabelText("План AtomLoom");
  edit(screen.getByLabelText("Разрешённый URL · before"),url+"2");
  expect(screen.queryByLabelText("План AtomLoom")).toBeNull();
});

it("сохраняет проверенный документ с ответами и повторяет только проверку версии после потери ответа", async () => {
  await open();
  click("Проверить без сети");
  const save = await screen.findByRole("button", { name:"Сохранить в библиотеку формул" });
  const draft = { document:portable.document, presentation:portable.presentation, sample:portable.sample, expected:portable.expected,
    http:{ reads:[{step:"get",url,body:portable.body}] } };
  const base = { id:portable.document.name,rev:1,versions:[{...draft,version:1,status:"draft",plan:{hash:reply.hash},save_id:""}] };
  const ids:string[]=[];
  api.mockImplementation(async (path,body) => {
    if(path==="/draft"){
      const submitted=body as {save_id:string};
      ids.push(submitted.save_id);
      base.versions[0].save_id=submitted.save_id;
      if(ids.length===1)throw Error("lost response");
      return base;
    }
    if(path==="/version")return {...base,rev:2,versions:[{...base.versions[0],status:"tested"}]};
    throw Error("Unexpected call "+path);
  });
  fireEvent.click(save);
  await screen.findByRole("alert");
  fireEvent.click(save);
  expect(await screen.findByText(/Сохранена и проверена read-post v1/)).toBeVisible();
  expect(ids).toHaveLength(2);
  expect(ids[0]).toMatch(/^[a-f0-9-]{36}$/);
  expect(ids[1]).toBe(ids[0]);
  const writes=requests().slice(-3);
  expect(writes[1]).toEqual(["/draft",{...draft,rev:0,purpose:"",save_id:ids[0]}]);
  expect(writes[2]).toEqual(["/version",{name:"read-post",rev:1,version:1,action:"test"}]);
  expect(requests().every(([path])=>["/http-replay","/draft","/version"].includes(path!))).toBe(true);
});
