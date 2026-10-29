import { render, screen, act } from "@testing-library/react";
import { describe, expect, it, vi, beforeEach, afterEach } from "vitest";
import ThreadRegistry from "./ThreadRegistry";

// Регрессия бага 29.10 (T317): при работе навыка «дежурство OMS» открытый
// реестр тредов показывал устаревшие данные до перезагрузки страницы.
// ThreadRegistry читал threads.json один раз при монтировании и не реагировал
// ни на репаблиш заметки-реестра (новый json в пропсах), ни на изменения
// threads.json на диске.

const thread = (id: string, title: string) => ({
  id, channel: "~oms-public", link: `https://chatzone.o3t.ru/t/${id}`,
  title, author: "@someone", created: "2026-10-29T09:00:00Z",
  last_at: "2026-10-29T09:30:00Z", last_author: "@user", reply_count: 1,
  status: "active", messages: [],
});

const reg = (threads: unknown[]) =>
  JSON.stringify({ registry: "duty", updated_at: "2026-10-29T09:00:00Z", threads });

vi.mock("../api", () => ({
  bridgeExec: vi.fn(),
}));

import { bridgeExec } from "../api";
const mockedExec = vi.mocked(bridgeExec);

beforeEach(() => {
  mockedExec.mockReset();
});

describe("ThreadRegistry — живое обновление без перезагрузки", () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it("новый json (репаблиш заметки-реестра) обновляет данные того же экземпляра, даже если мост недоступен", async () => {
    // мост лежит: перечитать threads.json нельзя — остаётся встроенный снимок
    mockedExec.mockRejectedValue(new Error("bridge down"));
    const { rerender } = render(<ThreadRegistry json={reg([thread("t1", "Старый тред")])} />);
    expect(await screen.findByText("Старый тред")).toBeInTheDocument();

    rerender(<ThreadRegistry json={reg([thread("t1", "Старый тред"), thread("t2", "Новый тред")])} />);
    // баг: раньше useState(fallback) не следовал за props — «Новый тред»
    // не появлялся до перезагрузки страницы
    expect(await screen.findByText("Новый тред")).toBeInTheDocument();
  });

  it("мягкий опрос threads.json (20 с) подтягивает свежие данные без новой заметки", async () => {
    vi.useFakeTimers();
    const ok = (stdout: string) => ({
      exit_code: 0, stdout, stderr: "", error: "",
    });
    mockedExec.mockResolvedValue(ok(reg([thread("t1", "Тред из файла")])));
    render(<ThreadRegistry json={reg([])} />);
    // пустой встроенный снимок, но файл уже с данными — подтянется опросом
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    expect(screen.getByText("Тред из файла")).toBeInTheDocument();

    // данные в файле изменились (агент обновил реестр) — опрос их принесёт
    mockedExec.mockResolvedValue(
      ok(reg([thread("t1", "Тред из файла"), thread("t3", "Свежий тред")])));
    await act(async () => { await vi.advanceTimersByTimeAsync(20000); });
    expect(screen.getByText("Свежий тред")).toBeInTheDocument();
  });
});
