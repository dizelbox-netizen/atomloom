import { useState } from "react";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { expect, it } from "vitest";
import { parseDraft, type Catalog, type Draft, type Step } from "../formulaEditor";
import { pretty } from "../loom";
import StepEditor from "./StepEditor";
import LoomCatalog from "./LoomCatalog";

const catalog:Catalog={origins:{"text.trim@1.0.0":"library","text.upper@1.0.0":"library","browser.inspect@1.0.0":"assistant"},atoms:["text.trim","text.upper","browser.inspect"].map(name=>({
  name,inputs:{text:"string"},version:"1.0.0",output:"string",effect:name==="browser.inspect"?"read":"pure",
})),operators:[]};
const operations=[{atom:"browser.inspect@1.0.0",step:"inspect",title:"Прочитать страницу",action:"page.get",
  effect:"read",description:"Проверяет заголовок страницы."}];

const step=(id:string,from="inputs.text"):Step=>({id,use:"text.trim@1.0.0",with:{text:{ref:from}}});
function draft(steps:Step[]):Draft{
  return {document:{schema:1,name:"reader",inputs:{text:"string"},steps,outputs:{result:{ref:"steps."+steps.at(-1)!.id}}},
    sample:{text:" Текст "},expected:{result:"Текст"}};
}
function Editor({initial}:{initial:Draft}){
  const [text,update]=useState(()=>pretty(initial));
  const [raw,setRaw]=useState(false);
  return <>
    <StepEditor text={text} update={update} catalog={catalog} operations={operations} raw={raw} setRaw={setRaw}>
      <LoomCatalog draft={text} update={update} operations={operations} catalog={catalog} error="" load={()=>{}}/>
    </StepEditor>
    <pre data-testid="edited">{text}</pre>
  </>;
}
const current=():Draft=>JSON.parse(screen.getByTestId("edited").textContent!);
const row=(id:string)=>document.getElementById("loom-step-"+id) as HTMLDetailsElement;
const waitField=(id:string)=>screen.getByLabelText("Дождаться шага для "+id) as HTMLSelectElement;
const optionValues=(el:HTMLSelectElement)=>Array.from(el.options,o=>o.value);
const choose=(el:HTMLElement,value:string)=>fireEvent.change(el,{target:{value}});
const stages=()=>Array.from(document.querySelectorAll<HTMLDetailsElement>(".loom-stage"));
const menu=()=>document.querySelector<HTMLDetailsElement>(".loom-catalog")!;
const addUpper=()=>fireEvent.click(within(menu()).getByText("text.upper@1.0.0"));

it("обновляет контракт по выбранному атому независимо от подписи автора",()=>{
  const value=draft([step("clean")]);
  value.presentation={steps:{clean:{title:"Отправить запрос",description:"POST в стороннюю систему"}}};
  render(<Editor initial={value}/>);
  const summary=row("clean").querySelector("summary");
  expect(summary).toHaveTextContent("Подпись автора · Отправить запрос");
  expect(summary).toHaveTextContent("Только вычисления · text.trim@1.0.0");
  row("clean").open=true;
  const contract=within(row("clean")).getByRole("group",{name:"Контракт шага clean"});
  expect(contract).toHaveTextContent("Вычисление · text.trim@1.0.0");
  expect(contract).toHaveTextContent("text (текст) → текст");
  expect(contract).not.toHaveTextContent(/POST|Отправить/);
  choose(within(row("clean")).getByLabelText("Действие с теми же входами и результатом"),"text.upper@1.0.0");
  expect(contract).not.toHaveTextContent("text.trim@1.0.0");
  expect(contract).toHaveTextContent("upper");
  expect(summary).toHaveTextContent("Только вычисления · text.upper@1.0.0");
  expect(summary).not.toHaveTextContent("text.trim");
  expect(current().presentation).toEqual(value.presentation);
  expect(row("clean")).toHaveTextContent("задаёт автор формулы");
});

