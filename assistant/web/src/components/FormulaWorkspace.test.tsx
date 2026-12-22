import { fireEvent,render,screen,waitFor,within } from "@testing-library/react";
import { beforeEach,expect,it,vi } from "vitest";
import { loomApi } from "../api";
import { countLetters,parseDraft } from "../formulaEditor";
import { readDraft,savedVersion,verifiedRevision,writeDraft } from "../loomDraft";
import { type Overview,pretty } from "../loom";
import FormulaWorkspace from "./FormulaWorkspace";
import FormulaMap from "./FormulaMap";
import SkillBinding from "./SkillBinding";
import legacyFlow from "../../../server/skills/oms-mr-approve/flow.json";

vi.mock("../api",()=>({loomApi:vi.fn()}));
vi.mock("./LoomRun",()=>({default:()=>null}));
const api=vi.mocked(loomApi);
function readExample(body:unknown){
  const d=parseDraft(pretty(body));
  if(!d)throw Error("Ожидалась формула с примером");
  return d;
}
const flow=readExample(legacyFlow);
const catalog={origins:{"text.trim@1.0.0":"library","text.rune_count@1.0.0":"library"} as const,atoms:["text.trim","text.rune_count"].map((name,i)=>({name,effect:"pure",version:"1.0.0",inputs:{text:"string"},output:i?"int64":"string"})),operators:[]};
const draft=countLetters(catalog)!;
const data:Overview={state:"ready",model:false,definitions:[],runs:[],bindings:[]};
const options={runner:"any",parameters:[{name:"line",kind:"string",label:"Входная строка"}],blocks:[]};
const plan={hash:"abc",outputs:{result:"int64"},nodes:draft.document.steps.map((s,i)=>({id:s.id,atom:catalog.atoms[i],dependencies:i?["clean"]:[]}))};
const v={...draft,plan,inputs:draft.document.inputs,version:1,status:"published",hybrid:false,scope:[],purpose:"Длина текста"};
beforeEach(()=>{
  sessionStorage.clear();api.mockReset();
  api.mockImplementation(async p=>p==="/catalog"?catalog:options);
});

const source={...draft,document:{...draft.document,name:"mail"},name:"mail",title:"Подготовить письмо",connector:"Почта",connection_kind:"smtp",
  presentation:{steps:{clean:{title:"Убрать пробелы"}}},version:2,rev:2,builtin:true,hash:"mailhash",outputs:plan.outputs};
