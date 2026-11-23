import { useRef } from "react";
import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { getTaskOpenRecorder } from "../taskOpenMetrics";
import { useTaskOpenPaint } from "./useTaskOpenPaint";

let clock = 0;
let frames: Map<number, FrameRequestCallback>;
let nextFrame: number;
const recorder = getTaskOpenRecorder();
function Content({ id, ready }: { id: string; ready: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useTaskOpenPaint(id, ready, ref);
  return ready ? <div ref={ref} data-testid="content" data-task-content-id={id}>Содержимое {id}</div> : <p>Загрузка</p>;
}
function frame() {
  const current = [...frames.values()]; frames.clear(); clock += 16;
  act(() => current.forEach((callback) => callback(clock)));
}
beforeEach(() => {
  clock = 0; frames = new Map(); nextFrame = 0;
  recorder.cancel(); recorder.clear();
  vi.spyOn(performance, "now").mockImplementation(() => clock);
  vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockReturnValue({ width: 200, height: 100 } as DOMRect);
  vi.spyOn(window, "requestAnimationFrame").mockImplementation((callback) => { const id = ++nextFrame; frames.set(id, callback); return id; });
  vi.spyOn(window, "cancelAnimationFrame").mockImplementation((id) => { frames.delete(id); });
});
afterEach(() => { recorder.cancel(); recorder.clear(); vi.restoreAllMocks(); });

it("does not finish on a skeleton or the first pre-paint callback", () => {
  recorder.begin("T1", "list");
  const view = render(<Content id="T1" ready={false} />);
  frame(); frame();
  expect(recorder.snapshot()[0].outcome).toBe("pending");
  clock = 420;
  view.rerender(<Content id="T1" ready />);
  expect(screen.getByTestId("content")).toHaveTextContent("T1");
  frame(); expect(recorder.snapshot()[0].outcome).toBe("pending");
  frame(); expect(recorder.snapshot()[0]).toMatchObject({ outcome: "opened", wallMs: 452 });
  frame(); expect(recorder.snapshot()).toHaveLength(1);
});

it("a stale frame cannot finish another task or a reopened copy", () => {
  recorder.begin("T1", "list");
  const view = render(<Content id="T1" ready />);
  frame(); recorder.cancel(); const reopened = recorder.begin("T1", "search");
  view.unmount(); frame();
  expect(recorder.snapshot().find((row) => row.id === reopened)?.outcome).toBe("pending");
});

it("waits for a visible frame after a background interval", () => {
  const visibility = vi.spyOn(document, "visibilityState", "get");
  recorder.begin("T1", "list");
  visibility.mockReturnValue("hidden"); recorder.visibilityChanged();
  render(<Content id="T1" ready />); frame(); frame();
  expect(recorder.snapshot()[0].outcome).toBe("pending");
  clock = 5000; visibility.mockReturnValue("visible");
  recorder.visibilityChanged(); act(() => document.dispatchEvent(new Event("visibilitychange")));
  frame(); frame();
  expect(recorder.snapshot()[0]).toMatchObject({ outcome: "opened", visibility: "background", wallMs: 5032, visibleMs: 32 });
});
