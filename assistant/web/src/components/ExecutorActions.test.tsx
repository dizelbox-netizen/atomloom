import { fireEvent,render,screen,within } from "@testing-library/react";
import { expect,it,vi } from "vitest";
import { loomApi } from "../api";
import type { Connector } from "../formulaBlocks";
import { currentExecutor, type ExecutorBinding, type Overview } from "../loom";
import ConnectorUsage from "./ConnectorUsage";
import FormulaView, { FormulaDetails } from "./FormulaView";
import FormulaWorkspace from "./FormulaWorkspace";

vi.mock("../api",()=>({loomApi:vi.fn()}));
const skill="verified", hash="current";
const action={step:"read_mr",number:2,source_step:"gl_get_request",output_step:"result",source_hash:"doc",pin_hash:"block",name:"checked-source",version:1,
  connector:"GitLab",title:"Прочитать merge request",action:"safari.verify",effect:"read"};
const executor:ExecutorBinding={skill,formula:skill,hash,version:3,binding_rev:4,actions:[action]};
const source={name:action.name,version:1,steps:{result:action.source_step}};
const atom={name:"object.set_string",version:"1.0.0",inputs:{},output:"object",effect:"pure"};
const catalog={atoms:[atom],operators:[]};
const steps=[action.source_step,action.step].map(id=>({id,use:"object.set_string@1.0.0"}));
const document={schema:1,name:skill,inputs:{},steps,outputs:{out:{ref:"steps.read_mr"}}};
const value={formula:skill,document,version:3,status:"published",paused:false,hash,hybrid:false,connectors:[source],
  connector_pins:[{name:source.name,hash:"block"}],
  plan:{hash,outputs:{out:"object"},nodes:steps.map(({id})=>({id,atom,dependencies:[]}))},
  presentation:{steps:{read_mr:{title:"Опубликовать сообщение"}}}};
const usage={skill,formula:skill,hash,version:3,binding_rev:4,paused:false,executor,
  steps:[{id:action.output_step,step:action.source_step,number:1}]};
const block:Connector={name:source.name,connector:"GitLab",title:"Неверная подпись",version:1,hash:"block",rev:1,
  builtin:false,presentation:{},document,outputs:{},used_by:[usage]};

it("открывает запрос и вызов исполнителя по разным номерам, не меняя эффект атома",()=>{
  render(<FormulaDetails value={value} library={[]} catalog={catalog} skill={skill} executor={executor}/>);
  const panel=screen.getByLabelText("Возможности исполнителя");
  expect(panel).toHaveTextContent("GitLab · Прочитать merge request");
  expect(panel).toHaveTextContent("Чтение · safari.verify");
  expect(panel).not.toHaveTextContent("Опубликовать сообщение");
  fireEvent.click(within(panel).getByText("Источник"));
  expect(within(panel).getByRole("link",{name:/checked-source/})).toHaveAttribute("href",
    "?page=connectors&block=checked-source&blockVersion=1");
  expect(panel).toHaveTextContent("Шаг result в коннекторе → gl_get_request в скиле");
  expect(panel).toHaveTextContent("Результат поступает в шаг read_mr");
  expect(panel).toHaveTextContent("Хеш плана коннектора · block");
  expect(screen.getByLabelText("По открытой формуле")).toHaveTextContent("Атомы только вычисляют значения");
  fireEvent.click(screen.getByText("Исходный код"));
  fireEvent.click(within(panel).getByRole("button",{name:/Шаг 2/}));
  expect(screen.getByLabelText("Подробности шага 2")).toHaveTextContent("Вычисление · object.set_string@1.0.0");
  fireEvent.click(within(panel).getByRole("button",{name:/gl_get_request/}));
  expect(screen.getByLabelText("Подробности шага 1")).toBeVisible();
  expect(screen.queryByLabelText("Подробности шага 2")).toBeNull();
});

it("скрывает полномочия для другой версии, копии, черновика и несовпадения вызова",()=>{
  const view=(overrides:Partial<typeof value>,name=skill)=>
    <FormulaDetails value={{...value,...overrides}} library={[]} catalog={catalog} skill={name} executor={executor}/>;
  const {rerender}=render(view({},"copy"));
  expect(screen.queryByLabelText("Возможности исполнителя")).toBeNull();
  for(const changes of [{version:4},{hash:"other"},{paused:true},{status:"draft"},
    {connectors:[{...source,version:2}]},{connectors:[{...source,steps:{result:"read_mr"}}]},
    {connector_pins:[]},{connector_pins:[{name:source.name,hash:"other"}]},
    {document:{...document,steps:[...steps].reverse()}}]){
    rerender(view(changes));
    expect(screen.queryByLabelText("Возможности исполнителя")).toBeNull();
  }
});