const pin={name:source.name,version:2,steps:{clean:"clean",count:"count"}};
const account="a".repeat(64);
const temporary=()=>readExample(JSON.parse(readDraft("letters")!.text));
async function openSource(){
  const before=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&block=mail&blockVersion=2");
  try{
    render(<FormulaWorkspace data={{...data,editor_schema:1,draft_receipts:true}} tasks={[]} skill="letters"/>);
    fireEvent.click(await screen.findByText("Открыть копию из коннектора"));
    await screen.findByLabelText("Источники шагов");
  }finally{history.replaceState(null,"",before);}
}
it("передаёт проверенную версию и выбранный SMTP отдельно от документа и показывает кеш сервиса",async()=>{
  api.mockImplementation(async (path,body)=>{
    if(path?.split("?")[0]==="/blocks")return [source];
    if(path==="/catalog")return catalog;
    if(path==="/connections")return [{kind:"smtp",title:"Тестовый аккаунт",id:account},
      {kind:"other",title:"Другой тип",id:"b".repeat(64)},{kind:"smtp",title:"Без ID",id:""}];
    if(path==="/validate")return {plan,connector_cache:{count:1,loaded:1,reused:false}};
    if(path==="/simulate")return {status:"succeeded",hash:plan.hash,outputs:draft.expected,connector_cache:{count:1,loaded:0,reused:true}};
    if(path==="/draft")return {id:readExample(body).document.name,rev:1,paused:false,history:[],schedules:[],
      versions:[{...v,...body as object,status:"tested",connector_pins:[{hash:"internal"}]}]};
    return options;
  });
  await openSource();
  expect(temporary().connectors).toEqual([pin]);
  expect(screen.getByText("Шаги 1–2")).toBeVisible();
  expect(api.mock.calls.some(([p])=>p==="/connections")).toBe(false);
  fireEvent.click(screen.getByText("Выбрать подключение SMTP"));
  const select=await screen.findByLabelText("Подключение SMTP · Шаги 1–2");
  expect(select).toHaveValue("");
  expect(within(select).getAllByRole("option")).toHaveLength(2);
  fireEvent.change(select,{target:{value:account}});
  const connectors=[{...pin,connection:account}];
  expect(temporary().connectors).toEqual(connectors);
  expect(readDraft("letters")!.text).not.toContain("Тестовый аккаунт");
  fireEvent.click(screen.getByText("Перейти к проверке"));
  expect(await screen.findByText(/AtomLoom собрал новый план/)).toHaveTextContent("Загружено в кеш · 1");
  fireEvent.click(screen.getByText("Пробный запуск"));
  expect(await screen.findByText(/AtomLoom использовал готовый план/)).toHaveTextContent("Загружено в кеш · 0");
  expect(screen.queryByText(/собрал новый план/)).toBeNull();
  fireEvent.click(screen.getByText("Сохранить и сверить с эталоном"));
  const edit=await screen.findByText("Редактировать формулу");
  expect(readDraft("letters")).toBeUndefined();
  expect(screen.getByText("Почта · Подготовить письмо · v2")).toBeVisible();
  const posts=api.mock.calls.filter(([,b])=>!!b);
  expect(posts.map(([p])=>p)).toEqual(["/validate","/simulate","/draft"]);
  for(const [,body] of posts){
    expect(body).toMatchObject({connectors});
    expect(body).not.toHaveProperty("document.connectors");
    expect(body).not.toHaveProperty("connector_pins");
  }
  fireEvent.click(edit);
  expect(temporary().connectors).toEqual(connectors);
  expect(temporary()).not.toHaveProperty("connector_pins");
  expect(api.mock.calls.filter(([p])=>p?.split("?")[0]==="/blocks")).toHaveLength(1);
});
it("при правке исходника сохраняет набор текста и отделяет изменённые шаги с их подключением при выходе",async()=>{
  const ex={...draft,connectors:[{...pin,connection:account}]};
  writeDraft("letters",{text:pretty(ex),raw:true,purpose:"Черновик"});
  api.mockImplementation(async path=>path?.split("?")[0]==="/blocks"?[source]:path==="/catalog"?catalog:options);
  render(<FormulaWorkspace data={{...data,editor_schema:1}} tasks={[]} skill="letters"/>);
  fireEvent.click(screen.getByText(/Продолжить черновик/));
  await screen.findByText("Почта · Подготовить письмо · v2");
  const code=screen.getByLabelText(/Документ, пример/);
  const edited=JSON.stringify(ex).replace("text.trim@","text.lower@")+" ";
  fireEvent.change(code,{target:{value:edited}});
  expect(screen.getByText(/Шаги изменены/)).toBeVisible();
  expect(code).toHaveValue(edited);
  fireEvent.click(screen.getByText("Визуальный редактор"));
  expect(screen.getByText(/Теперь это самостоятельные атомы/)).toBeVisible();
  expect(temporary().connectors).toBeUndefined();
  expect(temporary().document.steps[0].use).toBe("text.lower@1.0.0");
  expect(readDraft("letters")!.text).not.toContain(account);
  expect(api.mock.calls.every(([p,b])=>p!=="/connections" && !b)).toBe(true);
});
it("в визуальном редакторе сохраняет источник после переименования и отделяет после смены атома",async()=>{
  api.mockImplementation(async path=>path?.split("?")[0]==="/blocks"?[{...source,connection_kind:undefined,connector:"GitLab"}]:
    path==="/catalog"?{...catalog,atoms:[...catalog.atoms,{...catalog.atoms[0],name:"text.lower"}]}:options);
  await openSource();
  expect(screen.queryByText(/подключение SMTP/i)).toBeNull();
  fireEvent.click(screen.getByText("Все атомы"));
  const row=document.getElementById("loom-step-clean") as HTMLDetailsElement;
  row.open=true;
  fireEvent.change(await within(row).findByLabelText("Название шага"),{target:{value:"Моя подпись"}});
  expect(temporary().connectors).toEqual([pin]);
  fireEvent.change(within(row).getByLabelText("Действие с теми же входами и результатом"),{target:{value:"text.lower@1.0.0"}});
  expect(temporary().connectors).toBeUndefined();
  expect(temporary().presentation?.steps?.clean.title).toBe("Моя подпись");
  expect(screen.getByText(/Теперь это самостоятельные атомы/)).toBeVisible();
});
it("не подтверждает потерянный ответ о сохранении при расхождении источника или подключения",()=>{
  const ex={...v,connectors:[{...pin,connection:account}]};
  const receipt={purpose:v.purpose,text:"",raw:false,saving:{version:1}};
  expect(savedVersion([ex],receipt,ex)).toBe(ex);
  expect(savedVersion([v],receipt,ex)).toBeUndefined();
  expect(savedVersion([{...v,connectors:[pin]}],receipt,ex)).toBeUndefined();
  expect(savedVersion([{...v,connectors:[{...pin,version:3,connection:account}]}],receipt,ex)).toBeUndefined();
});

