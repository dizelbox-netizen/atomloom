import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { getSkillTriggers, loomApi } from "../api";
import { pretty, type Run, type Version } from "../loom";
import { runLabel } from "../approval";
import { checkTrial, simulate } from "./FormulaTrial";
import FormulaWorkspace from "./FormulaWorkspace";
import BrowserAccess from "./BrowserAccess";
import LoomRun from "./LoomRun";
import { browserDocument } from "./BrowserWorkspace";
import ConnectorsPage from "./ConnectorsPage";
import example from "../../../server/browser_examples/finish-item.json";
import withAPI from "../../../server/browser_examples/finish-item-api.json";

vi.mock("../api",()=>({loomApi:vi.fn(),getSkillTriggers:vi.fn()}));
vi.mock("../tasksEvents",()=>({subscribeTasksEvents:()=>()=>{}}));
const api=vi.mocked(loomApi);
const atoms=example.document.steps.map((step,i)=>({
  name:step.use.split("@")[0],version:"1.0.0",effect:i===2?"external":"read",
  output:i===0 || i===2?"string":"bool",inputs:Object.fromEntries(Object.keys(step.with).map(k=>[k,k==="enabled"?"bool":"string"])),
}));
const nodes=example.document.steps.map(({id},i)=>({id,atom:atoms[i],dependencies:i?[example.document.steps[i-1].id]:[]}));
const plan={hash:"e".repeat(64),outputs:{verified:"bool",delivery:"string"},nodes};
const scope="a".repeat(64);
const actions=example.document.steps.map(({id:step,use:atom},i)=>({step,atom,url:example.sample.url,
  op:["open","button","click","matches"][i],...i?{selector:i===3?"#state":"#finish",text:i===3?"Done":"Finish"}:{}}));
const operations=Object.fromEntries(actions.map(a=>[a.atom,a.op]));
const initial=location.href;
afterEach(()=>{history.replaceState(null,"",initial);api.mockReset();});

