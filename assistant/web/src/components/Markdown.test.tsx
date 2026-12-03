import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import Markdown from "./Markdown";

/** T568: clarify-блок в заметке должен превращаться в интерактивную карточку,
 *  а не показываться как код. */
describe("Markdown: clarify-блок (T568)", () => {
  it("рендерит ClarifyCard вместо код-блока", () => {
    const text = [
      "Прежде чем делать, уточню:",
      "",
      "```clarify",
      '{"title": "Как делать?", "questions": [\n{"text": "Формат отчёта?", "type": "single", "options": ["Таблица", "Диаграмма"]}\n  ]}',
      "```",
    ].join("\n");
    render(<Markdown text={text} />);
    expect(screen.getByText(/Как делать/)).toBeTruthy();
    expect(screen.getAllByRole("radio").length).toBe(2);
    expect(screen.getByRole("button", { name: "Ответить" })).toBeTruthy();
  });

  it("битый clarify-JSON виден как код (не падение)", () => {
    render(<Markdown text={"```clarify\n{битый\n```"} />);
    expect(screen.getByText(/битый/)).toBeTruthy();
  });

  it.each(["[агент]", "[агент] [агент]"])("форма уточнения после подписи %s", (author) => {
    // Сервер дописывает «[агент] » перед текстом заметки; если заметка
    // начинается прямо с clarify-блока, фенс перестаёт быть в начале строки
    // и карточка не рендерится (сырой JSON в чате).
    const text = [
      author + " ```clarify",
      '{"title": "Старт?", "questions": [\n{"text": "Начинаем?", "type": "single", "options": ["Да", "Нет"]}\n  ]}',
      "```",
    ].join("\n");
    render(<Markdown text={text} />);
    expect(screen.getByText(/Начинаем/)).toBeTruthy();
    expect(screen.getAllByRole("radio").length).toBe(2);
    expect(screen.getByRole("button", { name: "Ответить" })).toBeTruthy();
  });
});

/** T655: парные ##выделение## (артефакт обхода фильтра песочницы в T654:
 * ** и ` заменялись на ## при отправке note) — решёток в чате быть не должно. */
