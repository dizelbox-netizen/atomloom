import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { loomApi } from "../api";
import { blank, parseDraft, type Atom, type Catalog, type Draft } from "../formulaEditor";
import { connectorDraft, connectorOrigins, detachConnectors, extractConnector, insertConnector, type Connector } from "../formulaBlocks";
import FormulaBlocks from "./FormulaBlocks";

vi.mock("../api",()=>({loomApi:vi.fn()}));
vi.mock("./ConnectorSettings",()=>({default:({connector}:{connector:string})=><div>Настройка · {connector}</div>}));
const api=vi.mocked(loomApi);
beforeEach(()=>{api.mockReset();});

const trim="text.trim@1.0.0", upper="text.upper@1.0.0", join="text.join@1.0.0";
const catalog:Catalog={origins:{"text.trim@1.0.0":"library","text.upper@1.0.0":"library","text.join@1.0.0":"library"},operators:[],atoms:["text.trim","text.upper","text.join","host.local","assistant.helper",
  "custom.local","text.private","browser.open"].map((name):Atom=>({name,version:"1.0.0",effect:name==="text.private"?"read":"pure",
    inputs:name==="text.join"?{left:"string",right:"string"}:{text:"string"},output:"string"}))};
const managed={atom:"custom.local@1.0.0",step:"local",action:"custom",effect:"pure",title:"Локальный шаг",description:""};
const original:Draft={
  document:{schema:1,name:"source",inputs:{item:"string"},steps:[
    {id:"item",use:trim,with:{text:{ref:"inputs.item"}}},
    {id:"clean",use:trim,with:{text:{ref:"steps.item"}}},
    {id:"upper",use:upper,with:{text:{ref:"inputs.item"}},depends_on:["clean"]},
    {id:"join",use:join,with:{left:{ref:"steps.clean"},right:{ref:"steps.upper"}}},
    {id:"later",use:trim,with:{text:{ref:"steps.upper"}}},
  ],outputs:{caption:{ref:"steps.join"},alias:{ref:"steps.join"},other:{ref:"steps.later"}}},
  presentation:{inputs:{item:"Товар"},outputs:{caption:"Подпись"},
    steps:{item:{title:"Из первого шага"},clean:{group:"Подготовить строку",title:"Очистить"},
      upper:{group:"Подготовить строку"},join:{group:"Подготовить строку"}}},
  sample:{item:"private-example"},expected:{other:"private-output"},
};
function fixture():Connector{
  const extracted=extractConnector(original,catalog,1,3,"block-test");
  return {...extracted,connector:"Почта",title:"Подготовить строку",name:"block-test",hash:"known",rev:1,version:1,
    outputs:{caption:"string",alias:"string",upper:"string"}};
}
function builtin():Connector{
  return {...fixture(),builtin:true,connector:"Примеры",name:"builtin",sample:{item:" first ",item_2:"last"},
    expected:{caption:"firstLAST",alias:"firstLAST",upper:"LAST"}};
}

it("сохраняет внутренние связи, ожидания, имена и подписи выходов и разделяет одноимённые источники",()=>{
  const copy=structuredClone(original);
  const {document:d,presentation:p}=extractConnector(copy,catalog,1,3,"block-test");
  expect(d.inputs).toEqual({item:"string",item_2:"string"});
  expect(p.inputs).toEqual({item:"Из первого шага",item_2:"Товар"});
  expect(d.steps[0].with?.text.ref).toBe("inputs.item");
  expect(d.steps[1].with?.text.ref).toBe("inputs.item_2");
  expect(d.steps[1].depends_on).toEqual(["clean"]);
  expect(d.steps[2]).toEqual(original.document.steps[3]);
  expect(d.outputs).toEqual({caption:{ref:"steps.join"},alias:{ref:"steps.join"},upper:{ref:"steps.upper"}});
  expect(p.outputs?.caption).toBe("Подпись");
  p.steps!.clean.title="Новая подпись";
  expect(copy).toEqual(original);
  expect(extractConnector(copy,catalog,0,4,"whole").document.outputs).toEqual(original.document.outputs);
  expect(()=>extractConnector(copy,catalog,2,3,"wait")).toThrow(/Внешнее ожидание/);
  expect(()=>extractConnector(copy,catalog,3,2,"empty")).toThrow(/по порядку/);
});

