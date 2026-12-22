import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { chatZoneLogin, getInboxTriggers, submitTrigger, loomApi, type InboxTrigger, type TriggerList } from "../api";
import InboxAutomation from "./InboxAutomation";

vi.mock("../api", () => ({ loomApi: vi.fn(), chatZoneLogin: vi.fn(), getInboxTriggers: vi.fn(), submitTrigger: vi.fn() }));

const rule: InboxTrigger = {
  id: "approval", name: "Апрув MR", rev: 4, enabled: false, action: "skill",
  source: "chatzone", skill: "oms-mr-approve", configured: true, group_refs: [0],
  groups: [[{ field: "channel_type", op: "equals", value: "direct" }]],
};
const overview = (r: InboxTrigger): TriggerList => ({
  schema: 3, rules: [r], recent: [],
  skills: [{ name: rule.skill, title: "Апрув", source: "chatzone",
    external: true, consent: "Внешние действия требуют подтверждения владельца." }],
});
const mount = () => render(<InboxAutomation items={[]} scope="all" reload={() => {}} readOnly={false}/>);

beforeEach(() => {
  vi.resetAllMocks();
  vi.mocked(chatZoneLogin).mockResolvedValue({ status:"idle" });
});
it("показывает обе причины простоя и не выдаёт чужой запуск за апрув", async () => {
  vi.mocked(getInboxTriggers).mockResolvedValue({
    ...overview({...rule,enabled:true}),
    approval:{source:"auth",engine:"disabled",rules:{approval:{binding:"unknown",pending:0,since:"2026-12-18T20:06:47Z"}}},
    recent:[{rule:"other",item_id:"example",status:"succeeded"}],
  });
  mount();
  expect(await screen.findByText(/ChatZone отклонил вход/)).toBeInTheDocument();
  expect(screen.getByText(/AtomLoom недоступен/)).toBeInTheDocument();
  expect(screen.getByText(/23:06 МСК/)).toBeInTheDocument();
  expect(screen.getByText(/Срабатываний пока нет/)).toBeInTheDocument();
  expect(screen.queryByText("Последние срабатывания")).not.toBeInTheDocument();
  expect(submitTrigger).not.toHaveBeenCalled();
});
afterEach(() => { cleanup(); sessionStorage.clear(); });

it("после включения и повторного чтения показывает сохранённый статус вместо пустой галочки", async () => {
  const enabled = { ...rule, enabled: true, rev: 5 };
  vi.mocked(getInboxTriggers).mockResolvedValueOnce(overview(rule)).mockResolvedValueOnce(overview(enabled));
  vi.mocked(submitTrigger).mockResolvedValueOnce(enabled);
  mount();
  await screen.findByText("На паузе · Чатзон");
  expect(screen.getByText("Статус на сервере: на паузе.")).toBeVisible();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(submitTrigger).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Включить правило" }));
  expect(await screen.findByText("Статус на сервере: включено.")).toBeVisible();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(submitTrigger).toHaveBeenCalledWith({ ...rule, enabled: true, authorize: "external", command: "route" });
  fireEvent.click(screen.getByRole("button", { name: "Перечитать" }));
  expect(await screen.findByText("Статус на сервере: включено.")).toBeVisible();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(submitTrigger).toHaveBeenCalledTimes(1);
});

it("правки сами не дают согласия; его отправляет только кнопка применения", async () => {
  vi.mocked(getInboxTriggers).mockResolvedValue(overview({ ...rule, enabled: true }));
  mount();
  await screen.findByText("Статус на сервере: включено.");
  fireEvent.change(screen.getByLabelText("Название правила"), { target: { value: "Новое имя" } });
  expect(screen.getByText("Статус на сервере: включено.")).toBeVisible();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(submitTrigger).not.toHaveBeenCalled();
  vi.mocked(submitTrigger).mockResolvedValueOnce({ ...rule, name: "Новое имя", enabled: true, rev: 5 });
  fireEvent.click(screen.getByRole("button", { name: "Применить и включить" }));
  expect(submitTrigger).toHaveBeenCalledWith({ ...rule, name: "Новое имя", enabled: true, authorize: "external", command: "route" });
  await screen.findByText("Правило включено для новых сообщений.");
});

it("приостановка обновляет серверный статус без повторного включения", async () => {
  vi.mocked(getInboxTriggers).mockResolvedValue(overview({ ...rule, enabled: true }));
  vi.mocked(submitTrigger).mockResolvedValueOnce({ ...rule, rev: 5 });
  mount();
  await screen.findByText("Статус на сервере: включено.");
  fireEvent.click(screen.getByRole("button", { name: "Приостановить правило" }));
  expect(await screen.findByText("Статус на сервере: на паузе.")).toBeVisible();
  expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
  expect(submitTrigger).toHaveBeenCalledWith({ command: "route", operation: "pause", id: rule.id, rev: rule.rev });
});

