/** Тесты OptimizationPanel (промпт 29/30, T1515): loading/empty/error
 *  состояния, карточка с кнопками решения, история по раскрытию. */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import * as api from "../api";
import OptimizationPanel from "./OptimizationPanel";

const finding: api.WasteFinding = {
  schema_version: "1.0", id: "wf-test1234", kind: "stale-task",
  object_refs: ["2026-11-01-T001"], similar_refs: [], evidence: ["без обновлений 40 дн."],
  usage: {}, dependencies: [], risk: "low",
  proposed_action: "archive", status: "proposed",
  reason: "открытая задача без обновлений", expected_gain_basis: "не двигается 40 дн.",
  revisit_if: null, created_at: "2026-11-30T19:00:00", updated_at: "2026-11-30T19:00:00",
};

describe("OptimizationPanel", () => {
  beforeEach(() => {
    vi.spyOn(api, "getOptimizationFindings").mockResolvedValue([finding]);
    vi.spyOn(api, "getOptimizationDecisions").mockResolvedValue([]);
    vi.spyOn(api, "analyzeOptimization").mockResolvedValue({
      schema_version: "1.0", at: "2026-11-30T19:00:00", actor: "system",
      created: 1, updated: 0, suppressed: 0, by_kind: { "stale-task": 1 }, total: 1,
    });
    vi.spyOn(api, "previewOptimizationFinding").mockResolvedValue({
      schema_version: "1.0", finding_id: "wf-test1234", proposed_action: "archive",
      affected: [{ ref: "2026-11-01-T001", kind: "task" }],
      rollback: [{ ref: "2026-11-01-T001", step: "PATCH status=open" }],
      warnings: ["без обновлений 40 дн."], executable: false, note: "dry run",
    });
  });

  it("empty state без находок", async () => {
    vi.spyOn(api, "getOptimizationFindings").mockResolvedValue([]);
    render(<OptimizationPanel onClose={() => {}} />);
    expect(await screen.findByText(/Предложений по текущей очереди нет/)).toBeInTheDocument();
  });

  it("карточка с риском и кнопками решения", async () => {
    render(<OptimizationPanel onClose={() => {}} />);
    expect(await screen.findByText("Устаревшая задача")).toBeInTheDocument();
    expect(screen.getByText(/риск: низкий/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Оставить как есть" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Напомнить через 30 дней" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Скрыть на 90 дней" })).toBeInTheDocument();
  });

  it("решение отправляется на сервер", async () => {
    const decide = vi.spyOn(api, "decideOptimizationFinding")
      .mockResolvedValue({ ...finding, status: "dismissed" });
    render(<OptimizationPanel onClose={() => {}} />);
    await screen.findByText("Устаревшая задача");
    await userEvent.click(screen.getByRole("button", { name: "Скрыть на 90 дней" }));
    await waitFor(() => expect(decide).toHaveBeenCalledWith("wf-test1234", "dismiss"));
  });

  it("ошибка загрузки показывается пользователю", async () => {
    vi.spyOn(api, "getOptimizationFindings").mockRejectedValue(new Error("boom"));
    render(<OptimizationPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByRole("alert")).toHaveTextContent("boom"));
  });
});
