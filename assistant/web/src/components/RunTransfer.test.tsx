import {render,screen} from "@testing-library/react";
import {expect,it} from "vitest";
import type { Run } from "../loom";
import RunTransfer from "./RunTransfer";

const run:Run={id:"job42",task:"T0042",rev:2,name:"select-ready",version:3,history:[],steps:[],
  mode:"formula",models:0,completed:3,total:3,status:"succeeded",attached:true,outputs:{count:1},
  transfer:{origin:"skill",inputs:{rows:{type:"records",source:"shipments",json:true},
    state:{type:"string",source:null}},outputs:{count:"int64"}}};

it("shows the actual field mapping and distinguishes a committed result from a reply",()=>{
  const {rerender}=render(<RunTransfer run={run}/>);
  expect(screen.getByText(/Задача → AtomLoom → результат · без ИИ/)).toBeTruthy();
  expect(screen.getByText(/Поле скила «shipments» · разобрать JSON/)).toBeTruthy();
  expect(screen.getByText(/Постоянное значение/)).toBeTruthy();
  expect(screen.getByText("Результат сохранён в задаче T0042.")).toBeTruthy();
  rerender(<RunTransfer run={{...run,attached:false}}/>);
  expect(screen.getByText(/Связь с текущим результатом задачи не подтверждена/)).toBeTruthy();
  expect(screen.queryByText(/Результат сохранён в задаче/)).toBeNull();
});

it("does not claim a successful check or zero AI use after a hybrid failure",()=>{
  render(<RunTransfer run={{...run,attached:false,mode:"hybrid",models:1,status:"failed",outputs:undefined}}/>);
  expect(screen.queryByText(/без ИИ/)).toBeNull();
  expect(screen.queryByText(/плана и типы выходных полей совпали/)).toBeNull();
  expect(screen.getByText(/Ожидаемые поля · count/)).toBeTruthy();
});

it("describes a link by its recorded origin and port types, independently of field names",()=>{
  const inputs={location:{type:"string",source:"inbox.url"},serial:{type:"int64",source:"inbox.url.id"},
    lookup:{type:"string",source:"inbox.url.id"},label:{type:"string",source:null}};
  const value={...run,browser_run:true,transfer:{origin:"inbox",inputs,outputs:{verified:"bool"}}};
  const {rerender}=render(<RunTransfer run={value}/>);
  expect(screen.getByText("location").parentElement).toHaveTextContent("Ссылка из сообщения");
  expect(screen.getByText("serial").parentElement).toHaveTextContent("Номер из ссылки");
  expect(screen.getByText("lookup").parentElement).toHaveTextContent("Адрес GET с номером из ссылки");
  expect(screen.getByText("label").parentElement).toHaveTextContent("Постоянное значение");
  rerender(<RunTransfer run={{...value,transfer:{...value.transfer,origin:"skill"}}}/>);
  expect(screen.queryByText(/Ссылка из сообщения/)).toBeNull();
});
