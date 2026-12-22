import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import Markdown from "./Markdown";
import ResultBlocks, {
  parseResultBlocksPayload,
  ResultTable,
} from "./ResultBlocks";

const TASK_ID = "2026-11-30-T900";

const TABLE_BLOCK = {
  block_id: "recs",
  type: "table",
  version: 1,
  rev: 1,
  data: {
    head: ["id", "Рекомендация", "Эффект, %"],
    rows: [
      ["2", "Кэш", "30"],
      ["1", "Логи", "5"],
      ["10", "Индекс", "12"],
    ],
  },
};

const APPROVAL_BLOCK = {
  block_id: "apr",
  type: "approval",
  version: 1,
  rev: 1,
  data: {
    title: "Утвердите рекомендации",
    items: [{ id: "rec2", text: "Включить кэш" }],
  },
  actions: [
    {
      action_id: "dec-rec2",
      target_item: "rec2",
      label: "Решение",
      decisions: ["approve", "reject"],
    },
  ],
};

const DECK_BLOCK = {
  block_id: "deck",
  type: "deck",
  version: 1,
  rev: 1,
  data: {
    title: "Презентация",
    slides: [
      { title: "Слайд 1", bullets: ["a", "b"] },
      { title: "Слайд 2", body: "текст" },
    ],
  },
};

const payload = (blocks: unknown[]) =>
  JSON.stringify({ schema_version: 1, task_id: TASK_ID, blocks });

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("parseResultBlocksPayload", () => {
  it("принимает валидный payload", () => {
    const p = parseResultBlocksPayload(payload([TABLE_BLOCK]));
    expect(p?.blocks).toHaveLength(1);
  });

  it.each([
    ["не JSON", "{"],
    ["не та схема", JSON.stringify({ schema_version: 2, blocks: [TABLE_BLOCK] })],
    ["пустые blocks", JSON.stringify({ schema_version: 1, blocks: [] })],
    ["неизвестный тип", payload([{ block_id: "x", type: "iframe", version: 1, data: {} }])],
  ])("отклоняет %s", (_name, json) => {
    expect(parseResultBlocksPayload(json)).toBeNull();
  });
});

describe("ResultTable", () => {
  it("сортирует по клику на заголовок (числа по значению)", async () => {
    const user = userEvent.setup();
    render(<ResultTable block={TABLE_BLOCK as never} />);
    const rowsBefore = screen.getAllByRole("row").slice(1).map((r) => r.textContent);
    expect(rowsBefore[0]).toContain("Кэш");
    await user.click(screen.getByRole("button", { name: /Эффект, %/ }));
    const rowsAsc = screen.getAllByRole("row").slice(1).map((r) => r.textContent);
    expect(rowsAsc[0]).toContain("Логи"); // 5 — минимум
    await user.click(screen.getByRole("button", { name: /Эффект, %/ }));
    const rowsDesc = screen.getAllByRole("row").slice(1).map((r) => r.textContent);
    expect(rowsDesc[0]).toContain("Кэш"); // 30 — максимум
  });

  it("фильтрует по подстроке", async () => {
    const user = userEvent.setup();
    render(<ResultTable block={TABLE_BLOCK as never} />);
    await user.type(screen.getByLabelText("Фильтр по таблице"), "индекс");
    expect(screen.queryByText("Кэш")).toBeNull();
    expect(screen.getByText("Индекс")).toBeTruthy();
  });

  it("пагинация: 120 строк → 3 страницы по 50", () => {
    const big = {
      block_id: "big",
      type: "table",
      version: 1,
      data: {
        head: ["n"],
        rows: Array.from({ length: 120 }, (_, i) => [String(i + 1)]),
      },
    };
    render(<ResultTable block={big as never} />);
    const rows = screen.getAllByRole("row");
    expect(rows).toHaveLength(51); // заголовок + 50
    expect(screen.getByText("1 / 3")).toBeTruthy();
  });
});

