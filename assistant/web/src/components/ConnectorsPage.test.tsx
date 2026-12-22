import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { listSkills, loomApi } from "../api";
import type { Connector } from "../formulaBlocks";
import { countLetters, type Draft } from "../formulaEditor";
import { pretty } from "../loom";
import { readDraft, writeDraft } from "../loomDraft";
import ConnectorsPage from "./ConnectorsPage";
import FormulaWorkspace from "./FormulaWorkspace";

vi.mock("../api", () => ({ loomApi: vi.fn(), listSkills: vi.fn() }));
vi.mock("./LoomRun", () => ({ default: () => null }));
vi.mock("./ConnectorSettings", () => ({ default: ({ connector }: { connector: string }) =>
  <div>Подключение · {connector}<input aria-label="Настройки подключения" aria-invalid="true"/></div> }));

const api = vi.mocked(loomApi);
const catalog = { origins:{"text.trim@1.0.0":"library","text.rune_count@1.0.0":"library"} as const, operators: [], atoms: ["text.trim", "text.rune_count", "custom.local", "browser.open", "host.read", "secret.read"]
  .map((name, i) => ({ name, effect: name === "secret.read" ? "read" : "pure", version: "1.0.0", inputs: { text: "string" }, output: i === 1 ? "int64" : "string" })) };
const demo = countLetters(catalog)!;
const builtin: Connector = { ...demo, name: demo.document.name, connector: "Почта", title: "Очистить и посчитать",
  version: 1, rev: 0, builtin: true, hash: "original", presentation: { steps: { clean: { title: "Убрать пробелы" } } }, outputs: { result: "int64" } };
const mine: Connector = { ...builtin, builtin: false, name: "block-saved", connector: "GitLab", title: "Длина описания",
  version: 2, rev: 7, document: { ...demo.document, name: "block-saved" }, sample: undefined, expected: undefined };
const older = { ...mine, version: 1, title: "Старое название" };
const plan = { hash: builtin.hash, outputs: builtin.outputs, nodes: demo.document.steps.map((step, i) =>
  ({ id: step.id, atom: catalog.atoms[i], dependencies: i ? ["clean"] : [] })) };

function mock(rows = [builtin, older, mine]) {
  api.mockImplementation(async (path, body) => {
    if (!path) return { managed_templates: [{ operations: [{ atom: "custom.local@1.0.0" }] }] };
    if (path === "/blocks?in_use=true") return rows.filter(x=>!x.archived);
    if (path === "/blocks?include_archived=true") return rows;
    if (path === "/catalog") return catalog;
    if (path === "/validate") return { plan, origins:catalog.origins };
    if (path === "/simulate") return { status: "succeeded", hash: plan.hash, completed: 2, total: 2, outputs: demo.expected };
    if (path === "/save-block") {
      const payload = body as Connector;
      return { ...payload, name: payload.document.name, version: payload.rev ? 3 : 1, rev: payload.rev + 1, hash: "saved", outputs: builtin.outputs };
    }
    throw Error("Unexpected request · " + path);
  });
}
beforeEach(() => {
  api.mockReset();
  vi.mocked(listSkills).mockReset();
  mock();
});
const edit = (el: HTMLElement, value: string) => fireEvent.change(el, { target: { value } });
const code = () => screen.getByLabelText(/Документ, пример и эталон/) as HTMLTextAreaElement;
const saved = () => api.mock.calls.filter(([p]) => p === "/save-block").map(([, body]) => body as Connector);
const open = async () => {
  render(<ConnectorsPage onClose={vi.fn()}/>);
  await waitFor(() => expect(screen.getByText("Проверить на примере")).toBeEnabled());
};

it("по ссылке показывает архивную формулу отдельно от актуальных систем", async () => {
  const previous=location.href;
  history.replaceState(null,"","?page=connectors&block=old-rule&blockVersion=1");
  mock([mine,{...builtin,name:"old-rule",archived:true,connector:"Правила"}]);
  try {
    await open();
    expect(screen.getByText(/Открыта архивная формула/)).toBeVisible();
    const nav=within(screen.getByRole("navigation"));
    expect(nav.queryByText("Правила")).toBeNull();
    expect(nav.getByRole("button",{name:"GitLab 1"})).toBeVisible();
    expect(screen.getByLabelText("Название формулы")).toHaveValue(builtin.title);
  } finally { history.replaceState(null,"",previous); }
});

