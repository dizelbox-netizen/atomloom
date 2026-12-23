/**
 * Тесты карточки презентации: ссылка на .pptx в markdown рендерится
 * кнопкой «Просмотр», клик открывает полноэкранный вьюер (уточнение
 * владельца 22.12); ошибка загрузки показывается, ссылка не теряется.
 */
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import Markdown from "./Markdown";
import { DECK_FULLSCREEN_EVENT } from "./deckFullscreenEvent";
import PresentationLink, { isPresentationFile, isPresentationHref } from "./PresentationLink";

const DECK_JSON = {
  title: "Демо",
  slides: [{ title: "Слайд 1", bullets: ["a"] }],
};

afterEach(() => vi.restoreAllMocks());
describe('isPresentationHref', () => {
  it("распознаёт .pptx с процент-кодированием и без", () => {
    expect(isPresentationHref("/api/inbox/%D0%B4%D0%B5%D0%BC%D0%BE.pptx")).toBe(true);
    expect(isPresentationHref("/api/inbox/demo.pptx?v=2")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.pdf")).toBe(false);
    expect(isPresentationHref("/api/inbox/pptx-not.txt")).toBe(false);
  });

  it("распознаёт документы и таблицы (уточнение 22.12 21:31)", () => {
    expect(isPresentationHref("/api/inbox/report.docx")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.doc")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.xls")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.xlsx")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.csv")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.odt")).toBe(true);
    expect(isPresentationHref("/api/inbox/report.rtf")).toBe(true);
  });

  it("распознаёт файл презентации по имени вложения", () => {
    expect(isPresentationFile("демо-презентация.pptx")).toBe(true);
    expect(isPresentationFile("реестр.xlsx")).toBe(true);
    expect(isPresentationFile("акт.docx")).toBe(true);
    expect(isPresentationFile("данные.csv")).toBe(true);
    expect(isPresentationFile("отчёт.pdf")).toBe(false);
  });
});

describe('PresentationLink', () => {
  it("рендерится из markdown-ссылки на .pptx", () => {
    render(<Markdown text={'[Демо-презентация](/api/inbox/%D0%B4%D0%B5%D0%BC%D0%BE.pptx)'} />);
    expect(screen.getByTestId("presentation-link")).toBeTruthy();
    expect(screen.getByText("Просмотр")).toBeTruthy();
    expect(screen.getByText("Скачать")).toBeTruthy();
  });

  it("«Просмотр» открывает полноэкранный вьюер с полученными слайдами", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => DECK_JSON,
    });
    vi.stubGlobal("fetch", fetchMock);
    let event: CustomEvent | null = null;
    const listener = (e: Event) => { event = e as CustomEvent; }
    window.addEventListener(DECK_FULLSCREEN_EVENT, listener);
    try {
      render(<PresentationLink href="/api/inbox/demo.pptx" label="Демо" />);
      await userEvent.click(screen.getByText("Просмотр"));
      await waitFor(() => expect(event).not.toBeNull());
      expect(fetchMock).toHaveBeenCalledWith("/api/inbox/deck/demo.pptx");
      const detail = (event as CustomEvent).detail;
      expect(detail.deck.title).toBe("Демо");
      expect(detail.deck.slides).toHaveLength(1);
    } finally {
      window.removeEventListener(DECK_FULLSCREEN_EVENT, listener);
    }
  });

  it("вложение с датированным путём запрашивает слайды по полному пути", async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => DECK_JSON,
    });
    vi.stubGlobal("fetch", fetchMock);
    let event: CustomEvent | null = null;
    const listener = (e: Event) => { event = e as CustomEvent; }
    window.addEventListener(DECK_FULLSCREEN_EVENT, listener);
    try {
      render(<PresentationLink
        href="/api/inbox/2026/12/22/neonovaya-techno-ramka.pptx"
        label="2026/12/22/neonovaya-techno-ramka.pptx" />);
      await userEvent.click(screen.getByText("Просмотр"));
      await waitFor(() => expect(event).not.toBeNull());
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/inbox/deck/2026/12/22/neonovaya-techno-ramka.pptx");
    } finally {
      window.removeEventListener(DECK_FULLSCREEN_EVENT, listener);
    }
  });

  it("ошибка загрузки показывает сообщение, кнопка остаётся", async () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue({ ok: false, status: 404 }));
    render(<PresentationLink href="/api/inbox/demo.pptx" label="Демо" />);
    await userEvent.click(screen.getByText("Просмотр"));
    await waitFor(() => expect(screen.getByText("не удалось открыть")).toBeTruthy());
    expect(screen.getByText("Просмотр")).toBeTruthy();
  });

  it("офисный файл открывается как живой документ (уточнение владельца 23.12)", async () => {
    const DOC_JSON = {
      title: "demo-tablica.xlsx",
      kind: "document",
      blocks: [
        { t: "h", level: 2, text: "Реестр" },
        { t: "table", rows: [["Позиция", "Сумма"], ["Позиция 1", "200"]] },
      ],
    };
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => DOC_JSON,
    });
    vi.stubGlobal("fetch", fetchMock);
    let event: CustomEvent | null = null;
    const listener = (e: Event) => { event = e as CustomEvent; }
    window.addEventListener(DECK_FULLSCREEN_EVENT, listener);
    try {
      render(<PresentationLink href="/api/inbox/demo-tablica.xlsx" />);
      await userEvent.click(screen.getByText("Просмотр"));
      await waitFor(() => expect(event).not.toBeNull());
      const detail = (event as CustomEvent).detail;
      expect(detail.deck.kind).toBe("document");
      expect(detail.title).toBe("demo-tablica.xlsx");
    } finally {
      window.removeEventListener(DECK_FULLSCREEN_EVENT, listener);
    }
  });
});