it("не публикует версию с изменёнными шагами, правами или ответами после одобрения",()=>{
  const before={id:v.document.name,active:null,paused:false,rev:8,history:[],schedules:[],versions:[{...v,status:"tested"}]};
  const item={...v,status:"approved"};
  const ok={...before,rev:9,versions:[item]};
  expect(verifiedRevision(before,ok,1,"approve")).toBe(ok);
  for(const altered of [{...ok,rev:10},{...ok,id:"other"},{...ok,active:1},before,
    ...[{expected:{result:19}},{scope:["http"]},{document:{...item.document,steps:[]}},
      {http:{reads:[{step:"get",url:"https://other.invalid/",body:"different"}]}},
      {connectors:[pin]},{plan:{...plan,hash:"other"}}].map(patch=>({...ok,versions:[{...item,...patch}]}))
  ])expect(()=>verifiedRevision(before,altered,1,"approve")).toThrow(/состав или статус/);
  const published={...ok,active:1,rev:10,versions:[v]};
  expect(verifiedRevision(ok,published,1,"publish")).toBe(published);
  expect(()=>verifiedRevision(ok,{...published,active:null},1,"publish")).toThrow(/состав или статус/);
});
it("при отсутствии исходной версии ждёт повторной сверки или явного отделения атомов",async()=>{
  writeDraft("letters",{text:pretty({...draft,connectors:[pin]}),raw:false,purpose:"Черновик"});
  let available=false;
  api.mockImplementation(async path=>path?.split("?")[0]==="/blocks"?(available?[source]:[]):path==="/catalog"?catalog:options);
  render(<FormulaWorkspace data={{...data,editor_schema:1}} tasks={[]} skill="letters"/>);
  fireEvent.click(screen.getByText(/Продолжить черновик/));
  await screen.findByText("Обновить коннекторы");
  fireEvent.click(screen.getByText("Перейти к проверке"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Обновите коннекторы");
  expect(temporary().connectors).toEqual([pin]);
  expect(api.mock.calls.some(([path])=>path==="/validate")).toBe(false);
  available=true;
  fireEvent.click(screen.getByText("Обновить коннекторы"));
  expect(await screen.findByText("Почта · Подготовить письмо · v2")).toBeVisible();
  expect(screen.queryByRole("alert")).toBeNull();
  fireEvent.click(screen.getByText("Оставить только атомы"));
  expect(temporary().connectors).toBeUndefined();
  expect(temporary().document).toEqual(draft.document);
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});
it("открывает ссылку на точную версию и проверяет её только по кнопке",async()=>{
  const name=v.document.name;
  const other={...v,version:2,status:"tested",plan:{...plan,hash:"second"},sample:{line:"new"}};
  const d={id:name,active:1,paused:false,rev:5,versions:[v,other],history:[],schedules:[]};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:"letters",version:1,rev:1,hash:plan.hash}]};
  api.mockImplementation(async path=>path==="/definitions/"+name?d:path==="/simulate"?
    {status:"succeeded",hash:"second",outputs:other.expected,completed:2,total:2}:options);
  const previous=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&formula="+name+"&version=2");
  try{
    render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
    expect(await screen.findByLabelText("Версия")).toHaveValue("2");
    expect(screen.getByText(/скил использует v1/)).toBeVisible();
    expect(screen.getByRole("link",{name:"Ссылка на версию"})).toHaveAttribute("href",location.search);
    expect(api.mock.calls.filter(([path])=>path?.startsWith("/definitions/"))).toHaveLength(1);
    expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
    fireEvent.click(screen.getByText("Проверить формулу"));
    expect(await screen.findByText(/выполнено 2 из 2/)).toBeVisible();
    expect(api.mock.calls.filter(([,body])=>body)).toEqual([["/simulate",{document:v.document,sample:other.sample}]]);
    fireEvent.change(screen.getByLabelText("Версия"),{target:{value:"1"}});
    expect(screen.queryByText(/выполнено 2 из 2/)).toBeNull();
    expect(screen.getByText("Подключена к скилу")).toBeVisible();
  }finally{history.replaceState(null,"",previous);}
});
it("не открывает по ссылке формулу, которую к скилу не подключали",async()=>{
  const previous=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&formula=another&version=1");
  try{
    render(<FormulaWorkspace data={data} tasks={[]} skill="letters"/>);
    expect(await screen.findByRole("alert")).toHaveTextContent("Не удалось открыть версию");
    expect(api.mock.calls.every(([path,body])=>path==="/binding-options/letters" && !body)).toBe(true);
  }finally{history.replaceState(null,"",previous);}
});
it("изолирует черновики разных скилов, сохраняет правки в обоих режимах и защищает их от замены",async()=>{
  const s=render(<FormulaWorkspace data={data} tasks={[]} skill="first"/>);
  fireEvent.click(screen.getByText("Открыть пример"));
  fireEvent.click(await screen.findByText("Исходный код"));
  const source=screen.getByLabelText(/Документ, пример/);
  expect(JSON.parse((source as HTMLTextAreaElement).value)).toEqual(draft);
  fireEvent.change(source,{target:{value:pretty({...draft,document:{...draft.document,name:"mine"}})}});
  fireEvent.click(screen.getByText("Визуальный редактор"));
  expect(screen.getByLabelText("Имя формулы")).toHaveValue("mine");
  fireEvent.change(screen.getByLabelText("Имя формулы"),{target:{value:"mine2"}});
  fireEvent.click(screen.getByText("Исходный код"));
  expect(JSON.parse((screen.getByLabelText(/Документ, пример/) as HTMLTextAreaElement).value).document.name).toBe("mine2");
  s.unmount();
  const other=render(<FormulaWorkspace data={data} tasks={[]} skill="second"/>);
  expect(screen.queryByText(/Продолжить черновик/)).toBeNull();
  other.unmount();
  render(<FormulaWorkspace data={data} tasks={[]} skill="first"/>);
  fireEvent.click(screen.getByText(/Создать формулу/));
  fireEvent.click(screen.getByText("Оставить и открыть"));
  expect((await screen.findByLabelText(/Документ, пример/) as HTMLTextAreaElement).value).toContain("mine2");
  fireEvent.click(screen.getByText("Визуальный редактор"));
  expect(await screen.findByLabelText("Имя формулы")).toHaveValue("mine2");
  expect(api.mock.calls.every(c=>!c[1])).toBe(true);
});
it("не пропускает некорректные связи, ветки и зависимости в визуальный редактор",()=>{
  for(const extra of [{depends_on:"bad"},{with:{text:{ref:32}}},{control:{op:"switch",cases:{x:2}}}]){
    const doc=structuredClone(draft);
    Object.assign(doc.document.steps[0],extra);
    expect(parseDraft(pretty(doc))).toBeUndefined();
  }
});
it("показывает настоящий порядок независимых проверок и отделяет клик Safari от атомов",()=>{
  const nodes=flow.document.steps.map((s,i)=>({id:s.id,atom:{name:s.use.split("@")[0],version:"1.0.0",effect:"pure"},
    dependencies:i===3?["repository","sender","channel"]:[]}));
  render(<FormulaMap doc={flow.document} plan={{hash:"abc",outputs:{actions:"array"},nodes:nodes.reverse()}} example={flow.expected}/>);
  expect(screen.getAllByText("Источник не подтверждён")).toHaveLength(4);
  expect(screen.queryByText("Атом ассистента")).toBeNull();
  expect(screen.getByText(/После шагов 1, 2, 3/)).toBeVisible();
  expect(screen.queryByText("Проверить канал или директ")).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:/assistant.match_channel@1.0.0/}));
  expect(screen.getByLabelText("Подробности шага 1")).toBeVisible();
  expect(screen.getByText(/шаг 4, поле/)).toBeVisible();
  expect(screen.queryByText(/Safari|Учебное сообщение|Где написали/)).toBeNull();
  expect(api).not.toHaveBeenCalled();
});
it("подписи любой формулы идут из её версии, а не из имени скила",()=>{
  const presentation={steps:{clean:{title:"Подготовить адрес",description:"Уберите пробелы перед проверкой адреса."}},
    inputs:{text:"Адрес получателя"},outputs:{result:"Длина адреса"}};
  render(<FormulaMap doc={draft.document} plan={plan} presentation={presentation}/>);
  expect(screen.getByText("Подготовить адрес")).toBeVisible();
  expect(screen.getByText(/Уберите пробелы/)).toBeVisible();
  expect(screen.getByText("Адрес получателя")).toHaveTextContent("Подпись автора · Адрес получателя");
  expect(screen.getByText("Адрес получателя").parentElement).toHaveTextContent("text · текст");
  expect(screen.getByText("Длина адреса")).toHaveTextContent("Подпись автора · Длина адреса");
  expect(screen.getByText("Длина адреса").parentElement).toHaveTextContent("result · целое число");
  fireEvent.click(screen.getByText("Подготовить адрес"));
  expect(screen.getByText("text.trim@1.0.0")).toBeVisible();
  expect(screen.getByText(/Название задал автор/)).toBeVisible();
});
it("по умолчанию предлагает подходящее поле и подключает только по явному выбору",async()=>{
  render(<SkillBinding skill="letters" name="count-letters" v={v}/>);
  expect(await screen.findByLabelText("Источник входа text")).toHaveValue("line");
  expect(api).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByText(/Подключить формулу ·/));
  await waitFor(()=>expect(api).toHaveBeenCalledWith("/bind",expect.objectContaining({skill:"letters",defaults:{},mapping:{text:"line"}})));
});
it("не предлагает автозапуск с обязательными параметрами без значений",async()=>{
  api.mockResolvedValue({...options,event_only:true,event_inputs_required:["line"]});
  render(<SkillBinding skill="inbox" name="read-message" v={{...v,inputs:{event:"object"}}}/>);
  expect(await screen.findByText(/Обязательные поля · line/)).toBeVisible();
  expect(screen.queryByRole("button",{name:/Подключить/})).toBeNull();
});