it("скрывает демонстрационные формулы даже во время обновления старого сервера", async () => {
  mock([{...builtin,name:"demo-old"},mine]);
  await open();
  expect(screen.getByLabelText("Название формулы")).toHaveValue(mine.title);
  expect(screen.queryByText("Почта")).toBeNull();
  expect(api).toHaveBeenCalledWith("/blocks?in_use=true");
});

it("группирует действия без дублирования версий, ищет по названию и передаёт выбранную версию скилу", async () => {
  vi.mocked(listSkills).mockResolvedValue([{ name: "archived", title: "Архив", enabled: false }, { name: "почта", title: "Входящие" }]);
  await open();
  fireEvent.click(screen.getByText(/Настройки подключения ·/));
  expect(screen.getByText("Подключение · Почта")).toBeVisible();
  const nav = within(screen.getByRole("navigation", { name: "Системы и формулы" }));
  expect(nav.getByRole("button", { name: "GitLab 1" })).toBeVisible();
  edit(nav.getByRole("searchbox"), "описан");
  expect(nav.queryByText("Почта")).toBeNull();
  fireEvent.click(nav.getByText("Длина описания"));
  fireEvent.click(screen.getByText(/Настройки подключения ·/));
  expect(screen.getByText("Подключение · GitLab")).toBeVisible();
  const selector = screen.getByRole("combobox", { name: "Версия" });
  expect(selector).toHaveValue("2");
  edit(selector, "1");
  expect(screen.getByLabelText("Название формулы")).toHaveValue(older.title);
  expect(screen.getByText(/более новая версия · v2/)).toBeVisible();
  fireEvent.click(screen.getByText("Использовать в скиле"));
  const link = await screen.findByRole("link", { name: /Перейти к формуле скила/ });
  const params = new URLSearchParams(link.getAttribute("href")!);
  expect(Object.fromEntries(params)).toEqual({ page: "skills", skill: "почта", tab: "formula", block: "block-saved", blockVersion: "1" });
  expect(screen.queryByText("Архив")).toBeNull();
  expect(api.mock.calls.every(([, body]) => !body)).toBe(true);
});

it("проверяет входы в AtomLoom, сравнивает только исходный пример и сбрасывает устаревший результат", async () => {
  await open();
  const run = screen.getByText("Проверить на примере");
  fireEvent.click(run);
  expect(await screen.findByText(/Ответ совпал с эталоном/)).toBeVisible();
  expect(api).toHaveBeenCalledWith("/validate", { document: demo.document, sample: demo.sample });
  expect(api).toHaveBeenCalledWith("/simulate", { document: demo.document, sample: demo.sample });
  edit(screen.getByLabelText("Пример text"), "Новый текст");
  expect(screen.queryByText(/совпал с эталоном/)).toBeNull();
  fireEvent.click(run);
  expect(await screen.findByText(/Пробный запуск завершён/)).toBeVisible();
  expect(api).toHaveBeenLastCalledWith("/simulate", { document: demo.document, sample: { text: "Новый текст" } });
  expect(saved()).toHaveLength(0);
});

it("не запускает симуляцию при несовпадении плана с закреплённой версией", async () => {
  await open();
  api.mockResolvedValueOnce({ plan: { ...plan, hash: "changed" } });
  fireEvent.click(screen.getByText("Проверить на примере"));
  expect(await screen.findByRole("alert")).toHaveTextContent("План не совпал");
  expect(api.mock.calls.some(([p]) => p === "/simulate")).toBe(false);
});

it("не выдаёт неподтверждённые версии за библиотечные при проверке", async () => {
  await open();
  for (const reply of [{plan},{plan,origins:{"text.trim@1.0.0":"library","text.rune_count@1.0.0":"assistant"}}]) {
    api.mockResolvedValueOnce(reply);
    fireEvent.click(screen.getByText("Проверить на примере"));
    expect(await screen.findByRole("alert")).toHaveTextContent("План не совпал");
    expect(screen.queryByLabelText("План AtomLoom")).toBeNull();
  }
  expect(api.mock.calls.some(([p]) => p === "/simulate" || !p)).toBe(false);
});

