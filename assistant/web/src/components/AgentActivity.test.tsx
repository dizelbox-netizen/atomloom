import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "vitest";
import AgentActivity from "./AgentActivity";

const steps = ["💭 Проверяю данные", "🔧 Файл: отчёт", "✔ Файл проверен"].map((line,i) =>
  ({line, t: "", ms: 1000 + i}));

it("показывает роботов до начала работы, останавливает её на паузе", () => {
  const {container, rerender} = render(<AgentActivity lines={[]} status="in_progress"/>);
  expect(container.querySelector(".lab")).not.toBeNull();
  expect(screen.getByText("Агенты работают")).toBeVisible();
  expect(screen.getAllByRole("button",{name:/^Отряд · /})).toHaveLength(4);
  expect(container.querySelectorAll(".aa-cube")).toHaveLength(0);
  rerender(<AgentActivity lines={steps} status="blocked"/>);
  expect(container.querySelector(".lab")).toBeNull();
  expect(container.querySelector(".aa-cubes--live")).toBeNull();
  expect(screen.getByText("прогон остановлен")).toBeVisible();
});

it("выбирает шаг клавиатурой, сохраняет историю при поступлении следующего события", () => {
  const {container,rerender} = render(<AgentActivity lines={steps.slice(0,2)} status="in_progress"/>);
  const matrix = container.querySelector(".aa-cubes");
  const selected = screen.getByRole("button",{name:/Шаг 1 · Проверяю данные/});
  fireEvent.click(selected);
  rerender(<AgentActivity lines={steps} status="in_progress"/>);
  expect(container.querySelector(".aa-cubes")).toBe(matrix);
  expect(selected).toHaveAttribute("aria-pressed","true");
  expect(screen.getByText("Проверяю данные")).toBeVisible();
  fireEvent.keyDown(selected,{key:"ArrowRight"});
  expect(screen.getByRole("button",{name:/Шаг 2/})).toHaveFocus();
  fireEvent.click(screen.getByText("К последнему"));
  expect(screen.getByText("Файл проверен")).toBeVisible();
});

it("роботы фильтруют реальные операции, куб раскрывает сводку, Esc возвращает к потоку", () => {
  const lines = ["🔧 Read: a.txt", "💭 Сверяю требования", "🔧 Bash: git diff", "🔧 Bash: npm test", "🔧 Edit: a.txt"]
    .map(line => ({t:"12:45",ms:Date.now(),line}));
  const {container} = render(<AgentActivity lines={lines} status="in_progress"/>);
  expect(container.querySelector(".lab-station[data-active=true]")).toHaveClass("lab-build");
  const read = screen.getByRole("button",{name:"Чтение и поиск · 2"});
  fireEvent.click(read);
  expect(container.querySelectorAll(".aa-cube")).toHaveLength(2);
  expect(screen.getByText("Bash · git diff")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"Предыдущий шаг"}));
  fireEvent.click(screen.getByText("Read · a.txt"));
  expect(screen.getByText("🔧 Read: a.txt")).toBeVisible();
  fireEvent.click(screen.getByRole("button",{name:"Следующий шаг"}));
  const cube = screen.getByRole("button",{name:"Показать сводку действий"});
  fireEvent.click(cube);
  expect(container.querySelector(".aa-details")).toBeVisible();
  fireEvent.keyDown(cube,{key:"Escape"});
  expect(container.querySelector(".aa-details")).not.toBeVisible();
  expect(screen.getByText("Edit · a.txt")).toBeVisible();
});

it("не выдаёт тишину или упоминание команды за новый шаг, но сохраняет движение", () => {
  const {container} = render(<AgentActivity lines={[{line:"Планирую npm test", t:"12:00", ms:Date.now()-45_000}]} status="in_progress"/>);
  expect(container.querySelector(".lab-station[data-active=true]")).toBeNull();
  expect(container.querySelector(".lab")).toHaveAttribute("data-moving","true");
  expect(screen.getByText(/нет обновлений/)).toBeVisible();
  expect(container.querySelector(".lab-signal")).toBeNull();
});

it("анимирует открытый прогон с историей, отделяет просмотр и паузу от поступления шагов", () => {
  const log=steps.map(s=>({...s,ms:0}));
  const {container,rerender}=render(<AgentActivity lines={log} status="in_progress"/>);
  const lab=container.querySelector(".lab");
  expect(lab).toHaveAttribute("data-moving","true");
  expect(screen.getByText("Последняя запись")).toBeVisible();
  expect(container.querySelector(".lab-signal")).toBeNull();
  fireEvent.click(screen.getByRole("button",{name:"Анализ · 1"}));
  expect(lab).toHaveAttribute("data-moving","true");
  fireEvent.click(screen.getByRole("button",{name:"Приостановить анимацию"}));
  expect(lab).toHaveAttribute("data-moving","false");
  rerender(<AgentActivity lines={[...log,{line:"🔧 Bash: npm test",ms:Date.now(),t:""}]} status="in_progress"/>);
  expect(lab).toHaveAttribute("data-moving","false");
  expect(screen.getByText("шагов 4")).toBeVisible();
  fireEvent.click(screen.getByText("К последнему"));
  fireEvent.click(screen.getByRole("button",{name:"Включить анимацию"}));
  expect(lab).toHaveAttribute("data-moving","true");
  expect(container.querySelector(".lab-station[data-active=true]")).toHaveClass("lab-check");
  expect(container.querySelector(".lab-signal")).toBeInTheDocument();
});
