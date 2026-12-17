import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { defaultPins, loadPins, pinsKey } from "../sections";
import SectionsPage from "./SectionsPage";

it("находит раздел по назначению, позволяет закрепить и открыть", () => {
  const onPins = vi.fn(), navigate = vi.fn();
  render(<SectionsPage pins={defaultPins} onPins={onPins} navigate={navigate}/>);
  fireEvent.change(screen.getByLabelText("Найти раздел"), { target: { value: "протокол встречи" } });
  expect(screen.queryByText("Задачи")).toBeNull();
  fireEvent.click(screen.getByLabelText("Закрепить в меню · Встречи"));
  expect(onPins).toHaveBeenCalledWith([...defaultPins, "meetings"]);
  fireEvent.click(screen.getByText("Встречи"));
  expect(navigate).toHaveBeenCalledWith("meetings");
});

it("игнорирует устаревшие и повторные ключи меню", () => {
  localStorage.setItem(pinsKey, JSON.stringify(["home", "old", "home", "settings"]));
  expect(loadPins()).toEqual(["home", "settings"]);
  localStorage.removeItem(pinsKey);
  expect(loadPins()).toEqual(defaultPins);
});
