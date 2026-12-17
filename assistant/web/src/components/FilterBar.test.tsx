import { render } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import FilterBar from "./FilterBar";

describe("FilterBar (уточнения владельца T967, 14.11 17:12)", () => {
  it("«Ждут вашего ответа» стоит раньше «Завершённых»", () => {
    const { container } = render(
      <FilterBar value="fresh" onChange={() => {}} counts={{ waits_owner: 3, finished: 10 }} />,
    );
    const labels = [...container.querySelectorAll("button")].map((b) =>
      b.textContent ?? "",
    );
    const waiting = labels.findIndex((l) => l.includes("Ждут вашего ответа"));
    const finished = labels.findIndex((l) => l.includes("Завершённые"));
    expect(waiting).toBeGreaterThan(-1);
    expect(finished).toBeGreaterThan(waiting);
  });

  it("считает только задачи, ожидающие ответа, в основном фильтре", () => {
    const { container } = render(
      <FilterBar value="waits_owner" onChange={() => {}} counts={{ blocked: 7, waits_owner: 3 }} />,
    );
    const chip = [...container.querySelectorAll("button")].find((b) =>
      (b.textContent ?? "").includes("Ждут вашего ответа"),
    );
    expect(chip).toBeDefined();
    expect(chip!.className).toContain("border-accent");
    expect(chip!.textContent).toContain("3");
    expect(chip!.textContent).not.toContain("7");
  });

  it("чипы переносятся целиком: flex-wrap, без горизонтальной прокрутки (17:56)", () => {
    const { container } = render(
      <FilterBar value="all" onChange={() => {}} counts={{ all: 864 }} />,
    );
    const row = container.firstElementChild as HTMLElement;
    expect(row.className).toContain("flex-wrap");
    expect(row.className).not.toContain("overflow-x-auto");
  });
});

it("отражает выбранный дополнительный статус в обеих версиях фильтра", () => {
  const { getByLabelText } = render(<FilterBar value="blocked" onChange={() => {}} counts={{ blocked: 4 }} />);
  expect(getByLabelText("Другие фильтры задач")).toHaveValue("blocked");
  expect(getByLabelText("Фильтр задач")).toHaveValue("blocked");
});