it("не заменяет независимый эталон неверным ответом симуляции",async()=>{
  api.mockImplementation(async path=>path==="/catalog"?catalog:path==="/validate"?{plan}:
    path==="/simulate"?{status:"succeeded",outputs:{result:99},hash:plan.hash}:options);
  render(<FormulaWorkspace data={data} tasks={[]} skill="letters"/>);
  fireEvent.click(screen.getByText("Открыть пример"));
  fireEvent.click(await screen.findByText("Перейти к проверке"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  expect(await screen.findByText(/Ответ отличается от эталона/)).toBeVisible();
  expect(screen.queryByRole("button",{name:/Сохранить и сверить|Принять ответ/})).toBeNull();
  expect(api.mock.calls.some(([path])=>path==="/draft"||path==="/version")).toBe(false);
  fireEvent.click(screen.getByText("Вернуться к шагам"));
  fireEvent.click(screen.getByText("Исходный код"));
  expect(JSON.parse((screen.getByLabelText(/Документ, пример/) as HTMLTextAreaElement).value).expected).toEqual({result:12});
});

it("сравнивает все выходы, сохраняя типы и порядок списков",async()=>{
  const {sameResult}=await import("./FormulaTrial");
  expect(sameResult({x:[{a:1,b:2},null]},{x:[{b:2,a:1},null]})).toBe(true);
  expect(sameResult({x:[1,2]},{x:[2,1]})).toBe(false);
  expect(sameResult({x:1},{x:"1"})).toBe(false);
  expect(sameResult({x:{}},{x:[]})).toBe(false);
  expect(sameResult({x:0},{x:0,y:null})).toBe(false);
});

it.each(["","{ broken"])("сохраняет незаконченный исходник без связи с каталогом · %j",async text=>{
  const first=render(<FormulaWorkspace data={data} tasks={[]} skill="name"/>);
  fireEvent.click(screen.getByText("Открыть пример"));
  fireEvent.click(await screen.findByText("Исходный код"));
  fireEvent.change(screen.getByLabelText(/Документ, пример/),{target:{value:text}});
  first.unmount();
  api.mockClear();
  render(<FormulaWorkspace data={{...data,state:"offline"}} tasks={[]} skill="name"/>);
  fireEvent.click(screen.getByText("Продолжить черновик"));
  expect(screen.getByLabelText(/Документ, пример/)).toHaveValue(text);
  expect(screen.getByText("Перейти к проверке")).toBeDisabled();
  expect(api).not.toHaveBeenCalled();
});

it.each(["/draft","/version"])("после потери ответа %s сверяет точную версию без второй записи",async loss=>{
  const state={...data,editor_schema:1,draft_receipts:true};
  let stored:Record<string,unknown>|undefined;
  const first=render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
  api.mockImplementation(async (path,body)=>{
    if(path==="/catalog")return catalog;
    if(path==="/validate")return {plan};
    if(path==="/simulate")return {status:"succeeded",hash:plan.hash,outputs:draft.expected};
    if(path==="/draft"){
      stored={...v,...readExample(body),status:"draft"};
      if(loss===path)throw Error("offline");
    }
    if(path==="/version"){stored={...stored,status:"tested"};throw Error("offline");}
    if(path==="/draft"||path?.startsWith("/definitions/"))return {id:draft.document.name,rev:3,
      versions:[stored,{...v,version:2,save_id:"another"}],history:[],schedules:[]};
    return options;
  });
  fireEvent.click(screen.getByText("Открыть пример"));
  fireEvent.click(await screen.findByText("Перейти к проверке"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  fireEvent.click(await screen.findByText("Сохранить и сверить с эталоном"));
  await screen.findByText("Сверить с сервером");
  first.unmount();
  const before=api.mock.calls.filter(([,body])=>body).length;
  render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
  fireEvent.click(screen.getByText("Сверить с сервером"));
  expect(await screen.findByLabelText("Версия")).toHaveValue("1");
  expect(screen.getByText(loss==="/draft"?"Проверить по эталону":"Одобрить и опубликовать")).toBeVisible();
  expect(api.mock.calls.filter(([,body])=>body)).toHaveLength(before);
  expect(screen.queryByText("Сверить с сервером")).toBeNull();
});

it("не удаляет новый черновик после запоздалого ответа от закрытого редактора",async()=>{
  const state={...data,editor_schema:1,draft_receipts:true};
  const {readDraft,writeDraft}=await import("../loomDraft");
  let finish:()=>void=()=>{};
  const first=render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
  api.mockImplementation(async (path,body)=>{
    if(path==="/catalog")return catalog;
    if(path==="/validate")return {plan};
    if(path==="/simulate")return {status:"succeeded",hash:plan.hash,outputs:draft.expected};
    if(path==="/draft"){
      await new Promise<void>(resolve=>{finish=resolve;});
      return {id:draft.document.name,rev:1,versions:[{...v,...readExample(body),status:"tested"}]};
    }
    return options;
  });
  fireEvent.click(screen.getByText("Открыть пример"));
  fireEvent.click(await screen.findByText("Перейти к проверке"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  fireEvent.click(await screen.findByText("Сохранить и сверить с эталоном"));
  expect(readDraft("letters")?.saving?.id).toBeTruthy();
  first.unmount();
  const replacement={text:"other",purpose:"later",raw:true};
  writeDraft("letters",replacement);
  finish();
  await new Promise(resolve=>setTimeout(resolve,0));
  expect(readDraft("letters")).toEqual(replacement);
});

it("продолжает запуск только по кнопке и повторяет тот же идентификатор",async()=>{
  const {readRun,writeRun}=await import("../loomDraft");
  const request={name:"resume",version:3,inputs:{line:"text"},command:crypto.randomUUID()};
  writeRun("letters",request);
  api.mockImplementation(async path=>path==="/run"?{id:"run",name:"resume",version:3}:options);
  render(<FormulaWorkspace data={data} tasks={[]} skill="letters"/>);
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  fireEvent.click(screen.getByText("Повторить тот же запрос"));
  await waitFor(()=>expect(readRun("letters")).toBeUndefined());
  expect(api).toHaveBeenCalledWith("/run",request);
});

it("показывает конфликт сохранения без замены черновика и без повторной записи",async()=>{
  const {readDraft}=await import("../loomDraft");
  api.mockImplementation(async path=>{
    if(path==="/catalog")return catalog;
    if(path==="/validate")return {plan};
    if(path==="/simulate")return {status:"succeeded",hash:plan.hash,outputs:draft.expected};
    if(path==="/draft")throw Error('{"detail":"stale"}');
    if(path?.startsWith("/definitions/"))return {id:draft.document.name,rev:7,versions:[v]};
    return options;
  });
  render(<FormulaWorkspace data={{...data,draft_receipts:true}} tasks={[]} skill="letters"/>);
  fireEvent.click(screen.getByText("Открыть пример"));
  fireEvent.click(await screen.findByText("Перейти к проверке"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  fireEvent.click(await screen.findByText("Сохранить и сверить с эталоном"));
  fireEvent.click(await screen.findByText("Подготовить новую версию"));
  expect(screen.getByLabelText("Имя формулы")).toHaveValue(draft.document.name);
  expect(readDraft("letters")?.base?.rev).toEqual(7);
  expect(readDraft("letters")?.saving).toBeUndefined();
  expect(api.mock.calls.filter(([p])=>p==="/draft")).toHaveLength(1);
});

it("открывает рабочую формулу, позволяет явно выбрать обновление и сохранить изменения без переключения",async()=>{
  const full=readExample((await import("../../../server/skills/oms-mr-approve/flow-v2.json")).default);
  const name=flow.document.name;
  function explain(doc:typeof flow.document){
    return {hash:"hash-"+doc.steps.length,outputs:{},nodes:doc.steps.map(s=>({id:s.id,
      atom:{name:s.use.split("@")[0],version:"1.0.0",effect:"pure"},dependencies:[]}))};
  }
  const base={...v,...flow,inputs:flow.document.inputs,managed:true,plan:explain(flow.document)};
  const next={...base,...full,version:2,status:"tested",plan:explain(full.document)};
  const d={id:name,rev:6,active:1,paused:false,versions:[base,next],history:[],schedules:[]};
  const state={...data,editor_schema:1,draft_receipts:true,definitions:[d],bindings:[{name,skill:name,version:1,rev:1,hash:base.plan.hash}],
    managed_templates:[{skill:name,template:"old",operations:[],current:false,editor_version:2}]};
  let stored:Record<string,unknown>|undefined;
  api.mockImplementation(async (path,body)=>{
    if(path==="/catalog")return catalog;
    if(path==="/definitions/"+name)return d;
    if(path==="/validate")return {plan:explain(readExample(body).document)};
    if(path==="/simulate")return {hash:"hash-13",status:"succeeded",outputs:full.expected,completed:13,total:13};
    if(path==="/draft"){
      const payload=readExample(body);
      stored={...next,...payload,status:"draft",version:3,plan:explain(payload.document)};
      return {...d,rev:7,versions:[...d.versions,stored]};
    }
    if(path==="/version")return {...d,rev:8,versions:[...d.versions,{...stored,status:"tested"}]};
    return {...options,blocks:["managed"]};
  });
  render(<FormulaWorkspace data={state} skill={name} tasks={[]}/>);
  expect(await screen.findByText("Формула · "+name+" v1")).toBeVisible();
  fireEvent.click(await screen.findByText("Посмотреть обновление формулы"));
  expect(await screen.findByLabelText("Версия")).toHaveValue("2");
  fireEvent.click(screen.getByText("Редактировать формулу"));
  await screen.findByText(/Редактор формулы · шагов 12/);
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  fireEvent.click(screen.getByText("Добавить шаг"));
  const search=await screen.findByLabelText("Поиск атома");
  await waitFor(()=>expect(search).toHaveFocus());
  fireEvent.change(screen.getByLabelText("Куда вставить шаг"),{target:{value:"click_approve"}});
  fireEvent.change(search,{target:{value:"text.trim"}});
  fireEvent.click(screen.getByText("text.trim@1.0.0"));
  const inserted=document.getElementById("loom-step-step13") as HTMLDetailsElement;
  await waitFor(()=>expect(inserted.open).toBe(true));
  fireEvent.change(inserted.querySelector('[aria-label="Источник text"]')!,{target:{value:"steps.url"}});
  fireEvent.click(screen.getByText("Проверить изменения"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  fireEvent.click(await screen.findByText("Сохранить новую версию"));
  expect(await screen.findByText(/Сохранена и проверена версия v3/)).toBeVisible();
  expect(screen.getByLabelText("Версия")).toHaveValue("3");
  const doc=stored!.document as typeof full.document;
  expect(doc.steps[8]).toMatchObject({id:"step13",use:"text.trim@1.0.0",with:{text:{ref:"steps.url"}}});
  expect(doc.steps[9]).toMatchObject({id:"click_approve",depends_on:["step13"]});
  expect(api.mock.calls.filter(([,body])=>body).map(([p])=>p)).toEqual(["/validate","/simulate","/draft","/version"]);
  expect(api).toHaveBeenCalledWith("/version",{name,rev:7,version:3,action:"test"});
  expect(d.active).toBe(1);
});

it("прямая ссылка в редактор не затирает незаконченный черновик и не запускает формулу",async()=>{
  const {writeDraft,readDraft}=await import("../loomDraft");
  const old={text:"{",purpose:"Мой черновик",raw:true};
  writeDraft("letters",old);
  const name=v.document.name;
  const d={id:name,active:1,paused:false,rev:5,versions:[v],history:[],schedules:[]};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:"letters",version:1,rev:1,hash:plan.hash}]};
  api.mockImplementation(async path=>path==="/definitions/"+name?d:options);
  const previous=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&formula="+name+"&version=1&mode=edit");
  try{
    render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
    await screen.findByText("Заменить черновик");
    expect(readDraft("letters")).toEqual(old);
    fireEvent.click(screen.getByText("Оставить и открыть"));
    expect(screen.getByLabelText(/Документ, пример/)).toHaveValue("{");
    expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  }finally{history.replaceState(null,"",previous);}
});

it("переходит к шагу после получения версий, без ложного предупреждения и повторного запроса",async()=>{
  let loaded!:(items:unknown[])=>void;
  const delayed=new Promise<unknown[]>(resolve=>{loaded=resolve;});
  const name=v.document.name;
  const d={id:name,active:1,paused:false,rev:5,versions:[{...v,connectors:[pin]}],history:[],schedules:[]};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:"letters",version:1,rev:1,hash:plan.hash}]};
  api.mockImplementation(async path=>path==="/definitions/"+name?d:path==="/catalog"?catalog:
    path?.startsWith("/blocks?")?delayed:options);
  const previous=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&formula="+name+"&version=1&step=count");
  try{
    render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
    const view=within(await screen.findByLabelText("Формула AtomLoom"));
    expect(view.getByText("Сверяю версии коннекторов…")).toBeVisible();
    expect(view.queryByText(/Не удалось сверить все блоки/)).toBeNull();
    expect(view.queryByLabelText("Подробности шага 2")).toBeNull();
    loaded([source]);
    expect(await view.findByLabelText("Подробности шага 2")).toBeVisible();
    await waitFor(()=>expect(document.querySelector(".formula-node[aria-expanded=true]")).toHaveFocus());
    expect(api.mock.calls.filter(([path])=>path?.startsWith("/blocks?"))).toHaveLength(1);
    expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  }finally{history.replaceState(null,"",previous);}
});

it.each([false,true])("ссылка раскрывает указанную группу и шаг, режим редактирования %s",async edit=>{
  const name=v.document.name;
  const [first,last]=v.document.steps;
  const presentation={steps:{[first.id]:{group:"Вход"},[last.id]:{group:"Расчёт"}}};
  const d={id:name,active:1,paused:false,rev:5,versions:[{...v,presentation}],history:[],schedules:[]};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:"letters",version:1,rev:1,hash:plan.hash}]};
  api.mockImplementation(async path=>path==="/definitions/"+name?d:path==="/catalog"?catalog:options);
  const previous=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&formula="+name+"&version=1&step="+last.id+(edit?"&mode=edit":""));
  try{
    render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
    await waitFor(()=>expect(document.querySelectorAll<HTMLDetailsElement>(".loom-stage")[1]?.open).toBe(true));
    if(edit)expect(document.getElementById("loom-step-"+last.id)).toHaveAttribute("open");
    else expect(screen.getByRole("link",{name:"Ссылка на шаг"})).toHaveAttribute("href",location.search);
    expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  }finally{history.replaceState(null,"",previous);}
});

it("сравнивает по явному запросу обе версии на одном сообщении и сбрасывает устаревший результат",async()=>{
  const name=v.document.name;
  const other={...v,version:2,status:"tested",plan:{...plan,hash:"second"}};
  const d={id:name,active:1,paused:false,rev:5,versions:[v,other],history:[],schedules:[]};
  const rule={id:"first",rev:4,name:"Входящие",enabled:true};
  const source={source:"chat",label:"Чат",rules:[{...rule,enabled:false,id:"off"},rule]};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:"letters",version:1,rev:1,hash:plan.hash}],
    managed_templates:[{skill:"letters",template:"example",operations:[],message_preview:source}]};
  const result={allowed:true,total:2,completed:2,channel:true,sender:true,repository:true};
  api.mockImplementation(async path=>path==="/definitions/"+name?d:path==="/inbox-preview"?
    {matched:true,group:2,working:{...result,version:1,hash:plan.hash},candidate:{...result,version:2,hash:"second"}}:options);
  const previous=location.href;
  history.replaceState(null,"","?page=skills&skill=letters&tab=formula&formula="+name+"&version=2");
  try{
    render(<FormulaWorkspace data={state} tasks={[]} skill="letters"/>);
    fireEvent.click(await screen.findByText("Проверить на сообщении из Чат"));
    const input=screen.getByLabelText("Ссылка на сообщение в Чат");
    const post="https://example.test/post";
    fireEvent.change(input,{target:{value:post}});
    expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
    fireEvent.click(screen.getByText("Сравнить с рабочей версией"));
    await screen.findByText("Проверяемая v2");
    expect(screen.getByText("Рабочая v1")).toBeVisible();
    expect(screen.getAllByText("Условия выполнены")).toHaveLength(2);
    expect(api.mock.calls.filter(([,body])=>body)).toEqual([["/inbox-preview",{rule_id:"first",rev:4,post_url:post,
      candidate:{name,version:2,hash:"second"}}]]);
    fireEvent.change(input,{target:{value:post+"2"}});
    expect(screen.queryByText("Проверяемая v2")).toBeNull();
    api.mockResolvedValueOnce({working:{version:1,hash:"stale"}});
    fireEvent.click(screen.getByText("Сравнить с рабочей версией"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Условия изменились");
    expect(screen.queryByText("Рабочая v1")).toBeNull();
  }finally{history.replaceState(null,"",previous);}
});

