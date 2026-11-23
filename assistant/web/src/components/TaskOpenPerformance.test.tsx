import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import TaskOpenPerformance from "./TaskOpenPerformance";
import { getTaskOpenRecorder } from "../taskOpenMetrics";

const recorder = getTaskOpenRecorder();
afterEach(() => { recorder.cancel(); recorder.clear(); vi.restoreAllMocks(); });
it("shows the tail, cancelled slow cases and task navigation from local data", () => {
  let clock = performance.now();
  vi.spyOn(performance, "now").mockImplementation(() => clock);
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  const first = recorder.begin("T-slow", "search")!; clock += 2500; recorder.finish(first);
  recorder.begin("T-cancelled", "list"); clock += 4000; recorder.cancel();
  const open = vi.fn();
  render(<TaskOpenPerformance onOpenTask={open} />);
  const section = screen.getByRole("region", { name: "Скорость открытия задач" });
  expect(within(section).getByText("P95")).toBeInTheDocument();
  expect(within(section).getByRole("button", { name: "T-slow" })).toBeInTheDocument();
  expect(within(section).getByText(/4.00 с · Список · Отменено/)).toBeInTheDocument();
  fireEvent.click(within(section).getByRole("button", { name: "T-slow" }));
  expect(open).toHaveBeenCalledWith("T-slow");
  fireEvent.click(within(section).getByRole("button", { name: "Очистить историю замеров" }));
  expect(within(section).queryByRole("button", { name: "T-slow" })).toBeNull();
});
