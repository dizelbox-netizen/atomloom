import {fireEvent,render,screen} from "@testing-library/react";
import {it,expect,vi} from "vitest";
import AgentSwitches from "./AgentSwitches";
import {setAgentEnabled} from "../api";
vi.mock("../api",()=>({
  getOrchestratorAgents:async()=>({agents:{codex:{enabled:true},claude:{enabled:false}}}),
  setAgentEnabled:vi.fn().mockResolvedValue({enabled:false}),
}));
it("изменяет только выбранного агента после ответа сервера",async()=>{
  render(<AgentSwitches/>);
  fireEvent.click(await screen.findByText("Выключить codex"));
  expect(setAgentEnabled).toHaveBeenCalledWith("codex",false);
  expect(await screen.findByText("Включить codex")).toBeVisible();
  expect(screen.getByText("Включить claude")).toBeVisible();
});
