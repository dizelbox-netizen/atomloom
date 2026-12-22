import { fireEvent,render,screen } from "@testing-library/react";
import { expect,it,vi } from "vitest";
import { formulaValueError,parseFormulaJSON } from "../formulaJSON";
import FormulaValue from "./FormulaValue";

it.each([
  ["money",'{"minor":1,"currency":"usd"}'],
  ["money",'{"minor":false,"currency":"RUB"}'],
  ["money",'{"minor":1,"currency":"RUB","fee":3}'],
  ["object",'{"x":[1.0]}'],
  ["object",'{"a":1,"\\u0061":2}'],
  ["object",'{"x":[{"id":1,"id":2}]}'],
  ["records",'[{"n":9007199254740993}]'],
  ["records",'[1,null]'],
  ["array",'[true,1e2]'],
  ["int64","9007199254740992"],
  ["int64","false"],
  ["int64",""],
])("не передаёт некорректное значение %s · %s",(kind,text)=>{
  const change=vi.fn();
  render(<FormulaValue label="Поле" kind={kind} value={kind==="int64"?0:undefined} change={change}/>);
  const field=screen.getByLabelText("Поле");
  fireEvent.change(field,{target:{value:text}});
  expect(field).toHaveValue(text);
  expect(field).toHaveAttribute("aria-invalid","true");
  expect(screen.getByRole("alert")).toBeVisible();
  expect(change).not.toHaveBeenCalled();
});

it("после исправления передаёт сумму и заменяет текст при смене данных",()=>{
  const change=vi.fn();
  const props={label:"Сумма",kind:"money",value:{minor:0,currency:"EUR"},change};
  const view=render(<FormulaValue {...props}/>);
  const field=screen.getByLabelText("Сумма");
  fireEvent.change(field,{target:{value:"{}"}});
  expect(field).toHaveAttribute("aria-invalid","true");
  fireEvent.change(field,{target:{value:'{"minor":-120,"currency":"EUR"}'}});
  expect(change).toHaveBeenCalledWith({minor:-120,currency:"EUR"});
  expect(field).toHaveAttribute("aria-invalid","false");
  view.rerender(<FormulaValue {...props} value={{minor:300,currency:"USD"}}/>);
  expect((field as HTMLTextAreaElement).value).toContain("300");
});

it("отличает цифры и синтаксис JSON в строках от чисел и ключей",()=>{
  const data={text:'1.1e3, "x": { "x": 3 }',sample:[{x:1},{x:2}],nested:{x:{"x":0}},toString:"string",empty:null};
  expect(parseFormulaJSON(JSON.stringify(data))).toEqual(data);
  expect(formulaValueError("object",data)).toBe("");
  expect(formulaValueError("records",[{amount:2**53}])).toMatch(/точно/);
});

it("оставляет незаполненный эталон незаданным, пока пользователь не выберет null",()=>{
  const change=vi.fn();
  render(<FormulaValue kind="null" value={undefined} label="Эталон" change={change}/>);
  expect(change).not.toHaveBeenCalled();
  fireEvent.click(screen.getByLabelText("Эталон"));
  expect(change).toHaveBeenCalledWith(null);
});
