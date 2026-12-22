import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { browserPorts, linkNumber, previewNumber, suggestLink, validateLink } from "../browserInbox";
import { loomApi } from "../api";
import { type Data, type Version } from "../loom";
import SkillBinding, { type Options } from "./SkillBinding";

vi.mock("../api",()=>({loomApi:vi.fn()}));
const api=vi.mocked(loomApi);
const name="invoice";
const skill="custom";
const jsonKinds=["object","records","money","null","array"];
const line={name:"line",kind:"string",label:"Данные",optional:true,json_kinds:jsonKinds};
const options:Options={runner:"any",event_only:false,parameters:[line],blocks:[]};
it("использует ревизию отключённой формулы при повторном подключении",async()=>{
  respond({...options,binding:null,binding_rev:2});
  render(<SkillBinding skill={skill} name={name} v={version({text:"string"})}/>);
  await screen.findByLabelText("Источник входа text");
  save();
  expect(await screen.findByRole("status")).toHaveTextContent("Формула подключена");
  expect(api).toHaveBeenLastCalledWith("/bind",expect.objectContaining({skill,rev:2,mapping:{text:"line"}}));
});
function version(inputs:Record<string,string>,sample:Data={}):Version {
  return {document:{name,inputs,steps:[]},inputs,sample,expected:{count:2},version:3,status:"published",hybrid:false,scope:[],
    purpose:"Подсчёт",plan:{hash:"abc",nodes:[],outputs:{count:"int64"}},presentation:{outputs:{count:"Строк в счёте"}}};
}
function respond(opts:Options){
  api.mockImplementation(async(path,body)=>{
    if(path==="/binding-options/"+skill)return opts;
    if(path==="/bind"){
      const request=body as NonNullable<Options["binding"]>;
      return {...request,rev:request.rev+1,json_inputs:request.json_inputs?.toSorted()};
    }
    throw new Error("unexpected request");
  });
}
beforeEach(()=>{api.mockReset();respond(options);});
const source=(key:string)=>screen.getByLabelText("Источник входа "+key);
const choose=(key:string,value:string)=>fireEvent.change(source(key),{target:{value}});
const save=()=>fireEvent.click(screen.getByRole("button",{name:/Подключить формулу ·|Заменить подключение ·/}));

it("показывает только доступные источники, явно различает текст и JSON и сохраняет связь для каждого типа",async()=>{
  const inputs={line:"string",rows:"records",amount:"money",page:"object",items:"array",empty:"null",count:"int64",on:"bool"};
  const parameters=[line,{...line,name:"second"}, {name:"count",label:"Количество",kind:"int64",optional:false}];
  respond({...options,parameters});
  const onSaved=vi.fn();
  render(<SkillBinding skill={skill} name={name} v={version(inputs)} onSaved={onSaved}/>);
  expect(await screen.findByLabelText("Источник входа line")).toHaveValue("line");
  expect(source("count")).toHaveValue("count");
  expect(source("rows")).toHaveValue("");
  expect(within(source("rows")).getByText(/Данные · line/)).toBeInTheDocument();
  expect(within(source("rows")).getByText(/Данные · second/)).toBeInTheDocument();
  expect(within(source("line")).queryByText(/Разобрать JSON/)).toBeNull();
  expect(within(source("on")).queryByText(/Данные/)).toBeNull();
  expect(screen.getByText(/Строк в счёте · целое число/)).toBeVisible();
  fireEvent.click(screen.getByText(/Пример ожидаемого ответа/));
  expect(screen.getByText(/"count": 2/)).toBeVisible();
  for(const key of ["rows","amount","items","page","empty"])choose(key,"json:second");
  expect(screen.getAllByText(/в формате JSON/)).toHaveLength(5);
  expect(screen.getAllByText(/поле нужно заполнить/)).toHaveLength(6);
  expect(api).toHaveBeenCalledTimes(1);
  save();
  await waitFor(()=>expect(onSaved).toHaveBeenCalledWith(false));
  expect(api).toHaveBeenLastCalledWith("/bind",{skill,name,version:3,rev:0,hybrid:false,
    defaults:{on:false},mapping:{line:"line",count:"count",rows:"second",amount:"second",page:"second",items:"second",empty:"second"},
    json_inputs:["rows","amount","page","items","empty"]});
});

