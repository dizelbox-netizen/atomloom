/**
 * Код-блок и подсветка синтаксиса, вынесенные из Markdown.tsx (T1235):
 * тот же CodeBlock нужен всплывающему окну clarify-карточки, а прямой
 * импорт из Markdown давал цикл (Markdown импортирует ClarifyCard).
 * Лёгкая подсветка без внешних библиотек (T046), unified diff построчно
 * зелёным/красным (T685), разбиение кода по файлам (T1235: у правки
 * из нескольких файлов — свой блок на каждый файл).
 */
import React from "react";
import { openMarkdownFullscreen } from "./MdFullscreen";

/** Лёгкая подсветка синтаксиса без внешних библиотек (T046): строки,
 *  комментарии, числа и ключевые слова разными тонами. Возвращает массив
 *  React-узлов для строки исходника. Go-специфика (T1252, жалоба владельца
 *  19.11: range/nil/package/type и имена функций не подсвечивались) —
 *  ключевые слова, встроенные функции и литералы Go/JS добавлены к общему
 *  списку; вызов функции (имя перед «(») подсвечивается как имя функции. */
const CODE_KW_RE =
  /\b(if|then|else|elif|fi|for|while|do|done|case|esac|function|return|local|export|def|class|import|from|as|try|except|finally|with|lambda|pass|raise|break|continue|global|and|or|not|in|is|async|await|assert|del|None|True|False|echo|printf|exit|switch|func|let|var|const|range|nil|package|type|struct|interface|map|chan|go|defer|select|default|fallthrough|make|new|len|cap|append|panic|recover|copy|delete|true|false|null|undefined|string|int|int8|int16|int32|int64|uint|uint32|uint64|float32|float64|bool|byte|rune)\b/;

