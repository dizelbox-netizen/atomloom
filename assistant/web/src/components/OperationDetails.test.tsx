import { useState } from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { type Catalog, type Draft } from "../formulaEditor";
import { pretty } from "../loom";
import { FormulaDetails } from "./FormulaView";
import LoomCatalog from "./LoomCatalog";
import StepEditor from "./StepEditor";

const operation={
  atom:"warehouse.inspect@2.1.0",step:"lookup",action:"inventory.fetch",effect:"read",
  title:"Проверить остатки",description:"Загружает количество товаров на складе.",
  provider:"Складской учёт",scope:"Только склады выбранного региона.",
  calls:[{method:"GET",target:"/warehouses",purpose:"Найти склад"},
    {method:"GET",target:"/warehouses/{id}/stock",purpose:"Узнать остаток"}],
  returns:{available:"Остаток",reserved:"Резерв"},simulation:"Используется снимок из примера.",
};
const catalog:Catalog={origins:{"text.trim@1.0.0":"library","warehouse.inspect@2.1.0":"assistant","host.snapshot@1.0.0":"assistant","assistant.calc@1.0.0":"assistant"},atoms:["text.trim","host.snapshot","warehouse.inspect","assistant.calc"].map(name=>({
  name,version:name==="warehouse.inspect"?"2.1.0":"1.0.0",inputs:{text:"string"},output:"string",
  effect:name==="warehouse.inspect"?"read":"pure",
})),operators:[]};
const steps=Array.from({length:22},(_,i)=>({id:"node"+(i+1),
  use:i===1 || i===20?operation.atom:"text.trim@1.0.0",with:{text:{ref:"inputs.text"}}}));
const draft:Draft={document:{schema:1,name:"offline",inputs:{text:"string"},steps,outputs:{result:{ref:"steps.node21"}}},
  sample:{text:"item"},expected:{result:"item"},presentation:{steps:Object.fromEntries(steps.map((s,i)=>
    [s.id,{group:i<10?"Подготовка":"Сверка",title:"Действие "+(i+1),description:"Подробности для "+s.id}]))}};
const plan={hash:"test",outputs:{result:"string"},nodes:steps.map(s=>({
  id:s.id,atom:{name:s.use.split("@")[0],version:s.use.split("@")[1],effect:s.use===operation.atom?"read":"pure"},dependencies:[],
}))};
const change=(el:HTMLElement,value:string)=>fireEvent.change(el,{target:{value}});

function inspectOperation(){
  const box=screen.getByRole("group",{name:"Как работает "+operation.atom});
  expect(box).toHaveTextContent("Подключение ассистента");
  expect(box).toHaveTextContent("Только чтение");
  expect(box).toHaveTextContent(operation.action);
  // Ignore stale prose from older servers, including in source view.
  expect(box).not.toHaveTextContent(/Складской учёт|региона|снимок|warehouses|Найти склад|Остаток|Резерв/);
}

it("сохраняет выбранный шаг схемы рядом с исходником и раскрывает новую группу при возврате",async()=>{
  render(<FormulaDetails initialStep="node21" operations={[operation]} value={{...draft,formula:"offline",version:3,
    hash:plan.hash,status:"published",hybrid:false,paused:false,plan}}/>);
  const selected=()=>document.querySelector<HTMLButtonElement>(".formula-node[aria-expanded=true]")!;
  await waitFor(()=>expect(selected()).toHaveFocus());
  expect(selected()).toBeVisible();
  expect(selected()).toHaveTextContent("Действие 21");
  expect(selected()).toHaveTextContent("Подпись автора");
  expect(selected()).toHaveTextContent(operation.atom);
  expect(selected()).toHaveTextContent("Возможное действие исполнителя");
  expect(selected()).not.toHaveTextContent("Подробности для node21");
  expect(within(selected()).getByRole("img",{name:"Чтение"})).toBeVisible();
  expect(screen.getByLabelText("Подробности шага 21")).toHaveTextContent(operation.atom);
  expect(screen.getByText("Компактно")).toHaveAttribute("aria-pressed","true");
  inspectOperation();
  fireEvent.click(screen.getByText("Исходный код"));
  expect(JSON.parse(document.querySelector("pre")!.textContent!)).toEqual(draft.document);
  const picker=screen.getByLabelText("Разобрать действие шага");
  expect(picker).toHaveValue("node21");
  expect(within(picker).getAllByRole("option")).toHaveLength(2);
  change(picker,"node2");
  fireEvent.click(screen.getByLabelText("Показать шаг node2 в коде"));
  expect(window.getSelection()?.toString()).toBe('"id": "node2"');
  inspectOperation();
  fireEvent.click(screen.getByText("Схема"));
  await waitFor(()=>expect(selected()).toHaveFocus());
  expect(selected()).toHaveTextContent("Действие 2");
  fireEvent.click(screen.getByText("Карточки"));
  expect(selected()).toHaveTextContent(operation.atom);
  expect(selected()).toHaveTextContent("Подробности для node2");
  change(screen.getByLabelText("Поиск шага"),"inventory.fetch");
  expect(document.querySelectorAll(".formula-jumps button")).toHaveLength(2);
});

