import { fireEvent, render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { loomApi } from "../api";
import ApprovalResult from "./ApprovalResult";
import { legacyPlan, previewTitle } from "../approval";
import type { Run } from "../loom";
import type { Task } from "../types";

vi.mock("../api",()=>({loomApi:vi.fn()}));

it("разовая сверка читает статус без повтора и не исправляет исходную квитанцию",async()=>{
  vi.mocked(loomApi).mockResolvedValueOnce({id:"run",rev:5,checked_at:"2026-12-20T14:10:00",
    same_commit:true,open:true,approved:true,reacted:false});
  render(<ApprovalResult run={{...plan,id:"run",rev:5,managed:true,can_inspect_delivery:true,status:"failed"}}/>);
  expect(loomApi).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Сверить в Safari без повтора"));
  expect(await screen.findByText("Ваш апрув есть на том же коммите.")).toBeVisible();
  expect(screen.getByText("Нет подтверждения всех действий")).toBeVisible();
  expect(loomApi).toHaveBeenCalledExactlyOnceWith("/inspect-delivery",{id:"run",rev:5});
});

const plan={name:"oms-mr-approve",status:"succeeded",history:[],outputs:{
  channel:true,repository:true,sender:true,actions:["safari.approve","chatzone.approved","inbox.resolve"]}} as unknown as Run;
it("отличает ручной расчёт старого сервера от подтверждений",()=>{
  expect(legacyPlan({source:"atomloom",title:"AtomLoom · oms-mr-approve v1",loom_run:"r1"} as Task)).toBe(true);
  render(<ApprovalResult run={plan}/>);
  expect(screen.getByText(previewTitle)).toBeVisible();
  expect(screen.getByText(/Safari не открывался/)).toBeVisible();
  expect(screen.getAllByText("✓ Да")).toHaveLength(3);
  expect(screen.queryByText("Апрув подтверждён")).toBeNull();
});
it("не считает план подтверждением записи, показывает частичный результат",()=>{
  const partial={...plan,managed:true,reason:"reaction_failed",status:"failed",history:[{status:"safari.confirmed"},{status:"chatzone.approved"}]};
  render(<ApprovalResult run={partial}/>);
  expect(screen.getByText("Апрув подтверждён")).toBeVisible();
  expect(screen.getAllByText("Нет подтверждения")).toHaveLength(2);
  expect(screen.getByRole("alert")).toHaveTextContent("Чатзон не подтвердил реакцию");
});
it("выводит ссылки и SHA после подтверждений, отдельный случай уже одобренного MR",()=>{
  render(<ApprovalResult run={{...plan,managed:true,evidence:{approval:"existing",sha:"1".repeat(40),reaction:true,resolved:true,
    post_id:"abc",scope:"work",repository:"sample/project",iid:"7",item_id:"inb-demo"}}}/>);
  expect(screen.getByText("Уже одобрен")).toBeVisible();
  expect(screen.getByText("1".repeat(40))).toBeVisible();
  expect(screen.getByRole("link",{name:/MR !7/})).toHaveAttribute("href","https://gitlab.ozon.ru/sample/project/-/merge_requests/7");
  expect(screen.getByText("Решено")).toBeVisible();
});
it("не подтверждает одобрение до отдельной сверки владельца и коммита",()=>{
  const evidence={approval:"approved" as const,sha:"1".repeat(40),verified:false,
    post_id:"abc",scope:"work",repository:"sample/project",iid:"7",item_id:"inb-demo"};
  render(<ApprovalResult run={{...plan,managed:true,evidence,steps:["click_approve","read_mr"],
    history:[{status:"safari.confirmed"}],status:"failed",reason:"review_changed"}}/>);
  expect(screen.queryByText("Апрув подтверждён")).toBeNull();
  expect(screen.getByText(/Сверка пользователя и коммита не завершена/)).toBeVisible();
  expect(screen.getByRole("alert")).toHaveTextContent("Версия MR изменилась");
});

const action=(step:string,method:string,target:string,status="ok")=>({step,method,target,status});
const call=(step:string,name:string)=>({step,name,version:3,connector:"Safari",title:"Операция "+step});
const journal=()=>screen.getByLabelText("Действия исполнителя");
const expand=()=>fireEvent.click(within(journal()).getByText(/Журнал исполнителя · записей/));

it("оставляет фактические обращения при конфликте источников, убирает недостоверную ссылку",()=>{
  const c=call("read","read-item"),other={...c,version:4};
  const entry=action("read","GET","/items","200");
  const view=(connector_calls:typeof c[])=><ApprovalResult run={{...plan,managed:true,
    execution_trace:[entry,entry],connector_calls}}/>;
  const {rerender}=render(view([c,other,c]));
  expand();
  for(const calls of [[c,other,c],[other,c,other],[{...c,version:0}]]){
    rerender(view(calls));
    expect(journal()).toHaveTextContent("Не удалось однозначно определить коннектор");
    expect(within(journal()).queryByRole("link")).toBeNull();
    expect(within(journal()).getAllByText("/items")).toHaveLength(2);
  }
  rerender(view([c,c]));
  expect(within(journal()).getByRole("link")).toHaveAttribute("href",expect.stringContaining("blockVersion=3"));
  expect(within(journal()).getAllByText("/items")).toHaveLength(2);
});

it("сохраняет порядок записей, повторы и точную версию коннектора, но не выводит апрув из клика",()=>{
  const trace=[
    action("check_source","MCP","whoami"),action("check_source","MCP","get_thread"),
    action("open_mr","OPEN","https://gitlab.example"),
    action("find_approve","GET","/api/v4/user","200"),action("find_approve","DOM","Approve"),
    action("click_approve","CLICK","Approve"),action("click_approve","GET","/approvals","200"),
    action("click_approve","GET","/approvals","200"),action("react_approved","POST","/api/v4/reactions","403"),
    action("resolve_inbox","ARCHIVE","{item_id}"),
  ];
  render(<ApprovalResult run={{...plan,managed:true,status:"failed",execution_trace:trace,
    connector_calls:[call("click_approve","click-button")],steps:["open_mr","click_approve","read_mr"]}}/>);
  expect(journal()).toHaveTextContent("Журнал исполнителя · записей 10");
  expect(screen.getAllByText("Нет подтверждения")).toHaveLength(3);
  expand();
  const list=screen.getByRole("list",{name:"Хронология вызовов и пропусков"});
  const groups=within(list).getAllByRole("listitem");
  expect(groups).toHaveLength(6);
  expect(within(groups[0]).getByText("whoami")).not.toBeVisible();
  fireEvent.click(within(groups[0]).getByText(/Проверки MCP · 2/));
  expect(groups[0]).toHaveTextContent(/1\.MCP whoami.*2\.MCP get_thread/);
  expect(groups[1]).toHaveTextContent("3.OPEN https://gitlab.example");
  expect(groups[2]).toHaveTextContent(/4\.GET .*HTTP 200.*5\.DOM Approve/);
  expect(groups[3]).toHaveTextContent(/6\.CLICK Approve.*7\.GET .*8\.GET/);
  expect(within(groups[3]).getAllByText("/approvals")).toHaveLength(2);
  expect(groups[4]).toHaveTextContent("HTTP 403");
  expect(groups[5]).toHaveTextContent("10.ARCHIVE {item_id}");
  const links=within(list).getAllByRole("link");
  expect(links).toHaveLength(1);
  expect(links[0]).toHaveAttribute("href","?page=connectors&block=click-button&blockVersion=3");
});

it("отделяет явный пропуск и решение формулы от фактического запроса, без двойного счёта",()=>{
  render(<ApprovalResult run={{...plan,managed:true,execution_trace:[
    action("find_approve","DOM","Approve","existing"),action("click_approve","SKIP","Approve","existing"),
    action("react_approved","SKIP","/api/v4/reactions","existing")],
    skipped:{click_approve:"existing",react_approved:"existing",verify_reaction:"existing"},
    connector_calls:[call("find_approve","find-button"),call("resolve_inbox","archive")]}}/>);
  expect(journal()).toHaveTextContent("записей 3 · пропусков 3");
  expand();
  const list=screen.getByRole("list",{name:"Хронология вызовов и пропусков"});
  expect(within(list).getAllByText("Пропущено")).toHaveLength(2);
  expect(within(list).queryByText("CLICK")).toBeNull();
  expect(within(list).queryByText("POST")).toBeNull();
  expect(within(list).queryByText("Операция resolve_inbox")).toBeNull();
  expect(within(journal()).getByText("verify_reaction")).toBeVisible();
  expect(within(journal()).getByText(/Формула выбрала эти действия/)).toBeVisible();
  expect(within(journal()).getByRole("link",{name:/resolve_inbox/})).toHaveAttribute("href",
    "?page=connectors&block=archive&blockVersion=3");
});

it("обозначает неопределённый исход при потере результата, не склеивает несоседние проверки",()=>{
  render(<ApprovalResult run={{...plan,managed:true,execution_trace:[
    action("click_approve","MCP","find_users"),action("click_approve","MCP","find_channels","failed"),
    action("click_approve","RESULT","Safari","no_response"),
    action("click_approve","MCP","whoami"),action("click_approve","MCP","get_channel_members"),
    action("click_approve","RESULT","Safari","invalid_response"),
  ]}}/>);
  expand();
  expect(within(journal()).getAllByText(/Проверки MCP/)).toHaveLength(2);
  expect(within(journal()).getByText(/есть ошибка/)).toBeVisible();
  expect(within(journal()).getByText(/Нет ответа. Неизвестно/)).toBeVisible();
  expect(within(journal()).getByText(/Некорректный ответ. Неизвестно/)).toBeVisible();
  expect(within(journal()).queryByText("CLICK")).toBeNull();
  expect(screen.queryByText("Апрув подтверждён")).toBeNull();
});

it("не восстанавливает вызовы старой задачи по плану или квитанции и не показывает журнал для примера",()=>{
  const old={...plan,managed:true,history:[{status:"safari.confirmed"}],steps:["open_mr","click_approve"],
    connector_calls:[call("click_approve","click-button")]};
  const view=render(<ApprovalResult run={old}/>);
  expect(screen.getByText(/Журнал исполнителя недоступен/)).toBeVisible();
  expect(screen.queryByText(/вызовов 0|Повторного нажатия не было/)).toBeNull();
  fireEvent.click(screen.getByText("Решения формулы"));
  expect(screen.getByText(/Записей об их выполнении нет/)).toBeVisible();
  expect(within(journal()).queryByText("CLICK")).toBeNull();
  view.rerender(<ApprovalResult run={{...old,status:"running",execution_trace:[]}}/>);
  expect(screen.getByText(/пока нет записей/)).toBeVisible();
  view.rerender(<ApprovalResult run={{...old,execution_trace:[action("open_mr","OPEN","https://gitlab.example")]}}/>);
  expect(journal()).toHaveTextContent("Журнал исполнителя · записей 1");
  expect(screen.queryByText(/пока нет записей/)).toBeNull();
  for(const fields of [{example:true},{plan_only:true},{managed:false}]){
    view.rerender(<ApprovalResult run={{...old,...fields,execution_trace:[action("open_mr","OPEN","https://gitlab.example")]}}/>);
    expect(screen.queryByLabelText("Действия исполнителя")).toBeNull();
  }
});