it("на старом сервере не предлагает несуществующую конвертацию и отправляет именно показанные значения",async()=>{
  respond({...options,parameters:[{...line,json_kinds:undefined}]});
  render(<SkillBinding skill={skill} name={name} v={version({payload:"object",list:"array",table:"records",subtotal:"money",empty:"null",n:"int64",text:"string",flag:"bool"})}/>);
  await screen.findByLabelText("Источник входа payload");
  expect(screen.queryByText(/Разобрать JSON/)).toBeNull();
  save();
  expect(await screen.findByRole("status")).toHaveTextContent("Формула подключена");
  expect(api).toHaveBeenLastCalledWith("/bind",{skill,name,version:3,rev:0,hybrid:false,mapping:{},
    defaults:{payload:{},list:[],table:[],subtotal:{minor:0,currency:"RUB"},empty:null,n:0,text:"",flag:false}});
});

it("не подменяет ручной параметр event правилом входящих и убирает флаг JSON при смене режима",async()=>{
  const mapping={event:"event"};
  const binding={name,version:3,rev:8,mapping,defaults:{},json_inputs:["event"]};
  respond({...options,parameters:[{...line,name:"event"}],binding});
  const onSaved=vi.fn();
  render(<SkillBinding skill={skill} name={name} v={version({event:"object"})} onSaved={onSaved}/>);
  const mode=await screen.findByLabelText("Когда запускать");
  expect(mode).toHaveValue("skill");
  expect(source("event")).toHaveValue("json:event");
  save();
  await waitFor(()=>expect(onSaved).toHaveBeenCalledWith(false));
  expect(api).toHaveBeenLastCalledWith("/bind",{...binding,skill,hybrid:false});
  fireEvent.change(mode,{target:{value:"event"}});
  expect(screen.queryByLabelText("Источник входа event")).toBeNull();
  save();
  await waitFor(()=>expect(onSaved).toHaveBeenCalledWith(true));
  expect(api).toHaveBeenLastCalledWith("/bind",{name,skill,version:3,rev:9,mapping,defaults:{},hybrid:false});
});

it("не заменяет исчезнувший источник значением из примера, сохраняет исправление и ревизию",async()=>{
  respond({...options,binding:{name,version:3,rev:11,mapping:{rows:"gone"},defaults:{limit:0},json_inputs:["rows"]}});
  render(<SkillBinding skill={skill} name={name} v={version({rows:"array",limit:"int64"},{rows:[1],limit:50})}/>);
  expect(await screen.findByLabelText("Источник входа rows")).toHaveValue("json:gone");
  expect(screen.getByLabelText("Значение входа limit")).toHaveValue("0");
  save();
  expect(api).toHaveBeenCalledTimes(1);
  expect(source("rows")).toHaveFocus();
  choose("rows","");
  save();
  await screen.findByRole("status");
  expect(api).toHaveBeenLastCalledWith("/bind",{name,skill,version:3,rev:11,mapping:{},defaults:{rows:[1],limit:0},hybrid:false});
});

it("проверяет сложные константы после визуального редактирования и при вводе JSON",async()=>{
  render(<SkillBinding skill={skill} name={name} v={version({amount:"money",rows:"records"})}/>);
  const currency=await screen.findByLabelText("Значение входа amount.currency");
  fireEvent.change(currency,{target:{value:"ru"}});
  save();
  expect(screen.getByText(/три заглавные/)).toBeVisible();
  fireEvent.change(currency,{target:{value:"EUR"}});
  const rows=screen.getByLabelText("Значение входа rows");
  fireEvent.change(rows,{target:{value:'[{"a":1,"a":2}]'}});
  save();
  expect(rows).toHaveAttribute("aria-invalid","true");
  expect(api).toHaveBeenCalledTimes(1);
  fireEvent.change(rows,{target:{value:'[{"a":2}]'}});
  save();
  await screen.findByRole("status");
  expect(api).toHaveBeenLastCalledWith("/bind",expect.objectContaining({defaults:{amount:{minor:0,currency:"EUR"},rows:[{a:2}]}}));
});