export function highlightCodeLine(line: string, lang: string, i: number): React.ReactNode {
  const nodes: React.ReactNode[] = [];
  // комментарии по языку: python/bash/yaml — #, js/ts/go — //, sql - --
  const cmt = /^(#|\/\/|--)/.test(line.trim()) && lang !== "json"
    ? line : null;
  if (cmt !== null) {
    return <span key={i} className="text-muted italic">{line}</span>;
  }
  const parts = line.split(
    /("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|`(?:[^`\\]|\\.)*`|\b\d+(?:\.\d+)?\b|\b[a-zA-Z_]\w*\b|[^\w]+)/g,
  );
  // split с capture-группой вставляет пустые строки между частями —
  // lookahead для имени функции ищет следующую НЕпустую часть
  const nextPart = (from: number): string => {
    for (let j = from; j < parts.length; j++) if (parts[j]) return parts[j];
    return "";
  };
  for (let pi = 0; pi < parts.length; pi++) {
    const p = parts[pi];
    if (!p) continue;
    if (/^"|^'|^`/.test(p)) {
      nodes.push(<span key={`${i}s${nodes.length}`} className="text-accent-2/80">{p}</span>);
    } else if (/^\d+(\.\d+)?$/.test(p)) {
      nodes.push(<span key={`${i}n${nodes.length}`} className="text-warn/80">{p}</span>);
    } else if (CODE_KW_RE.test(p)) {
      nodes.push(<span key={`${i}k${nodes.length}`} className="text-ok/80">{p}</span>);
    } else if (/^[a-zA-Z_]\w*$/.test(p) && line.startsWith(p) && /\bdef\s+\w+|class\s+\w+/.test(line)) {
      nodes.push(<span key={`${i}d${nodes.length}`} className="text-accent">{p}</span>);
    } else if (/^[a-zA-Z_]\w*$/.test(p) && nextPart(pi + 1).startsWith("(")) {
      // вызов функции: имя непосредственно перед «(» (T1252) — как в Go-коде
      nodes.push(<span key={`${i}f${nodes.length}`} className="text-accent">{p}</span>);
    } else {
      nodes.push(<span key={`${i}t${nodes.length}`}>{p}</span>);
    }
  }
  return <span key={i}>{nodes}</span>;
}

/** Похоже ли содержимое код-блока на unified diff (T685). Явный lang
 *  diff/patch — всегда да. Эвристика содержимого работает и без языка,
 *  и с указанным языком: агенты часто оборачивают диффы в фенс с языком
 *  (T685-2), а строки +/- и ханк-заголовок @@ в обычном коде не
 *  встречаются. С языком признак строже: ханк + маркеры, либо >=3 строк
 *  маркер+табуляция, либо файловый заголовок diff --git. */
function looksLikeDiff(lang: string, code: string): boolean {
  const l = (lang || "").toLowerCase();
  if (l === "diff" || l === "patch") return true;
  const lines = code.split("\n").filter((x) => x.trim().length > 0);
  if (!lines.length) return false;
  if (/^diff --git /.test(lines[0])) return true;
  const hasHunk = lines.some((x) => /^@@ -\d+(,\d+)? \+\d+(,\d+)? @@/.test(x));
  const hasDelta = lines.some((x) => /^[+-]/.test(x));
  if (l) {
    if (hasHunk && hasDelta) return true;
    return lines.filter((x) => /^[+-]\t/.test(x)).length >= 3;
  }
  return hasHunk && hasDelta;
}

/** Строка unified diff после парсинга (T685): вид + номера строк
 *  старого/нового файла, если строка входит в ханк. */
type DiffRow = {
  kind: "hunk" | "add" | "del" | "file" | "ctx";
  text: string;
  oldNo?: number;
  newNo?: number;
};

const HUNK_RE = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/;

/** Парсинг unified diff (T685): ханк-заголовок задаёт стартовые номера,
 *  дальше счётчики ведутся по маркерам (+/-/пробел). Файловые шапки
 *  (diff --git, index, ---, +++) и маркер «No newline at end of file»
 *  (строка с обратным слешем) — без номеров. */
function parseDiffRows(code: string): DiffRow[] {
  const rows: DiffRow[] = [];
  let oldNo = 0;
  let newNo = 0;
  for (const line of code.split("\n")) {
    const hunk = line.match(HUNK_RE);
    if (hunk) {
      oldNo = parseInt(hunk[1], 10);
      newNo = parseInt(hunk[2], 10);
      rows.push({ kind: "hunk", text: line });
      continue;
    }
    if (/^(diff --git |index |--- |---$|\+\+\+ |\+\+\+$)/.test(line) || line.startsWith("\\")) {
      rows.push({ kind: "file", text: line });
      continue;
    }
    if (line.startsWith("+")) {
      rows.push({ kind: "add", text: line.slice(1), newNo });
      newNo++;
    } else if (line.startsWith("-")) {
      rows.push({ kind: "del", text: line.slice(1), oldNo });
      oldNo++;
    } else {
      // контекст: пробел-маркер или пустая строка внутри ханка
      rows.push({ kind: "ctx", text: line.replace(/^ /, ""), oldNo, newNo });
      oldNo++;
      newNo++;
    }
  }
  return rows;
}

/** Фоны строк диффа (T685): тёмная и светлая темы берут одни и те же
 *  токены с прозрачностью — контраст обеспечивает палитра index.css. */
const DIFF_ROW_CLS: Record<DiffRow["kind"], string> = {
  add: "bg-ok/10",
  del: "bg-bad/10",
  hunk: "bg-accent/10 text-accent-2",
  file: "text-muted bg-panel/40",
  ctx: "",
};

/** Тело diff-блока: гаттер с номерами строк старого/нового файла и
 *  маркером +/-, содержимое — с подсветкой синтаксиса (как у GitHub). */
function DiffBody({ rows, lang }: { rows: DiffRow[]; lang: string }): JSX.Element {
  return (
    <div className="overflow-x-auto text-[0.8125rem] leading-relaxed font-mono">
      {rows.map((r, i) => {
        const rowCls = "flex min-w-max " + DIFF_ROW_CLS[r.kind];
        const oldTxt = r.oldNo ?? "";
        const newTxt = r.newNo ?? "";
        const markCls =
          "w-4 shrink-0 select-none text-center " +
          (r.kind === "add" ? "text-ok" : r.kind === "del" ? "text-bad" : "text-muted");
        const mark = r.kind === "add" ? "+" : r.kind === "del" ? "-" : r.kind === "hunk" ? "@" : " ";
        const body = r.kind === "hunk" || r.kind === "file" ? r.text : highlightCodeLine(r.text, lang, i);
        return (
          <div key={i} data-diff={r.kind} className={rowCls}>
            <span className="w-10 shrink-0 select-none pr-1.5 text-right text-muted/60">
              {oldTxt}
            </span>
            <span className="w-10 shrink-0 select-none pr-1.5 text-right text-muted/60">
              {newTxt}
            </span>
            <span className={markCls}>
              {mark}
            </span>
            <span className="whitespace-pre pr-4">
              {body}
            </span>
          </div>
        );
      })}
    </div>
  );
}

/** Код-блок с подписью языка и кнопкой «копировать» (T046); содержимое
 *  в формате unified diff рендерится построчно зелёным/красным (T685).
 *  title (T1235) — имя файла правки: у многофайловой правки заголовок
 *  каждого блока называет свой файл (как в review-интерфейсах). */
function CodeBlock({ lang, code, title }: { lang?: string; code: string; title?: string }): JSX.Element {
  const [copied, setCopied] = React.useState(false);
  const isDiff = looksLikeDiff(lang ?? "", code);
  const diffRows = React.useMemo(
    () => (isDiff ? parseDiffRows(code) : []),
    [isDiff, code],
  );
  const adds = diffRows.filter((r) => r.kind === "add").length;
  const dels = diffRows.filter((r) => r.kind === "del").length;
  const langLabel = lang || (isDiff ? "diff" : "text");
  const copyLabel = copied ? "✓ скопировано" : "⧉ копировать";
  const langPlain = lang ?? "";
  const lines = code.split("\n");
  const codeNodes = lines.map((ln, i) => (
    <span key={i} className="block">
      {highlightCodeLine(ln, langPlain, i)}
    </span>
  ));
  return (
    <div className="rounded-lg border border-edge bg-panel-2 overflow-hidden">
      <div className="flex items-center justify-between px-2 py-0.5 border-b border-edge bg-panel/60">
        <span className="flex items-center gap-2 min-w-0">
          {title && (
            <span className="text-[0.6875rem] text-text font-mono truncate" title={title}>{title}</span>
          )}
          <span className="text-[0.6875rem] text-muted uppercase tracking-wide">{langLabel}</span>
        </span>
        <span className="flex items-center gap-2">
          {isDiff && (adds > 0 || dels > 0) && (
            <span className="text-[0.75rem] font-mono" aria-label="статистика изменений">
              <span className="text-ok">+{adds}</span>{" "}
              <span className="text-bad">−{dels}</span>
            </span>
          )}
          <button
            onClick={() =>
              openMarkdownFullscreen({ text: code, title: title || langLabel, code: true, lang: langPlain })
            }
            title="На весь экран"
            className="text-[0.75rem] text-muted hover:text-text px-1.5 py-0.5 rounded hover:bg-panel-2"
          >
            ⛶
          </button>
          <button
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(code);
                setCopied(true);
                setTimeout(() => setCopied(false), 1200);
              } catch { /* буфер может быть недоступен — не мешаем */ }
            }}
            className="text-[0.75rem] text-muted hover:text-text px-1.5 py-0.5 rounded hover:bg-panel-2"
          >
            {copyLabel}
          </button>
        </span>
      </div>
      {isDiff ? (
        <div className="p-1">
          <DiffBody rows={diffRows} lang={langPlain} />
        </div>
      ) : (
        <pre className="p-3 overflow-x-auto text-[0.8125rem] leading-relaxed">
          <code>{codeNodes}</code>
        </pre>
      )}
    </div>
  );
}

