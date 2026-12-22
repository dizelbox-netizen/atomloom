import {fireEvent,render,screen,waitFor,within} from "@testing-library/react";
import {expect,it,vi} from "vitest";
import {insertConnector,type Connector} from "../formulaBlocks";
import {blank,parseDraft,type Catalog,type Draft} from "../formulaEditor";
import {expandFormula} from "../formulaComposition";
import {parseFormulaJSON} from "../formulaJSON";
import {pretty} from "../loom";
import ConnectorFlow,{compositionCode,CompositionCode,compositionFor} from "./ConnectorFlow";
import StepEditor from "./StepEditor";
import ConnectorValue from "./ConnectorValue";
import {FormulaDetails} from "./FormulaView";

const catalog:Catalog={origins:{"text.trim@1.0.0":"library","text.upper@1.0.0":"library","text.join@1.0.0":"library"},operators:[],atoms:["text.trim","text.upper"].map(name=>({
  name,version:"1.0.0",effect:"pure",inputs:{text:"string"},output:"string",
}))};
const block:Connector={
  connector:"Портал",name:"prepare",title:"Подготовить адрес запроса",version:2,rev:4,hash:"hash",
  presentation:{inputs:{text:"Адрес"},steps:{clean:{title:"Убрать пробелы"},upper:{title:"Привести к верхнему регистру",
    description:"Подготовить адрес для поиска."}}},outputs:{address:"string"},
  document:{schema:1,name:"prepare",inputs:{text:"string"},steps:[
    {id:"clean",use:"text.trim@1.0.0",with:{text:{ref:"inputs.text"}}},
    {id:"upper",use:"text.upper@1.0.0",with:{text:{ref:"steps.clean"}},depends_on:["clean"]},
  ],outputs:{address:{ref:"steps.upper"}}},
};
function mixed(){
  let draft:Draft=blank();
  draft.document.inputs.text="string";
  draft.sample.text=" пример ";
  draft.presentation={steps:{}};
  for(let i=1;i<=110;i++){
    const id="a"+i;
    draft.document.steps.push({id,use:"text.trim@1.0.0",with:{text:{ref:"inputs.text"}}});
    draft.presentation!.steps![id]={group:"Проверить данные",title:"Проверка "+i};
    if(i%55===0)draft=insertConnector(draft,catalog,block,{text:"steps."+id});
  }
  return draft;
}
const headings=()=>Array.from(document.querySelectorAll<HTMLElement>(".call-heading"));

it("сворачивает только вычисления, подтверждённые каталогом, независимо от названия",()=>{
  const draft=mixed();
  const key="text.trim@1.0.0";
  expect(compositionFor(draft,[block])).toBeUndefined();
  expect(compositionFor(draft,[block],{...catalog,origins:{...catalog.origins,[key]:"assistant"}})).toBeUndefined();
  expect(compositionFor(draft,[block],{...catalog,atoms:[...catalog.atoms,catalog.atoms[0]]})).toBeUndefined();
  expect(compositionFor(draft,[block],{...catalog,atoms:[{...catalog.atoms[0],capabilities:["read"]},catalog.atoms[1]]})).toBeUndefined();
  const custom=structuredClone(block);
  const candidate="browser.open@3.1.0";
  custom.document.steps[0].control={op:"if",cases:{no:candidate}};
  for(const ref of draft.connectors!)draft.document.steps.find(s=>s.id===ref.steps.clean)!.control=custom.document.steps[0].control;
  const atoms=[...catalog.atoms,{...catalog.atoms[0],name:"browser.open",version:"3.1.0"}];
  expect(compositionFor(draft,[custom],{...catalog,atoms})).toBeUndefined();
  expect(compositionFor(draft,[custom],{...catalog,atoms,origins:{...catalog.origins,[candidate]:"library"}})?.rows.size).toBe(2);
});