it("вставляет повторно с новыми именами и перенаправляет ссылки только внутри копии",()=>{
  const b=builtin(),originalBlock=structuredClone(b);
  const first=insertConnector(blank(),catalog,b,{});
  expect(first.document.outputs).toEqual(b.document.outputs);
  expect(first.expected).toEqual(b.expected);
  expect(first.sample).toEqual(b.sample);
  const second=insertConnector(first,catalog,b,{item:"steps.join"});
  const [clean,cap,combine]=second.document.steps.slice(3);
  expect([clean.id,cap.id,combine.id]).toEqual(["clean_2","upper_2","join_2"]);
  expect(second.connectors).toEqual([
    {name:b.name,version:1,steps:{clean:"clean",upper:"upper",join:"join"}},
    {name:b.name,version:1,steps:{clean:"clean_2",upper:"upper_2",join:"join_2"}},
  ]);
  expect(connectorOrigins(second,[b]).every(r=>!r.changed)).toBe(true);
  expect(clean.with?.text.ref).toBe("steps.join");
  expect(cap.with?.text.ref).toBe("inputs.item_2_2");
  expect(cap.depends_on).toEqual(["clean_2"]);
  expect(combine.with).toEqual({left:{ref:"steps.clean_2"},right:{ref:"steps.upper_2"}});
  expect(second.document.outputs).toEqual(first.document.outputs);
  expect(second.expected).toEqual(first.expected);
  expect(second.presentation?.steps?.clean_2.group).not.toBe(first.presentation?.steps?.clean.group);
  expect(first.document.steps).toHaveLength(3);
  expect(b).toEqual(originalBlock);
  const existing={...blank(),sample:{item:"owner"},expected:{caption:"owner"}};
  const inserted=insertConnector(existing,catalog,b,{});
  expect(inserted.sample.item).toBe("owner");
  expect(inserted.expected).toEqual(existing.expected);
  expect(()=>insertConnector(first,catalog,b,{item:"steps.unknown"})).toThrow(/Источник изменился/);
});

it("отделяет изменённый экземпляр, сохраняя остальные копии и результат",()=>{
  const b=fixture();
  const first=insertConnector(blank(),catalog,b,{});
  const both=insertConnector(first,catalog,b,{item:"steps.join"});
  const independent=structuredClone(both);
  independent.document.steps[3].use=upper;
  independent.connectors![1].connection="a".repeat(64);
  const origins=connectorOrigins(independent,[b]);
  expect(origins.map(r=>r.changed)).toEqual([false,true]);
  const out=detachConnectors(independent,[origins[1]]);
  expect(out.connectors).toEqual(first.connectors);
  expect(out.document).toEqual(independent.document);
  expect(out.presentation?.steps?.clean_2.group).toMatch(/свои шаги/);
  expect(independent.connectors).toHaveLength(2);
  expect(independent.presentation?.steps?.clean_2.group).toContain("v1");
  expect(connectorDraft(b).connectors).toBeUndefined();
  expect(connectorDraft(b,"different").connectors).toEqual(first.connectors);
  expect(extractConnector(both,catalog,0,2,"new")).not.toHaveProperty("connectors");
});

it("проверяет литералы, ожидания, ветки и единое значение для повторного входа",()=>{
  const b=fixture();
  b.document.steps[1].with!.text={ref:"inputs.item"};
  b.document.steps[2].with!.right={value:"fixed"};
  const d=insertConnector(blank(),catalog,b,{});
  const changed=(draft:Draft)=>connectorOrigins(draft,[b])[0].changed;
  d.sample.item="другой пример";
  d.presentation!.steps!.clean.title="Любое описание";
  d.document.steps[0].with!.text={value:"one"};
  expect(changed(d)).toBe(true);
  d.document.steps[1].with!.text={value:"one"};
  expect(changed(d)).toBe(false);
  for(const mutate of [
    (x:Draft)=>{delete x.document.steps[1].depends_on;},
    (x:Draft)=>{x.document.steps[1].control={op:"cache"};},
    (x:Draft)=>{x.document.steps[2].with!.left={ref:"steps.upper"};},
    (x:Draft)=>{x.document.steps[2].with!.right={value:"other"};},
    (x:Draft)=>{x.document.steps.splice(0,1);},
    (x:Draft)=>{for(const s of x.document.steps.slice(0,2))s.with!.text={ref:"steps.upper"};},
  ]){
    const next=structuredClone(d);
    mutate(next);
    expect(changed(next)).toBe(true);
  }
  expect(connectorOrigins(d,[{...b,version:2}])[0].block).toBeUndefined();
});

