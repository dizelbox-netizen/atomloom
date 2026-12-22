import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import ApprovalRuleTools from "./ApprovalRuleTools";
import { loomApi, getInboxItems } from "../api";

vi.mock("../api",()=>({loomApi:vi.fn(),getInboxItems:vi.fn(),submitTrigger:vi.fn()}));
const api=vi.mocked(loomApi);
const rule={name:"Проверка",id:"one",source:"chatzone",action:"skill",skill:"oms-mr-approve",rev:2,enabled:true,
  groups:[[{field:"channel_type",op:"equals",value:"direct"}]],parameters:[{repositories:["sample/project"]}]};
const id="p".repeat(26);
beforeEach(()=>{
  vi.resetAllMocks();
  api.mockResolvedValueOnce({schema:3,rules:[rule]});
  vi.mocked(getInboxItems).mockResolvedValue({items:[]} as never);
});
afterEach(()=>window.history.replaceState(null,"","/"));

it("показывает три исхода нового сообщения без доставки и повторных запросов",async()=>{
  window.history.replaceState(null,"","/?post="+id);
  render(<ApprovalRuleTools ruleId="one" revision={2} onSaved={vi.fn()}/>);
  const calc=await screen.findByRole("button",{name:"Рассчитать план"});
  const path="?page=skills&skill=oms-mr-approve&tab=formula";
  expect(screen.getByRole("link",{name:/Открыть формулу скила/})).toHaveAttribute("href",path);
  const confirmed=["safari.confirmed","chatzone.approved","chatzone.confirmed"];
  const result={decision:{accepted:true},matched:true,channel:true,repository:true,sender:true,version:1,delivery_limits:["expired"],
    actions:["safari.approve","chatzone.approved","inbox.resolve"],review:{repository:"sample/project",iid:"513"},
    scenarios:{available:{steps:["safari.approve",...confirmed]},existing:{steps:confirmed},missing:{steps:[],reason:"no_button"}}};
  api.mockResolvedValueOnce(result);
  fireEvent.click(calc);
  expect(await screen.findByText("safari.approve")).toBeVisible();
  expect(screen.getByText(/вне допустимого времени/)).toBeVisible();
  expect(screen.getByRole("link",{name:/Проверена формула v1/})).toHaveAttribute("href",path+"&formula=oms-mr-approve&version=1");
  expect(screen.getByText(/MR !513/)).toBeVisible();
  fireEvent.click(screen.getByText("Апрув и реакция уже есть"));
  expect(screen.queryByText("safari.approve")).toBeNull();
  expect(screen.queryByText(/уйдёт в архив/)).toBeNull();
  fireEvent.click(screen.getByText("Кнопка недоступна"));
  expect(screen.queryByText("chatzone.confirmed")).toBeNull();
  expect(screen.getByText("no_button")).toBeVisible();
  expect(api).toHaveBeenCalledTimes(2);
  api.mockResolvedValueOnce({...result,decision:{accepted:false},actions:["safari.approve"]});
  fireEvent.click(calc);
  expect(await screen.findByText("Формула отклонила запрос.")).toBeVisible();
  expect(screen.queryByText("Кнопка недоступна")).toBeNull();
});

it("проверяет ссылку только после нажатия, объясняет отказ и не дублирует редактор",async()=>{
  window.history.replaceState(null,"","/?post="+id);
  render(<ApprovalRuleTools ruleId="one" revision={2} onSaved={vi.fn()}/>);
  const calc=await screen.findByRole("button",{name:"Рассчитать план"});
  expect(api).toHaveBeenCalledTimes(1);
  expect(getInboxItems).not.toHaveBeenCalled();
  api.mockResolvedValueOnce({own:true,self_dm:true,matched:true,decision:{accepted:false,labels:{sender:"Автор разрешён"}},channel:true,repository:true,sender:false,
    review:{repository:"sample/project",iid:"8"},actions:[]});
  fireEvent.click(calc);
  expect(await screen.findByText(/Это чат с собой/)).toBeVisible();
  expect(api).toHaveBeenLastCalledWith("/inbox-preview",{rule_id:"one",rev:2,post_url:"https://chatzone.o3t.ru/ozon/pl/"+id});
  expect(screen.getByText("Нет")).toBeVisible();
  expect(screen.getByText(/MR !8/)).toBeVisible();
  fireEvent.change(screen.getByLabelText(/Ссылка на сообщение/),{target:{value:"https://example.invalid"}});
  expect(calc).toBeDisabled();
  expect(screen.queryByText(/Это чат с собой/)).toBeNull();
  fireEvent.click(screen.getByText("Скрыть проверку"));
  expect(screen.getAllByText("Изменить проекты")).toHaveLength(1);
});

