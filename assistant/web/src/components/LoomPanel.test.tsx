import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { vi, it, expect, beforeEach } from "vitest";
import { loomApi } from "../api";
import LoomPanel from "./LoomPanel";

vi.mock("../api", () => ({ loomApi: vi.fn() }));
vi.mock("./Markdown", () => ({default: () => null}));
const api = vi.mocked(loomApi);
beforeEach(()=>{
  api.mockReset();
  sessionStorage.clear();
  HTMLDialogElement.prototype.showModal = function(){ this.open = true; };
});
it("keeps the ordinary navigation when the host is disabled", async()=>{
  api.mockResolvedValue({state:"disabled"});
  const {container}=render(<LoomPanel tasks={[]}/>);
  await waitFor(()=>expect(api).toHaveBeenCalled());
  expect(container.childElementCount).toBe(0);
});
it("читает закреплённую версию скила при отключённом движке", async()=>{
  const target=document.createElement("div");document.body.append(target);
  api.mockResolvedValueOnce({state:"disabled"}).mockResolvedValueOnce({
    formula:"example", version:1, hash:"abc", document:{name:"example",inputs:{},steps:[]},plan:{hash:"abc",nodes:[],outputs:{}}
  });
  const mounted=render(<LoomPanel tasks={[]} target={target} selectedSkill="foo"/>);
  expect(await screen.findByText("Формула · example v1")).toBeVisible();
  expect(screen.queryByText("Запустить")).toBeNull();
  expect(api).toHaveBeenCalledWith("/saved/skills/foo");
  expect(api.mock.calls.every(args=>!args[1])).toBe(true);
  mounted.unmount();target.remove();
});
it("recovers the draft and reports JSON errors without invoking the host", async()=>{
  api.mockImplementation(async path=>path==="/catalog"?{atoms:[],operators:[]}:{state:"ready",definitions:[],runs:[]});
  const panel=render(<LoomPanel tasks={[]}/>);
  fireEvent.click(await screen.findByText("Формулы · 0"));
  fireEvent.click(screen.getByText("Создать формулу"));
  fireEvent.click(await screen.findByText("Исходный код"));
  fireEvent.change(screen.getByLabelText(/Документ, пример/),{target:{value:"{"}});
  expect(screen.getByText("Перейти к проверке")).toBeDisabled();
  expect(await screen.findByRole("alert")).toHaveTextContent("Ошибка в JSON");
  expect(api.mock.calls.some(c=>c[0]==="/validate")).toBe(false);
  panel.unmount();
  render(<LoomPanel tasks={[]}/>);
  fireEvent.click(await screen.findByText("Формулы · 0"));
  fireEvent.click(screen.getByText("Продолжить черновик"));
  expect(await screen.findByLabelText(/Документ, пример/)).toHaveValue("{");
});

it("добавляет шаг из фактического каталога хоста без запуска",async()=>{
  api.mockImplementation(async path=>path==="/catalog"?{atoms:[{name:"text.trim",version:"1.0.0",
    inputs:{text:"string"},output:"string",effect:"pure"}],operators:[]}:{state:"ready",definitions:[],runs:[]});
  render(<LoomPanel tasks={[]}/>);
  fireEvent.click(await screen.findByText("Формулы · 0"));
  fireEvent.click(screen.getByText("Создать формулу"));
  fireEvent.click(await screen.findByText("text.trim@1.0.0"));
  fireEvent.click(screen.getByRole("button",{name:"Исходный код"}));
  const data=JSON.parse((screen.getByLabelText(/Документ, пример/) as HTMLTextAreaElement).value);
  expect(data.document.steps[0]).toEqual({id:"step1",use:"text.trim@1.0.0",with:{text:{value:""}}});
  expect(data.document.outputs.result).toEqual({ref:"steps.step1"});
  expect(api.mock.calls.every(args=>!args[1])).toBe(true);
});

it("в обзоре показывает только шаги проверенной привязки и не запускает формулу",async()=>{
  const target=document.createElement("div");document.body.append(target);
  const binding={skill:"custom",name:"letter",version:2,hash:"trusted",rev:4};
  api.mockResolvedValueOnce({state:"ready",bindings:[binding],definitions:[{id:"letter",active:2,rev:3}],runs:[]})
    .mockResolvedValueOnce({formula:"letter",version:2,hash:"other",plan:{hash:"other",nodes:[]},
      document:{name:"letter",inputs:{},steps:[]},presentation:{inputs:{text:"Чужая версия"}}});
  const mounted=render(<LoomPanel tasks={[]} target={target} selectedSkill="custom" overview/>);
  expect(await screen.findByRole("alert")).toHaveTextContent(/хеш не совпадают/);
  expect(target).not.toHaveTextContent("Чужая версия");
  expect(api).toHaveBeenCalledWith("/saved/skills/custom");
  expect(api.mock.calls.every(args=>!args[1])).toBe(true);
  mounted.unmount();target.remove();
});