it("редактирует одну копию в двух режимах и повторяет сохранение под тем же ID без входов и эталона", async () => {
  await open();
  const row = document.getElementById("loom-step-clean")!;
  edit(within(row).getByLabelText("Название шага"), "Обработать тему");
  fireEvent.click(screen.getByText("Исходный код"));
  const d = JSON.parse(code().value) as Draft;
  expect(d.presentation?.steps?.clean.title).toBe("Обработать тему");
  d.document.name = mine.name;
  d.sample = { text: "my private example" };
  d.presentation!.steps!.count = { title: "Проверить длину" };
  edit(code(), pretty(d));
  fireEvent.click(screen.getByText("Визуальный редактор"));
  expect(document.getElementById("loom-step-count")?.querySelector("summary")).toHaveTextContent("Проверить длину");
  const save = screen.getByText("Сохранить свою копию");
  api.mockRejectedValueOnce(Error("disconnected"));
  fireEvent.click(save);
  await screen.findByRole("alert");
  fireEvent.click(save);
  expect(await screen.findByText(/Сохранено · .*v1/)).toBeVisible();
  const [first, second] = saved();
  expect(first).toEqual(second);
  expect(first).toEqual({ connector: builtin.connector, title: builtin.title, rev: 0, presentation: d.presentation,
    document: { ...d.document, name: expect.stringMatching(/^block-[a-f0-9-]{36}$/) } });
  expect(JSON.stringify(second)).not.toContain("my private example");
  expect(screen.getByText("Сохранить новую версию")).toBeVisible();
});

it("сохраняет предыдущую версию как следующую с актуальной ревизией и оставляет историю", async () => {
  await open();
  fireEvent.click(screen.getByRole("button", { name: "GitLab 1" }));
  const versions = screen.getByRole("combobox", { name: "Версия" });
  edit(versions, "1");
  fireEvent.click(screen.getByText("Сохранить новую версию"));
  expect(await screen.findByText(/Сохранено · .*v3/)).toBeVisible();
  expect(saved()[0]).toMatchObject({ title: older.title, rev: 7, document: older.document });
  expect(versions).toHaveValue("3");
  expect(within(versions).getAllByRole("option")).toHaveLength(3);
  edit(versions, "2");
  expect(screen.getByLabelText("Название формулы")).toHaveValue(mine.title);
});

it("создаёт действие для новой системы из каталога без локальных операций", async () => {
  mock([]);
  await open();
  edit(screen.getByPlaceholderText("Выберите или введите новую"), "Портал");
  edit(screen.getByLabelText("Название формулы"), "Убрать пробелы");
  const menu = within(document.querySelector(".loom-catalog") as HTMLElement);
  expect(menu.getByText("Атомы · 2")).toBeVisible();
  expect(menu.queryByText(/host.read|custom.local|secret.read|browser.open/)).toBeNull();
  fireEvent.click(menu.getByText("text.trim@1.0.0"));
  fireEvent.click(screen.getByText("Сохранить формулу"));
  expect(await screen.findByText(/Сохранено · .*v1/)).toBeVisible();
  expect(saved()[0]).toMatchObject({ connector: "Портал", rev: 0, document: { steps: [{ use: "text.trim@1.0.0" }] } });
});

it("блокирует локальные действия в ветке исходного кода до проверки и сохранения", async () => {
  await open();
  fireEvent.click(screen.getByText("Исходный код"));
  const d = JSON.parse(code().value) as Draft;
  d.document.steps[0].control = { op: "if", cases: { else: "custom.local@1.0.0" } };
  edit(code(), pretty(d));
  for (const label of ["Проверить на примере", "Сохранить свою копию"]) {
    fireEvent.click(screen.getByText(label));
    expect(screen.getByRole("alert")).toHaveTextContent("не подтверждено вычисление из библиотеки");
  }
  expect(api.mock.calls.every(([, body]) => !body)).toBe(true);
});

it("переносит точную версию в скил только по кнопке и защищает существующий черновик", async () => {
  const before = location.href;
  const local = { text: pretty(demo), purpose: "Свой черновик", raw: false };
  writeDraft("letters", local);
  history.replaceState(null, "", "?page=skills&skill=letters&tab=formula&block=block-saved&blockVersion=1");
  const overview = { state: "ready", model: false, definitions: [], runs: [], bindings: [] };
  api.mockImplementation(async path => path?.split("?")[0] === "/blocks" ? [mine, older] : path === "/catalog" ? catalog : { blocks: [] });
  try {
    render(<FormulaWorkspace data={overview} tasks={[]} skill="letters"/>);
    expect(await screen.findByText("GitLab · Старое название · v1")).toBeVisible();
    expect(readDraft("letters")).toEqual(local);
    fireEvent.click(screen.getByText("Открыть копию из коннектора"));
    const replace = await screen.findByText("Заменить черновик");
    expect(readDraft("letters")).toEqual(local);
    fireEvent.click(replace);
    expect(screen.getByLabelText("Что делает формула")).toHaveValue(older.title);
    const copy = JSON.parse(readDraft("letters")!.text);
    expect(copy.document).toEqual({ ...older.document, name: expect.stringMatching(/^formula-/) });
    expect(copy.sample).toEqual({ text: "" });
    expect(copy.expected).toEqual({});
    expect(api.mock.calls.every(([, body]) => !body)).toBe(true);
  } finally {
    history.replaceState(null, "", before);
    writeDraft("letters");
  }
});