it("сохраняет только параметры скила с ревизией и сообщает о паузе",async()=>{
  render(<ApprovalRuleTools ruleId="one" revision={2} onSaved={vi.fn()}/>);
  fireEvent.click(await screen.findByText("Изменить проекты"));
  fireEvent.change(screen.getByLabelText(/Группа 1/),{target:{value:"new/project\nsample/project"}});
  const parameters=[{repositories:["new/project","sample/project"]}];
  api.mockResolvedValueOnce({...rule,rev:3,enabled:false,parameters});
  fireEvent.click(screen.getByText("Сохранить и поставить на паузу"));
  await screen.findByText("new/project, sample/project");
  expect(screen.getByText("new/project, sample/project")).toBeVisible();
  expect(api).toHaveBeenLastCalledWith("/inbox-parameters",{id:"one",rev:2,skill:rule.skill,parameters});
});

it("объясняет несовпадение с проектом отдельно от условий входящих",async()=>{
  window.history.replaceState(null,"","/?post="+id);
  render(<ApprovalRuleTools ruleId="one" revision={2} onSaved={vi.fn()}/>);
  await waitFor(()=>expect(screen.getByText("Рассчитать план")).toBeEnabled());
  api.mockResolvedValueOnce({matched:false,checks:[[true,false,true]],failed:[["repository"]],actions:[]});
  fireEvent.click(screen.getByText("Рассчитать план"));
  expect(await screen.findByText("Директ · проект")).toBeVisible();
  expect(screen.queryByText("Формула отклонила запрос.")).toBeNull();
});

it("разделяет учебный план, причину отказа и подтверждения рабочего запуска",async()=>{
  api.mockReset().mockResolvedValueOnce({schema:3,rules:[rule],
    approval:{source:"ready",engine:"ready",rules:{one:{binding:"ready",pending:0}}}});
  render(<ApprovalRuleTools ruleId="one" revision={2} onSaved={vi.fn()}/>);
  fireEvent.click(await screen.findByText("Пробный прогон"));
  expect(screen.queryByText(/Срабатываний/)).toBeNull();
  expect(api).toHaveBeenCalledTimes(1);
  api.mockResolvedValueOnce({example:true,decision:{accepted:true,labels:{request:"Следующий запрос"}},matched:true,project:"sample/project",version:1,
    outputs:{channel:true,repository:true,sender:true,request:{method:"GET",path:"/current",step:"read"}}});
  fireEvent.click(screen.getByText("Проверить пример"));
  expect(await screen.findByText("Начальные проверки пройдены")).toBeVisible();
  expect(screen.getByText("Следующий запрос")).toBeVisible();
  expect(screen.getByText(/current/)).toHaveTextContent("GET");
  expect(screen.queryByText(/нажать Approve|разрешила бы апрув|Закрыть входящее/i)).toBeNull();
  expect(api).toHaveBeenLastCalledWith("/inbox-preview",{example:"member",group:0,rule_id:rule.id,rev:2});
  fireEvent.change(screen.getByLabelText("Что проверить"),{target:{value:"outsider"}});
  expect(screen.queryByText("Начальные проверки пройдены")).toBeNull();
  api.mockResolvedValueOnce({example:true,matched:false,project:"sample/project",version:1,
    outputs:{channel:true,repository:true,sender:false,actions:[]}});
  fireEvent.click(screen.getByText("Проверить пример"));
  expect(await screen.findByText("Сообщение не прошло условия правила")).toBeVisible();
  expect(api).toHaveBeenLastCalledWith("/inbox-preview",{example:"outsider",group:0,rule_id:rule.id,rev:2});
  expect(getInboxItems).not.toHaveBeenCalled();
});

it("не подставляет соседнее правило или другую ревизию",async()=>{
  render(<ApprovalRuleTools ruleId="one" revision={8} onSaved={vi.fn()}/>);
  expect(await screen.findByRole("alert")).toHaveTextContent("Правило изменилось");
  expect(screen.queryByText("Изменить проекты")).toBeNull();
  expect(api).toHaveBeenCalledTimes(1);
});