it("редактирует и проверяет закреплённую версию даже при наличии более нового шаблона",async()=>{
  const name=v.document.name;
  const d={id:name,rev:6,active:1,paused:false,versions:[v],history:[],schedules:[]};
  const meta={skill:"any-skill",template:"old",editor_template:"letters-full",operations:[],expanded:false};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:meta.skill,version:1,rev:1,hash:plan.hash}],managed_templates:[meta]};
  api.mockImplementation(async path=>path==="/definitions/"+name?d:path==="/catalog"?catalog:{...options,blocks:["managed"]});
  render(<FormulaWorkspace skill={meta.skill} tasks={[]} data={state}/>);
  expect(await screen.findByText("Формула · "+name+" v1")).toBeVisible();
  fireEvent.click(screen.getByText("Проверить на примере"));
  expect(await screen.findByText(/сохранённый в версии v1/)).toBeVisible();
  fireEvent.click(screen.getByText("← К формуле скила"));
  fireEvent.click(screen.getByText("Редактировать формулу"));
  await screen.findByLabelText("Имя формулы");
  fireEvent.click(screen.getByText("Исходный код"));
  const code=screen.getByLabelText(/Документ, пример/) as HTMLTextAreaElement;
  expect(JSON.parse(code.value).document).toEqual(v.document);
  expect(api.mock.calls.some(([path])=>path.startsWith("/templates/"))).toBe(false);
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});