it("открывает чтение MR в исторической версии v3 и выделяет его строку в полном документе",async()=>{
  const {default:flow}=await import("../../../server/skills/oms-mr-approve/flow-v3.json");
  const example=flow as unknown as Draft;
  const nodes=example.document.steps.map(step=>({id:step.id,dependencies:[],
    atom:{name:step.use.split("@")[0],version:step.use.split("@")[1],effect:step.id==="read_mr"?"read":"pure"}}));
  const read={atom:"gitlab.read_merge_request@1.0.0",step:"read_mr",action:"gitlab.read_merge_request",
    effect:"read",title:"Прочитать состояние MR",description:"Сверить статус и список одобрений.",
    provider:"GitLab",scope:"Только доступные проекты.",simulation:"Данные берутся из примера."};
  render(<FormulaDetails operations={[read]} value={{...example,formula:example.document.name,version:3,
    hash:"pinned",status:"published",hybrid:false,paused:false,plan:{nodes,hash:"pinned",outputs:{}}}}/>);
  expect(document.querySelectorAll(".formula-node")).toHaveLength(82);
  expect(document.querySelectorAll(".loom-stage[open]")).toHaveLength(0);
  change(screen.getByLabelText("Поиск шага"),"gitlab.read_merge_request");
  const matches=document.querySelectorAll<HTMLButtonElement>(".formula-jumps button");
  expect(matches).toHaveLength(1);
  fireEvent.click(matches[0]);
  const details=screen.getByLabelText("Подробности шага 62");
  await waitFor(()=>expect(details).toBeVisible());
  expect(details).toHaveTextContent("Подключение ассистента");
  expect(details).toHaveTextContent("Только чтение");
  expect(details).not.toHaveTextContent("Данные берутся из примера.");
  fireEvent.click(screen.getByText("Исходный код"));
  expect(screen.getByLabelText("Разобрать действие шага")).toHaveValue("read_mr");
  fireEvent.click(screen.getByLabelText("Показать шаг read_mr в коде"));
  expect(window.getSelection()?.toString()).toBe('"id": "read_mr"');
});

it("фильтрует локальные атомы, подключения и библиотеку до вставки шага",()=>{
  const update=vi.fn();
  render(<LoomCatalog expanded draft={pretty(draft)} update={update} catalog={catalog} operations={[operation]} error="" load={vi.fn()}/>);
  const tabs=within(screen.getByRole("group",{name:"Источник атомов"}));
  fireEvent.click(tabs.getByText("Ассистент · 3"));
  expect(screen.getByText(operation.atom)).toBeVisible();
  expect(screen.getByText("host.snapshot@1.0.0")).toBeVisible();
  expect(screen.getByText("assistant.calc@1.0.0")).toBeVisible();
  expect(screen.queryByText("text.trim@1.0.0")).toBeNull();
  change(screen.getByLabelText("Поиск атома"),"зарезервировано");
  expect(screen.getByText("Совпадений нет")).toBeVisible();
  change(screen.getByLabelText("Поиск атома"),"reserved");
  expect(screen.getByText("Совпадений нет")).toBeVisible();
  change(screen.getByLabelText("Поиск атома"),"inventory.fetch");
  expect(screen.getByText(operation.atom)).toBeVisible();
  expect(screen.queryByText("host.snapshot@1.0.0")).toBeNull();
  change(screen.getByLabelText("Поиск атома"),"");
  change(screen.getByLabelText("Группа атомов"),"host");
  fireEvent.click(tabs.getByText("Библиотека AtomLoom · 1"));
  expect(screen.getByLabelText("Группа атомов")).toHaveValue("");
  expect(screen.getByText("text.trim@1.0.0")).toBeVisible();
  expect(screen.queryByText(operation.atom)).toBeNull();
  expect(update).not.toHaveBeenCalled();
});

function Editor(){
  const [text,update]=useState(pretty(draft));
  const [raw,setRaw]=useState(false);
  return <StepEditor text={text} update={update} raw={raw} setRaw={setRaw} operations={[operation]} catalog={catalog}/>;
}

