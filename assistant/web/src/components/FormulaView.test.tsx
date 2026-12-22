import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import FormulaView from "./FormulaView";
import FormulaMap from "./FormulaMap";
import { loomApi } from "../api";
import type {Run} from "../loom";

vi.mock("../api",()=>({loomApi:vi.fn()}));
it("проверяет сохранённую версию с закреплённым подключением",async()=>{
  const sample={text:" abc "}, expected={clean:"abc"};
  const version={version:1,document:doc,plan,sample,expected,status:"tested",
    connectors:[{name:"my-source",version:2,steps:{first:"trim"},connection:"1".repeat(64)}]};
  vi.mocked(loomApi).mockResolvedValueOnce({id:"history",versions:[version]}).mockResolvedValueOnce({
    status:"succeeded",hash:"abc",outputs:expected,total:1,completed:1,
    connector_cache:{count:1,loaded:0,reused:true}});
  render(<FormulaView catalog={{atoms:[],operators:[]}} skill="example" pin={{formula:"history",version:1,hash:"abc"}}/>);
  fireEvent.click(await screen.findByText("Проверить формулу"));
  expect(await screen.findByText(/AtomLoom использовал готовый план/)).toBeVisible();
  expect(loomApi).toHaveBeenLastCalledWith("/simulate",{saved:{name:"history",version:1,hash:"abc"},sample});
});
const doc={name:"history",steps:[{id:"trim",use:"text.trim@1.0.0"}],inputs:{text:"string"}};
const plan={nodes:[{id:"trim",atom:{name:"text.trim",version:"1.0.0"},dependencies:[]}],hash:"abc",outputs:{clean:"string"}};
const definition={id:"history",active:2,versions:[{version:1,document:doc,plan},{version:2,document:{...doc,steps:[]},plan:{...plan,hash:"other"}}]};
it("объясняет общие проверки по схеме выбранной версии без запуска формулы",async()=>{
  vi.mocked(loomApi).mockResolvedValueOnce(definition);
  render(<FormulaView catalog={{atoms:[],operators:[]}} skill="sample" pin={{formula:"history",version:1,hash:"abc"}} sources={{text:"поле «Строка»"}}/>);
  const panel=await screen.findByLabelText("Проверки при запуске");
  fireEvent.click(panel.querySelector("summary")!);
  expect(panel).toHaveTextContent("поле «Строка» → text · текст");
  expect(panel).toHaveTextContent("Общий исполнитель ассистента");
  expect(panel).toHaveTextContent("сохранённым для v1");
  expect(panel).toHaveTextContent("clean · текст");
  expect(panel).toHaveTextContent("ИИ не нужен");
  expect(loomApi).toHaveBeenLastCalledWith("/definitions/history");
});
it("задача показывает закреплённую версию даже после публикации новой",async()=>{
  vi.mocked(loomApi).mockResolvedValueOnce(definition);
  render(<FormulaView run={{name:"history",version:1,hash:"abc",steps:["trim"],completed:1} as Run} runId="previous"/>);
  expect(await screen.findByText(/Формула · history v1/)).toBeVisible();
  expect(screen.getByText("Есть результат вычисления")).toBeVisible();
  fireEvent.click(screen.getByText("Исходный код"));
  expect(JSON.parse(document.querySelector("pre")!.textContent!)).toEqual(doc);
});
it("не подменяет документ при несовпадении хеша",async()=>{
  vi.mocked(loomApi).mockResolvedValueOnce(definition);
  render(<FormulaView pin={{formula:"history",version:1,hash:"changed"}}/>);
  expect(await screen.findByRole("alert")).toHaveTextContent("не совпадают");
  expect(screen.queryByText("Исходный код")).toBeNull();
});

it("при смене версии сразу убирает старые действия и не переносит ошибку на другую версию",async()=>{
  vi.mocked(loomApi).mockResolvedValueOnce(definition).mockResolvedValueOnce(definition).mockResolvedValueOnce(definition);
  const view=(hash:string)=><FormulaView pin={{formula:"history",version:1,hash}}/>;
  const {rerender}=render(view("abc"));
  expect(await screen.findByText("Исходный код")).toBeVisible();
  rerender(view("wrong"));
  expect(screen.queryByText("Исходный код")).toBeNull();
  expect(await screen.findByRole("alert")).toHaveTextContent("не совпадают");
  rerender(view("abc"));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(await screen.findByText("Исходный код")).toBeVisible();
});