it("в общей библиотеке всегда открывает активную редакцию, даже если есть новый черновик",async()=>{
  const name=v.document.name;
  const next={...v,version:2,status:"tested",managed:true,plan:{...plan,hash:"b"}};
  const d={id:name,rev:6,active:1,paused:false,versions:[v,next],history:[],schedules:[]};
  const state={...data,editor_schema:1,definitions:[d],bindings:[{name,skill:name,version:1,rev:1,hash:plan.hash}],
    managed_templates:[{skill:name,template:"first",editor_template:"full",expanded_version:2,operations:[]}]};
  api.mockResolvedValue(d);
  render(<FormulaWorkspace data={state} tasks={[]}/>);
  fireEvent.click(screen.getByText(v.purpose));
  expect(await screen.findByLabelText("Версия")).toHaveValue("1");
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});

it("правит вызов коннектора как один шаг и проверяет именно изменённые входы",async()=>{
  api.mockImplementation(async path=>path?.split("?")[0]==="/blocks"?[source]:path==="/catalog"?catalog:path==="/validate"?{plan}:options);
  await openSource();
  const flow=screen.getByLabelText("Сценарий формулы");
  expect(flow.querySelectorAll(".call-heading")).toHaveLength(1);
  expect(flow.querySelector("a")).toHaveAttribute("href","?page=connectors&block=mail&blockVersion=2");
  fireEvent.click(flow.querySelector("summary")!);
  const input=await within(flow).findByRole("combobox");
  fireEvent.change(input,{target:{value:""}});
  fireEvent.change(within(flow).getByRole("textbox"),{target:{value:"  смена источника  "}});
  expect(temporary().document.steps[0].with?.text.value).toBe("  смена источника  ");
  expect(temporary().connectors).toEqual([pin]);
  fireEvent.click(screen.getByText("Исходный код"));
  const code=screen.getByLabelText(/Формула с коннекторами/) as HTMLTextAreaElement;
  expect(JSON.parse(code.value).steps).toEqual([{call:"mail@2",with:{text:{value:"  смена источника  "}}}]);
  const original=code.value;
  fireEvent.change(code,{target:{value:original.replace("mail@2","mail@3")}});
  expect(screen.getByText("Перейти к проверке")).toBeDisabled();
  expect(readDraft("letters")?.compositionText).toContain("mail@3");
  fireEvent.click(screen.getByText("Применить код"));
  expect(screen.getByRole("alert")).toHaveTextContent("mail@3");
  expect(temporary().connectors).toEqual([pin]);
  fireEvent.change(code,{target:{value:original.replace("смена источника","новый вход")}});
  fireEvent.click(screen.getByText("Применить код"));
  expect(readDraft("letters")?.compositionText).toBeUndefined();
  fireEvent.click(screen.getByText("Перейти к проверке"));
  await screen.findByText("Пробный запуск");
  expect(api).toHaveBeenCalledWith("/validate",expect.objectContaining({connectors:[pin],
    document:expect.objectContaining({steps:[expect.objectContaining({with:{text:{value:"  новый вход  "}}}),draft.document.steps[1]]})}));
});