it("не допускает пересечение вставок и передачу конфигурации подключения через JSON",()=>{
  const b=fixture(), d=insertConnector(blank(),catalog,b,{});
  const ref=d.connectors![0];
  expect(parseDraft(JSON.stringify(d))).toEqual(d);
  for(const refs of [[ref,ref],[{...ref,steps:{a:"clean",b:"clean"}}],[{...ref,version:0}],
    [{...ref,connection:{password:"not-allowed"}}],[{...ref,connection:"private"}],[{...ref,config:{}}]]){
    expect(parseDraft(JSON.stringify({...d,connectors:refs}))).toBeUndefined();
  }
  const many=Array.from({length:32},(_,i)=>({...ref,steps:{clean:"x"+i}}));
  expect(()=>insertConnector({...d,connectors:many},catalog,b,{})).toThrow(/32/);
  expect(parseDraft(JSON.stringify({...d,connectors:[...many,ref]}))).toBeUndefined();
});

it("не переносит локальные операции, неизвестные версии, неверные связи и округлённые числа",()=>{
  for(const use of ["host.local@1.0.0","assistant.helper@1.0.0","browser.open@1.0.0",managed.atom,
    "text.private@1.0.0","text.trim@9.0.0"]){
    const d=structuredClone(original),b=fixture();
    d.document.steps[1].use=use;
    b.document.steps[0].control={op:"if",cases:{else:use}};
    expect(()=>extractConnector(d,catalog,1,3,"invalid",[managed])).toThrow(/библиотеки/);
    expect(()=>insertConnector(blank(),catalog,b,{},[managed])).toThrow(/библиотеки/);
  }
  const broken=fixture();
  broken.document.steps[0].depends_on=["elsewhere"];
  expect(()=>insertConnector(blank(),catalog,broken,{})).toThrow(/Внешнее ожидание/);
  const unknown=fixture();
  unknown.document.outputs.caption.ref="outside.join";
  expect(()=>insertConnector(blank(),catalog,unknown,{})).toThrow(/Проверьте связь/);
  const huge=builtin();
  huge.expected!.caption=Number.MAX_SAFE_INTEGER+1;
  expect(()=>insertConnector(blank(),catalog,huge,{})).toThrow(/точно передать/);
});

function Editor({initial}:{initial:Draft}){
  const [draft,update]=useState(initial);
  return <><FormulaBlocks draft={draft} catalog={catalog} operations={[managed]} update={s=>update(JSON.parse(s))}/>
    <pre data-testid="draft">{JSON.stringify(draft)}</pre></>;
}
const current=():Draft=>JSON.parse(screen.getByTestId("draft").textContent!);
const choose=(name:string,value:string)=>fireEvent.change(screen.getByLabelText(name),{target:{value}});
async function open(initial:Draft,items:Connector[]){
  api.mockResolvedValueOnce(items);
  render(<Editor initial={initial}/>);
  fireEvent.click(screen.getByText(/Коннекторы ·/));
  await waitFor(()=>expect(api).toHaveBeenCalledWith("/blocks"));
  await waitFor(()=>expect(screen.getByText("Обновить список")).toBeEnabled());
}

it("не предлагает архивные операции при вставке",async()=>{
  await open(original,[{...builtin(),archived:true},{...builtin(),name:"demo-old"},fixture()]);
  expect(screen.queryByRole("option",{name:"Примеры"})).toBeNull();
  expect(screen.getByLabelText("Формула коннектора")).toHaveValue("block-test@1");
});

