/** Тесты DigestsPanel (промпт 12/30, T1508): loading/empty/error состояния,
 *  секции свежего дайджеста, предупреждение о неполноте, история. */
import { render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach } from "vitest";
import DigestsPanel from "./DigestsPanel";
import type { DigestRun, DigestSettings } from "../api";

const previewMock = vi.fn();
const settingsMock = vi.fn();
const historyMock = vi.fn();

vi.mock("../api", async (importOriginal) => {
  const orig = await importOriginal<typeof import("../api")>();
  return {
    ...orig,
    getDigestPreview: (...a: unknown[]) => previewMock(...(a as [])),
    getDigestSettings: () => settingsMock(),
    getDigestHistory: () => historyMock(),
    patchDigestSettings: vi.fn(),
    testDigestSend: vi.fn(),
  };
});

const SETTINGS: DigestSettings = {
  frequency: "daily",
  timezone: "Europe/Moscow",
  send_hour: 9,
  quiet_start: 23,
  quiet_end: 8,
  max_items: 12,
  send_enabled: false,
  test_chat_id: "",
};

const RUN: DigestRun = {
  digest_id: "abc123",
  window: { start: "2026-11-29T07:00:00", end: "2026-11-30T07:00:00" },
  sections: {
    main: [{ text: "Завершено задач: 2", ref: "digest:main" }],
    done: [{ text: "Завершена: Починить дайджесты", ref: "task:t1" }],
  },
  counts: { done: 1, attention: 0, next: 0, created: 0 },
  confidence: "full",
  warnings: [],
  empty: false,
  delivery_status: "skipped_send_disabled",
  created_at: "2026-11-30T07:00:05",
};

beforeEach(() => {
  previewMock.mockReset().mockResolvedValue(RUN);
  settingsMock.mockReset().mockResolvedValue({ settings: SETTINGS, enabled: true });
  historyMock.mockReset().mockResolvedValue({ runs: [RUN] });
});

describe("DigestsPanel", () => {
  it("показывает секции свежего дайджеста и состояние prod-рассылки", async () => {
    render(<DigestsPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Завершена: Починить дайджесты/)).toBeTruthy());
    expect(screen.getByText(/Рассылка выключена/)).toBeTruthy();
    expect(screen.getByText(/окно 29\.11/)).toBeTruthy();
  });

  it("пустой день: сообщение об отсутствии изменений", async () => {
    previewMock.mockResolvedValue({ ...RUN, empty: true, sections: {} });
    render(<DigestsPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/значимых изменений нет/)).toBeTruthy());
  });

  it("ошибка загрузки видна пользователю", async () => {
    previewMock.mockRejectedValue(new Error("boom"));
    render(<DigestsPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Не удалось загрузить/)).toBeTruthy());
  });

  it("partial confidence показывает предупреждение о неполноте", async () => {
    previewMock.mockResolvedValue({
      ...RUN,
      confidence: "partial",
      warnings: ["источник событий (events.outbox) недоступен"],
    });
    render(<DigestsPanel onClose={() => {}} />);
    await waitFor(() => expect(screen.getByText(/Получены данные не из всех источников/)).toBeTruthy());
    expect(screen.getByText(/недоступен/)).toBeTruthy();
  });
});