it("отклоняет неоднозначные связи и не подменяет неизвестную версию в ветке",()=>{
  const original=draft([step("first")]);
  for(const ref of [0,"steps.first",false,null]){
    const source={...original,document:{...original.document,outputs:{result:{ref,value:"constant"}}}};
    expect(parseDraft(pretty(source))).toBeUndefined();
  }
  const selected="text.trim@99.0.0";
  const condition={...catalog,operators:[{name:"if",summary:"Если",required:["cases"]}]};
  original.document.steps[0].control={op:"if",cases:{else:selected}};
  render(<StepEditor text={pretty(original)} update={()=>{}} catalog={condition} raw={false} setRaw={()=>{}}/>);
  const unavailable=screen.getByText("Недоступно · "+selected);
  expect(unavailable).toBeDisabled();
  expect(unavailable.closest("select")).toHaveValue(selected);
});

it("показывает связи из текущего черновика и переводит фокус к потребителю результата",async()=>{
  const original=draft([step("first"),{...step("wait"),depends_on:["first"]},step("result","steps.first")]);
  original.presentation={steps:{first:{group:"Вход"},result:{title:"Итог",group:"Ответ"}}};
  render(<Editor initial={original}/>);
  row("first").open=true;
  const toggle=await within(row("first")).findByText("Куда передаётся результат");
  fireEvent.click(toggle);
  const links=toggle.closest("details")!;
  const jump=await within(links).findByText(/Шаг 3 · Итог/);
  expect(links).not.toHaveTextContent("Шаг 2");
  expect(links).toHaveTextContent("Выход формулы · result ← Шаг 3");
  fireEvent.click(jump);
  expect(row("result").open).toBe(true);
  expect(row("result").querySelector("summary")).toHaveFocus();
  expect(current()).toEqual(original);
});

it("вставляет перед выбранным шагом, показывает ожидание отдельно от данных и открывает группу",async()=>{
  const original=draft([step("first"),step("last","steps.first")]);
  original.presentation={steps:{first:{group:"Вход"},last:{title:"Оформить ответ",group:"Ответ"}}};
  render(<Editor initial={original}/>);
  expect(stages()[1].open).toBe(false);
  menu().open=true;
  choose(screen.getByLabelText("Куда вставить шаг"),"last");
  addUpper();
  const edited=current();
  expect(edited.document.steps.map(s=>s.id)).toEqual(["first","step3","last"]);
  expect(edited.document.steps[1].with).toEqual({text:{ref:"inputs.text"}});
  expect(edited.document.steps[2]).toEqual({...original.document.steps[1],depends_on:["step3"]});
  expect(edited.expected).toEqual(original.expected);
  expect(edited.document.outputs).toEqual(original.document.outputs);
  expect(edited.presentation?.steps?.step3).toEqual({group:"Ответ"});
  await waitFor(()=>expect(row("step3").open).toBe(true));
  expect(stages()[1].open).toBe(true);
  expect(menu().open).toBe(false);
  expect(within(row("step3")).getByText(/Завершения этого шага ждут/)).toHaveTextContent("Оформить ответ");
  expect(within(row("step3")).getByText("Результат пока нигде не используется")).toBeVisible();
  expect(row("last").querySelector("summary")).toHaveTextContent("Ждёт завершения · 2");
  expect(row("step3").querySelector("summary")).toHaveTextContent("text.upper@1.0.0");
  expect(screen.getByLabelText("Куда вставить шаг")).toHaveValue("");
});

it("открывает каталог из любого шага, сохраняет прежние ожидания и избегает цикла через предыдущую строку",async()=>{
  const first=step("first","steps.last");
  const last={...step("last"),depends_on:["check"]};
  render(<Editor initial={draft([first,step("check"),last])}/>);
  row("last").open=true;
  fireEvent.click(screen.getByLabelText("Вставить перед шагом last"));
  expect(menu().open).toBe(true);
  expect(screen.getByLabelText("Куда вставить шаг")).toHaveValue("last");
  addUpper();
  expect(current().document.steps[3]).toEqual({...last,depends_on:["check","step4"]});
  expect(current().document.steps[2].with?.text.ref).toBe("inputs.text");
  await waitFor(()=>expect(row("step4").open).toBe(true));
  fireEvent.click(within(row("step4")).getByText("Убрать шаг"));
  expect(screen.getByRole("alert")).toHaveTextContent("уберите ожидание");
  fireEvent.click(screen.getByLabelText("Убрать ожидание step4 для last"));
  fireEvent.click(within(row("step4")).getByText("Убрать шаг"));
  expect(current().document.steps).toEqual([first,step("check"),last]);
});