it("не сохраняет недоступное подключение и объясняет ограничение",async()=>{
  respond({...options,blocks:["workflow"],runner:"codex"});
  render(<SkillBinding skill={skill} name={name} v={version({})}/>);
  expect(await screen.findByRole("alert")).toHaveTextContent("отдельный процесс");
  expect(screen.getByText(/выберите исполнителя/)).toBeVisible();
  expect(screen.queryByText(/Подключить формулу/)).toBeNull();
  expect(api).toHaveBeenCalledTimes(1);
});

it("не объявляет успех, если сервер не подтвердил JSON, и позволяет перечитать настройки",async()=>{
  const onSaved=vi.fn();
  api.mockResolvedValueOnce(options).mockResolvedValueOnce({name,version:3,rev:1,mapping:{rows:"line"},defaults:{}});
  render(<SkillBinding skill={skill} name={name} v={version({rows:"records"})} onSaved={onSaved}/>);
  await screen.findByLabelText("Источник входа rows");
  choose("rows","json:line");
  save();
  expect(await screen.findByRole("alert")).toHaveTextContent("не подтвердил настройки");
  expect(onSaved).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Загрузить подключение заново"));
  expect(await screen.findByLabelText("Источник входа rows")).toHaveValue("");
  expect(api).toHaveBeenCalledTimes(3);
});

it("сохраняет изменения при повторной отрисовке и не показывает их для другой версии",async()=>{
  const v=version({rows:"records"});
  const view=render(<SkillBinding skill={skill} name={name} v={v}/>);
  await screen.findByLabelText("Источник входа rows");
  choose("rows","json:line");
  view.rerender(<SkillBinding skill={skill} name={name} v={structuredClone(v)}/>);
  expect(source("rows")).toHaveValue("json:line");
  expect(api).toHaveBeenCalledTimes(1);
  view.rerender(<SkillBinding skill={skill} name={name} v={{...v,version:4}}/>);
  expect(await screen.findByLabelText("Источник входа rows")).toHaveValue("");
  expect(api).toHaveBeenCalledTimes(2);
});

const openAtom={name:"library.visit",version:"7",effect:"read",output:"string",inputs:{url:"string"}};
const getAtom={...openAtom,name:"library.request"};
const browser={atoms:[openAtom,getAtom],operations:{"library.visit@7":"open","library.request@7":"get"}};
const template="https://work.invalid/teams/2/items/{id}";
const itemApi="https://work.invalid/api/items/{id}/state";
const link={page:"target",templates:{target:template,lookup:itemApi}};
function browserVersion(){
  const v=version({target:"string",lookup:"string",item:"int64",label:"string",enabled:"bool"},
    {target:template.replace("{id}","81"),lookup:itemApi.replace("{id}","81"),item:81,label:"Submit",enabled:true});
  v.browser={replay:{check:true}};
  v.document.steps=[
    {id:"first",use:"library.visit@7",with:{url:{ref:"inputs.target"}}},
    {id:"read",use:"library.request@7",with:{url:{ref:"inputs.lookup"}}},
    {id:"unknown",use:"library.request@8",with:{url:{ref:"inputs.label"}}},
  ];
  return v;
}

