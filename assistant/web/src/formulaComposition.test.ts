import {expect, it} from "vitest";
import {compactFormula,expandFormula} from "./formulaComposition";
import {connectorAtoms,insertConnector, type Connector} from "./formulaBlocks";
import {blank, type Catalog, type Draft, type Link, type Step} from "./formulaEditor";
import {parseFormulaJSON} from "./formulaJSON";

const catalog:Catalog={origins:{"text.trim@1.0.0":"library","text.upper@1.0.0":"library","text.join@1.0.0":"library"},operators:[],atoms:["text.trim","text.upper","text.join"].map(name=>({
  name,version:"1.0.0",effect:"pure",inputs:name==="text.join"?{left:"string",right:"string"}:{text:"string"},output:"string",
}))};
const allowed=connectorAtoms(catalog);
const allowZero=new Set([...allowed,"test.zero@1.0.0"]);
const block:Connector={
  connector:"Почта",name:"mail-clean",title:"Подготовить текст",version:2,rev:5,hash:"hash",
  presentation:{steps:{trim:{title:"Очистить строку"},join:{title:"Собрать ответ"}}},outputs:{answer:"string"},
  document:{schema:1,name:"mail-clean",inputs:{raw:"string"},steps:[
    {id:"trim",use:"text.trim@1.0.0",with:{text:{ref:"inputs.raw"}}},
    {id:"upper",use:"text.upper@1.0.0",with:{text:{ref:"inputs.raw"}},depends_on:["trim"]},
    {id:"join",use:"text.join@1.0.0",with:{left:{ref:"steps.trim"},right:{ref:"steps.upper"}}},
    {id:"end",use:"text.join@1.0.0",with:{left:{ref:"steps.join"},right:{value:"!"}}},
  ],outputs:{answer:{ref:"steps.end"}}},
};
const versions=[{...block,version:3},block];
const first={call:"mail-clean@2",with:{raw:{ref:"inputs.raw"}}};
type Call={call:string;with:Record<string,Link>;ids?:Record<string,string>};
type Compact=Omit<Draft["document"],"steps"> & {steps:(Call|Step)[]};
function single(){
  const d=insertConnector(blank(),catalog,block,{});
  d.connectors![0].connection="a".repeat(64);
  d.sample.raw="private sample";
  d.expected.answer="private answer";
  return d;
}
function compact(d:Draft){
  return parseFormulaJSON(JSON.stringify(compactFormula(d,versions,allowed))) as Compact;
}

it("сворачивает только точные вызовы, оставляет обычный атом, не копирует настройки из примера",()=>{
  const base=single();
  const visible:Step={id:"plain",use:"text.trim@1.0.0",with:{text:{ref:"steps.end"}}};
  base.document.steps.push(visible);
  const next=insertConnector(base,catalog,block,{raw:"steps.plain"});
  next.connectors!.reverse();
  const before=structuredClone(next);
  const source=compact(next);
  expect(source).toStrictEqual({...next.document,steps:[first,visible,
    {call:"mail-clean@2",with:{raw:{ref:"steps.plain"}},ids:{trim:"trim_2",upper:"upper_2",join:"join_2",end:"end_2"}}]});
  expect(JSON.stringify(source)).not.toMatch(/private|presentation|connection|a{64}/);
  const result=expandFormula(source,versions,next,allowed);
  expect(result).toStrictEqual(before);
  result.sample.raw="other";
  result.presentation!.steps!.trim.title="Другое имя";
  result.document.steps[0].with!.text.ref="inputs.changed";
  expect(next).toStrictEqual(before);
  expect(source.steps[0]).toStrictEqual(first);
  expect(block.document.steps[0].with!.text.ref).toBe("inputs.raw");
});