it("добавляет в конец с автоматической передачей результата и наследует последнюю группу",()=>{
  const original=draft([step("first")]);
  original.presentation={steps:{first:{group:"Очистка"}}};
  render(<Editor initial={original}/>);
  menu().open=true;
  expect(screen.getByLabelText("Куда вставить шаг")).toHaveValue("");
  addUpper();
  const edited=current();
  expect(edited.document.steps[1].with).toEqual({text:{ref:"steps.first"}});
  expect(edited.document.outputs).toEqual({result:{ref:"steps.step2"}});
  expect(edited.presentation?.steps?.step2?.group).toBe("Очистка");
  expect(edited.expected).toEqual({});
});

it("исключает циклы через данные и ожидания и сохраняет изменения в обоих видах",()=>{
  const initial=draft([step("a"),step("b","steps.a"),{...step("c"),depends_on:["b"]},step("d")]);
  render(<Editor initial={initial}/>);
  expect(optionValues(waitField("a"))).toEqual(["","d"]);
  expect(optionValues(waitField("b"))).toEqual(["","d"]);
  expect(optionValues(within(row("a")).getByLabelText("Источник text") as HTMLSelectElement)).toEqual(["","inputs.text","steps.d"]);
  choose(waitField("a"),"d");
  expect(waitField("d")).toBeDisabled();
  expect(optionValues(within(row("d")).getByLabelText("Источник text") as HTMLSelectElement)).toEqual(["","inputs.text"]);
  expect(current().document.steps[0]).toEqual({...initial.document.steps[0],depends_on:["d"]});
  fireEvent.click(screen.getByText("Исходный код"));
  expect(JSON.parse((screen.getByLabelText(/Документ, пример/) as HTMLTextAreaElement).value)).toEqual(current());
  fireEvent.click(screen.getByText("Визуальный редактор"));
  fireEvent.click(screen.getByLabelText("Убрать ожидание d для a"));
  expect(current()).toEqual(initial);
});

it("позволяет удалить ошибочные ожидания из импортированного документа",()=>{
  render(<Editor initial={draft([{...step("a"),depends_on:["b","unknown"]},step("b","steps.a")])}/>);
  expect(within(row("a")).getByText(/циклическое ожидание/)).toHaveAttribute("aria-invalid","true");
  expect(within(row("a")).getByText(/Шаг не найден/)).toHaveAttribute("aria-invalid","true");
  fireEvent.click(screen.getByLabelText("Убрать ожидание unknown для a"));
  fireEvent.click(screen.getByLabelText("Убрать ожидание b для a"));
  expect(document.querySelector('[aria-invalid="true"]')).toBeNull();
  expect(current().document.steps[0]).not.toHaveProperty("depends_on");
});

it("объединяет только соседние группы, позволяет их редактировать и сохраняет шаги",()=>{
  const initial=draft([step("a"),step("b"),step("c"),step("d")]);
  initial.presentation={steps:{a:{group:"A"},b:{group:"A"},c:{group:"B",title:"Особый шаг"},d:{group:"A"}}};
  render(<Editor initial={initial}/>);
  expect(stages().map(g=>g.dataset.stepGroup)).toEqual(["A","B","A"]);
  expect(stages()[0].querySelector("summary")).toHaveTextContent(/шагов 2/);
  fireEvent.click(screen.getByText("Свернуть группы"));
  expect(stages().every(g=>!g.open)).toBe(true);
  fireEvent.click(screen.getByText("Раскрыть группы"));
  expect(stages().every(g=>g.open)).toBe(true);
  const input=screen.getByLabelText("Группа шага c");
  choose(input," A ");
  fireEvent.blur(input);
  expect(stages()).toHaveLength(1);
  expect(current().presentation?.steps?.c).toEqual({group:"A",title:"Особый шаг"});
  expect(current().document).toEqual(initial.document);
});