it("не выбирает действие по порядку регистрации в схеме, коде и поиске",async()=>{
  const operations=[operation,{...operation,step:"node2",action:"inventory.replace",effect:"write"},operation];
  render(<FormulaDetails initialStep="node21" operations={operations} value={{...draft,formula:"offline",version:3,
    hash:plan.hash,status:"published",hybrid:false,paused:false,plan}}/>);
  const selected=()=>document.querySelector<HTMLButtonElement>(".formula-node[aria-expanded=true]")!;
  await waitFor(()=>expect(selected()).toHaveFocus());
  expect(selected()).toHaveTextContent("зарегистрированы разные действия исполнителя");
  expect(screen.queryByRole("group",{name:"Как работает "+operation.atom})).toBeNull();
  for(const query of ["inventory.fetch","inventory.replace"]){
    change(screen.getByLabelText("Поиск шага"),query);
    expect(document.querySelectorAll(".formula-jumps button")).toHaveLength(0);
  }
  fireEvent.click(screen.getByText("Исходный код"));
  const panel=screen.getByLabelText("Подключения в исходном коде");
  expect(panel).toHaveTextContent("зарегистрированы разные действия исполнителя");
  expect(panel).not.toHaveTextContent(/inventory.fetch|inventory.replace|Только чтение/);
  expect(within(panel).getAllByRole("option")).toHaveLength(2);
});

it("не выдаёт спорное подключение за атом библиотеки в палитре",()=>{
  const operations=[operation,{...operation,effect:"external"}];
  render(<LoomCatalog expanded draft={pretty(draft)} update={vi.fn()} error="" load={vi.fn()}
    catalog={{...catalog,origins:{...catalog.origins,[operation.atom]:"library"}}} operations={operations}/>);
  fireEvent.click(screen.getByText("Источник не подтверждён · 1"));
  expect(screen.getByText(operation.atom)).toBeVisible();
  expect(screen.getByText(/зарегистрированы разные действия/)).toBeVisible();
  expect(screen.queryByText("Атом библиотеки AtomLoom")).toBeNull();
  change(screen.getByLabelText("Поиск атома"),operation.action);
  expect(screen.getByText("Совпадений нет")).toBeVisible();
});

it("показывает действия в редакторе, поддерживает поиск и сохраняет фокус при незавершённом JSON",async()=>{
  render(<Editor/>);
  const row=document.getElementById("loom-step-node21") as HTMLDetailsElement;
  expect(row.querySelector("summary")).toHaveTextContent(operation.atom);
  expect(row.querySelector("summary")).toHaveTextContent("Подпись автора");
  change(screen.getByLabelText("Найти шаг в редакторе"),"inventory.fetch");
  fireEvent.click(screen.getByLabelText("Перейти к шагу node21"));
  expect(row.open).toBe(true);
  await within(row).findByLabelText("Название шага");
  inspectOperation();
  fireEvent.click(screen.getByText("Карточки"));
  expect(row.querySelector("summary")).toHaveTextContent(operation.atom);
  fireEvent.click(screen.getByText("Исходный код"));
  expect(screen.getByLabelText("Разобрать действие шага")).toHaveValue("node21");
  const input=screen.getByLabelText(/Документ, пример/) as HTMLTextAreaElement;
  fireEvent.click(screen.getByLabelText("Показать шаг node21 в коде"));
  expect(input.value.slice(input.selectionStart,input.selectionEnd)).toBe('"id": "node21"');
  expect(input).toHaveFocus();
  change(input,"{");
  expect(input).toHaveFocus();
  expect(screen.queryByLabelText("Подключения в исходном коде")).toBeNull();
  change(input,pretty(draft).replaceAll(operation.atom,"warehouse.inspect@3.0.0"));
  expect(input).toHaveFocus();
  expect(screen.queryByLabelText("Подключения в исходном коде")).toBeNull();
  change(input,pretty(draft));
  expect(input).toHaveFocus();
  inspectOperation();
  change(screen.getByLabelText("Разобрать действие шага"),"node2");
  fireEvent.click(screen.getByText("Визуальный редактор"));
  await waitFor(()=>expect(document.getElementById("loom-step-node2")?.querySelector("summary")).toHaveFocus());
});

it("определяет источник по точной версии из реестра и не выдаёт неизвестное за библиотеку",()=>{
  const atoms=["1.0.0","2.0.0","3.0.0"].map(version=>({...catalog.atoms[0],name:"warehouse.check",version}));
  render(<LoomCatalog expanded draft={pretty(draft)} update={vi.fn()} error="" load={vi.fn()}
    catalog={{operators:[],atoms,origins:{"warehouse.check@1.0.0":"library","warehouse.check@2.0.0":"assistant"}}}/>);
  const tabs=within(screen.getByRole("group",{name:"Источник атомов"}));
  for(const [label,shown] of [["Ассистент","2"],["Библиотека AtomLoom","1"],["Источник не подтверждён","3"]]){
    fireEvent.click(tabs.getByText(label+" · 1"));
    expect(screen.getByText("warehouse.check@"+shown+".0.0")).toBeVisible();
    expect(screen.getAllByText(/^warehouse.check@/)).toHaveLength(1);
  }
});