describe("ResultBlocks (интеграция с сервером)", () => {
  it("неизвестный тип → безопасный фолбэк без исполнения", () => {
    render(
      <ResultBlocks
        json={payload([{ block_id: "weird", type: "script", version: 9, data: {} }])}
      />,
    );
    // весь payload невалиден → сырой JSON как код-блок, интерактивности нет
    expect(screen.getByText(/script/)).toBeTruthy();
    expect(screen.queryByTestId("result-table")).toBeNull();
  });

  it("битый JSON → код-блок, не падение", () => {
    render(<ResultBlocks json="{oops" />);
    expect(screen.getByText(/oops/)).toBeTruthy();
  });

  it("ошибка одного блока не ломает остальные (error boundary)", () => {
    // approval без actions и без task_id — рендерится фолбэк, чат жив
    const broken = { block_id: "b1", type: "approval", version: 1, data: {} };
    render(
      <ResultBlocks json={JSON.stringify({ schema_version: 1, blocks: [TABLE_BLOCK, broken] })} />,
    );
    expect(screen.getByTestId("result-table")).toBeTruthy();
  });

  it("approval: клик «Утвердить» вызывает POST и показывает решение", async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn(async (url: string) => {
      if (String(url).includes("/results/structured")) {
        return { ok: true, json: async () => ({ blocks: [APPROVAL_BLOCK] }) } as Response;
      }
      expect(String(url)).toContain("/blocks/apr/actions/dec-rec2");
      return {
        ok: true,
        json: async () => ({
          block: {
            ...APPROVAL_BLOCK,
            rev: 2,
            decisions: [{ action_id: "dec-rec2", decision: "approve", actor: "owner" }],
          },
          already_applied: false,
        }),
      } as Response;
    });
    vi.stubGlobal("fetch", fetchMock);

    render(<ResultBlocks json={payload([APPROVAL_BLOCK])} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Утвердить" })).toBeTruthy());
    await user.click(screen.getByRole("button", { name: "Утвердить" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Утвердить" }).className).toContain("border-ok"),
    );
    const body = JSON.parse(String(fetchMock.mock.calls[1][1]?.body));
    expect(body).toEqual({ decision: "approve", actor: "owner", expected_revision: 1 });
  });

  it("approval: 409 устаревшей ревизии → блок перечитывается с сервера", async () => {
    const user = userEvent.setup();
    const fresh = {
      ...APPROVAL_BLOCK,
      rev: 2,
      decisions: [{ action_id: "dec-rec2", decision: "reject", actor: "owner" }],
    };
    const fetchMock = vi.fn(async (url: string) => {
      if (String(url).includes("/results/structured")) {
        return { ok: true, json: async () => ({ blocks: [APPROVAL_BLOCK] }) } as Response;
      }
      return {
        ok: false,
        status: 409,
        json: async () => ({ detail: { code: "result_block_revision", revision: 2 } }),
      } as Response;
    });
    vi.stubGlobal("fetch", fetchMock);
    // второй вызов structured (после 409) вернёт свежий блок
    let call = 0;
    fetchMock.mockImplementation(async (url: string) => {
      if (String(url).includes("/results/structured")) {
        call += 1;
        return { ok: true, json: async () => ({ blocks: call > 1 ? [fresh] : [APPROVAL_BLOCK] }) } as Response;
      }
      return { ok: false, status: 409, json: async () => ({}) } as Response;
    });

    render(<ResultBlocks json={payload([APPROVAL_BLOCK])} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Утвердить" })).toBeTruthy());
    await user.click(screen.getByRole("button", { name: "Утвердить" }));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Отклонить" }).className).toContain("border-bad"),
    );
  });
});

describe("ResultDeck", () => {
  it("рендерит слайд и листает по кнопкам", async () => {
    const user = userEvent.setup();
    render(<ResultBlocks json={payload([DECK_BLOCK])} />);
    expect(await screen.findByTestId("result-deck")).toBeTruthy();
    expect(screen.getByText("Слайд 1")).toBeTruthy();
    await user.click(screen.getByTitle("Следующий слайд"));
    expect(screen.getByText("Слайд 2")).toBeTruthy();
    expect(screen.queryByText("Слайд 1")).toBeNull();
  });

  it("слайд рендерится канвой фиксированной пропорции 16:9", async () => {
    render(<ResultBlocks json={payload([DECK_BLOCK])} />);
    const canvas = await screen.findByTestId("slide-canvas");
    const inner = canvas.firstElementChild as HTMLElement;
    // Канва 960×540 (дизайн-пиксели), масштабируется целиком — не адаптивный блок.
    expect(inner.style.width).toBe("960px");
    expect(inner.style.height).toBe("540px");
    expect(inner.style.transform).toContain("scale(");
  });
});

describe("Markdown: фенс result-blocks", () => {
  it("рендерится интерактивным блоком", () => {
    render(<Markdown text={"```result-blocks\n" + payload([TABLE_BLOCK]) + "\n```"} />);
    expect(screen.getByTestId("result-table")).toBeTruthy();
  });

  it("обычный код-блок остаётся код-блоком", () => {
    render(<Markdown text={"```json\n{\"a\":1}\n```"} />);
    expect(screen.queryByTestId("result-table")).toBeNull();
  });
});