it("берёт шаблоны только из объявленных операций и сверяет все параметры с примером",()=>{
  const v=browserVersion();
  const ports=browserPorts(v,browser);
  expect(ports).toEqual({page:"target",gets:["lookup"]});
  expect(suggestLink(ports,v)).toEqual(link);
  expect(validateLink({...link,number:"item"},ports,v)).toBe("");
  expect(validateLink({...link,number:"label"},ports,v)).toMatch(/целочисленный/);
  expect(validateLink({...link,templates:{...link.templates,label:template}},ports,v)).toMatch(/не задаёт адрес/);
  expect(validateLink({...link,templates:{...link.templates,lookup:template}},ports,v)).toMatch(/lookup/);
  expect(linkNumber("http://127.0.0.1:9000/items/{id}","http://127.0.0.1:9000/items/78")).toBe("78");
  expect(linkNumber("https://[::1]/items/{id}","https://[::1]/items/7")).toBe("7");
  for(const bad of ["http://other.invalid/q/{id}","http://127.0.0.1/q/{id}","https://me@host.invalid/q/{id}",
    template+"?x=1",template+"#section",template+"/.",template+"/..",template+"/%2e",template+"/a b",template+"?x",
    template+"/{id}",template+"-item",template.replace("{id}","v{id}"),template.replace("{id}","81")]){
    expect(linkNumber(bad,bad.replaceAll("{id}","81"))).toBeUndefined();
  }
  expect(linkNumber(template,template.replace("{id}","9223372036854775807"))).toBe("9223372036854775807");
  expect(linkNumber(template,template.replace("{id}","9007199254740992"),true)).toBeUndefined();
  const tooLong=template+"/"+"q".repeat(2048);
  expect(linkNumber(tooLong,tooLong.replace("{id}","21"))).toBeUndefined();
  for(const id of ["0","012","-1","1.1","1/a","9223372036854775808"])expect(linkNumber(template,template.replace("{id}",id))).toBeUndefined();
});

it("не разрешает подставить из входящих текст кнопки, селектор или номер напрямую в результат",()=>{
  const v=browserVersion();
  const atom={...openAtom,name:"library.inspect",inputs:{text:"string",selector:"string"}};
  const profile={atoms:[...browser.atoms,atom],operations:{...browser.operations,"library.inspect@7":"button"}};
  for(const [port,key] of [["text","target"],["selector","lookup"],["text","item"]]){
    v.document.steps.push({id:"inspect",use:"library.inspect@7",with:{[port]:{ref:"inputs."+key}}});
    expect(validateLink({...link,number:"item"},browserPorts(v,profile),v)).toMatch(/отдельный вход/);
    expect(validateLink({...link,number:"item"},browserPorts(v,browser),v)).toBe("");
    v.document.steps.pop();
  }
  v.document.outputs={num:{ref:"inputs.item"}};
  expect(validateLink({...link,number:"item"},browserPorts(v,profile),v)).toMatch(/на выход/);
  expect(validateLink(link,browserPorts(v,profile),v)).toBe("");
});

it("проверяет число шаблонов и длину каждого адреса после подстановки номера",()=>{
  const v=browserVersion();
  const extra=Object.fromEntries(Array.from({length:8},(_,i)=>["extra"+i,itemApi]));
  expect(validateLink({...link,templates:{...link.templates,...extra}},browserPorts(v,browser),v)).toMatch(/не больше восьми/);
  const lookup="https://work.invalid/"+"x".repeat(2016)+"/{id}";
  const long={...link,templates:{...link.templates,lookup}};
  expect(previewNumber(long,template.replace("{id}","81"))).toBe("81");
  expect(previewNumber(long,template.replace("{id}","9223372036854775807"))).toBeUndefined();
});