it("показывает все атомы версии, быстро находит шаг и раскрывает фактические значения",async()=>{
  const {default:flow}=await import("../../../server/skills/oms-mr-approve/flow-v2.json");
  const nodes=flow.document.steps.map(s=>({id:s.id,atom:{name:s.use.split("@")[0],version:"1.0.0"},
    dependencies:Object.values(s.with).flatMap(v=>v && "ref" in v && v.ref?.startsWith("steps.")?[v.ref.slice(6)]:[])}));
  const version={...flow,version:2,plan:{nodes,hash:"v2",outputs:{}},status:"published"};
  vi.mocked(loomApi).mockResolvedValueOnce({id:flow.document.name,versions:[version]})
    .mockResolvedValueOnce({status:"succeeded",hash:"v2",outputs:flow.expected,total:12,completed:12,
      step_values:{find_approve:"ready",click_approve:"approved"}});
  render(<FormulaView catalog={{atoms:[],operators:[]}} pin={{formula:flow.document.name,version:2,hash:"v2"}} skill="example"/>);
  fireEvent.click(await screen.findByText("Проверить формулу"));
  expect(await screen.findByText(/выполнено 12 из 12/)).toBeVisible();
  expect(document.querySelectorAll(".formula-node")).toHaveLength(12);
  fireEvent.change(screen.getByLabelText("Поиск шага"),{target:{value:"click_approve"}});
  const choices=document.querySelectorAll<HTMLButtonElement>(".formula-jumps button");
  expect(choices).toHaveLength(1);
  fireEvent.click(choices[0]);
  const detail=screen.getByLabelText("Подробности шага 9");
  expect(detail).toHaveTextContent('"ready"');
  expect(detail).toHaveTextContent('"approved"');
  expect(detail).toHaveTextContent("assistant.click_approve@1.0.0");
  expect(loomApi).toHaveBeenLastCalledWith("/simulate",{document:flow.document,sample:flow.sample});
});
it("пропущенная операция в журнале запуска не выглядит выполненной",async()=>{
  vi.mocked(loomApi).mockResolvedValueOnce(definition);
  render(<FormulaView run={{name:"history",version:1,hash:"abc",steps:["trim"],completed:1,
    skipped:{trim:"existing"}} as Run} runId="previous"/>);
  expect(await screen.findByText("Пропущено · результат уже есть")).toBeVisible();
  expect(screen.queryByText("Есть результат вычисления")).toBeNull();
});

it("в обзоре скила отделяет подпись от операции из закреплённого плана",async()=>{
  const atom={name:"parcel.pack",version:"3.4.0",effect:"pure"};
  vi.mocked(loomApi).mockResolvedValueOnce({
    formula:"dispatch",version:3,hash:"xyz",
    document:{name:"dispatch",inputs:{},steps:[{id:"ship",use:"parcel.pack@3.4.0"}]},
    presentation:{steps:{ship:{title:"Передать посылку курьеру"}}},
    plan:{nodes:[{id:"ship",atom,dependencies:[]}],outputs:{},hash:"xyz"},
  });
  render(<FormulaView compact skill="warehouse"/>);
  const step=await screen.findByText("Передать посылку курьеру");
  expect(step).toHaveTextContent("Подпись автора · Передать посылку курьеру");
  expect(step).toHaveTextContent("Только вычисления · parcel.pack@3.4.0");
});

it("вычисленный объект с полем sent не доказывает, что исполнитель отправил данные",()=>{
  const atom={name:"object.set_string",version:"1.0.0",effect:"pure",output:"object"};
  const sent={sent:true,method:"POST"};
  const doc={name:"dispatch",inputs:{},steps:[{id:"build",use:"object.set_string@1.0.0"}],outputs:{command:{ref:"steps.build"}}};
  const run={steps:["build"],completed:1,outputs:{command:sent}} as Run;
  render(<FormulaMap doc={doc} plan={{hash:"h",nodes:[{id:"build",atom,dependencies:[]}],outputs:{command:"object"}}}
    presentation={{steps:{build:{title:"Отправить документ",description:"Публикует в архиве."}}}} run={run}/>);
  const step=screen.getByRole("button",{name:/Отправить документ/});
  expect(step).toHaveTextContent("Подпись автора · Отправить документ");
  expect(step).toHaveTextContent("Пояснение автора · Публикует в архиве.");
  expect(step).toHaveTextContent("Только вычисления · object.set_string@1.0.0");
  expect(step).toHaveTextContent('Результат вычисления · {"sent":true');
  expect(step).not.toHaveTextContent(/Внешнее действие|Отправлено/);
});

it("компактная группа показывает возможную запись в ветке и не присваивает эффект другой версии",()=>{
  const steps=Array.from({length:20},(_,i)=>({id:"row"+i,use:"custom.decode@1.0.0",control:i?undefined:
    {op:"if",cases:{else:"custom.save@2.0.0"}}}));
  const nodes=steps.map(s=>({id:s.id,atom:{name:"custom.decode",version:"1.0.0",effect:"pure"},dependencies:[]}));
  const presentation={steps:Object.fromEntries(steps.map(s=>[s.id,{group:"Разобрать строки",title:"Начислить бонусы"}]))};
  const table=(version:string)=><FormulaMap doc={{name:"custom",steps,inputs:{}}} plan={{hash:"h",nodes,outputs:{}}}
    presentation={presentation} catalog={{operators:[],atoms:[{name:"custom.save",version,effect:"write",inputs:{},output:"object"}]}}/>;
  const {rerender}=render(table("1.0.0"));
  const summary=document.querySelector("summary")!;
  expect(summary).toHaveTextContent("Подпись автора · Разобрать строки");
  expect(summary).toHaveTextContent("Эффект неизвестен");
  expect(summary).not.toHaveTextContent(/Только вычисления|Запись/);
  rerender(table("2.0.0"));
  expect(summary).toHaveTextContent("Запись");
  fireEvent.click(summary);
  const first=screen.getAllByRole("button",{name:/Начислить бонусы/})[0];
  expect(first).toHaveTextContent("Подпись автора · Начислить бонусы");
  expect(first).toHaveTextContent("Вычисление / Запись · custom.decode@1.0.0, custom.save@2.0.0");
});