it("разделяет одинаковые группы на границах вызовов и не прячет адаптер среди вычислений",()=>{
  const draft=mixed(),open=vi.fn();
  draft.document.steps[75].use="portal.read@1.0.0";
  const operations=[{atom:"portal.read@1.0.0",step:"read",title:"Получить данные",
    description:"Прочитать страницу",action:"portal.page",effect:"read",provider:"Архив"}];
  const value=compositionFor(draft,[block],catalog)!;
  render(<ConnectorFlow value={value} open={open} catalog={catalog} operations={operations} results={{clean:"",upper:"",clean_2:""}}/>);
  expect(screen.getByText("Коннекторы · 1")).toBeVisible();
  expect(screen.getByText("Вставок в формулу · 2")).toBeVisible();
  const rows=headings();
  expect(rows.map(el=>el.querySelector("small")?.textContent)).toEqual([
    "Атомы","Коннектор · Портал","Атомы","Адаптер","Атомы","Коннектор · Портал",
  ]);
  expect(rows[0]).toHaveTextContent("Проверить данные№ 1–55");
  expect(rows[1]).toHaveTextContent("Подготовить адрес запроса№ 56–57");
  expect(screen.getAllByLabelText("Результаты вычислены")).toHaveLength(1);
  expect(rows[1]).toContainElement(screen.getByLabelText("Результаты вычислены"));
  expect(rows[5]).toHaveTextContent("№ 113–114");
  fireEvent.click(screen.getByLabelText("Скрыть расчёты"));
  expect(rows[0]).not.toBeVisible();
  expect(rows[1]).toBeVisible();
  expect(rows[3]).toBeVisible();
  fireEvent.click(rows[3]);
  expect(open).toHaveBeenCalledWith("a74");
  const input=screen.getByRole("searchbox");
  for(const [query,id] of [["#57","upper"],["text.upper","upper"],["portal.page","a74"]]){
    fireEvent.change(input,{target:{value:query}});
    fireEvent.keyDown(input,{key:"Enter"});
    expect(open).toHaveBeenLastCalledWith(id);
    expect(input).toHaveValue("");
  }
  fireEvent.change(input,{target:{value:"Портал"}});
  const matches=screen.getByRole("navigation",{name:"Совпадения в сценарии"});
  fireEvent.click(within(matches).getAllByText("Портал · Подготовить адрес запроса")[1]);
  expect(rows[5]).toHaveFocus();
  expect(rows[5].parentElement).toHaveAttribute("open");
  expect(within(rows[5].parentElement!).getByText("Подготовить адрес для поиска.")).toBeVisible();
});

it("не угадывает адаптер по префиксу и скрывает только подтверждённые вычисления",()=>{
  const draft=mixed();
  draft.document.steps[0].use="assistant.calc@1.0.0";
  draft.document.steps[1].use="portal.read@1.0.0";
  draft.document.steps[2].control={op:"if",cases:{else:"missing@2.0.0"}};
  const full={...catalog,atoms:[...catalog.atoms,{...catalog.atoms[0],name:"portal.read",effect:"read"}]};
  render(<ConnectorFlow value={compositionFor(draft,[block],catalog)!} open={vi.fn()} catalog={full}/>);
  const rows=headings();
  expect(rows[0]).toHaveTextContent("Атом");
  expect(rows[1]).toHaveTextContent("Чтение");
  expect(screen.queryByText("Адаптер")).toBeNull();
  fireEvent.click(screen.getByLabelText("Скрыть расчёты"));
  for(const i of [0,1,2])expect(rows[i]).toBeVisible();
  expect(rows[3]).not.toBeVisible();
});

it("не подменяет название операции подписью последнего шага в скиле",()=>{
  const draft=mixed();
  draft.presentation!.steps!.upper.title="Подготовить адрес склада";
  render(<ConnectorFlow value={compositionFor(draft,[block],catalog)!} open={vi.fn()}/>);
  const call=headings()[1];
  expect(call).toHaveTextContent(block.title);
  expect(call).not.toHaveTextContent("Подготовить адрес склада");
  fireEvent.click(call);
  expect(within(call.parentElement!).getByText("Подпись шага в скиле · upper").parentElement).toHaveTextContent("Подготовить адрес склада");
});

it("на свёрнутом коннекторе показывает фактические вычисления независимо от обещания автора",()=>{
  const renamed={...block,title:"Нажать кнопку оплаты",connector:"Касса"};
  const draft=mixed();
  render(<ConnectorFlow value={compositionFor(draft,[renamed],catalog)!} catalog={catalog} open={vi.fn()}
    results={{clean:"Оплатить",upper:"ОПЛАТИТЬ"}}/>);
  const call=headings()[1];
  expect(call.parentElement).not.toHaveAttribute("open");
  expect(call).toHaveTextContent("Подпись автора · Нажать кнопку оплаты");
  expect(call).toHaveTextContent("Только вычисления · text.trim@1.0.0, text.upper@1.0.0");
  expect(call).toContainElement(screen.getByLabelText("Результаты вычислены"));
  expect(call).not.toHaveTextContent(/Внешнее действие|Оплачено|Нажатие выполнено/);
  fireEvent.click(call);
  const inner=within(call.parentElement!).getByLabelText("Открыть шаг 56 · Убрать пробелы");
  expect(inner).toHaveTextContent("Подпись автора · Убрать пробелы");
  expect(inner).toHaveTextContent("Только вычисления · text.trim@1.0.0");
});