it("переносит компактный JSON в пустой редактор скила без переноса примера и подключения",async()=>{
  let release!:(data:typeof catalog)=>void;
  const pending=new Promise<typeof catalog>(resolve=>{release=resolve;});
  api.mockImplementation(async path=>path?.split("?")[0]==="/blocks"?[source]:path==="/catalog"?pending:options);
  render(<FormulaWorkspace data={{...data,editor_schema:1}} tasks={[]} skill="letters"/>);
  fireEvent.click(await screen.findByText("Создать формулу →"));
  fireEvent.click(screen.getByText("Исходный код"));
  const document={...draft.document,name:"copied",steps:[{call:"mail@2",with:{text:{ref:"inputs.text"}}}]};
  fireEvent.change(screen.getByLabelText(/Документ, пример/),{target:{value:pretty(document)}});
  fireEvent.click(screen.getByText("Импортировать документ из Studio"));
  expect(screen.getByText("Сверяю версии…")).toBeDisabled();
  expect(api.mock.calls.filter(([path])=>path==="/catalog")).toHaveLength(1);
  release(catalog);
  expect(await screen.findByLabelText("Сценарий формулы")).toBeVisible();
  expect(temporary().connectors).toEqual([pin]);
  expect(temporary().document).toEqual({...draft.document,name:"copied"});
  expect(temporary().expected).toEqual({});
  expect(temporary().sample).toEqual({text:""});
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});

