import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { asMoscow, groupResults } from "./DayOverview";
import { DEFAULT_FILTERS, foldInbox, indexInbox, inboxView, purpose, ruleSuggestions } from "./inboxView";
import HomePage from "./HomePage";
import type { InboxItem } from "../api";
import type { Task } from "../types";
import VersionDiff from "./VersionDiff";

function message(id:string, patch:Partial<InboxItem>={}):InboxItem {
  return {source:"email",item_id:id,title:"Нужны документы?",preview:"",sender:"a@example.org",scope:"work",
    received_at:"2026-12-15T13:00:00Z", classification:"unclassified",processing_status:"new",history:[],...patch} as InboxItem;
}
it("не объединяет похожие уведомления, учётные записи и области", () => {
  const list = [message("1"),message("2")];
  const view = (items:InboxItem[]) => inboxView(indexInbox(items),DEFAULT_FILTERS, Date.now());
  expect(foldInbox(view(list),new Set()).groups[0].items).toHaveLength(2);
  const items = [...list, message("3",{account:"other"}), message("4",{scope:"personal"})].map(x=>({...x,thread_ref:"x"}));
  const grouped = foldInbox(view(items), new Set());
  expect(grouped.groups[0].items).toHaveLength(3);
  expect(foldInbox(view(items), new Set([grouped.threads.get("1")!.key])).groups[0].items).toHaveLength(4);
  expect(purpose(list[0])).toBe("reply");
  expect(inboxView(indexInbox(items),{...DEFAULT_FILTERS,purpose:"info"},Date.now()).groups).toEqual([]);
});
it("предлагает правило только на основании ручных решений", () => {
  const items = ["1","2","3"].map(id=>message(id,{processing_status:"archived",history:[{action:"archived",at:"",by:"owner"}]}));
  expect(ruleSuggestions(items)).toEqual([["a@example.org",3]]);
  items[0].history[0].rule_ids = ["automatic"];
  expect(ruleSuggestions(items)).toEqual([]);
});
it("группирует результаты, сохраняет отметки и поддерживает отмену", () => {
  localStorage.removeItem("assistant.viewed");
  const tasks = ["a","b"].map(id=>({id,status:"done",updated:"2026-12-15T23:00:00Z",title:"Готовая сводка"} as Task));
  expect(groupResults(tasks)).toHaveLength(1);
  expect(asMoscow(Date.parse(tasks[0].updated!)).slice(0,10)).toBe("2026-12-16");
  render(<HomePage tasks={tasks} onOpenTask={vi.fn()} onOpenTasks={vi.fn()} onCreated={vi.fn()} />);
  fireEvent.click(screen.getByText("Отметить все просмотренными"));
  expect(Object.keys(JSON.parse(localStorage.getItem("assistant.viewed")!))).toHaveLength(2);
  fireEvent.click(screen.getByText(/Отменить отметку/));
  expect(JSON.parse(localStorage.getItem("assistant.viewed")!)).toEqual({});
});
it("отмечает повтор без изменения вывода", () => {
  render(<VersionDiff current="То же" history={[{text:"То же"}]}/>);
  fireEvent.click(screen.getByText(/Сравнить версии/));
  expect(screen.getByText(/Текст совпадает/)).toBeVisible();
});