it("не предлагает заменять закреплённую формулу скила по ссылке из коннектора", async () => {
  const before = location.href;
  history.replaceState(null, "", "?page=skills&skill=managed&tab=formula&block=block-saved&blockVersion=2");
  const overview = { state: "ready", model: false, definitions: [], runs: [], bindings: [] };
  api.mockImplementation(async path => path?.split("?")[0] === "/blocks" ? [mine] : { blocks: ["managed"] });
  try {
    render(<FormulaWorkspace data={overview} tasks={[]} skill="managed"/>);
    expect(await screen.findByText(/У этого скила закреплена версия/)).toBeVisible();
    expect(screen.queryByText("Открыть копию из коннектора")).toBeNull();
    expect(readDraft("managed")).toBeUndefined();
    expect(api.mock.calls.every(([, body]) => !body)).toBe(true);
  } finally { history.replaceState(null, "", before); }
});

it("из скила открывает ровно указанную версию коннектора, даже когда есть более новая",async()=>{
  const previous=location.href;
  history.replaceState(null,"","?page=connectors&block=block-saved&blockVersion=1");
  try{
    await open();
    expect(screen.getByLabelText("Название формулы")).toHaveValue(older.title);
    expect(screen.getByRole("combobox",{name:"Версия"})).toHaveValue("1");
    expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  }finally{history.replaceState(null,"",previous);}
});

it("открывает независимую формулу без записи в каталог и без отправки содержимого файла", async () => {
  await open();
  const get = {name:"http.get",version:"1.0.0",effect:"read",inputs:{url:"string"},output:"string"};
  const doc = {schema:1,name:"any-reader",inputs:{url:"string"},
    steps:[{id:"load",use:"http.get@1.0.0",with:{url:{ref:"inputs.url"}}}],outputs:{value:{ref:"steps.load"}}};
  const choose = (body: object) => fireEvent.change(screen.getByLabelText("Файл HTTP-формулы"),
    {target:{files:[{size:1024, text:async()=>JSON.stringify(body)}]}});
  api.mockResolvedValueOnce({get});
  choose({document:doc,bearer:"invalid"});
  expect(await screen.findByText(/лишние поля/)).toBeVisible();
  expect(screen.getByLabelText("Название формулы")).toHaveValue(builtin.title);
  api.mockResolvedValueOnce({get});
  choose(doc);
  expect(await screen.findByText("Из файла · any-reader")).toBeVisible();
  expect(screen.getByLabelText("Разрешённый URL для GET")).toHaveValue("");
  expect(screen.getByText("Проверить без сети")).toBeDisabled();
  expect(screen.queryByText("Использовать в скиле")).toBeNull();
  expect(screen.queryByText("Сохранить свою копию")).toBeNull();
  expect(api.mock.calls.filter(([,b])=>b)).toEqual([]);
});

it("показывает только точные привязки, номера и источники без выдачи подписей за вызовы",async()=>{
  const block={...mine,used_by:[{skill:"warehouse",formula:"report",version:7,paused:false,
    steps:[{id:"clean",step:"trim_text",number:34},{id:"count",step:"calc",number:35}],
    sources:{text:"steps.previous",suffix:null}}]};
  mock([block]);
  await open();
  const usage=screen.getByLabelText("Где используется");
  expect(usage).toHaveTextContent("warehouse · report v7");
  fireEvent.click(within(usage).getByText(/Связи и входы/));
  expect(usage).toHaveTextContent("suffix ← Константа");
  const link=within(usage).getByText("calc").closest("a")!;
  expect(link).toHaveAttribute("href","?page=skills&skill=warehouse&tab=formula&formula=report&version=7&step=calc");
  expect(within(usage).getByText(/steps\.previous/)).toHaveAttribute("href",expect.stringContaining("step=previous"));
  edit(screen.getByLabelText("Название формулы"),"Новое название");
  expect(screen.queryByLabelText("Где используется")).toBeNull();
  expect(screen.getByText(/редактируете копию/)).toBeVisible();
});

