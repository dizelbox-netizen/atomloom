import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";
import { loomApi } from "../api";
import ConnectorsPage from "./ConnectorsPage";
import example from "../../../server/portable/chatzone-ensure-reaction.json";

vi.mock("../api", () => ({ loomApi: vi.fn(), listSkills: vi.fn() }));
const api = vi.mocked(loomApi);
const atom = {name:"http.get",version:"1.0.0",inputs:{url:"string"},output:"string",effect:"read"};
const post_atom = {name:"http.post_json_if",version:"1.0.0",inputs:{url:"string",body:"object",enabled:"bool"},output:"string",effect:"external"};
const operations = ["GET","POST"];
const click = (name:string) => fireEvent.click(screen.getByRole("button",{name}));
const input = () => screen.getByLabelText(/Документ, пример и эталон/) as HTMLTextAreaElement;
const edit = (data:object) => fireEvent.change(input(),{target:{value:JSON.stringify(data)}});
const item = {name:"custom",version:1,title:"Проверить",connector:"Мой сервис",presentation:{},outputs:{},
  document:{schema:1,name:"custom",inputs:{},steps:[],outputs:{}}};
const replay = {mode:"replay",hash:"a".repeat(64),steps:example.document.steps.map(s=>s.id),outputs:example.expected,
  delivery:"simulated",gets:example.reads.map(({step,url})=>({step,url})),post:example.post};
beforeEach(()=>{
  api.mockReset();
  api.mockImplementation(async path=>{
    if(!path)return {};
    if(path==="/blocks?in_use=true")return [item];
    if(path==="/http-examples")return [example];
    if(path==="/http-profiles")return {get:atom,post:post_atom};
    if(path==="/catalog")return {origins:{},atoms:[],operators:[]};
    if(path==="/http-action-replay")return replay;
    throw Error("Unexpected request "+path);
  });
});
async function open(){
  const previous=location.href;
  history.replaceState(null,"","?page=connectors&example="+example.document.name);
  try {
    render(<ConnectorsPage onClose={vi.fn()}/>);
    await waitFor(()=>expect(screen.getByText(example.document.name).closest("button")).toHaveAttribute("aria-pressed","true"));
  }finally{history.replaceState(null,"",previous);}
}

it("opens an independent document by exact name without attaching it to the selected connector or auto-running it",async()=>{
  await open();
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  const actions=screen.getByLabelText("По открытой формуле");
  expect(actions.textContent?.match(/http\.get@/g)).toHaveLength(4);
  expect(actions.textContent?.match(/http\.post_json_if@/g)).toHaveLength(1);
  for(const method of operations)expect(screen.getByLabelText("Разрешения и ответы для примера")).toHaveTextContent(method);
  click("Проверить без сети");
  expect(await screen.findByText("Результат действия подтверждён на примере")).toBeVisible();
  expect(api.mock.calls.at(-1)).toEqual(["/http-action-replay",{document:example.document,input:example.sample,reads:example.reads,post:example.post}]);
  api.mockResolvedValueOnce({...replay,delivery:"skipped",outputs:{already_present:true,verified:false}});
  click("Проверить без сети");
  expect(await screen.findByText("Результат действия не подтверждён на примере")).toBeVisible();
  expect(screen.getByText(/Формула пропустила POST/)).toBeVisible();
});

it("requires a data dependency on the final observation and resets permissions on renamed steps",async()=>{
  await open();
  click("Исходный код");
  const data=JSON.parse(input().value);
  const saved=JSON.parse(input().value);
  data.document.steps.at(-1).with.rows.ref="steps.rows";
  data.document.steps.at(-1).depends_on=["check"];
  edit(data);
  click("Проверить без сети");
  expect(screen.getByText(/Свяжите выход verified/)).toBeVisible();
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
  const doc=saved.document;
  doc.steps.find((s:{id:string})=>s.id==="submit").id="new_submit";
  doc.steps.find((s:{id:string})=>s.id==="check").depends_on=["new_submit"];
  doc.presentation=undefined;
  delete saved.presentation.steps.submit;
  edit(saved);
  click("Обновить список по шагам");
  expect(screen.getByLabelText("Разрешённый URL · new_submit")).toHaveValue("");
  expect(screen.getByLabelText("Разрешённый URL · check")).toHaveValue(example.reads.at(-1)!.url);
  expect(screen.getByText("Проверить без сети")).toBeDisabled();
  expect(api.mock.calls.every(([,body])=>!body)).toBe(true);
});