it("сохраняет одну версию после потери ответа и копирует её без примеров или изменения исходника",async()=>{
  await open(original,[]);
  fireEvent.click(screen.getByText("Сохранить свои шаги"));
  choose("Система","Почта");
  choose("Группа шагов","0");
  expect(screen.getByLabelText("Название формулы")).toHaveValue("Подготовить строку");
  api.mockRejectedValueOnce(new Error("offline"));
  fireEvent.click(screen.getByText("Сохранить в коннектор"));
  await screen.findByRole("alert");
  const sent=api.mock.calls[1][1] as {document:Draft["document"]};
  expect(sent).toMatchObject({connector:"Почта",title:"Подготовить строку",rev:0});
  expect(JSON.stringify(sent)).not.toMatch(/private-example|private-output|sample|expected/);
  expect(sent.document.steps.map(s=>s.id)).toEqual(["clean","upper","join"]);
  const saved={...fixture(),document:sent.document,name:sent.document.name};
  api.mockResolvedValueOnce(saved);
  fireEvent.click(screen.getByText("Сохранить в коннектор"));
  expect(await screen.findByRole("status")).toHaveTextContent("Сохранена формула");
  expect(api.mock.calls[2]).toEqual(["/save-block",sent]);
  expect(current()).toEqual(original);
  expect(screen.queryByText("Проверить пример без отправки")).toBeNull();
  fireEvent.click(screen.getByText("Сохранить свои шаги"));
  expect(screen.getByLabelText("Куда сохранить")).toHaveValue("");
  choose("Куда сохранить",saved.name+"@1");
  api.mockResolvedValueOnce({...saved,rev:2,version:2});
  fireEvent.click(screen.getByText("Сохранить новую версию после v1"));
  await screen.findByText(/Сохранена формула .*v2/);
  expect(api.mock.calls[3][1]).toMatchObject({rev:1,document:{name:saved.name}});
  expect(screen.getByLabelText("Формула коннектора")).toHaveValue(saved.name+"@2");
  fireEvent.click(screen.getByText("Вставить копию и редактировать"));
  expect(current().document.steps).toHaveLength(8);
  expect(current().expected).toEqual(original.expected);
  expect(current().sample.item).toBe("private-example");
  expect(api).toHaveBeenCalledTimes(4);
});

function record(name:string,patch:Partial<Connector>={}):Connector{
  const entry=fixture();
  return {...entry,name,document:{...entry.document,name},...patch};
}

it("отличает одноимённые формулы и по умолчанию создаёт отдельную запись без чужого профиля",async()=>{
  const first=record("letters",{connection_kind:"smtp"}),second=record("replies");
  await open(original,[first,second,builtin()]);
  expect(screen.getByRole("option",{name:/Подготовить строку · v1 · SMTP · letters/})).toHaveValue("letters@1");
  expect(screen.getByRole("option",{name:/Подготовить строку · v1 · replies/})).toHaveValue("replies@1");
  fireEvent.click(screen.getByText("Сохранить свои шаги"));
  choose("Система",first.connector);
  choose("Группа шагов","0");
  expect(screen.getByLabelText("Куда сохранить")).toHaveValue("");
  expect(screen.queryByRole("option",{name:/Примеры/})).toBeNull();
  api.mockImplementationOnce(async(_,payload)=>{
    const body=payload as Connector;
    return {...body,name:body.document.name,rev:1,version:1,hash:"saved",outputs:first.outputs};
  });
  fireEvent.click(screen.getByText("Сохранить в коннектор"));
  expect(await screen.findByRole("status")).toHaveTextContent("Сохранена формула");
  const sent=api.mock.calls[1][1] as Connector;
  expect(sent.document.name).toMatch(/^block-/);
  expect(sent).toMatchObject({rev:0,title:first.title,connector:first.connector});
  expect(sent).not.toHaveProperty("connection_kind");
  expect(current()).toEqual(original);
});