it("при повторном входе обновляет диагностику и сохраняет правки правила", async () => {
  const form = overview({...rule, enabled:true});
  const approval = {engine:"ready", rules:{approval:{binding:"ready",pending:0}}};
  vi.mocked(getInboxTriggers).mockResolvedValueOnce({...form, approval:{...approval, source:"auth"}})
    .mockResolvedValue({...form, approval:{...approval, source:"ready"}});
  vi.mocked(chatZoneLogin).mockImplementation(async start => ({status:start ? "verified" : "idle"}));
  mount();
  const button = await screen.findByRole("button", {name:"Войти в ChatZone"});
  fireEvent.change(screen.getByLabelText("Название правила"), {target:{value:"Черновик"}});
  fireEvent.click(button);
  expect(await screen.findByText("ChatZone отвечает. Формула подключена.")).toBeVisible();
  expect(screen.getByLabelText("Название правила")).toHaveValue("Черновик");
  expect(chatZoneLogin).toHaveBeenCalledWith(true);
  expect(submitTrigger).not.toHaveBeenCalled();
});

it("сохраняет проекты и перечитывает выбранное второе правило на паузе",async()=>{
  const other={...rule,id:"second",name:"Второе правило",enabled:true,parameters:[{repositories:["test/before"]}]};
  const paused={...other,rev:5,enabled:false,parameters:[{repositories:["test/after"]}]};
  const initial={...overview(rule),rules:[rule,other]};
  const fresh={...initial,rules:[rule,paused]};
  vi.mocked(getInboxTriggers).mockResolvedValueOnce(initial).mockResolvedValue(fresh);
  let resolveSave!:(value:typeof paused)=>void;
  vi.mocked(loomApi).mockResolvedValueOnce(initial)
    .mockReturnValueOnce(new Promise<typeof paused>(resolve=>{resolveSave=resolve;})).mockResolvedValue(fresh);
  mount();
  fireEvent.click(await screen.findByText("Второе правило"));
  fireEvent.click(screen.getByText("Проекты и проверка апрува"));
  fireEvent.click(await screen.findByText("Изменить проекты"));
  fireEvent.change(screen.getByLabelText(/Группа 1 · Директ/),{target:{value:"test/after"}});
  fireEvent.click(screen.getByText("Сохранить и поставить на паузу"));
  expect(screen.getByLabelText("Название правила")).toBeDisabled();
  expect(loomApi).toHaveBeenLastCalledWith("/inbox-parameters",{skill:other.skill,id:other.id,rev:4,parameters:paused.parameters});
  resolveSave(paused);
  expect(await screen.findByText("test/after",{selector:"span"})).toBeVisible();
  expect(screen.getByText("Статус на сервере: на паузе.")).toBeVisible();
  fireEvent.click(screen.getByText("Перечитать"));
  expect(await screen.findByDisplayValue("Второе правило")).toBeEnabled();
  expect(getInboxTriggers).toHaveBeenCalledTimes(3);
  expect(submitTrigger).not.toHaveBeenCalled();
});

it("разрешает браузерное правило без параметров специального скила только с каналом и автором в каждой группе",async()=>{
  const base:InboxTrigger={id:"route-7",name:"Ссылки команды",rev:3,enabled:false,action:"skill",source:"chatzone",skill:"custom-web",
    groups:[[{field:"channel_id",op:"equals",value:"a".repeat(26)},{field:"sender",op:"in",value:"b".repeat(26)+","+"c".repeat(26)}],
      [{field:"channel_type",op:"equals",value:"direct"},{field:"member_of",op:"equals",value:"team"}]]};
  vi.mocked(getInboxTriggers).mockResolvedValue({schema:3,rules:[base],recent:[],skills:[{name:base.skill,title:"Сценарий браузера",
    browser:true,external:true,source:"chatzone",consent:"Разрешить действия в браузере по этому правилу."}]});
  vi.mocked(submitTrigger).mockResolvedValue({...base,enabled:true,rev:4});
  mount();
  const panel=await screen.findByLabelText("Запуск браузера из Чатзона");
  expect(panel).toHaveTextContent("route-7");
  expect(panel).toHaveTextContent("Для личного или группового чата по ID");
  expect(panel).toHaveTextContent("Публичные и закрытые каналы по ID подключаются автоматически");
  expect(panel).toHaveTextContent("Уже отправленные команды отменить нельзя");
  expect(screen.getByText(/Разрешить действия в браузере/)).toBeVisible();
  expect(screen.queryByText("Проекты и проверка апрува")).toBeNull();
  const enable=screen.getByText("Включить правило");
  expect(enable).toBeEnabled();
  const values=screen.getAllByLabelText("Значение правила");
  for(const [i,value] of ["short","b".repeat(26)+","+"C".repeat(26)].entries()){
    fireEvent.change(values[i],{target:{value}});
    expect(values[i]).toHaveAttribute("aria-invalid","true");
    expect(enable).toBeDisabled();
    expect(panel).toHaveTextContent("26 символов");
    fireEvent.change(values[i],{target:{value:base.groups[0][i].value}});
    expect(enable).toBeEnabled();
  }
  expect(submitTrigger).not.toHaveBeenCalled();
  const source=screen.getByLabelText("Источник правила");
  fireEvent.change(source,{target:{value:"any"}});
  expect(enable).toBeDisabled();
  fireEvent.change(source,{target:{value:"chatzone"}});
  const author=screen.getAllByLabelText("Условие правила")[1];
  fireEvent.change(author,{target:{value:"contains"}});
  expect(enable).toBeDisabled();
  expect(panel).toHaveTextContent("Проверьте группы · 1");
  fireEvent.change(author,{target:{value:"in"}});
  fireEvent.click(enable);
  await screen.findByText("Правило включено для новых сообщений.");
  expect(submitTrigger).toHaveBeenCalledWith({...base,enabled:true,authorize:"external",command:"route"});
});