/** Эвристика языка по содержимому (T1235): в поле `code` clarify-вопроса
 *  агент язык не передаёт — распознаём распространённые языки, чтобы
 *  всплывающий код подсвечивался как в чате. */
export function guessLang(code: string): string {
  const c = code ?? "";
  if (/^\s*(?:#!\/bin\/(?:ba|z|k)?sh|#!\/usr\/bin\/env\s+(?:ba)?sh)/.test(c)) return "bash";
  if (/^\s*<\?xml|^\s*<!DOCTYPE html/i.test(c)) return "xml";
  if (/\bfunc\s+\w+\s*\(|^\s*package\s+\w+/.test(c)) return "go";
  if (/^\s*def\s+\w+\s*\(|^\s*import\s+\w+|^\s*from\s+[\w.]+\s+import\s/m.test(c)) return "python";
  if (/\binterface\s+\w+|:\s*(?:string|number|boolean)\b/.test(c)) return "ts";
  if (/\bfunction\s+\w*\s*\(|=>|\bconst\s+\w+\s*=/.test(c)) return "js";
  if (/\bSELECT\b[\s\S]*\bFROM\b/i.test(c)) return "sql";
  if (/\$\(|\$\{|\bif\b.*\bthen\b|\becho\b/.test(c)) return "bash";
  if (/^\s*[\w.-]+:\s*(?:\S|$)/m.test(c) && !/[{};]/.test(c)) return "yaml";
  return "";
}

/** Секция кода после разбиения по файлам (T1235). */
export type CodeSection = {
  /** имя файла правки — заголовок блока. */
  title?: string;
  /** язык секции (из расширения маркера или эвристики). */
  lang?: string;
  code: string;
};

const EXT_LANG: Record<string, string> = {
  go: "go", py: "python", ts: "ts", tsx: "ts", js: "js", jsx: "js",
  sh: "bash", bash: "bash", zsh: "bash", sql: "sql", yaml: "yaml",
  yml: "yaml", json: "json", md: "md", html: "xml", xml: "xml",
  css: "css", proto: "proto", pl: "perl", rb: "ruby",
};

function langByPath(path: string): string {
  const m = path.match(/\.([A-Za-z0-9_]+)$/);
  return m ? EXT_LANG[m[1].toLowerCase()] ?? "" : "";
}

const FILE_MARK_RE =
  /^\s*(?:#|\/\/|--)?\s*(?:файл|file)\s*[:=]\s*(\S+)\s*$|^\s*={2,}\s*(\S+\.[\w.-]+)\s*={2,}\s*$/;

/** Разбиение кода на секции по файлам (T1235): у правки из нескольких
 *  файлов — отдельный блок на каждый файл, как в лучших review-интерфейсах.
 *  Распознаются: multi-file unified diff (разбиение по `diff --git`) и
 *  маркеры-комментарии перед кодом файла — `// file: путь/файл.go`,
 *  `# file: ...`, `файл: ...`, `=== путь ===`. Обычный код и дифф одного
 *  файла возвращаются одной секцией без изменений. */
export function splitCodeByFile(code: string): CodeSection[] {
  const text = (code ?? "").replace(/\r\n/g, "\n");
  // 1) multi-file unified diff: разрез по границе diff --git
  const parts = text.split(/^(?=diff --git )/m).filter((s) => s.trim().length > 0);
  if (parts.length > 1 && /^diff --git /.test(parts[0])) {
    return parts.map((part) => {
      const m = part.match(/^diff --git a\/(\S+) b\/(\S+)/);
      const secTitle = m ? m[2] : undefined;
      const secCode = part.replace(/\n$/, "");
      return { title: secTitle, lang: "diff", code: secCode };
    });
  }
  // 2) маркеры файла: комментарий «file: путь» или «=== путь ===».
  //    Путь обязан выглядеть как путь (расширение или /), чтобы не
  //    среагировать на обычный текст/комментарий.
  const lines = text.split("\n");
  const sections: CodeSection[] = [];
  let cur: CodeSection | null = null;
  const preamble: string[] = [];
  for (const line of lines) {
    const m = line.match(FILE_MARK_RE);
    const path = m?.[1] ?? m?.[2];
    if (path && (/[/\\]/.test(path) || /\.[\w.-]+$/.test(path))) {
      cur = { title: path, lang: langByPath(path), code: "" };
      sections.push(cur);
      continue;
    }
    if (cur) cur.code += (cur.code ? "\n" : "") + line;
    else preamble.push(line);
  }
  if (!sections.length) {
    // один файл (или фрагмент) — одна секция, язык эвристикой
    const only = text.replace(/\n$/, "");
    return [{ code: only, lang: guessLang(only) }];
  }
  const pre = preamble.join("\n").replace(/^\n+|\n+$/g, "");
  const out: CodeSection[] = pre ? [{ code: pre, lang: guessLang(pre) }] : [];
  for (const s of sections) {
    const cleaned = s.code.replace(/^\n+|\n+$/g, "");
    out.push({ title: s.title, lang: s.lang, code: cleaned });
  }
  return out;
}

export default CodeBlock;