it("по запросу показывает путь данных через развилку и объединение, без констант и простых ожиданий",async()=>{
  const block={...mine,used_by:[{skill:"stock",formula:"totals",version:4,hash:"bound",paused:false,
    steps:[{id:"clean",step:"x",number:1},{id:"count",step:"y",number:2}]}]};
  mock([block]);
  const savedDoc={formula:"totals",version:4,hash:"bound",status:"published",plan:{hash:"bound"},
    connectors:[{name:block.name,version:2,steps:{clean:"x",count:"y"}}],
    document:{name:"totals",inputs:{},steps:[
      {id:"x",use:"text.trim@1.0.0",with:{text:{value:"hidden-literal"}}},
      {id:"y",use:"text.rune_count@1.0.0",with:{text:{ref:"steps.x"}}},
      {id:"wait",use:"other.wait@1",depends_on:["y"]},
      {id:"left",use:"other.first@1",with:{a:{ref:"steps.y"}}},
      {id:"join",use:"other.join@1",with:{first:{ref:"steps.left"},second:{ref:"steps.right"}}},
      {id:"right",use:"other.last@1",with:{b:{ref:"steps.y"}}},
    ],outputs:{value:{ref:"steps.join"},sibling:{ref:"steps.wait"},direct:{ref:"steps.y"}}},
    presentation:{steps:{join:{title:"Свести суммы"}}}};
  await open();
  expect(api.mock.calls.some(([p])=>p==="/saved/skills/stock")).toBe(false);
  const button=screen.getByText("Куда передаётся результат в скиле");
  api.mockResolvedValueOnce(savedDoc);
  fireEvent.click(button);
  const link=await screen.findByText(/Шаг 5 · Свести суммы/);
  expect(link).toHaveAttribute("href",expect.stringContaining("step=join"));
  expect(api).toHaveBeenLastCalledWith("/saved/skills/stock");
  const links=button.closest("details")!;
  expect(links).toHaveTextContent("Выход формулы · value ← Шаг 5");
  expect(links).toHaveTextContent("Выход формулы · direct ← Шаг 2");
  expect(links).toHaveTextContent("Шаг 4 → first");
  expect(links).toHaveTextContent("Шаг 6 → second");
  expect(links).not.toHaveTextContent(/sibling|other.wait|hidden-literal/);
  expect(within(links).getAllByRole("listitem")).toHaveLength(3);
  fireEvent.click(button);
  await waitFor(()=>expect(links).not.toHaveTextContent("Свести суммы"));
  api.mockResolvedValueOnce({...savedDoc,hash:"changed",plan:{hash:"changed"}});
  fireEvent.click(button);
  expect(await screen.findByText(/Не удалось сверить опубликованную/)).toBeVisible();
  expect(links).not.toHaveTextContent("Свести суммы");
  expect(api.mock.calls.some(([,payload])=>payload)).toBe(false);
});

it("после повторного сохранения той же версии не теряет действующую привязку",async()=>{
  const block={...mine,used_by:[{skill:"stock",formula:"totals",version:4,paused:false,
    steps:[{id:"clean",step:"x",number:1},{id:"count",step:"y",number:2}]}]};
  mock([block]);
  await open();
  api.mockResolvedValueOnce(mine);
  fireEvent.click(screen.getByText("Сохранить новую версию"));
  await screen.findByText(/Сохранено ·/);
  expect(screen.getByLabelText("Где используется")).toHaveTextContent("stock · totals v4");
  expect(screen.queryByText(/Эта версия не используется/)).toBeNull();
});

it("по умолчанию показывает только подключённое, по запросу открывает сохранённые версии и их историю",async()=>{
  const active={...older,used_by:[{skill:"stock",formula:"count",version:1,paused:false}]};
  mock([active]);
  await open();
  expect(screen.getByLabelText("Версия")).toHaveDisplayValue("v1 · подключена");
  expect(screen.queryByText(/последняя/)).toBeNull();
  expect(screen.queryByText(/Длина описания/)).toBeNull();
  api.mockResolvedValueOnce([active]).mockResolvedValueOnce([older,mine,{...builtin,name:"demo-unrelated"}]);
  fireEvent.click(screen.getByText("Показать и мои сохранённые"));
  await screen.findByText("Только подключённые");
  expect(screen.getByLabelText("Версия")).toHaveValue("1");
  expect(screen.getByLabelText("Название формулы")).toHaveValue(older.title);
  expect(screen.queryByText("Почта")).toBeNull();
  edit(screen.getByLabelText("Версия"),"2");
  expect(screen.getByLabelText("Название формулы")).toHaveValue(mine.title);
  expect(screen.getByText(/Эта версия не используется/)).toBeVisible();
  expect(screen.getByText("Показать журнал этой версии")).toBeVisible();
  fireEvent.click(screen.getByText("Только подключённые"));
  expect(within(screen.getByRole("navigation")).queryByText(/Длина описания/)).toBeNull();
  expect(screen.getByLabelText("Версия")).toHaveValue("2");
});