it("сохраняет версию только выбранной записи и берёт профиль из последней версии этого ID",async()=>{
  const old=record("letters",{connection_kind:"smtp",rev:6});
  const renamed=record("letters",{title:"Другая подпись",rev:6,version:2});
  const same=record("replies",{connection_kind:"smtp",rev:3});
  await open(original,[old,renamed,same]);
  fireEvent.click(screen.getByText("Сохранить свои шаги"));
  expect(screen.queryByRole("option",{name:/Почта · Подготовить строку · v1 · SMTP · letters/})).toBeNull();
  choose("Куда сохранить","letters@2");
  choose("Группа шагов","0");
  expect(screen.getByLabelText("Система")).toBeDisabled();
  expect(screen.getByLabelText("Название формулы")).toHaveValue(renamed.title);
  choose("Название формулы",old.title);
  api.mockRejectedValueOnce(new Error("offline"));
  fireEvent.click(screen.getByText("Сохранить новую версию после v2"));
  await screen.findByRole("alert");
  expect(api.mock.calls[1][1]).toMatchObject({rev:6,title:old.title,document:{name:renamed.name}});
  expect(api.mock.calls[1][1]).not.toHaveProperty("connection_kind");
  choose("Куда сохранить","replies@1");
  expect(screen.getByText(/Тип подключения сохранится/)).toHaveTextContent("SMTP");
  api.mockResolvedValueOnce({...same,rev:4,version:2});
  fireEvent.click(screen.getByText("Сохранить новую версию после v1"));
  expect(await screen.findByRole("status")).toHaveTextContent("Сохранена формула");
  expect(api.mock.calls[2][1]).toMatchObject({rev:3,connection_kind:"smtp",document:{name:same.name}});
  expect(screen.getByLabelText("Формула коннектора")).toHaveValue("replies@2");
});

it("после обновления списка требует заново выбрать изменившуюся версию",async()=>{
  const row=fixture();
  await open(original,[row]);
  fireEvent.click(screen.getByText("Сохранить свои шаги"));
  choose("Куда сохранить",row.name+"@1");
  api.mockResolvedValueOnce([row,{...row,version:2,rev:2}]);
  fireEvent.click(screen.getByText("Обновить список"));
  expect(await screen.findByRole("alert")).toHaveTextContent("Выберите формулу заново");
  expect(screen.getByText("Сохранить в коннектор")).toBeDisabled();
  choose("Куда сохранить",row.name+"@2");
  expect(screen.getByText("Сохранить новую версию после v2")).toBeEnabled();
  expect(api.mock.calls.every(([path])=>path==="/blocks")).toBe(true);
});

it("после потери ответа разделяет новые формулы с одинаковым названием и разными шагами",async()=>{
  await open(original,[]);
  fireEvent.click(screen.getByText("Сохранить свои шаги"));
  choose("Система","Мои операции");
  choose("Группа шагов","0");
  for(const end of ["3","2","3"]){
    choose("По шаг включительно",end);
    api.mockRejectedValueOnce(new Error("offline"));
    fireEvent.click(screen.getByText("Сохранить в коннектор"));
    await screen.findByRole("alert");
  }
  const [first,second,retry]=api.mock.calls.slice(1).map(([,body])=>body as Connector);
  expect(first.document.name).not.toBe(second.document.name);
  expect(first).toEqual(retry);
});

it("сверяет встроенный пример с хешем и эталоном, переключает подключение и не отправляет данные черновика",async()=>{
  const demo=builtin();
  await open(original,[demo,fixture()]);
  const info=screen.getByLabelText("Что входит в формулу коннектора");
  expect(info).toHaveTextContent("Только вычисления · text.trim@1.0.0, text.upper@1.0.0");
  expect(info).toHaveTextContent("Подпись автора · Подпись");
  expect(screen.getByText("Настройка · Примеры")).toBeVisible();
  api.mockResolvedValueOnce({status:"succeeded",outputs:demo.expected,hash:"wrong"});
  fireEvent.click(screen.getByText("Проверить пример без отправки"));
  await screen.findByRole("alert");
  api.mockResolvedValueOnce({status:"succeeded",outputs:demo.expected,hash:demo.hash});
  fireEvent.click(screen.getByText("Проверить пример без отправки"));
  expect(await screen.findByRole("status")).toHaveTextContent("Ответ совпал");
  expect(api).toHaveBeenLastCalledWith("/simulate",{document:demo.document,sample:demo.sample});
  choose("Коннектор","Почта");
  expect(screen.getByText("Настройка · Почта")).toBeVisible();
  expect(screen.queryByText("Проверить пример без отправки")).toBeNull();
  expect(current()).toEqual(original);
});