it("меняет все использования входа и сохраняет точный источник, порядок ожиданий и настройки",()=>{
  const base=single();
  const source=compact(base);
  (source.steps[0] as Call).with.raw={value:"hello"};
  const out=expandFormula(source,versions,base,allowed);
  expect(out.document.steps.slice(0,2).map(step=>step.with!.text)).toStrictEqual([{value:"hello"},{value:"hello"}]);
  expect(out.document.steps[1].depends_on).toEqual(["trim"]);
  expect(out.document.steps[3].with!.right).toEqual({value:"!"});
  expect(out.connectors).toStrictEqual(base.connectors);
  expect(compact(out)).toStrictEqual(source);
  (source.steps[0] as Call).call="mail-clean@3";
  expect(()=>expandFormula(source,versions,base,allowed)).toThrow(/снимите.*подключение|подключение.*снимите/i);
  delete base.connectors![0].connection;
  expect(expandFormula(source,versions,base,allowed).connectors).toStrictEqual([{name:block.name,version:3,steps:base.connectors![0].steps}]);
});

it("не теряет выбранный аккаунт при удалении, замене или переименовании вызова",()=>{
  const base=single(),source=compact(base);
  for(const steps of [[],base.document.steps,[{...first,ids:{trim:"local",upper:"upper",join:"join",end:"end"}}]]){
    expect(()=>expandFormula({...source,steps},versions,base,allowed)).toThrow(/снимите его в настройках/);
  }
  expect(base.connectors![0].connection).toBe("a".repeat(64));
});

it("оставляет изменение контракта в полном исходнике и снимает устаревшую подпись после замены атома",()=>{
  const base=single();
  base.document.steps.push({id:"visible",use:"text.trim@1.0.0",with:{text:{ref:"steps.end"}}});
  base.presentation!.steps!.visible={title:"Убрать пробелы",description:"Удаляет пробелы по краям"};
  const source=compact(base);
  for(const change of [{inputs:{raw:"string",extra:"bool"}}, {outputs:{}},
    {outputs:{answer:{ref:"steps.visible"}}},{outputs:{answer:{value:123}}}]){
    expect(()=>expandFormula({...source,...change},versions,base,allowed)).toThrow(/в полном исходнике/);
  }
  expect(()=>expandFormula({...source,inputs:{raw:"bool"}},versions,base,allowed)).toThrow(SyntaxError);
  (source.steps[1] as Step).use="text.upper@1.0.0";
  const out=expandFormula(source,versions,base,allowed);
  expect(out.presentation!.steps!.visible).toBeUndefined();
  expect(out.presentation!.steps!.trim).toEqual(base.presentation!.steps!.trim);
  expect(out.expected).toEqual(base.expected);
});

it("оставляет исходный формат у шагов без портов и не добавляет лишние поля",()=>{
  const doc={...block.document,inputs:{},steps:[{id:"empty",use:"test.zero@1.0.0"}],outputs:{out:{ref:"steps.empty"}}};
  const zero={...block,document:doc};
  const draft={...blank(),document:doc,connectors:[{name:zero.name,version:2,steps:{empty:"empty"}}]};
  const source=compactFormula(draft,[zero],allowZero);
  expect(source).toEqual({...doc,steps:[{call:"mail-clean@2",with:{}}]});
  expect(expandFormula(source,[zero],draft,allowZero)).toStrictEqual(draft);
  const added={...draft,document:{...doc,steps:[{...doc.steps[0],with:{}}]}};
  expect(expandFormula(source,[zero],added,allowZero)).toStrictEqual(added);
  for(const plain of [blank(),{...blank(),connectors:[]}]){
    expect(expandFormula(compactFormula(plain,[],allowed),[],plain,allowed)).toStrictEqual(plain);
  }
});