it("не записывает неприкреплённую версию в архив и не подменяет недоступный пример молча",async()=>{
  const prev=location.href;
  history.replaceState(null,"","?page=connectors&block=block-saved&blockVersion=2&view=action");
  mock([mine]);
  api.mockResolvedValueOnce([]);
  try{
    await open();
    expect(screen.getByText(/Эта версия не используется/)).toBeVisible();
    expect(screen.queryByText(/архивная формула/)).toBeNull();
    expect(screen.getByText(/Запрошенный пример недоступен/)).toBeVisible();
    expect(location.search).not.toContain("view=");
  }finally{history.replaceState(null,"",prev);}
});

it("задаёт профиль по настройке документа, независимо от названия системы",async()=>{
  mock([mine]);
  await open();
  fireEvent.click(screen.getByText(/Настройки подключения ·/));
  const profile=screen.getByLabelText("Тип подключения");
  expect(profile).toHaveValue("");
  edit(profile,"smtp");
  fireEvent.click(screen.getByText("Сохранить новую версию"));
  await waitFor(()=>expect(saved()).toHaveLength(1));
  expect(saved()[0]).toMatchObject({connection_kind:"smtp",connector:"GitLab"});
  await screen.findByText(/Сохранено ·/);
  expect(screen.getByLabelText("Тип подключения")).toHaveValue("smtp");
});

it("читает журнал по запросу, показывает реальные строки и не переносит их на другую версию",async()=>{
  mock([{...mine,used_by:[{skill:"reports",formula:"stats",version:3,paused:false,steps:[{id:"clean",number:1,step:"norm"}]}]}]);
  await open();
  expect(api.mock.calls.some(([p])=>p?.endsWith("/activity"))).toBe(false);
  const response={name:mine.name,version:mine.version,runs:[{id:"trace",status:"failed",name:"stats",version:3,
    task:"task-1",updated:"2026-12-20T08:00:00",execution_trace:[{step:"norm",method:"GET",target:"/only-recorded",status:"403"}]}]};
  api.mockResolvedValueOnce(response);
  fireEvent.click(screen.getByText("Показать журнал этой версии"));
  fireEvent.click(await screen.findByText(/Журнал исполнителя · записей 1/));
  expect(api).toHaveBeenLastCalledWith("/blocks/block-saved/2/activity");
  expect(screen.getByText("/only-recorded")).toBeVisible();
  expect(screen.getByText("HTTP 403")).toBeVisible();
  expect(screen.getByText(/task-1/)).toHaveAttribute("href","?task=task-1");
  api.mockResolvedValueOnce({...response,version:1});
  fireEvent.click(screen.getByText("Обновить журнал"));
  expect(await screen.findByRole("alert")).toBeVisible();
  expect(screen.queryByText("/only-recorded")).toBeNull();
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});

it("получает план операции по её шагам, не запускает её и сбрасывает план после правок",async()=>{
  await open();
  fireEvent.click(screen.getByText("Показать план AtomLoom"));
  const view=await screen.findByLabelText("План AtomLoom");
  expect(view).toHaveTextContent("План проверен · шагов 2");
  expect(view).toHaveTextContent("Шаги не запускались");
  expect(api.mock.calls.filter(([,body])=>body)).toEqual([["/validate",{document:demo.document,sample:demo.sample}]]);
  fireEvent.click(within(view).getByText("Все шаги и зависимости"));
  expect(view).toHaveTextContent("text.trim@1.0.0");
  edit(screen.getByLabelText("Пример text"),"Новый текст");
  expect(screen.queryByLabelText("План AtomLoom")).toBeNull();
  api.mockResolvedValueOnce({plan:{...plan,nodes:[plan.nodes[1],plan.nodes[1]]}});
  fireEvent.click(screen.getByText("Показать план AtomLoom"));
  expect(await screen.findByRole("alert")).toHaveTextContent("План не совпал");
});