describe("Markdown: парные ##...## без решёток (T655)", () => {
  it("рендерит ##текст## как выделение без решёток", () => {
    render(<Markdown text={"Это ##set_call_me## — метод core"} />);
    expect(screen.getByText("set_call_me")).toBeTruthy();
    expect(screen.queryByText(/##/)).toBeNull();
  });

  it("####имя#### (двойная пара) тоже без решёток", () => {
    render(<Markdown text={"в топике ####oms-orders-events#### (событие)"} />);
    expect(screen.getByText("oms-orders-events")).toBeTruthy();
    expect(screen.queryByText(/##/)).toBeNull();
  });

  it("заголовок ## с пробелом остаётся заголовком", () => {
    render(<Markdown text={"## Ответ на уточнение"} />);
    expect(screen.getByRole("heading", { level: 2 })).toBeTruthy();
  });

  it("реальный пример из T655 рендерится без решёток", () => {
    const line =
      "##set_call_me## — это ##не API-метод OMS api-сервисов##. В ##web##, ##web-v2## такого метода нет.";
    render(<Markdown text={line} />);
    expect(screen.getByText("set_call_me")).toBeTruthy();
    expect(screen.getByText("web")).toBeTruthy();
    expect(screen.queryByText(/##/)).toBeNull();
  });
});

/** T655, этап 2: остались артефакты заметок — префикс сервера «[агент] »
 *  ломал заголовок (решётки в тексте) и слеш-экранирование (\*, \`) из
 *  обхода фильтра песочницы показывалось как сырой текст. */
describe("Markdown: артефакты заметок агента (T655, этап 2)", () => {
  it("показывает заголовок последнего сообщения T655 с одной подписью", () => {
    render(<Markdown text="[агент] [агент] ## Артефакты в чате" />);
    const heading = screen.getByRole("heading", { level: 2 });
    expect(heading.textContent).toBe("[агент]Артефакты в чате");
  });

  it("[агент] ## Резюме — префикс не ломает заголовок, решёток нет", () => {
    render(<Markdown text={"[агент] ## Резюме"} />);
    expect(screen.getByRole("heading", { level: 2 })).toBeTruthy();
    expect(screen.getByText(/Резюме/)).toBeTruthy();
    expect(screen.getByText("[агент]")).toBeTruthy();
    expect(screen.queryByText(/##/)).toBeNull();
  });

  it("слеш-экранирование \\* в начале строки — пункт списка без слеша", () => {
    render(
      <Markdown
        text={"\\* 409 у T652/T658 — contention claude#1/#2, все погашены backoff'ом"}
      />,
    );
    expect(screen.getByText(/409 у T652\/T658/)).toBeTruthy();
    expect(screen.queryByText(/\\/)).toBeNull();
  });

  it("слеш-экранирование \\`код\\` — инлайн-код без слешей", () => {
    render(<Markdown text={"Правка в \\`inline()\\` Markdown.tsx"} />);
    expect(screen.getByText("inline()")).toBeTruthy();
    expect(screen.queryByText(/\\/)).toBeNull();
  });

  it("внутри код-блока слеш-экранирование сохраняется как есть", () => {
    const NL = String.fromCharCode(10);
    const BS = String.fromCharCode(92);
    const { container } = render(
      <Markdown text={"```" + NL + "line = " + BS + "* 1" + NL + "```"} />,
    );
    const code = container.querySelector("pre code");
    expect(code?.textContent?.indexOf(BS + "*")).toBeGreaterThanOrEqual(0);
  });
});

/** T685: diff-блок рендерится «как у серьёзного ПО» — зелёный фон у
 *  добавленных строк, красный у удалённых, ханк-заголовок, номера строк
 *  и статистика +N/−M в шапке. */
describe("Markdown: diff-код-блок (T685)", () => {
  const diff = [
    "@@ -27,8 +28,20 @@ func NewSaver(ctx context.Context)",
    " \t}",
    " ",
    "-func (s *Saver) createPosting(p *entity.Posting) (*entity.Posting, error) {",
    "-\treturn posting.Create(s.ctx, s.dbTx, p, s.clientID, orderNumber, true)",
    "+func (s *Saver) createPostingWithAutoNumber(p *entity.Posting) (*entity.Posting, error) {",
    "+\tautoNumber := p.Number == 0",
    "+\tif autoNumber && s.nextPostingNumber != 0 {",
    "+\t\tp.Number = s.nextPostingNumber",
    "+\t}",
  ].join("\n");

  it("автодетект без lang: 2 удаления, 5 добавлений, ханк", () => {
    const { container } = render(<Markdown text={"```\n" + diff + "\n```"} />);
    expect(container.querySelectorAll("[data-diff=add]").length).toBe(5);
    expect(container.querySelectorAll("[data-diff=del]").length).toBe(2);
    expect(container.querySelectorAll("[data-diff=hunk]").length).toBe(1);
    expect(container.querySelectorAll("[data-diff=ctx]").length).toBe(2);
  });

  it("lang=diff тоже рендерится как diff", () => {
    const { container } = render(<Markdown text={"```diff\n" + diff + "\n```"} />);
    expect(container.querySelectorAll("[data-diff=add]").length).toBe(5);
  });

  it("номера строк считаются от ханка: 2 контекстные строки сдвигают счётчики (del → 29, add → 30)", () => {
    const { container } = render(<Markdown text={"```\n" + diff + "\n```"} />);
    const del = container.querySelector("[data-diff=del]");
    const add = container.querySelector("[data-diff=add]");
    expect(del?.textContent).toContain("29");
    expect(del?.textContent).not.toContain("27");
    expect(add?.textContent).toContain("30");
    expect(add?.textContent).not.toContain("28");
  });

  it("статистика +5/−2 в шапке блока", () => {
    render(<Markdown text={"```\n" + diff + "\n```"} />);
    expect(screen.getByLabelText("статистика изменений").textContent).toBe("+5 −2");
  });

  it("обычный код с минусами внутри строк — не diff", () => {
    const { container } = render(
      <Markdown text={"```go\nx := a - b\ny := -1 // не минус-маркер\n```"} />,
    );
    expect(container.querySelector("[data-diff]")).toBeNull();
    expect(container.querySelector("pre code")).toBeTruthy();
  });

  it("дифф в фенсе с языком (go): ханк + маркеры — рендерится как diff (T685-2)", () => {
    const { container } = render(<Markdown text={"```go\n" + diff + "\n```"} />);
    expect(container.querySelectorAll("[data-diff=add]").length).toBe(5);
    expect(container.querySelectorAll("[data-diff=del]").length).toBe(2);
    expect(container.querySelectorAll("[data-diff=hunk]").length).toBe(1);
  });

  it("дифф без ханк-заголовка в фенсе go: >=3 строк маркер+табуляция — тоже diff", () => {
    const body = [
      "-\tnextPostingNumber, err := adaptersingle.NewPostingSingleAdapter(ctx)",
      "-\tif err != nil {",
      "-\t\treturn result, err",
      "-\t}",
      "+\tcreatedPostings, err := splitter.CreateNewPosting(saver, spl)",
    ].join("\n");
    const { container } = render(<Markdown text={"```go\n" + body + "\n```"} />);
    expect(container.querySelectorAll("[data-diff=add]").length).toBe(1);
    expect(container.querySelectorAll("[data-diff=del]").length).toBe(4);
  });

  it("обычный go-код с табуляцией и минусами в строках — не diff (нет маркерных строк)", () => {
    const body = [
      "func f() {",
      "\tx := -1",
      "\ty := a - b",
      "\treturn y",
      "}",
    ].join("\n");
    const { container } = render(<Markdown text={"```go\n" + body + "\n```"} />);
    expect(container.querySelector("[data-diff]")).toBeNull();
    expect(container.querySelector("pre code")).toBeTruthy();
  });
});


/** T826: перекрёстные ссылки на задачи — id вида 2026-11-12-T720 в тексте
 *  рендерится ссылкой, клик дергает событие assistant:open-task. */
describe("Markdown: перекрёстные ссылки на задачи (T826)", () => {
  it("id задачи в тексте рендерится ссылкой с href ?task=<id>", () => {
    render(
      <Markdown
        text={"OMS-10088 выполнялся в задаче 2026-11-12-T720 — скил oms-audit-flow."}
      />,
    );
    const link = screen.getByText("2026-11-12-T720");
    expect(link.tagName).toBe("A");
    expect(link.getAttribute("href")).toBe("?task=2026-11-12-T720");
  });

  it("клик по ссылке диспатчит событие assistant:open-task с id", () => {
    let received: string | null = null;
    const onOpen = (e: Event) => {
      received = (e as CustomEvent).detail?.id ?? null;
    };
    window.addEventListener("assistant:open-task", onOpen);
    try {
      render(<Markdown text={"см. 2026-11-12-T720"} />);
      fireEvent.click(screen.getByText("2026-11-12-T720"));
      expect(received).toBe("2026-11-12-T720");
    } finally {
      window.removeEventListener("assistant:open-task", onOpen);
    }
  });

  it("две ссылки в одном абзаце и в таблице", () => {
    render(
      <Markdown
        text={"Группа 1 в 2026-11-12-T720, продолжение в 2026-11-13-T826.\n\n| Задача |\n| --- |\n| 2026-11-12-T720 |"}
      />,
    );
    expect(screen.getAllByText("2026-11-12-T720").length).toBe(2);
    expect(screen.getByText("2026-11-13-T826")).toBeTruthy();
  });

  it("id внутри `кода` ссылкой НЕ становится", () => {
    render(<Markdown text={"смотри `2026-11-12-T720`"} />);
    const code = screen.getByText("2026-11-12-T720");
    expect(code.tagName).toBe("CODE");
  });

  it("дата-подобный текст без T-хвоста ссылкой не становится", () => {
    render(<Markdown text={"дедлайн 2026-11-12, задача T720"} />);
    const el = screen.getByText(/дедлайн 2026-11-12/);
    expect(el.tagName).not.toBe("A");
  });
});

/** T1076: инлайн-математика $…$ (уточнение владельца — формулы в уроках
 *  навыка «знания-топ-вузов» показывались сырым LaTeX-текстом; блочная
 *  $$…$$ уже работала). */
describe("Markdown: инлайн-математика $…$ (T1076)", () => {
  it("формула $\\bar{X}_n$ рендерится katex-спаном без сырых долларов", async () => {
    const { container } = render(
      <Markdown text={"Среднее у $\\bar{X}_n$ то же, что у одного"} />,
    );
    await waitFor(() => expect(container.querySelector(".katex")).toBeTruthy());
    expect(container.textContent).not.toContain("$");
    expect(container.textContent).toContain("то же, что у одного");
  });

  it("две формулы в одном абзаце", async () => {
    const { container } = render(
      <Markdown text={"SD меньше в $\\sqrt{n}$ раз, а именно $\\sigma/\\sqrt{n}$"} />,
    );
    await waitFor(() => expect(container.querySelectorAll(".katex").length).toBe(2));
    expect(container.textContent).not.toContain("$");
  });

  it("одиночный $ (цена) математикой не становится", () => {
    const { container } = render(<Markdown text={"цена $5 за штуку"} />);
    expect(container.querySelector(".katex")).toBeNull();
    expect(container.textContent).toContain("$5");
  });

  it("два $ без пары на строке — не математика («$5 и $6»)", () => {
    const { container } = render(<Markdown text={"цена $5 и $6"} />);
    expect(container.querySelector(".katex")).toBeNull();
    expect(container.textContent).toContain("$5 и $6");
  });

  it("сумма с $ по краям текста без пары — не математика", () => {
    const { container } = render(<Markdown text={"получил $100 , потратил $80"} />);
    expect(container.querySelector(".katex")).toBeNull();
    expect(container.textContent).toContain("$100 , потратил $80");
  });
});

/** T1076-2: однострочный display-блок «$$…$$» — раньше только открывал
 *  math-блок и глотал абзацы до следующего $$ (katex-error на весь текст). */
describe("Markdown: однострочная display-формула $$…$$ (T1076)", () => {
  it("$$E=mc^2$$ на одной строке — блок, а не открывающий делимитер", async () => {
    const { container } = render(<Markdown text={"$$E=mc^2$$"} />);
    await waitFor(() => expect(container.querySelector(".katex-display")).toBeTruthy());
  });

  it("текст ПОСЛЕ однострочной $$…$$ не глотается в формулу", async () => {
    const text = [
      "$$\\bar{X}_n = \\frac{X_1 + \\cdots + X_n}{n}$$",
      "Среднее у $\\bar{X}_n$ то же, что у одного наблюдения.",
    ].join("\n");
    const { container } = render(<Markdown text={text} />);
    await waitFor(() => expect(container.querySelectorAll(".katex").length).toBe(2));
    expect(container.textContent).toContain("то же, что у одного наблюдения");
    expect(container.querySelectorAll(".katex-error").length).toBe(0);
  });
});

/** T1076-3: callout-блоки с заголовком после типа (уточнение владельца —
 *  «Неправильно отображаются блоки, например: :::details Ответ»). Раньше
 *  CALLOUT_OPEN_RE матчил только тип без заголовка: строка
 *  «:::details Ответ» уходила в абзац сырым текстом, ответ карточки не
 *  сворачивался, закрывающий маркер тоже светился сырым текстом. */
/** T2885: план этапа :::plan — карточка в стиле вкладки «План»:
 *  заголовок с прогрессом, чекбоксы, нумерация, вложенность,
 *  детали пункта в свёртке. */
describe("Markdown: план этапа :::plan (T2885)", () => {
  it("рендерит карточку с прогрессом, чекбоксами и нумерацией путей", () => {
    const text = [
      ":::plan",
      "- [ ] Первый шаг;",
      "  - [ ] Подпункт;",
      "- [x] Второй шаг.",
      ":::",
    ].join("\n");
    render(<Markdown text={text} />);
    expect(screen.getByText(/План этапа/)).toBeTruthy();
    expect(screen.getByText(/выполнено 1\/3/)).toBeTruthy();
    const boxes = screen.getAllByRole("checkbox");
    expect(boxes.length).toBe(3);
    expect((boxes[0] as HTMLInputElement).checked).toBe(false);
    expect((boxes[2] as HTMLInputElement).checked).toBe(true);
    expect(screen.getByText("1")).toBeTruthy();
    expect(screen.getByText("1.1")).toBeTruthy();
    expect(screen.getByText("2")).toBeTruthy();
    expect(screen.queryByText(/:::/)).toBeNull();
  });

  it("строки после пункта с отступом уходят в свёртку «детали»", () => {
    const text = [
      ":::plan",
      "- [ ] Обход шардов;",
      "  ```sql",
      "  SELECT * FROM posting LIMIT 10",
      "  ```",
      ":::",
    ].join("\n");
    render(<Markdown text={text} />);
    const details = document.querySelector("details");
    expect(details).toBeTruthy();
    expect(details!.textContent).toContain("SELECT * FROM posting LIMIT 10");
  });

  it("префикс «[агент]» перед ::: не ломает карточку", () => {
    const text = [
      "[агент] :::plan",
      "- [ ] Коммит и пуш;",
      ":::",
    ].join("\n");
    render(<Markdown text={text} />);
    expect(screen.getByText(/План этапа/)).toBeTruthy();
    expect(screen.getAllByRole("checkbox").length).toBe(1);
  });
});

describe("Markdown: callout-блоки с заголовком (T1076)", () => {
  it("details Ответ — свёртываемая секция, сырых ::: в тексте нет", () => {
    const text = [
      "**Во сколько раз SD выборочного среднего меньше?**",
      "",
      ":::details Ответ",
      "В **√n** раз (дисперсия в n раз меньше).",
      ":::",
    ].join("\n");
    const { container } = render(<Markdown text={text} />);
    const det = container.querySelector("details");
    expect(det).toBeTruthy();
    expect(det?.querySelector("summary")?.textContent).toContain("Ответ");
    expect(det?.textContent).toContain("√n");
    expect(container.textContent).not.toContain(":::");
  });

  it("tip с заголовком — панель с заголовком и телом, сырых ::: нет", () => {
    const text = [":::tip Суть за 30 секунд", "Тело подсказки.", ":::"].join("\n");
    const { container } = render(<Markdown text={text} />);
    expect(container.textContent).toContain("Суть за 30 секунд");
    expect(container.textContent).toContain("Тело подсказки");
    expect(container.textContent).not.toContain(":::");
  });

  /** T1252: код-фенс внутри details должен рендериться ВНУТРИ свёртываемой
   *  панели; раньше фенс перехватывался парсером верхнего уровня и 86 строк
   *  go-тестов рендерились выше панели (жалоба владельца 19.11). */
  it("код-фенс внутри details вложен в панель, а не выше неё", () => {
    const text = [
      ":::details Тесты правки",
      "Покрытие нового поведения:",
      "",
      "```go",
      "func TestFetchOrder(t *testing.T) {",
      "    t.Parallel()",
      "}",
      "```",
      ":::",
    ].join("\n");
    const { container } = render(<Markdown text={text} />);
    const det = container.querySelector("details");
    expect(det).toBeTruthy();
    expect(det?.textContent).toContain("TestFetchOrder");
    expect(det?.querySelector("pre")).toBeTruthy();
    // код не вынесен на верхний уровень: единственный <pre> — внутри панели
    expect(container.querySelectorAll("pre").length).toBe(1);
    expect(container.textContent).not.toContain(":::");
  });

  it("два details подряд не склеиваются в один блок", () => {
    const text = [
      "**Вопрос 1**",
      "",
      ":::details Ответ",
      "Первый ответ.",
      ":::",
      "",
      "**Вопрос 2**",
      "",
      ":::details Ответ",
      "Второй ответ.",
      ":::",
    ].join("\n");
    const { container } = render(<Markdown text={text} />);
    expect(container.querySelectorAll("details").length).toBe(2);
    expect(container.textContent).toContain("Первый ответ");
    expect(container.textContent).toContain("Второй ответ");
    expect(container.textContent).not.toContain(":::");
  });
});
