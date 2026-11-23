import { useLayoutEffect, type RefObject } from "react";
import { getTaskOpenRecorder } from "../taskOpenMetrics";

/** Two animation frames put the endpoint after a frame containing real data. */
export function useTaskOpenPaint(taskId: string, ready: boolean, content: RefObject<HTMLElement>) {
  useLayoutEffect(() => {
    if (!ready) return;
    const recorder = getTaskOpenRecorder();
    const token = recorder.token(taskId);
    if (!token) return;
    let first = 0;
    let second = 0;
    let closed = false;
    const schedule = () => {
      window.cancelAnimationFrame(first);
      window.cancelAnimationFrame(second);
      if (closed || document.visibilityState !== "visible") return;
      first = window.requestAnimationFrame(() => {
        second = window.requestAnimationFrame(() => {
          const element = content.current;
          const rect = element?.getBoundingClientRect();
          if (!closed && document.visibilityState === "visible" && element?.isConnected
              && element.dataset.taskContentId === taskId && rect && rect.width > 0 && rect.height > 0)
            recorder.finish(token);
        });
      });
    };
    schedule();
    const resize = typeof ResizeObserver === "undefined" ? null : new ResizeObserver(schedule);
    if (content.current) resize?.observe(content.current);
    document.addEventListener("visibilitychange", schedule);
    return () => {
      closed = true;
      window.cancelAnimationFrame(first);
      window.cancelAnimationFrame(second);
      document.removeEventListener("visibilitychange", schedule);
      resize?.disconnect();
    };
  }, [taskId, ready, content]);
}
