import { expect, it } from "vitest";
import { stepProperty } from "./formulaNavigation";

it("находит свойство шага по структуре JSON, включая экранированные ключи",()=>{
  const doc={steps:[
    {id:"first",use:"noop",with:{nested:{value:{steps:[{id:"select",use:"nested"}]}}}},
    {use:"real",with:{field:{value:'"id":"select"'}},id:"select"},
  ]};
  for(const obj of [doc,{sample:doc,document:doc,expected:doc}]){
    const text=JSON.stringify(obj,null,2).replaceAll('"use"',String.raw`"\u0075se"`);
    const pos=stepProperty(text,"select","use")!;
    expect(text.slice(pos.start,pos.end)).toBe(String.raw`"\u0075se": "real"`);
    expect(pos.start).toBeGreaterThan(text.indexOf('"document"'));
    expect(stepProperty(text,"absent","id")).toBeUndefined();
  }
  expect(stepProperty(JSON.stringify({steps:[...doc.steps,...doc.steps]}),"select","id")).toBeUndefined();
});
