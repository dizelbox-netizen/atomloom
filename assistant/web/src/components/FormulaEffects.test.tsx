import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import { blank, title, type Catalog } from "../formulaEditor";
import FormulaEffects, { StepContract } from "./FormulaEffects";
import { TrialOutput } from "./FormulaTrial";
import { stepFacts } from "./StepFacts";

const catalog: Catalog = { operators: [], atoms: [
  { name: "object.set_string", version: "1.0.0", inputs: {}, effect: "pure", output: "object" },
  { name: "sample.store", version: "1.2.0", inputs: {}, effect: "write", output: "object" },
  { name: "sample.load", version: "1.2.0", inputs: {}, effect: "read", output: "object" },
] };

it("derives effects from exact versions and branches, ignoring captions and request-shaped data", async () => {
  const draft = blank();
  draft.document.name = "chatzone-add-reaction";
  draft.presentation = { steps: { request: { title: "POST https://example.invalid" } } };
  draft.document.steps = [{ id: "request", use: "object.set_string@1.0.0", with: {
    object: { value: { method: "POST" } }, field: { value: "path" }, value: { value: "/send" },
  } }];
  draft.document.outputs = { request: { ref: "steps.request" } };
  const { rerender } = render(<FormulaEffects draft={draft} catalog={catalog}/>);
  const summary = screen.getByLabelText("По открытой формуле");
  expect(summary).toHaveTextContent("Внешних вызовов в формуле нет");
  fireEvent.click(screen.getByText("Атомы и выходы"));
  expect(await screen.findByText("steps.request → request")).toBeVisible();
  expect(summary).not.toHaveTextContent(/POST|send|example.invalid/);
  draft.document.name = "unrelated-document";
  draft.document.steps[0].control = { op: "if", cases: { else: "sample.store@1.2.0" } };
  rerender(<FormulaEffects draft={draft} catalog={catalog}/>);
  expect(summary).toHaveTextContent("ветка else");
  expect(summary).toHaveTextContent("Запись");
  expect(summary).not.toHaveTextContent("Только вычисления");
  draft.document.steps = [{ id: "request", use: "sample.load@1.2.0" }];
  rerender(<FormulaEffects draft={draft} catalog={catalog}/>);
  expect(summary).toHaveTextContent("Чтение");
  expect(summary).not.toHaveTextContent("Запись");
  draft.document.steps[0].use = "sample.load@2.0.0";
  rerender(<FormulaEffects draft={draft} catalog={catalog}/>);
  expect(summary).toHaveTextContent("Не все действия определены");
  expect(summary).not.toHaveTextContent(/Чтение|Только вычисления/);
  rerender(<FormulaEffects draft={draft}/>);
  expect(screen.getByText(/Без каталога/)).toBeVisible();
  rerender(<FormulaEffects catalog={catalog}/>);
  expect(screen.getByText(/Исправьте исходный код/)).toBeVisible();
});

it("links the current step to its argument sources without exposing constant values", () => {
  const draft = blank();
  draft.document.steps = [{id:"send",use:"sample.store@1.2.0",depends_on:["ready"],with:{
    payload:{ref:"steps.data"},enabled:{ref:"inputs.ok"},value:{value:"private-value"},
  }}];
  let selected = "";
  const {rerender} = render(<FormulaEffects draft={draft} catalog={catalog} reveal={id => { selected = id; }}/>);
  const summary = screen.getByLabelText("По открытой формуле");
  expect(summary).toHaveTextContent("payload ← steps.data");
  expect(summary).toHaveTextContent("enabled ← inputs.ok");
  expect(summary).toHaveTextContent("После · ready");
  expect(summary).not.toHaveTextContent("private-value");
  fireEvent.click(screen.getByRole("button",{name:"Шаг 1 ↓"}));
  expect(selected).toBe("send");
  draft.document.steps[0].with = {enabled:{ref:"steps.changed"}};
  rerender(<FormulaEffects draft={draft} catalog={catalog}/>);
  expect(summary).toHaveTextContent("enabled ← steps.changed");
  expect(summary).not.toHaveTextContent("inputs.ok");
});

