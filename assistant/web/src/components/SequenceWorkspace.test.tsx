import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { loomApi } from "../api";
import { readReplies, readSequence, type Sequence, type Replies } from "../actionSequence";
import ConnectorsPage from "./ConnectorsPage";
import example from "../../../server/browser_examples/finish-item.json";

vi.mock("../api",()=>({loomApi:vi.fn()}));
vi.mock("../tasksEvents",()=>({subscribeTasksEvents:()=>()=>{}}));
const api=vi.mocked(loomApi);
const atoms=example.document.steps.map((step,i)=>({
  name:step.use.split("@")[0],version:"1.0.0",effect:i===2?"external":"read",
  output:i===0||i===2?"string":"bool",inputs:Object.fromEntries(Object.keys(step.with).map(k=>[k,k==="enabled"?"bool":"string"])),
}));
const nodes=example.document.steps.map(({id},i)=>({id,atom:atoms[i],dependencies:i?[example.document.steps[i-1].id]:[]}));
const plan={hash:"e".repeat(64),outputs:{verified:"bool",delivery:"string"},nodes};
const actions=example.document.steps.map(({id:step,use:atom},i)=>({step,atom,url:example.sample.url,
  op:["open","button","click","matches"][i],...i?{selector:i===3?"#state":"#finish",text:i===3?"Done":"Finish"}:{}}));
const initial=location.href;
afterEach(()=>{history.replaceState(null,"",initial);api.mockReset();});

async function setup(bad=false){
  history.replaceState(null,"","?page=connectors&workspace=sequence&stage=browser:finish-item&stage=browser:finish-item");
  api.mockImplementation(async (url,body)=>{
    if(url==="/browser-profiles")return {atoms,examples:[example]};
    if(url==="/http-profiles")return {};
    if(url==="/http-examples"||url==="/blocks?in_use=true")return [];
    if(url==="/catalog")return {origins:{},atoms:[],operators:[]};
    if(!["/sequence-replay","/sequence-plan"].includes(url))throw Error(url);
    const {sequence,replies}=body as {sequence:Sequence;replies:Replies};
    const stages=sequence.stages.map(s=>({id:s.id,profile:s.profile,bind:s.bind,verification_step:"check",actions,plan}));
    const scope_sha256="f".repeat(64);
    const view={schema:1,scope_sha256,stages};
    if(!replies)return {mode:"plan",plan:view};
    const stop=stages.find(s=>!replies.stages[s.id].check);
    return {mode:"replay",plan:view,result:{mode:"replay",scope_sha256,verified:!stop,stopped_at:stop?.id,
      stages:stages.slice(0,stop?stages.indexOf(stop)+1:undefined).map(s=>({id:s.id,profile:s.profile,
        steps:nodes.map(n=>n.id),checks:replies.stages[s.id],delivery:"simulated",plan_sha256:bad?"1".repeat(64):plan.hash,
        outputs:{verified:s!==stop,delivery:"simulated"}}))}};
  });
  render(<ConnectorsPage onClose={()=>{}}/>);
  await screen.findByLabelText("Этап s2");
}

it("открывает указанную цепочку, меняет пример и останавливается на неподтверждённом этапе",async()=>{
  await setup();
  expect(api.mock.calls.some(([url])=>url==="/sequence-replay")).toBe(false);
  const run=screen.getByRole("button",{name:"Проверить без сети"});
  fireEvent.click(run);
  await screen.findByText("Все этапы подтверждены на примере");
  expect(screen.getAllByText("Нажать по условию")).toHaveLength(2);
  fireEvent.change(screen.getByLabelText("s1.check"),{target:{value:"false"}});
  expect(screen.queryByText("Все этапы подтверждены на примере")).toBeNull();
  expect(location.search).not.toContain("stage=");
  fireEvent.click(run);
  await screen.findByText("Проверка остановилась на этапе s1");
  const second=within(screen.getByLabelText("Этап s2"));
  expect(second.getByText("Пропущен")).toBeInTheDocument();
  expect(second.queryByText("· имитация")).toBeNull();
  fireEvent.change(screen.getByLabelText("Источник s2.label"),{target:{value:"s1.delivery"}});
  expect(screen.getByText("s1.delivery → s2.label")).toBeInTheDocument();
  expect(screen.queryByText("Пропущен")).toBeNull();
  fireEvent.click(within(screen.getByLabelText("Этап s1")).getByText("Убрать"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Сначала уберите ссылки");
});

it("сверяет ответ с открытой версией и сбрасывает результат при перестановке",async()=>{
  await setup(true);
  fireEvent.click(screen.getByRole("button",{name:"Проверить без сети"}));
  expect(await screen.findByRole("alert")).toHaveTextContent("расходится");
  fireEvent.click(screen.getByRole("button",{name:"Показать план AtomLoom"}));
  await screen.findByText("План проверен. Шаги не запускались.");
  fireEvent.click(within(screen.getByLabelText("Этап s2")).getByText("↑ Выше"));
  await waitFor(()=>expect(screen.queryByText("План проверен. Шаги не запускались.")).toBeNull());
  expect(within(screen.getByLabelText("Этап s1")).getByText("s2")).toBeInTheDocument();
});

it("отклоняет дубли ключей, потерю точности и полномочия в исходнике",()=>{
  expect(()=>readReplies('{"schema":1,"stages":{},"stages":{}}')).toThrow();
  expect(()=>readSequence('{"schema":1,"stages":[],"n":9007199254740992}')).toThrow();
  const stage={profile:"browser",id:"a",document:example.document,input:example.sample};
  for(const patch of [{bearer:"x"},{driver:"x"},{bind:{label:{stage:"a",output:"delivery"}}}]){
    expect(()=>readSequence(JSON.stringify({schema:1,stages:[{...stage,...patch}]}))).toThrow();
  }
});


it("сохраняет номера из исходного документа при другом порядке плана",async()=>{
  await setup();
  fireEvent.click(screen.getByRole("button",{name:"Исходный код цепочки"}));
  const input=screen.getByLabelText("Формулы и связи") as HTMLTextAreaElement;
  const doc=readSequence(input.value);
  const steps=doc.stages[0].document.steps;
  [steps[2],steps[3]]=[steps[3],steps[2]];
  fireEvent.change(input,{target:{value:JSON.stringify(doc)}});
  fireEvent.click(screen.getByRole("button",{name:"Показать план AtomLoom"}));
  await screen.findByText("План проверен. Шаги не запускались.");
  const actions=within(screen.getByLabelText("Этап s1")).getAllByRole("listitem");
  expect(actions[2]).toHaveTextContent("Шаг 4 · Нажать по условию");
  expect(actions[3]).toHaveTextContent("Шаг 3 · Проверить текст");
});