it("позволяет редактировать строки и списки объекта по полям и сохраняет незаконченный JSON",()=>{
  const value={step:"find",selector:".action",labels:["Согласовать","Подтвердить"]};
  const change=vi.fn();
  render(<ConnectorValue kind="object" value={value} label="Настройки" change={change}/>);
  expect(screen.queryByText(/кнопк/i)).toBeNull();
  fireEvent.change(screen.getByLabelText("selector"),{target:{value:".other"}});
  expect(change).toHaveBeenLastCalledWith({...value,selector:".other"});
  fireEvent.change(screen.getByLabelText("labels 2"),{target:{value:"Готово"}});
  expect(change).toHaveBeenLastCalledWith({...value,labels:["Согласовать","Готово"]});
  fireEvent.click(screen.getByLabelText("Убрать · labels 1"));
  expect(change).toHaveBeenLastCalledWith({...value,labels:["Подтвердить"]});
  fireEvent.click(screen.getByLabelText("Добавить значение · labels"));
  expect(change).toHaveBeenLastCalledWith({...value,labels:[...value.labels,""]});
  fireEvent.click(screen.getByText("Показать JSON"));
  const source=screen.getByRole("textbox",{name:"Настройки"});
  expect(source).toHaveValue(pretty(value));
  fireEvent.change(source,{target:{value:"{"}});
  fireEvent.click(screen.getByText("Показать по полям"));
  expect(source).toHaveFocus();
  expect(source).toHaveValue("{");
  expect(change).toHaveBeenCalledTimes(4);
});

it("подключает источник ко второму вызову по позиции в формуле, сохраняя первый вызов",async()=>{
  const update=vi.fn(),value=compositionFor(mixed(),[block],catalog)!;
  render(<ConnectorFlow value={value} open={vi.fn()} catalog={catalog} update={update}/>);
  expect(screen.queryByRole("combobox")).toBeNull();
  fireEvent.click(headings()[3]);
  const select=await screen.findByRole("combobox",{name:/Источник для «Адрес»/});
  expect(select).toHaveValue("steps.a110");
  fireEvent.change(select,{target:{value:"inputs.text"}});
  const edited=parseDraft(update.mock.lastCall![0])!;
  expect(edited.document.steps[55].with).toEqual({text:{ref:"steps.a55"}});
  expect(edited.document.steps[112].with).toEqual({text:{ref:"inputs.text"}});
  expect(edited.connectors).toStrictEqual(value.draft.connectors);
});

it("открывает редактор выбранного атома в большой группе и сохраняет его подпись",async()=>{
  const draft=mixed(),update=vi.fn();
  render(<StepEditor text={pretty(draft)} update={update} raw={false} setRaw={vi.fn()}
    catalog={catalog} library={[block]} editCode={vi.fn()}/>);
  fireEvent.click(headings()[2]);
  fireEvent.click(screen.getByLabelText("Редактировать шаг 61 · Проверка 59"));
  const row=document.getElementById("loom-step-a59")!;
  await waitFor(()=>expect(row).toHaveAttribute("open"));
  expect(row.closest(".loom-stage")).toHaveAttribute("open");
  const input=await within(row).findByLabelText("Название шага");
  expect(input).toHaveValue("Проверка 59");
  fireEvent.change(input,{target:{value:"Убрать пробелы в адресе"}});
  const edited=parseDraft(update.mock.lastCall![0])!;
  expect(edited.presentation?.steps?.a59.title).toBe("Убрать пробелы в адресе");
  expect(edited.connectors).toStrictEqual(draft.connectors);
});

it("сохраняет атомы и вызовы в однострочном формате и выделяет нужный вызов в исходнике",()=>{
  const draft=mixed();
  Object.assign(draft.document.steps[1],{with:{text:{value:'  "поле"\n '}},control:{op:"cache"},depends_on:["a1"]});
  const value=compositionFor(draft,[block],catalog)!,code=compositionCode(value);
  expect(code.split("\n")).toHaveLength(value.source.steps.length+8);
  expect(parseFormulaJSON(code)).toStrictEqual(value.source);
  expect(expandFormula(parseFormulaJSON(code),[block],draft,value.allowed)).toStrictEqual(draft);
  render(<CompositionCode value={value} edit={vi.fn()} apply={vi.fn()}/>);
  const select=screen.getByRole("combobox",{name:"Перейти к вызову в исходном коде"});
  expect(select).toHaveTextContent("№ 113–114 · Портал · Подготовить адрес запроса");
  fireEvent.change(select,{target:{value:"111"}});
  const text=screen.getByRole("textbox") as HTMLTextAreaElement;
  expect(text).toHaveFocus();
  const selection=text.value.slice(text.selectionStart,text.selectionEnd);
  expect(selection).toContain('"call": "prepare@2"');
  expect(selection).toContain('"ids"');
  expect(selection).toContain("steps.a110");
});

it("находит вызов по тем же номерам в исходнике сохранённой формулы",()=>{
  const draft=mixed();
  draft.connectors!.reverse();
  render(<FormulaDetails catalog={catalog} library={[block]} value={{...draft,formula:draft.document.name,hash:"h",version:2,
    plan:{hash:"h",nodes:[],outputs:{}},paused:false,status:"tested",hybrid:false}}/>);
  fireEvent.click(screen.getByText("Исходный код"));
  const select=screen.getByRole("combobox",{name:"Перейти к вызову в исходном коде"});
  expect(select).toHaveTextContent("№ 56–57 · Портал");
  fireEvent.change(select,{target:{value:"55"}});
  expect(window.getSelection()?.toString()).toContain("steps.a55");
  expect(window.getSelection()?.toString()).not.toContain("steps.a110");
});