async function open(corrupt:boolean|"op"|"delivery"=false){
  history.replaceState(null,"","?page=connectors&workspace=browser");
  api.mockImplementation(async(path,body)=>{
    if(path==="/blocks?in_use=true")return [];
    if(path==="/catalog")return {atoms:[],operators:[],origins:{}};
    if(path==="/browser-profiles")return {atoms,operations,examples:[example]};
    if(path==="/browser-plan")return {mode:"plan",scope_sha256:scope,actions,plan};
    if(path==="/browser-replay"){
      const {ready,check}=(body as typeof example).replay;
      const delivery=(corrupt==="delivery"?!ready:ready)?"simulated":"skipped";
      return {mode:"replay",scope_sha256:scope,actions:corrupt==="op"?actions.map((a,i)=>i===1?{...a,op:"matches"}:a):actions,plan,result:{mode:"replay",plan_sha256:plan.hash,
        scope_sha256:corrupt===true?"0".repeat(64):scope,steps:nodes.map(n=>n.id),checks:{ready,check},delivery,outputs:{verified:check,delivery}}};
    }
    throw Error("Unexpected "+path);
  });
  render(<ConnectorsPage onClose={vi.fn()}/>);
  await screen.findByText("Проверить без сети");
}
it("берёт адрес, кнопку и условие из плана и различает пропуск и проверку результата",async()=>{
  await open();
  fireEvent.click(screen.getByText("Показать план AtomLoom"));
  const panel=await screen.findByLabelText("План браузера");
  expect(panel).toHaveTextContent("#finish");
  expect(panel).toHaveTextContent("steps.ready");
  expect(panel).toHaveTextContent(example.sample.url);
  expect(panel).not.toHaveTextContent("смоделировано");
  fireEvent.click(within(panel).getByRole("button",{name:/Шаг 3/}));
  expect(document.getElementById("loom-step-submit")).toHaveAttribute("open");
  fireEvent.click(screen.getByText("Проверить без сети"));
  expect(await screen.findByText(/Нажатие смоделировано/)).toBeVisible();
  expect(within(screen.getByLabelText("План браузера")).getAllByText("Результат · да")).toHaveLength(2);
  fireEvent.click(screen.getByRole("checkbox",{name:/ready/}));
  expect(screen.queryByLabelText("План браузера")).toBeNull();
  fireEvent.click(screen.getByRole("checkbox",{name:/check/}));
  fireEvent.click(screen.getByText("Проверить без сети"));
  expect(await screen.findByText(/Нажатие пропущено/)).toHaveTextContent("отсутствует");
  expect(screen.getByText("Сохранить в библиотеку формул")).toBeDisabled();
  expect(api).toHaveBeenLastCalledWith("/browser-replay",{document:example.document,input:example.sample,replay:{ready:false,check:false}});
  expect(location.search).toBe("?page=connectors&workspace=browser");
});
it("отбрасывает чужую квитанцию, сбрасывает план после правки и не подставляет действие по имени",async()=>{
  await open(true);
  fireEvent.click(screen.getByText("Проверить без сети"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Ответ не совпал");
  expect(screen.queryByLabelText("План браузера")).toBeNull();
  fireEvent.click(screen.getByText("Показать план AtomLoom"));
  await screen.findByLabelText("План браузера");
  fireEvent.click(screen.getByText("Исходный код"));
  const code=screen.getByLabelText(/Документ, пример и эталон/);
  fireEvent.change(code,{target:{value:pretty({...example,document:{...example.document,steps:[{id:"submit",use:"unknown@1.0.0"}]}})}});
  expect(screen.queryByLabelText("План браузера")).toBeNull();
  expect(screen.getByLabelText("По открытой формуле")).toHaveTextContent("Не все действия определены");
  expect(screen.queryByText(/Нажать кнопку по условию/)).toBeNull();
});
it("открывает автономные формулы и запрещает импорт настроек драйвера и вымышленных ответов",()=>{
  expect(browserDocument(pretty(example))).toEqual(example);
  expect(browserDocument(pretty(example.document)).replay).toEqual({});
  for(const patch of [{driver:"test.py"},{replay:{check:1}},{allow_scope:"example"},{atoms}]){
    expect(()=>browserDocument(pretty({...example,...patch}))).toThrow();
  }
});

it("проверяет все наблюдения файла и допускает отдельный документ без ответов",()=>{
  const browserAtoms=atoms.map(a=>({...a,inputs:{...a.inputs}}));
  for(const replay of [{ready:true},{ready:true,check:true,typo:false},{ready:true,check:true,submit:true}]){
    expect(()=>browserDocument(pretty({...example,replay}),browserAtoms)).toThrow(/ответ/i);
  }
  expect(browserDocument(pretty(example.document),browserAtoms).replay).toEqual({});
  expect(browserDocument(pretty(example),browserAtoms)).toEqual(example);
});

it("различает текст GET и ответ кнопки по контракту и проверяет тип каждого поля файла",()=>{
  const profile=[...atoms,{name:"http.get",version:"1.0.0",effect:"read",output:"string",inputs:{url:"string"},capabilities:["network.get"]}];
  expect(browserDocument(pretty(withAPI),profile)).toEqual(withAPI);
  for(const changes of [{before:false},{ready:"yes"},{after:1},{before:"x".repeat((1<<20)+1)}]){
    expect(()=>browserDocument(pretty({...withAPI,replay:{...withAPI.replay,...changes}}),profile)).toThrow(/ответ/i);
  }
});

it("привязывает ответы GET к ID шагов при смене примера и не выдаёт их за ответы DOM",async()=>{
  const profile=[...atoms,{name:"http.get",version:"1.0.0",effect:"read",output:"string",inputs:{url:"string"},capabilities:["network.get"]}];
  history.replaceState(null,"","?page=connectors&workspace=browser");
  api.mockImplementation(async(path)=>{
    if(path==="/blocks?in_use=true")return [];
    if(path==="/catalog")return {atoms:[],operators:[],origins:{}};
    if(path==="/browser-profiles")return {atoms:profile,operations:{...operations,"http.get@1.0.0":"get"},examples:[withAPI,example]};
    if(path==="/browser-replay")return {};
    throw Error("Unexpected "+path);
  });
  render(<ConnectorsPage onClose={vi.fn()}/>);
  await screen.findByRole("checkbox",{name:/check/});
  fireEvent.click(screen.getByText("Пример · finish-item-api"));
  expect(screen.queryByRole("checkbox",{name:/check/})).toBeNull();
  const get=(id:string)=>screen.getByRole("textbox",{name:new RegExp("Тело ответа GET.*"+id)});
  expect(get("before")).toHaveValue(withAPI.replay.before);
  expect(get("after")).toHaveValue(withAPI.replay.after);
  fireEvent.change(get("after"),{target:{value:withAPI.replay.before}});
  fireEvent.click(screen.getByText("Проверить без сети"));
  expect(api).toHaveBeenLastCalledWith("/browser-replay",{document:withAPI.document,input:withAPI.sample,
    replay:{...withAPI.replay,after:withAPI.replay.before}});
  expect(await screen.findByText("Ответ не совпал с шагами или версией формулы.")).toHaveAttribute("role","alert");
});

it("после обновления перечитывает профиль, оставляет правки и скрывает старый план",async()=>{
  await open();
  fireEvent.click(screen.getByRole("checkbox",{name:/ready/}));
  fireEvent.click(screen.getByText("Показать план AtomLoom"));
  await screen.findByLabelText("План браузера");
  fireEvent.click(screen.getByText("Обновить каталог"));
  expect(screen.queryByLabelText("План браузера")).toBeNull();
  expect(await screen.findByRole("checkbox",{name:/ready/})).not.toBeChecked();
  for(const type of ["/browser-profiles","/catalog"])
    expect(api.mock.calls.filter(([url])=>url===type)).toHaveLength(2);
});

it("показывает условие из чистого атома в порядке исполнения и открывает его в исходном порядке",async()=>{
  const gate={name:"logic.and",version:"1.0.0",effect:"pure",inputs:{a:"bool",b:"bool"},output:"bool"};
  const doc=JSON.parse(pretty(example));
  doc.document.steps[2].with.enabled={ref:"steps.gate"};
  doc.document.steps.push({id:"gate",use:"logic.and@1.0.0",with:{a:{ref:"steps.ready"},b:{value:false}}});
  const order=[...nodes.slice(0,2),{id:"gate",atom:gate,dependencies:["ready"]},...nodes.slice(2)];
  history.replaceState(null,"","?page=connectors&workspace=browser");
  api.mockImplementation(async(path)=>{
    if(path==="/blocks?in_use=true")return [];
    if(path==="/catalog")return {atoms:[gate],operators:[],origins:{"logic.and@1.0.0":"library"}};
    if(path==="/browser-profiles")return {atoms,operations,examples:[doc]};
    if(path==="/browser-plan")return {mode:"plan",scope_sha256:scope,actions,plan:{...plan,nodes:order}};
    throw Error("Unexpected "+path);
  });
  render(<ConnectorsPage onClose={vi.fn()}/>);
  fireEvent.click(await screen.findByText("Показать план AtomLoom"));
  const panel=await screen.findByLabelText("План браузера");
  const links=within(panel).getAllByRole("button");
  expect(links).toHaveLength(5);
  expect(links[2]).toHaveTextContent("Шаг 5");
  expect(panel).toHaveTextContent("a ← steps.ready");
  expect(panel).toHaveTextContent("b ← false");
  expect(panel).toHaveTextContent("steps.gate");
  expect(panel).toHaveTextContent("В плане № 3");
  expect(screen.queryByRole("checkbox",{name:/gate/})).toBeNull();
  fireEvent.click(links[2]);
  expect(document.getElementById("loom-step-gate")).toHaveAttribute("open");
});

it.each(["op","delivery"] as const)("отклоняет ответ с подменой %s при неизменной версии плана",async corrupt=>{
  await open(corrupt);
  fireEvent.click(screen.getByText("Проверить без сети"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Ответ не совпал");
  expect(screen.queryByLabelText("План браузера")).toBeNull();
});

it("открывает атом в исходном коде без переключения режима и пропускает одноимённые поля примера",async()=>{
  await open();
  fireEvent.click(screen.getByText("Исходный код"));
  const code=screen.getByLabelText(/Документ, пример и эталон/) as HTMLTextAreaElement;
  const draft=JSON.parse(code.value);
  const sample={...draft.sample,steps:[{id:"submit",use:actions[2].atom}]};
  fireEvent.change(code,{target:{value:JSON.stringify({sample,document:draft.document,expected:draft.expected})}});
  fireEvent.click(screen.getByText("Показать план AtomLoom"));
  const panel=await screen.findByLabelText("План браузера");
  fireEvent.click(within(panel).getByRole("button",{name:/Шаг 3/}));
  expect(code).toHaveFocus();
  expect(code.value.slice(code.selectionStart,code.selectionEnd)).toBe('"use":"browser.click_if@1.0.0"');
  expect(code.selectionStart).toBeGreaterThan(code.value.indexOf('"document":'));
});

const replayResult={status:"succeeded",mode:"replay",hash:plan.hash,steps:nodes.map(n=>n.id),checks:{ready:true,check:true},
  delivery:"simulated",outputs:{delivery:"simulated",verified:true},completed:nodes.length,total:nodes.length};
const {replay:answers,...sample}=browserDocument(pretty(example),atoms);
const stored:Version={...sample,document:{...sample.document,name:"my-browser-formula"},version:1,hybrid:false,
  inputs:sample.document.inputs,expected:replayResult.outputs,browser:{replay:answers},plan,status:"published",purpose:"Закрыть заявку",scope:["browser"]};

it("проверяет только сохранённую версию и сверяет условия, порядок, подтверждение и режим примера",async()=>{
  expect(checkTrial(replayResult,plan,stored).step_values).toEqual({...replayResult.checks,submit:"simulated"});
  for(const patch of [{mode:"live"},{outputs:{verified:1,delivery:"simulated"}},{steps:[...replayResult.steps].reverse()},
    {delivery:"attempted"},{delivery:"skipped"},{checks:{ready:true,check:false}},{completed:undefined},{total:0}]){
    expect(()=>checkTrial({...replayResult,...patch},plan,stored)).toThrow(/verification_failed/);
  }
  expect(()=>checkTrial(replayResult,plan,stored,true)).toThrow(/verification_failed/);
  await expect(simulate(stored,plan)).rejects.toThrow(/invalid_version/);
  expect(api).not.toHaveBeenCalled();
});

it("повторяет сохранение с тем же номером и отклоняет подменённые ответы браузера до проверки версии",async()=>{
  await open();
  fireEvent.click(screen.getByText("Проверить без сети"));
  const save=await screen.findByText("Сохранить в библиотеку формул");
  const ids:string[]=[];
  const name=sample.document.name;
  const draft={...sample,expected:replayResult.outputs,presentation:sample.presentation??{},browser:{replay:answers}};
  const d={id:name,rev:1,versions:[{...draft,version:1,status:"draft",plan,save_id:""}]};
  api.mockImplementation(async(path,body)=>{
    if(path==="/draft"){
      const id=(body as {save_id:string}).save_id;
      ids.push(id);d.versions[0].save_id=id;
      if(ids.length===1)throw Error("lost response");
      if(ids.length===2)return {...d,versions:[{...d.versions[0],browser:{replay:{ready:false,check:true}}}]};
      return d;
    }
    if(path==="/version")return {...d,rev:2,versions:[{...d.versions[0],status:"tested"}]};
    throw Error("unexpected "+path);
  });
  fireEvent.click(save);
  await screen.findByRole("alert");
  fireEvent.click(save);
  await screen.findByText(/Сервер не подтвердил состав версии/);
  expect(api.mock.calls.some(([path])=>path==="/version")).toBe(false);
  fireEvent.click(save);
  expect(await screen.findByText(/Сохранена и проверена finish-item v1/)).toBeVisible();
  expect(ids).toEqual([ids[0],ids[0],ids[0]]);
  expect(ids[0]).toMatch(/^[a-f0-9-]{36}$/);
  expect(api.mock.calls.slice(-2)).toEqual([
    ["/draft",{...draft,save_id:ids[0],rev:0,purpose:""}],
    ["/version",{name,version:1,rev:1,action:"test"}],
  ]);
});

it("открывает шаг браузера из скила, проверяет без сети, сохраняет новую версию и подключает только после публикации",async()=>{
  const name=stored.document.name;
  const d={id:name,rev:4,active:1,paused:false,versions:[stored],history:[],schedules:[]};
  const binding={skill:"warehouse",name,version:1,hash:plan.hash,rev:2,mapping:{},defaults:stored.sample};
  const options={binding,runner:"any",parameters:[],blocks:[],event_only:false};
  const v2={...stored,version:2,save_id:"",status:"draft"};
  const second={...d,rev:5,versions:[stored,v2]};
  api.mockImplementation(async(path,body)=>{
    if(path==="/definitions/"+name)return d;
    if(path==="/binding-options/warehouse")return options;
    if(path==="/catalog")return {atoms:[],operators:[],origins:{}};
    if(path==="/browser-profiles")return {atoms,operations,examples:[example]};
    if(path==="/select-execution")return {binding_rev:2,mode:"wait_owner",reason:"browser_grant_required",message:"Нет разрешения на браузер."};
    if(path==="/try-binding")return {...replayResult,preview_only:true,inputs:stored.sample,execution:{mode:"preview",reason:"replay_only",message:"Без сети."}};
    if(path==="/simulate")return replayResult;
    if(path==="/browser-replay")return {mode:"replay",scope_sha256:scope,actions,plan,
      result:{...replayResult,plan_sha256:plan.hash,scope_sha256:scope}};
    if(path==="/draft"){
      v2.save_id=(body as {save_id:string}).save_id;
      return second;
    }
    if(path==="/version"){
      const {action,rev}=body as {action:string;rev:number};
      const status=action==="test"?"tested":action==="approve"?"approved":"published";
      return {...second,rev:rev+1,active:action==="publish"?2:1,versions:[stored,{...v2,status}]};
    }
    if(path==="/bind")return {...body as object,rev:3};
    throw Error("unexpected "+path);
  });
  render(<FormulaWorkspace data={{state:"ready",model:false,editor_schema:1,definitions:[d],runs:[],bindings:[binding],binding_preview:true}}
    skill="warehouse" tasks={[]}/>);
  fireEvent.click(await screen.findByText("Проверить с данными скила"));
  fireEvent.click(screen.getByText("Проверить разрешение для браузера"));
  expect(await screen.findByText("Нет разрешения на браузер.")).toBeVisible();
  expect(api).toHaveBeenCalledWith("/select-execution",{skill:"warehouse",rev:2,inputs:{}});
  fireEvent.click(screen.getByText("Проверить подключение"));
  expect(await screen.findByText(/Браузер не открывался/)).toBeVisible();
  expect(api).toHaveBeenCalledWith("/try-binding",{skill:"warehouse",rev:2,inputs:{}});
  expect(screen.getByLabelText("По открытой формуле")).toHaveTextContent("Нажать кнопку с названием из поля «label», если шаг «ready» вернул «Да» · в примере «Finish»");
  fireEvent.click(screen.getByText("Проверить на примере"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  await screen.findByText(/Браузер не открывался/);
  expect(api).toHaveBeenCalledWith("/simulate",{saved:{name,version:1,hash:plan.hash},sample:stored.sample});
  expect(screen.queryByText("Выполнить отдельно от скила")).toBeNull();
  fireEvent.click(screen.getByText("К версии"));
  fireEvent.click(await within(await screen.findByLabelText("По открытой формуле")).findByText("Шаг 3 ↓"));
  fireEvent.click(await screen.findByText("Редактировать шаг →"));
  await waitFor(()=>expect(document.querySelector("#loom-step-submit summary")).toHaveFocus());
  fireEvent.click(screen.getByText("Исходный код"));
  const code=screen.getByLabelText(/Документ, пример и эталон/) as HTMLTextAreaElement;
  expect(JSON.parse(code.value).document).toEqual(stored.document);
  fireEvent.click(screen.getByText("Проверить без сети"));
  fireEvent.click(await screen.findByText("Сохранить новую версию"));
  fireEvent.click(await screen.findByText("Одобрить и опубликовать"));
  expect(api).toHaveBeenCalledWith("/draft",{document:stored.document,presentation:stored.presentation??{},sample:stored.sample,
    expected:stored.expected,browser:stored.browser,save_id:v2.save_id,rev:4,purpose:stored.purpose});
  fireEvent.click(await screen.findByText("Заменить подключение · "+name+" v2"));
  await waitFor(()=>expect(api).toHaveBeenCalledWith("/bind",{skill:"warehouse",name,version:2,rev:2,mapping:{},defaults:stored.sample,hybrid:false}));
  expect(api.mock.calls.filter(([path])=>path==="/version").map(([,body])=>body)).toEqual(["test","approve","publish"].map((action,i)=>({name,version:2,rev:5+i,action})));
  expect(api.mock.calls.some(([path])=>path==="/run" || path==="/browser-execute")).toBe(false);
});

it("показывает срок только для действующего разрешения на выбранную привязку",async()=>{
  const decision={mode:"formula",binding_rev:3,browser_expires:Date.now()/1000+3600,message:"Доступ разрешён."};
  api.mockResolvedValueOnce({...decision,binding_rev:2}).mockResolvedValueOnce({...decision,browser_expires:1}).mockResolvedValueOnce(decision);
  render(<BrowserAccess skill="work" rev={3} inputs={{url:"https://example.invalid"}} click/>);
  const check=screen.getByText("Проверить разрешение для браузера");
  for(let i=0;i<2;i++){
    fireEvent.click(check);
    expect(await screen.findByRole("alert")).toHaveTextContent("не подтверждено");
    expect(screen.queryByText(/Доступ разрешён/)).toBeNull();
  }
  fireEvent.click(check);
  expect(await screen.findByRole("status")).toHaveTextContent(/Доступ разрешён.*Срок до/);
  expect(api.mock.calls.every(([path])=>path==="/select-execution")).toBe(true);
});

it("отличает прошлую попытку нажатия от подтверждения результата",async()=>{
  const run={id:"work",rev:1,name:stored.document.name,version:1,steps:replayResult.steps,total:4,completed:4,
    history:[],browser_run:true,status:"succeeded",outputs:{verified:false},
    browser_result:{recheck:true,delivery:"attempted",write:true,scope_sha256:scope,steps:replayResult.steps}};
  api.mockResolvedValueOnce(run).mockResolvedValueOnce({...run,rev:2,outputs:{verified:true}});
  render(<LoomRun id={run.id}/>);
  const status=await screen.findByLabelText("Результат браузера");
  expect(status).toHaveTextContent("в предыдущем процессе");
  expect(status).toHaveTextContent("пока не подтверждён");
  expect(screen.queryByText(/Готово/)).toBeNull();
  fireEvent.click(screen.getByText("Обновить статус"));
  await waitFor(()=>expect(status).toHaveTextContent("Контрольная проверка подтвердила результат"));
  expect(api.mock.calls.every(([path])=>path==="/runs/work")).toBe(true);
});

it("отличает сводку от полной квитанции и не подтверждает результат потерянной привязки",()=>{
  const summary:Run={id:"work",name:"browser-work",task:"T01",version:1,rev:1,history:[],steps:[],models:0,
    completed:4,total:4,status:"succeeded",browser_run:true,browser_confirmed:true,verified:true};
  const label=(run:Run,detail=false)=>runLabel(run,"Готово",detail);
  expect(label(summary)).toBe("Готово");
  expect(label({...summary,browser_confirmed:undefined})).not.toBe("Готово");
  expect(label({...summary,verified:false})).not.toBe("Готово");
  expect(label(summary,true)).not.toBe("Готово");
  const run:Run={...summary,attached:true,outputs:{verified:true},browser_result:{
    scope_sha256:scope,steps:replayResult.steps,recheck:false,write:true,delivery:"attempted"}};
  expect(label(run,true)).toBe("Готово");
  expect(label({...run,browser_confirmed:false},true)).not.toBe("Готово");
  expect(label({...run,attached:false},true)).not.toBe("Готово");
  expect(label({...run,browser_result:undefined},true)).not.toBe("Готово");
  expect(label({...run,outputs:{verified:1}},true)).not.toBe("Готово");
  const http:Run={...summary,browser_run:false,http_run:true,outputs:{verified:true},http_result:{write:true,steps:["send","check"]}};
  expect(label(http,true)).toBe("Готово");
  expect(label({...http,outputs:{verified:false}},true)).not.toBe("Готово");
  expect(label({...http,attached:false},true)).not.toBe("Готово");
  expect(label({...http,http_result:{write:false,steps:["read"]},outputs:{text:"ok"}},true)).toBe("Готово");
});

it("предлагает включить приостановленное правило до подготовки разрешения",async()=>{
  vi.mocked(getSkillTriggers).mockResolvedValueOnce({schema:3,skills:[],recent:[],rules:[
    {skill:"work",source:"chatzone",id:"paused-rule",rev:8,action:"skill",enabled:false,name:"Пауза",groups:[]},
  ]});
  render(<BrowserAccess skill="work" rev={1} inputs={{url:"https://example.invalid/items/8"}} click fromLink/>);
  expect(await screen.findByRole("option",{name:/Пауза.*редакция 8/})).toBeDisabled();
  expect(screen.getByText("Проверить разрешение для браузера")).toBeDisabled();
  expect(screen.queryByText("Как подготовить разрешение на этом компьютере")).toBeNull();
  expect(screen.getByLabelText("Доступ к браузеру")).toHaveTextContent("Сначала включите правило");
  expect(api).not.toHaveBeenCalled();
});

it("проверяет одну ссылку без запуска и отдельно сверяет доступ для выбранного правила",async()=>{
  const skill="custom-inbox";
  const name=stored.document.name;
  const page="https://service.invalid/items/12";
  const url="https://service.invalid/items/77";
  const v={...stored,sample:{...stored.sample,url:page}};
  const d={id:name,rev:3,active:1,paused:false,versions:[v],history:[],schedules:[]};
  const binding={skill,name,rev:8,version:1,hash:plan.hash,mapping:{},defaults:{},
    inbox_link:{page:"url",templates:{url:"https://service.invalid/items/{id}"}}};
  vi.mocked(getSkillTriggers).mockResolvedValue({schema:3,recent:[],skills:[],rules:[
    {skill,source:"chatzone",id:"old-rule",rev:4,action:"skill",enabled:false,name:"Прежнее правило",groups:[]},
    {skill,source:"chatzone",id:"link-rule",rev:3,action:"skill",enabled:true,name:"Новые заявки",groups:[]},
    {skill:"other",source:"chatzone",id:"foreign",rev:3,action:"skill",enabled:true,name:"Другое правило",groups:[]},
  ]});
  api.mockImplementation(async(path)=>{
    if(path==="/definitions/"+name)return d;
    if(path==="/binding-options/"+skill)return {binding,run_mode:"manual",runner:"any",event_only:false,blocks:[],
      parameters:[{name:"comment",label:"Комментарий скила",kind:"string"}]};
    if(path==="/catalog")return {atoms:[],operators:[],origins:{}};
    if(path==="/browser-profiles")return {atoms,operations,examples:[example]};
    if(path==="/try-binding")return {...replayResult,preview_only:true,inputs:{...v.sample,url},
      execution:{mode:"preview",reason:"replay_only",message:"Без сети."}};
    if(path==="/select-execution")return {binding_rev:8,mode:"wait_owner",reason:"browser_grant_required",message:"Доступ для правила не выдан."};
    throw Error("unexpected "+path);
  });
  render(<FormulaWorkspace skill={skill} tasks={[]} data={{state:"ready",model:false,editor_schema:1,binding_preview:true,
    bindings:[{...binding,inbox_link:true}],definitions:[d],runs:[]}}/>);
  expect(await screen.findByLabelText("Запуск по ссылке из входящих")).toHaveTextContent("Ручной запуск отключён");
  expect(screen.queryByText("К запуску скила →")).toBeNull();
  fireEvent.click(await screen.findByText("Проверить с данными скила"));
  const input=await screen.findByLabelText("Ссылка из сообщения Чатзона");
  expect(input).toHaveValue(page);
  expect(screen.queryByText("Комментарий скила")).toBeNull();
  await waitFor(()=>expect(screen.getByLabelText("Правило Чатзона")).toHaveValue("link-rule"));
  expect(screen.getByRole("option",{name:/Новые заявки.*редакция 3/})).toBeEnabled();
  expect(screen.getByRole("option",{name:/Прежнее правило.*редакция 4/})).toBeDisabled();
  expect(screen.queryByText(/Другое правило/)).toBeNull();
  fireEvent.change(input,{target:{value:url+"?go=1"}});
  expect(screen.getByText("Проверить подключение")).toBeDisabled();
  expect(screen.getByText("Проверить разрешение для браузера")).toBeDisabled();
  fireEvent.change(input,{target:{value:url}});
  fireEvent.click(screen.getByText("Проверить подключение"));
  await screen.findByText(/Браузер не открывался/);
  expect(api).toHaveBeenCalledWith("/try-binding",{skill,rev:8,inputs:{url}});
  fireEvent.click(screen.getByText("Проверить разрешение для браузера"));
  expect(await screen.findByText("Доступ для правила не выдан.")).toBeVisible();
  expect(api).toHaveBeenCalledWith("/select-execution",{skill,rev:8,inputs:{url},rule_id:"link-rule"});
  expect(screen.getByLabelText("Доступ к браузеру")).toHaveTextContent("prepare custom-inbox --rule link-rule --out draft.json --expires <ISO8601> --operation");
  expect(screen.queryByText("Скачать входы скила")).toBeNull();
  fireEvent.change(input,{target:{value:page}});
  expect(screen.queryByText("Доступ для правила не выдан.")).toBeNull();
  expect(api.mock.calls.filter(([,body])=>!!body)).toHaveLength(2);
});
