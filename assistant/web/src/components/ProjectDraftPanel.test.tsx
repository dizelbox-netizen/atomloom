import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import ProjectDraftPanel from "./ProjectDraftPanel";

/** Проект из результата (промпт 30/30, T1516): кнопка и предпросмотр.
 *  Проверяем состояния idle/загрузка/ошибка/успех и правило: неподтверждённая
 *  рекомендация включается только явным решением владельца. */

const previewMock = vi.fn();
const confirmMock = vi.fn();
const openTaskSpy = vi.spyOn(window, "dispatchEvent");

vi.mock("../api", () => ({
  previewProjectDraft: (...a: unknown[]) => previewMock(...a),
  confirmProjectDraft: (...a: unknown[]) => confirmMock(...a),
}));

const draft = {
  schema_version: "1.0",
  draft_id: "draft-2026-11-30-T1-abc12345",
  status: "draft",
  source_task: "2026-11-30-T1",
  source_result_hash: "h",
  idempotency_key: "to-project:2026-11-30-T1:abc12345",
  title: "Аудит OMS",
  goal: "Повысить надёжность",
  criteria: [],
  task_nodes: [
    { key: "rec-1-ret", title: "Добавить ретраи", decision: "approved",
      verification_status: "confirmed",
      provenance: { finding_id: "F001", source_task: "2026-11-30-T1" } },
    { key: "rec-2-al", title: "Настроить алерт", decision: "proposed",
      verification_status: "unverified",
      provenance: { finding_id: "F003", source_task: "2026-11-30-T1" } },
    { key: "rec-3-lim", title: "Удвоить лимит", decision: "excluded",
      verification_status: "refuted",
      provenance: { finding_id: "F002", source_task: "2026-11-30-T1" } },
  ],
  duplicates: [],
};

beforeEach(() => {
  previewMock.mockReset();
  confirmMock.mockReset();
  openTaskSpy.mockClear();
  confirmMock.mockResolvedValue({
    reused: false,
    run: { status: "confirmed", parent_id: "2026-12-01-T9", created_task_ids: ["a", "b"] },
    parent: { id: "2026-12-01-T9" },
    stages: ["a", "b"],
  });
});

describe("ProjectDraftPanel", () => {
  it("не показывается для незавершённой задачи", () => {
    const { container } = render(<ProjectDraftPanel taskId="2026-11-30-T1" done={false} />);
    expect(container.childElementCount).toBe(0);
    expect(screen.queryByText("Создать проект из результата")).toBeNull();
  });

  it("ошибка preview показывает сообщение сервера", async () => {
    previewMock.mockRejectedValue(new Error("в результате нет находок"));
    render(<ProjectDraftPanel taskId="2026-11-30-T1" done />);
    fireEvent.click(screen.getByText("Создать проект из результата"));
    await waitFor(() => expect(screen.getByTestId("project-draft-panel").textContent).toContain("в результате нет находок"));
  });

  it("предпросмотр: подтверждённая включена, неподтверждённая по решению, отклонённая без кнопки", async () => {
    previewMock.mockResolvedValue(draft);
    render(<ProjectDraftPanel taskId="2026-11-30-T1" done />);
    fireEvent.click(screen.getByText("Создать проект из результата"));
    await waitFor(() => expect(screen.getByText("Предпросмотр проекта")).toBeTruthy());
    expect(screen.getByText("Этапы-кандидаты (1):")).toBeTruthy();
    // неподтверждённую включаем вручную
    fireEvent.click(screen.getByText("включить"));
    expect(screen.getByText("Этапы-кандидаты (2):")).toBeTruthy();
    // предупреждение о непроверенной рекомендации видно
    expect(screen.getByText(/не подтверждена независимой проверкой/i)).toBeTruthy();
    // у отклонённой нет кнопки «включить»
    expect(screen.getByText(/Отклонена проверкой/)).toBeTruthy();
    // и для неё нет кнопки «включить»
    expect(screen.queryByText("включить")).toBeNull();
  });

  it("confirm отправляет решения и показывает созданный проект", async () => {
    previewMock.mockResolvedValue(draft);
    render(<ProjectDraftPanel taskId="2026-11-30-T1" done />);
    fireEvent.click(screen.getByText("Создать проект из результата"));
    await waitFor(() => expect(screen.getByText("Предпросмотр проекта")).toBeTruthy());
    fireEvent.click(screen.getByText("Создать проект"));
    await waitFor(() => expect(screen.getByTestId("project-created").textContent).toContain("2026-12-01-T9"));
    expect(confirmMock).toHaveBeenCalledWith("2026-11-30-T1", expect.objectContaining({
      draft_id: draft.draft_id,
      idempotency_key: draft.idempotency_key,
    }));
    const nodes = confirmMock.mock.calls[0][1].nodes;
    expect(nodes).toEqual([
      { key: "rec-1-ret", decision: "approved" },
      { key: "rec-2-al", decision: "proposed" },
      { key: "rec-3-lim", decision: "excluded" },
    ]);
  });
});

