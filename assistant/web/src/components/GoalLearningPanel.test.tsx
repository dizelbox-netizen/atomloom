import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { goalLearning } from "../api";
import GoalLearningPanel from "./GoalLearningPanel";

vi.mock("../api", () => ({ goalLearning: vi.fn() }));

it("разделяет прогноз и допуск, показывает причины отключения моделей", async () => {
  vi.mocked(goalLearning).mockResolvedValue({
    sources: {}, reports: 0, applied: 1,
    models: [
      { key: "stress", name: "Стресс", state: "active", metric: "Brier", samples: 225,
        validation: 45, minimum: 100, loss: .05, baseline: .1 },
      { key: "agent", name: "Исполнитель", state: "quarantined", metric: "Brier",
        samples: 120, minimum: 100 },
      { key: "profit", name: "Прибыль", state: "waiting", metric: "MAE", samples: 0, minimum: 100 },
    ],
    archive: { screens: 500, portfolios: 29, updated: "2026-12-16T00:00:00Z", rejected: 3,
      counts: { complete: 140 }, source: "lab.sqlite3", ideas: 200, reasons: [],
      candidates: [{ trial: "trial", version: "v", idea: "IDEA-1", trades: 4, sessions: 171,
        base: 50, stress: 10, drawdown: 1 }] },
  });
  render(<GoalLearningPanel id="g-01234567" revision={2} />);
  fireEvent.click(await screen.findByText(/прошли проверку 1 из 3/));
  expect(screen.getByText(/не подтверждает доход или допуск/)).toBeInTheDocument();
  expect(screen.getByText(/закрытых сделок 4/)).toBeInTheDocument();
  expect(screen.getByText("Не прошла проверку")).toBeInTheDocument();
  expect(screen.getByText("Ждёт данных")).toBeInTheDocument();
  expect(screen.getByText(/Brier 0.0500/)).toBeInTheDocument();
});

it("предлагает повторить загрузку после ошибки чтения", async () => {
  vi.mocked(goalLearning).mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce({ models: [], applied: 0, reports: 0, sources: {} });
  render(<GoalLearningPanel id="g-01234567" revision={3} />);
  fireEvent.click(await screen.findByText("Обновить"));
  expect(await screen.findByText(/Обучение/)).toBeInTheDocument();
});