it("проверяет ревизию подключения в скиле при просмотре текущего плана",async()=>{
  const b={skill,name:skill,version:3,rev:4,hash};
  const versions=[1,2,3].map(version=>({...value,version,inputs:{},purpose:"Пример",scope:[],sample:{},expected:{}}));
  const d={id:skill,active:3,rev:4,paused:false,versions,history:[],schedules:[]};
  const data:Overview={state:"ready",bindings:[b],definitions:[d],model:false,runs:[],
    managed_templates:[{skill,template:"managed",operations:[],executor_binding:executor}]};
  expect(currentExecutor(data,skill)).toEqual(executor);
  expect(currentExecutor({...data,bindings:[b,{...b,rev:5}]},skill)).toBeUndefined();
  expect(currentExecutor({...data,definitions:[d,{...d,paused:true}]},skill)).toBeUndefined();
  vi.mocked(loomApi).mockImplementation(async path=>path==="/definitions/"+skill?d:path==="/catalog"?catalog:
    path?.startsWith("/blocks")?[]:{blocks:["managed"],binding:{...b,mapping:{}},parameters:[],runner:"any"});
  const {rerender}=render(<FormulaWorkspace data={data} tasks={[]} skill={skill}/>);
  expect(await screen.findByLabelText("Возможности исполнителя")).toHaveTextContent("safari.verify");
  rerender(<FormulaWorkspace data={{...data,bindings:[{...b,rev:5}]}} tasks={[]} skill={skill}/>);
  await screen.findByText(/Формула · verified v3/);
  expect(screen.queryByLabelText("Возможности исполнителя")).toBeNull();
});

it("в разделе использования связывает только подтверждённую вставку с шагом вызова",()=>{
  const view=(entry:typeof usage,dirty=false)=><ConnectorUsage block={{...block,used_by:[entry]}} dirty={dirty}/>;
  const {rerender}=render(view(usage));
  const panel=screen.getByLabelText("Возможное действие исполнителя");
  expect(panel).toHaveTextContent("safari.verify");
  fireEvent.click(within(panel).getByText("Источник"));
  expect(panel).toHaveTextContent("Формула коннектора · checked-source v1");
  expect(panel).toHaveTextContent("Шаг result в коннекторе → gl_get_request в скиле");
  expect(within(panel).getByRole("link")).toHaveAttribute("href",expect.stringContaining("step=read_mr"));
  for(const changes of [{skill:"copy"},{hash:"other"},{paused:true},{binding_rev:9},{steps:[{...usage.steps[0],step:"other"}]}]){
    rerender(view({...usage,...changes}));
    expect(screen.queryByLabelText("Возможное действие исполнителя")).toBeNull();
  }
  rerender(view(usage,true));
  expect(screen.queryByLabelText("Возможное действие исполнителя")).toBeNull();
});

it("показывает все операции одного выхода и скрывает противоречивую привязку",()=>{
  const next={...action,number:3,step:"record",action:"audit.save",effect:"write" as const};
  const view=(other:typeof next)=><ConnectorUsage dirty={false} block={{...block,used_by:[{
    ...usage,executor:{...executor,actions:[action,other]}}]}}/>;
  const {rerender}=render(view(next));
  const panels=screen.getAllByLabelText("Возможное действие исполнителя");
  expect(panels).toHaveLength(2);
  expect(panels[0]).toHaveTextContent("safari.verify");
  expect(panels[1]).toHaveTextContent("audit.save");
  expect(within(panels[1]).getByRole("link")).toHaveAttribute("href",expect.stringContaining("step=record"));
  for(const changes of [{step:action.step},{number:action.number},{version:2},{source_step:"other"},{pin_hash:"old"}]){
    rerender(view({...next,...changes}));
    expect(screen.queryByLabelText("Возможное действие исполнителя")).toBeNull();
  }
});

it("обзор и редактор сверяют одинаковые привязки и переходят к нужной версии",async()=>{
  vi.mocked(loomApi).mockResolvedValue(value);
  const compact=(binding:ExecutorBinding)=><FormulaView skill={skill} compact
    pin={{formula:skill,hash,version:3}} executor={binding}/>;
  const {rerender}=render(compact(executor));
  fireEvent.click(await screen.findByText("Возможные действия исполнителя · 1"));
  const panel=screen.getByLabelText("Возможности исполнителя");
  expect(panel).toHaveTextContent("safari.verify");
  expect(panel).not.toHaveTextContent("Опубликовать сообщение");
  const href="?page=skills&skill=verified&tab=formula&formula=verified&version=3&step=";
  expect(within(panel).getByRole("link",{name:/Шаг 2/})).toHaveAttribute("href",href+"read_mr");
  expect(within(panel).getByRole("link",{name:/Запрос из/})).toHaveAttribute("href",href+"gl_get_request");
  for(const actions of [[{...action,pin_hash:"other"}],[action,action],[{...action,effect:"unknown"}]]){
    rerender(compact({...executor,actions}));
    expect(screen.queryByLabelText("Возможности исполнителя")).toBeNull();
  }
});