it("различает эффект атома и возможное действие подключённого исполнителя",()=>{
  const draft=blank();
  draft.document.steps=[{id:"observe",use:"sample.load@1.2.0"}];
  render(<FormulaEffects draft={draft} catalog={catalog} operations={[{atom:"sample.load@1.2.0",action:"move",
    title:"Перенести",description:"",step:"observe",effect:"external"}]}/>);
  const summary=screen.getByLabelText("По открытой формуле");
  expect(summary).toHaveTextContent("Чтение");
  expect(summary).toHaveTextContent("Возможное действие исполнителя · Внешнее действие");
});

it("не выбирает удобный контракт из двух одноимённых версий",()=>{
  const draft=blank();
  const step={id:"check",use:"sample.store@1.2.0"};
  draft.document.steps=[step];
  const ambiguous={...catalog,atoms:[...catalog.atoms,{...catalog.atoms[1],effect:"pure"}]};
  render(<><FormulaEffects draft={draft} catalog={ambiguous}/><StepContract step={step} catalog={ambiguous}/></>);
  const summary=screen.getByLabelText("По открытой формуле");
  expect(summary).toHaveTextContent("Не все действия определены");
  expect(summary).not.toHaveTextContent(/Только вычисления|Запись/);
  expect(screen.getByLabelText("Контракт шага check")).toHaveTextContent("несколько записей этой версии");
  expect(stepFacts(ambiguous)([step]).label).toBe("Эффект неизвестен");
  expect(title("http.post_json_if@9.9.9",catalog)).toBe("http.post_json_if@9.9.9");
});

it("не скрывает конфликт действий у вычисления, в том числе внутри ветки",()=>{
  const draft=blank(),atom="object.set_string@1.0.0";
  const op={atom,action:"store",step:"a",effect:"write"};
  draft.document.steps=[{id:"a",use:atom}];
  const {rerender}=render(<FormulaEffects draft={draft} catalog={catalog} operations={[op,{...op,step:"b"}]}/>);
  const summary=screen.getByLabelText("По открытой формуле");
  expect(summary).toHaveTextContent("Возможное действие исполнителя · Запись");
  for(const other of [{...op,effect:"read"},{...op,action:"delete"}]){
    for(const operations of [[op,other,op],[other,op,other]]){
      rerender(<FormulaEffects draft={draft} catalog={catalog} operations={operations}/>);
      expect(summary).toHaveTextContent("зарегистрированы разные действия исполнителя");
      expect(summary).not.toHaveTextContent(/Только вычисления|Возможное действие исполнителя|Чтение|Запись/);
      expect(stepFacts(catalog,undefined,operations)(draft.document.steps)).toMatchObject({
        pure:false,conflict:true,effect:"unknown",adapters:[],
      });
    }
  }
  draft.document.steps=[{id:"a",use:"sample.load@1.2.0",control:{op:"if",cases:{else:atom}}}];
  rerender(<FormulaEffects draft={draft} catalog={catalog} operations={[op,{...op,effect:"external"}]}/>);
  expect(summary).toHaveTextContent("ветка else");
  expect(summary).toHaveTextContent("зарегистрированы разные действия исполнителя");
  expect(summary).toHaveTextContent("Чтение");
});

it("оставляет настоящее имя результата видимым при вводящей в заблуждение подписи",()=>{
  render(<TrialOutput output={{ok:true}} presentation={{outputs:{ok:"Платёж отправлен"}}}/>);
  const row=screen.getByText("ok").closest("div")!;
  expect(row).toHaveTextContent("Подпись автора · Платёж отправлен");
  expect(row.querySelector("b")).toHaveTextContent("Да");
  expect(row.querySelector("code")).toHaveTextContent("ok");
});