it("запрещает скрывать удалённые, переставленные, разделённые и изменённые шаги",()=>{
  for(const mutate of [
    (d:Draft)=>{d.document.steps[0].use="text.upper@1.0.0";},
    (d:Draft)=>{d.document.steps[0].with!.text={value:"different"};},
    (d:Draft)=>{d.document.steps[2].with!.left={ref:"steps.upper"};},
    (d:Draft)=>{d.document.steps[3].with!.right.value="?";},
    (d:Draft)=>{delete d.document.steps[1].depends_on;},
    (d:Draft)=>{d.document.steps[2].control={op:"cache"};},
    (d:Draft)=>{d.document.steps.reverse();},
    (d:Draft)=>{d.document.steps.splice(1,1);},
    (d:Draft)=>{d.document.steps.splice(1,0,{id:"inserted",use:"text.upper@1.0.0",with:{text:{ref:"inputs.raw"}}});},
    (d:Draft)=>{delete d.connectors![0].steps.upper;},
    (d:Draft)=>{d.connectors![0].steps.join="upper";},
  ]){
    const base=single();
    const before=compact(base);
    mutate(base);
    expect(()=>compactFormula(base,versions,allowed)).toThrow(SyntaxError);
    expect(()=>expandFormula(before,versions,base,allowed)).toThrow(SyntaxError);
  }
});

it("отклоняет неизвестные и неоднозначные версии, подмену библиотеки и привилегированные операции",()=>{
  const base=single(), source=compact(base);
  const changed=structuredClone(block);
  changed.document.steps[0].use="text.upper@1.0.0";
  for(const library of [[],[versions[0]],[block,changed],[changed]]){
    expect(()=>compactFormula(base,library,allowed)).toThrow(SyntaxError);
    expect(()=>expandFormula(source,library,base,allowed)).toThrow(SyntaxError);
  }
  const host=structuredClone(block);
  host.document.steps[0].control={op:"switch",cases:{run:"browser.open@1.0.0"}};
  expect(()=>expandFormula(source,[host],blank(),allowed)).toThrow(/подтверждены каталогом/);
});

it("отклоняет коллизии, неполные карты id, лишние параметры, ошибки ссылок и формата",()=>{
  const base=single(), source=compact(base);
  for(const invalid of [
    null, "mail-clean@2", [], {}, {...source,schema:2}, {...source,sample:{}}, {...source,connectors:[]},
    {...source,steps:[first,first]}, {...source,steps:[first,{id:"trim",use:"text.trim@1.0.0"}]},
    {...source,outputs:{answer:{ref:"steps.missing"}}},
    ...[
      {call:"mail-clean"}, {call:"mail-clean@0"}, {call:"mail-clean@02"}, {call:5}, {call:"missing@1"},
      {use:"text.trim@1.0.0"}, {steps:[]}, {connection:"f".repeat(64)}, {ids:null}, {ids:{trim:"a"}},
      {ids:{trim:"trim",upper:"trim",join:"join",end:"end"}}, {with:{}}, {with:null},
      {with:{raw:{ref:"inputs.raw",value:"x"}}}, {with:{raw:{value:15}}}, {with:{raw:{value:undefined}}},
      {with:{raw:{ref:"steps.trim"}}}, {with:{raw:{ref:"inputs.missing"}}}, {with:{raw:{ref:"inputs.raw.x"}}},
      {with:{raw:{ref:"steps.unknown"}}}, {with:{...first.with,unused:{value:"text"}}},
    ].map(change=>({...source,steps:[{...first,...change}]})),
  ])expect(()=>expandFormula(invalid,versions,base,allowed)).toThrow(SyntaxError);
});

it("не принимает опасные поля, поддельные прототипы и неточные числа",()=>{
  const base=single(), source=compact(base);
  for(const value of [JSON.parse('{"__proto__":"x"}'),{constructor:{}},{prototype:{}},Object.create({ref:"inputs.raw"}),
    Number.MAX_SAFE_INTEGER+1,0.7,Infinity,NaN,undefined]){
    const invalid={...source,steps:[{id:"hidden",use:"text.trim@1.0.0",with:{x:{value}}},...source.steps]};
    expect(()=>expandFormula(invalid,versions,base,allowed)).toThrow(SyntaxError);
  }
});