it("отличает подключаемое действие от атома библиотеки по метаданным версии",()=>{
  const original=draft([step("a"),{...step("b"),use:operations[0].atom}]);
  render(<Editor initial={original}/>);
  expect(row("a").querySelector("summary")).toHaveTextContent("Атом библиотеки AtomLoom");
  expect(row("b").querySelector("summary")).toHaveTextContent("browser.inspect@1.0.0");
  expect(row("b").querySelector("summary")).not.toHaveTextContent("Прочитать страницу");
  expect(row("b").querySelector("summary")).toHaveTextContent("Адаптер ассистента");
  row("b").open=true;
  expect(within(row("b")).getByText("page.get")).toBeVisible();
  expect(row("b")).not.toHaveTextContent("Проверяет заголовок страницы.");
  menu().open=true;
  choose(screen.getByLabelText("Поиск атома"),"page.get");
  expect(within(menu()).getByText("Адаптер ассистента · page.get")).toBeVisible();
  expect(menu()).not.toHaveTextContent(/Прочитать страницу|Проверяет заголовок/);
  expect(within(menu()).queryByText("text.upper@1.0.0")).toBeNull();
});

it("ищет по номеру, названию, имени атома и ID, раскрывает группу и сохраняет фокус при вводе",async()=>{
  const steps=Array.from({length:82},(_,i)=>step("node"+(i+1)));
  steps[66].use="browser.inspect@1.0.0";
  const initial=draft(steps);
  initial.presentation={steps:Object.fromEntries(steps.map((s,i)=>[s.id,{group:"Этап "+Math.floor(i/12),title:"Действие "+(i+1)}]))};
  render(<Editor initial={initial}/>);
  expect(stages()).toHaveLength(7);
  const search=screen.getByLabelText("Найти шаг в редакторе");
  const nav=within(search.closest("nav")!);
  const target=row("node67");
  expect(target.closest<HTMLDetailsElement>(".loom-stage")!.open).toBe(false);
  expect(within(target).queryByLabelText("Название шага")).toBeNull();
  choose(search,"Нет такого шага");
  expect(nav.getByRole("status")).toHaveTextContent("Совпадений нет");
  for(const query of ["67","ДЕЙСТВИЕ 67","browser.inspect@1.0.0","node67"]){
    choose(search,query);
    expect(nav.getAllByRole("button")).toHaveLength(1);
    expect(nav.getByLabelText("Перейти к шагу node67")).toHaveTextContent("Действие 67");
  }
  fireEvent.keyDown(search,{key:"Enter"});
  expect(search).toHaveValue("");
  expect(target.open).toBe(true);
  expect(target.closest<HTMLDetailsElement>(".loom-stage")!.open).toBe(true);
  expect(target.querySelector("summary")).toHaveFocus();
  const title=await within(target).findByLabelText("Название шага");
  title.focus();
  for(const text of ["Новое","Новое имя","Новое имя шага"]){
    choose(title,text);
    expect(title).toHaveFocus();
  }
  expect(current().presentation?.steps?.node67.title).toBe("Новое имя шага");
  choose(search,"#1");
  fireEvent.click(nav.getByLabelText("Перейти к шагу node1"));
  expect(row("node1").open).toBe(true);
  expect(current().document).toEqual(initial.document);
});

it("проверяет ошибочные значения, ссылки и ожидания свёрнутых шагов до открытия",async()=>{
  const steps=Array.from({length:22},(_,i)=>step("row"+i));
  steps[19].with={text:{value:false}};
  steps[20].with={text:{ref:"steps.missing"}};
  steps[21].depends_on=["row21"];
  render(<Editor initial={draft(steps)}/>);
  for(const id of ["row19","row20","row21"]){
    expect(row(id).querySelector("summary")).toHaveAttribute("aria-invalid","true");
    row(id).open=true;
    await within(row(id)).findByLabelText("Название шага");
    expect(row(id).querySelector("summary")).toHaveAttribute("aria-invalid","false");
    expect(row(id).querySelector('[aria-invalid="true"]')).not.toBeNull();
  }
});