it("держит незавершённый код коннекторов в черновике при выходе и запрещает пробу прежних входов",async()=>{
  api.mockImplementation(async path=>path?.split("?")[0]==="/blocks"?[source]:path==="/catalog"?catalog:options);
  await openSource();
  fireEvent.click(screen.getByText("Исходный код"));
  fireEvent.change(screen.getByLabelText(/Формула с коннекторами/),{target:{value:"{"}});
  fireEvent.click(screen.getByText("Вернуться без публикации"));
  fireEvent.click(screen.getByText(/Продолжить черновик/));
  expect(await screen.findByLabelText(/Формула с коннекторами/)).toHaveValue("{");
  expect(screen.getByText("Проверить изменения")).toBeDisabled();
  expect(screen.getByText("Визуальный редактор")).toBeDisabled();
  fireEvent.click(screen.getByText("Отменить правки кода"));
  expect(screen.getByText("Проверить изменения")).toBeEnabled();
  expect(temporary().connectors).toEqual([pin]);
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});

it("открывает HTTP-версию в редакторе с ответами примера, показывает права отдельно от проверки и запрещает прямой запуск",async()=>{
  const url="https://warehouse.invalid/open";
  const get={name:"http.get",version:"1.0.0",effect:"read",inputs:{url:"string"},output:"string"};
  const ex={document:{schema:1,name:"warehouse-read",inputs:{target:"string"},steps:[
    {id:"lookup",use:"http.get@1.0.0",with:{url:{ref:"inputs.target"}}}
  ],outputs:{body:{ref:"steps.lookup"}}},sample:{target:url},expected:{body:"ok"},
    http:{reads:[{step:"lookup",url,body:"ok"}]},version:1,status:"published",hybrid:false,purpose:"",scope:["network.get"],
    inputs:{target:"string"},plan:{nodes:[{id:"lookup",atom:get,dependencies:[]}],outputs:{body:"string"},hash:"a".repeat(64)}};
  const name=ex.document.name;
  const definition={id:name,rev:4,paused:false,active:1,versions:[ex],history:[],schedules:[]};
  const binding={name,hash:ex.plan.hash,rev:2,version:1,skill:"warehouse",mapping:{target:"line"},defaults:{}};
  api.mockImplementation(async path=>{
    if(path==="/definitions/"+name)return definition;
    if(path==="/binding-options/warehouse")return {...options,binding};
    if(path==="/http-profiles")return {get};
    if(path==="/catalog")return catalog;
    if(path==="/simulate")return {status:"succeeded",hash:ex.plan.hash,outputs:ex.expected,completed:1,total:1};
    if(path==="/select-execution")return {binding_rev:2,mode:"wait_owner",message:"Разрешение отсутствует."};
    throw Error("unexpected "+path);
  });
  render(<FormulaWorkspace data={{...data,definitions:[definition],bindings:[binding],binding_preview:true}} tasks={[]} skill="warehouse"/>);
  fireEvent.click(await screen.findByText("Проверить с данными скила"));
  fireEvent.click(screen.getByText("Проверить разрешение на HTTP"));
  expect(await screen.findByText("Разрешение отсутствует.")).toBeVisible();
  expect(api.mock.calls.filter(([,body])=>body)).toEqual([["/select-execution",{skill:"warehouse",rev:2,inputs:{}}]]);
  fireEvent.click(screen.getByText("Проверить на примере"));
  fireEvent.click(await screen.findByText("Пробный запуск"));
  await waitFor(()=>expect(api).toHaveBeenCalledWith("/simulate",{saved:{name,version:1,hash:ex.plan.hash},sample:ex.sample}));
  expect(screen.queryByText("Выполнить отдельно от скила")).toBeNull();
  fireEvent.click(screen.getByText("К версии"));
  fireEvent.click(document.querySelector(".formula-node")!);
  fireEvent.click(screen.getByText("Редактировать шаг →"));
  expect(await screen.findByLabelText("Самостоятельная формула HTTP")).toBeVisible();
  await waitFor(()=>expect(document.querySelector("#loom-step-lookup summary")).toHaveFocus());
  expect(screen.getByLabelText("Ответ HTTP для примера")).toHaveValue("ok");
  expect(screen.getByLabelText("По открытой формуле")).toHaveTextContent("http.get@1.0.0");
  expect(api.mock.calls.some(([p])=>p==="/run"||p==="/http-execute")).toBe(false);
});
