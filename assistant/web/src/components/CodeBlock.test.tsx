import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import CodeBlock, { guessLang, splitCodeByFile, highlightCodeLine } from "./CodeBlock";

/** T1235: код во всплывающем окне clarify-карточки — с подсветкой и
 *  по блоку на файл, как в лучших review-интерфейсах. Разбиение:
 *  multi-file unified diff по diff --git, иначе маркеры «file: путь». */
describe(`CodeBlock: разбиение кода по файлам (T1235)`, () => {
  it(`multi-file unified diff делится по diff --git, у секции имя файла`, () => {
    const diff = [
      `diff --git a/internal/app/a.go b/internal/app/a.go`,
      `index 111111..222222 100644`,
      `--- a/internal/app/a.go`,
      `+++ b/internal/app/a.go`,
      `@@ -1,2 +1,2 @@`,
      `-oldLine1`,
      `+newLine1`,
      `diff --git a/internal/app/b.go b/internal/app/b.go`,
      `index 333333..444444 100644`,
      `--- a/internal/app/b.go`,
      `+++ b/internal/app/b.go`,
      `@@ -3,2 +3,2 @@`,
      `-oldLine2`,
      `+newLine2`,
    ].join(`\n`);
    const sections = splitCodeByFile(diff);
    expect(sections.length).toBe(2);
    expect(sections[0].title).toBe(`internal/app/a.go`);
    expect(sections[1].title).toBe(`internal/app/b.go`);
    expect(sections[0].lang).toBe(`diff`);
    expect(sections[1].code).toContain(`+newLine2`);
  });

  it(`маркеры «// file: путь» задают по блоку на файл`, () => {
    const code = [
      `// file: internal/app/a.go`,
      `package app`,
      ``,
      `// file: internal/app/b.go`,
      `package app`,
    ].join(`\n`);
    const sections = splitCodeByFile(code);
    expect(sections.length).toBe(2);
    expect(sections[0].title).toBe(`internal/app/a.go`);
    expect(sections[0].lang).toBe(`go`);
    expect(sections[0].code).toBe(`package app`);
    expect(sections[1].lang).toBe(`go`);
  });

  it(`одиночный фрагмент — одна секция, язык угадывается по содержимому`, () => {
    const go = `package app\n\nfunc F() int {\n\treturn 1\n}`;
    const py = `def f(x):\n    return x + 1`;
    expect(splitCodeByFile(go).length).toBe(1);
    expect(splitCodeByFile(go)[0].lang).toBe(`go`);
    expect(guessLang(py)).toBe(`python`);
    expect(splitCodeByFile(py)[0].lang).toBe(`python`);
  });

  it(`путь без расширения (распознаётся по /) тоже делит файлы`, () => {
    const code = [
      `# file: Makefile-targets/build`,
      `all: build`,
      ``,
      `# file: other/script`,
      `run: ;`,
    ].join(`\n`);
    const sections = splitCodeByFile(code);
    expect(sections.length).toBe(2);
    expect(sections[0].title).toBe(`Makefile-targets/build`);
  });

  it(`CodeBlock показывает имя файла в заголовке рядом с языком`, () => {
    render(<CodeBlock lang={`go`} code={`func A() {}`} title={`internal/app/a.go`} />);
    expect(screen.getByText(`internal/app/a.go`)).toBeTruthy();
    expect(screen.getByText(`go`)).toBeTruthy();
  });
});

/** T1252: Go-специфика подсветки (жалоба владельца 19.11 — range/nil/package/
 *  type и имена функций не подсвечивались): ключевые слова и литералы —
 *  тоном ключевых слов, имя перед «(» — как имя функции. */
describe("CodeBlock: подсветка Go-специфики (T1252)", () => {
  const classesOf = (node: React.ReactNode): string[] => {
    const out: string[] = [];
    const walk = (n: React.ReactNode): void => {
      if (!n || typeof n === "string" || typeof n === "number" || typeof n === "boolean") return;
      if (Array.isArray(n)) { n.forEach(walk); return; }
      const el = n as React.ReactElement;
      if (el.props && typeof el.props === "object") {
        const cls = (el.props as { className?: string }).className;
        if (cls) out.push(...cls.split(/\s+/));
        walk((el.props as { children?: React.ReactNode }).children);
      }
    };
    walk(node);
    return out;
  };

  it("ключевые слова и литералы Go подсвечиваются тоном ключевых слов", () => {
    for (const line of [
      "if v == nil {",
      "for i := range items {",
      "package loader",
      "type Order struct {",
      "return true",
    ]) {
      const cls = classesOf(highlightCodeLine(line, "go", 0));
      expect(cls.some((c) => c.includes("text-ok"))).toBe(true);
    }
  });

  it("имя функции перед скобкой подсвечивается как имя функции", () => {
    const cls = classesOf(highlightCodeLine("if err := fetchOrder(id); err != nil {", "go", 0));
    expect(cls.filter((c) => c.includes("text-accent")).length).toBeGreaterThanOrEqual(1);
  });

  it("ключевое слово перед скобкой не становится именем функции", () => {
    const rendered = render(<CodeBlock lang={`go`} code={`if (x) { return }`} />);
    const spans = Array.from(rendered.container.querySelectorAll("span"));
    const ifSpan = spans.find((s) => s.textContent === "if");
    expect(ifSpan?.className ?? "").toContain("text-ok");
    expect(ifSpan?.className ?? "").not.toContain("text-accent");
  });
});