it("вместо ручных параметров сохраняет шаблоны, номер и только постоянные входы, затем возвращает ручной режим",async()=>{
  const v=browserVersion();
  const onSaved=vi.fn();
  api.mockImplementation(async(path,body)=>{
    if(path==="/binding-options/"+skill)return {...options,run_mode:"manual"};
    if(path==="/browser-profiles")return browser;
    if(path==="/bind"){
      const req=body as NonNullable<Options["binding"]>;
      return {...req,rev:req.rev+1};
    }
    throw Error("unexpected "+path);
  });
  render(<SkillBinding skill={skill} name={name} v={v} onSaved={onSaved}/>);
  const mode=await screen.findByLabelText("Когда запускать");
  fireEvent.change(mode,{target:{value:"link"}});
  expect(await screen.findByLabelText("Шаблон страницы")).toHaveValue(template);
  expect(screen.getByLabelText("Шаблон GET lookup")).toHaveValue(itemApi);
  expect(screen.queryByLabelText("Источник входа label")).toBeNull();
  fireEvent.change(screen.getByLabelText("Вход для номера"),{target:{value:"item"}});
  expect(screen.queryByLabelText("Значение входа item")).toBeNull();
  fireEvent.change(screen.getByLabelText("Шаблон GET lookup"),{target:{value:template}});
  expect(screen.getByRole("button",{name:/Подключить формулу/})).toBeDisabled();
  expect(screen.getByRole("alert")).toHaveTextContent("lookup");
  fireEvent.change(screen.getByLabelText("Шаблон GET lookup"),{target:{value:itemApi}});
  save();
  await waitFor(()=>expect(onSaved).toHaveBeenCalledWith(true));
  expect(api).toHaveBeenLastCalledWith("/bind",{skill,name,version:3,rev:0,hybrid:false,mapping:{},defaults:{label:"Submit",enabled:true},
    inbox_link:{...link,number:"item"}});
  fireEvent.change(mode,{target:{value:"skill"}});
  save();
  await waitFor(()=>expect(onSaved).toHaveBeenLastCalledWith(false));
  expect(api).toHaveBeenLastCalledWith("/bind",{skill,name,version:3,rev:1,hybrid:false,mapping:{},defaults:v.sample});
});

it("сохраняет явный выбор статического GET и отклоняет ответ с другим шаблоном",async()=>{
  const binding={name,version:3,rev:4,mapping:{},defaults:{label:"Run",enabled:true,item:81,lookup:"https://work.invalid/state"},
    inbox_link:{page:"target",templates:{target:template}}};
  api.mockResolvedValueOnce({...options,run_mode:"manual",binding}).mockResolvedValueOnce(browser)
    .mockResolvedValueOnce({...binding,rev:5,inbox_link:link});
  render(<SkillBinding skill={skill} name={name} v={browserVersion()}/>);
  expect(await screen.findByLabelText("Когда запускать")).toHaveValue("link");
  expect(await screen.findByLabelText("Шаблон страницы")).toHaveValue(template);
  expect(screen.queryByLabelText("Шаблон GET lookup")).toBeNull();
  expect(screen.getByLabelText("Значение входа lookup")).toHaveValue(binding.defaults.lookup);
  save();
  expect(await screen.findByRole("alert")).toHaveTextContent("не подтвердил настройки");
  expect(api).toHaveBeenLastCalledWith("/bind",{...binding,skill,hybrid:false});
});

it.each([{run_mode:"schedule",event_inputs_required:[]},{run_mode:"manual",event_inputs_required:["key"]}])(
  "блокирует запуск по ссылке с несовместимыми настройками %j",async settings=>{
    respond({...options,...settings});
    render(<SkillBinding skill={skill} name={name} v={browserVersion()}/>);
    const mode=await screen.findByLabelText("Когда запускать");
    if(settings.run_mode==="schedule"){
      expect(screen.getByRole("alert")).toHaveTextContent("Браузерные формулы не запускаются по расписанию");
      expect(screen.queryByRole("button",{name:/Подключить формулу/})).toBeNull();
    }
    fireEvent.change(mode,{target:{value:"link"}});
    expect(await screen.findByRole("alert")).toHaveTextContent(/расписания|key/);
    expect(screen.queryByRole("button",{name:/Подключить формулу/})).toBeNull();
    expect(api.mock.calls.some(([path])=>path==="/bind")).toBe(false);
  });
