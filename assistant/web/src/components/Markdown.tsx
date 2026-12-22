/**
 * Лёгкий markdown-рендер без внешних библиотек (офлайн-сборка).
 * Поддерживает: заголовки, параграфы, код-блоки, таблицы, списки, цитаты,
 * жирный/курсив, `код`, ссылки, картинки, авто-ссылки на голые URL,
 * чек-листы с прогрессом (- [x]), цветные callout-блоки (:::warn и др.),
 * свёртываемые секции (:::details <заголовок>), LaTeX $$…$$ и инлайн $…$ (katex),
 * спарклайны ~[1,2,3]~, подсветка кода с кнопкой копирования, mermaid.
 * Безопасен: строится через React-элементы; единственное исключение —
 * SVG из mermaid (securityLevel=strict, встроенная санитизация DOMPurify).
 */
import React, { memo } from "react";
import { openLightbox } from "./Lightbox";
import { openMarkdownFullscreen } from "./MdFullscreen";
import ThreadRegistry from "./ThreadRegistry";
import ClarifyCard from "./ClarifyCard";
import CodeBlock from "./CodeBlock";
import ResultBlocks from "./ResultBlocks";
import PresentationLink, {
  isPresentationHref,
} from "./PresentationLink";
import "katex/dist/katex.min.css";

const URL_RE_G = /(https?:\/\/[^\s<>"']+)/g;

/** Перекрёстные ссылки на задачи (T826): id вида 2026-11-12-T720 в тексте
 *  заметки/результата/лога рендерится ссылкой, клик открывает задачу
 *  (событие ловит App.tsx — по образцу openLightbox). */
export const OPEN_TASK_EVENT = "assistant:open-task";
const TASK_ID_RE = /\d{4}-\d{2}-\d{2}-T\d+/;

export function openTaskRef(id: string): void {
  window.dispatchEvent(new CustomEvent(OPEN_TASK_EVENT, { detail: { id } }));
}

/** Bare URL → img (по расширению), иначе остаётся ссылкой. */
const IMG_EXT_RE = /\.(?:png|jpe?g|webp|gif|avif|svg)(?:[?#]|$)/i;

/** Плейсхолдер для сохранения заэкранированной ссылки при tokenize.
 *  Карта — ЛОКАЛЬНАЯ на один вызов inline(): глобальная давала устаревшие
 *  записи (текст с литеральным __ref297__ мог отрендериться чужой ссылкой). */
let _refSeq = 0;
type RefsMap = Map<string, string>;

// Текст кладётся в React text-node, который экранирует сам — доп-экранирование
// здесь давало двойное («&gt;» вместо «>», напр. «=>» → «=&gt;»). Убираем.
function escapeInline(text: string): string {
  return text;
}

function hrefSafe(url: string): string {
  // только http/https и ./относительные пути — защита от javascript: и т.п.
  const u = url.trim();
  if (/^(https?:|#|\/|\.\.?\/)/i.test(u)) return u;
  return "#";
}

/** Замена токенов [text](url), ![alt](url), авто-URL на ссылки-узлы. */
/** Собирает все изображения из markdown-текста — для листания в лайтбоксе. */
export function collectImgs(text: string): string[] {
  const out: string[] = [];
  const seen = new Set<string>();
  const add = (u: string) => {
    const url = hrefSafe(u.trim());
    if (url !== "#" && !seen.has(url)) {
      seen.add(url);
      out.push(url);
    }
  };
  for (const m of (text ?? "").matchAll(/!\[[^\]]*\]\(([^)\s]+)\)/g))
    add(m[1]);
  for (const m of (text ?? "").matchAll(URL_RE_G))
    if (IMG_EXT_RE.test(m[1])) add(m[1]);
  return out;
}

const clickImg = (text: string, url: string) => () => {
  const srcs = collectImgs(text);
  const idx = Math.max(0, srcs.indexOf(hrefSafe(url.trim())));
  openLightbox(srcs, idx);
};

/** Картинки из текста абзаца в порядке следования: ![alt](url) и «голые» URL. */
function collectParaImages(text: string): { alt: string; url: string }[] {
  const out: { alt: string; url: string }[] = [];
  const re =
    /!\[([^\]]*)\]\(([^)\s]+)\)|(https?:\/\/[^\s<>"']+\.(?:png|jpe?g|webp|gif|avif|svg)(?:[?#][^\s<>"']*)?)/gi;
  let m: RegExpExecArray | null;
  while ((m = re.exec(text))) out.push({ alt: m[1] ?? "", url: m[2] ?? m[3] });
  return out;
}

/** Инлайн-карусель фото (крупные: ~1/3 экрана, горизонтальный скролл,
 *  стрелки ‹ ›), клик — полноэкранный лайтбокс со всеми фото сообщения. */
function ImgCarousel({ imgs, full }: { imgs: { alt: string; url: string }[]; full: string }): JSX.Element {
  const rowRef = React.useRef<HTMLDivElement>(null);
  const srcs = collectImgs(full);
  const scrollBy = (dx: number) =>
    rowRef.current?.scrollBy({ left: dx, behavior: "smooth" });
  return (
    <div className="relative my-1 flex items-center gap-1">
      <button
        onClick={() => scrollBy(-260)}
        title="Листать влево"
        className="shrink-0 select-none rounded border border-edge bg-panel-2/70 px-1 text-muted hover:text-text"
        style={{ height: "28vh", minHeight: 120 }}
      >
        ‹
      </button>
      <div
        ref={rowRef}
        className="flex min-w-0 flex-1 gap-1.5 overflow-x-auto py-0.5"
        style={{ scrollSnapType: "x mandatory", scrollbarWidth: "thin" }}
      >
        {imgs.map((im, j) => (
          <img
            key={j}
            src={hrefSafe(im.url)}
            alt={im.alt || "фото"}
            loading="lazy"
            onClick={() => openLightbox(srcs, Math.max(0, srcs.indexOf(hrefSafe(im.url))))}
            title="Клик — увеличить (карусель всех фото)"
            className="shrink-0 cursor-zoom-in rounded border border-edge"
            style={{ height: "28vh", minHeight: 120, width: "auto", maxWidth: "70vw", scrollSnapAlign: "start" }}
          />
        ))}
      </div>
      <button
        onClick={() => scrollBy(260)}
        title="Листать вправо"
        className="shrink-0 select-none rounded border border-edge bg-panel-2/70 px-1 text-muted hover:text-text"
        style={{ height: "28vh", minHeight: 120 }}
      >
        ›
      </button>
    </div>
  );
}

/** Карусель превью для группы подряд идущих картинок (T004): высота превью
 *  28vh, лента листается стрелками, клик — полноэкранный лайтбокс. */
function ImageCarousel({ imgs }: { imgs: React.ReactElement[]; full?: string }): JSX.Element {
  const ref = React.useRef<HTMLDivElement>(null);
  const scroll = (dir: number) => () => {
    const el = ref.current;
    if (el) el.scrollBy({ left: dir * el.clientWidth * 0.8, behavior: "smooth" });
  };
  return (
    <div className="my-1 flex items-center gap-0.5">
      <button onClick={scroll(-1)} aria-label="назад"
        className="shrink-0 text-muted hover:text-text px-1 select-none text-lg leading-none">‹</button>
      <div ref={ref}
        className="flex gap-1.5 overflow-x-auto flex-1 min-w-0 py-0.5
        [&::-webkit-scrollbar]:h-1 [&::-webkit-scrollbar-thumb]:bg-edge [&::-webkit-scrollbar-thumb]:rounded">
        {imgs.map((im, i) =>
          React.cloneElement(im, {
            key: `ci${i}`,
            style: { height: "28vh", minHeight: 120, maxHeight: 420, width: "auto", maxWidth: "70vw" },
            className: "rounded cursor-zoom-in shrink-0",
          }))}
      </div>
      <button onClick={scroll(1)} aria-label="вперёд"
        className="shrink-0 text-muted hover:text-text px-1 select-none text-lg leading-none">›</button>
    </div>
  );
}

/** Подряд идущие <img> в узлах inline() сворачиваются в карусель (≥2 шт.) —
 *  лента с крупными фото (28vh) и горизонтальным скроллом. */
function groupImages(nodes: React.ReactNode[]): React.ReactNode[] {
  const out: React.ReactNode[] = [];
  let run: React.ReactElement[] = [];
  const flush = () => {
    if (run.length >= 2) out.push(<ImageCarousel key={`car${out.length}`} imgs={run} />);
    else out.push(...run);
    run = [];
  };
  for (const n of nodes) {
    if (React.isValidElement(n) && (n.type === "img" || n.props?.src)) {
      // только настоящие <img>: type === 'img' (строковый тег)
      if (n.type === "img") { run.push(n); continue; }
    }
    flush();
    out.push(n);
  }
  flush();
  return out;
}

let _mmdSeq = 0;
type MermaidApi = {
  render(id: string, code: string): Promise<{ svg: string }>;
};
let _mmdLoad: Promise<MermaidApi> | null = null;

/** Ленивая инициализация mermaid: пакет тянется только когда в тексте
 *  появляется диаграмма. securityLevel=strict — встроенная санитизация
 *  SVG (DOMPurify), сторонний HTML без экранирования не проходит. */
function mermaidLoad(): Promise<MermaidApi> {
  if (!_mmdLoad) {
    _mmdLoad = import("mermaid").then((mod) => {
      mod.default.initialize({
        startOnLoad: false,
        securityLevel: "strict",
        theme: "dark",
        fontFamily: "inherit",
        // без этого mermaid при синтаксической ошибке рисует гигантский
        // error-SVG прямо в document.body («Syntax error in text», ломает
        // страницу); suppressErrorRendering → чистый throw, наш catch
        // показывает код-блок фолбэком.
        suppressErrorRendering: true,
      });
      return mod.default as unknown as MermaidApi;
    });
  }
  return _mmdLoad;
}

/** Mermaid-диаграмма: async-рендер в SVG; при ошибке синтаксиса/загрузки —
 *  аккуратный фолбэк в обычный код-блок. */
function MermaidBlock({ code }: { code: string }): JSX.Element {
  const [svg, setSvg] = React.useState<string | null>(null);
  const [failed, setFailed] = React.useState(false);
  React.useEffect(() => {
    let alive = true;
    mermaidLoad()
      .then((m) => m.render(`mmd-${++_mmdSeq}`, code))
      .then((out) => { if (alive) setSvg(out.svg); })
      .catch(() => { if (alive) setFailed(true); });
    return () => { alive = false; };
  }, [code]);
  if (failed) {
    return (
      <pre className="bg-panel-2 border border-edge rounded-lg p-3
        overflow-x-auto text-[0.8125rem]">
        <code>{code}</code>
      </pre>
    );
  }
  if (!svg) {
    return <div className="my-1 text-muted text-[0.8125rem]">⏳ диаграмма рендерится…</div>;
  }
  return (
    <div className="my-2 overflow-x-auto rounded-lg border border-edge bg-panel-2 p-2
      [&_svg]:max-w-full [&_svg]:h-auto"
      dangerouslySetInnerHTML={{ __html: svg }} />
  );
}

/** Мини-график из `~[1,2,5,3]~` (T046): инлайн-спарклайн без внешних
 *  библиотек — SVG-бары, пометим нормировкой по диапазону значений. */
const SPARK_MAX = 30;
function Sparkline({ values }: { values: number[] }): JSX.Element {
  const vs = values.slice(0, SPARK_MAX);
  if (!vs.length) return <span />;
  const min = Math.min(...vs);
  const max = Math.max(...vs);
  const span = max - min || 1;
  const W = vs.length * 8;
  return (
    <svg
      viewBox={`0 0 ${W} 28`}
      className="inline-block h-7 align-middle rounded border border-edge bg-surface/50 px-0.5"
      style={{ minWidth: Math.min(W, 320), width: Math.min(W, 320) }}
      aria-label={`спарклайн: ${vs.join(", ")}`}
    >
      {vs.map((v, i) => {
        const h = ((v - min) / span) * 22 + 2;
        return (
          <rect key={i} x={i * 8} y={28 - h - 1} width={6} height={h} rx={1}
                fill="var(--color-accent)" />
        );
      })}
    </svg>
  );
}

/** LaTeX-блок $$…$$ через katex (katex уже в бандле от mermaid). Рендер
 *  ленивый; при ошибке/недоступности — аккуратный фолбэк в код-блок. */
type KatexApi = {
  renderToString(s: string, o: { throwOnError: boolean; displayMode: boolean }): string;
};
let _katex: Promise<KatexApi> | null = null;
function katexLoad(): Promise<KatexApi> {
  if (!_katex) {
    _katex = import("katex").then((mod) => (mod.default ?? mod) as KatexApi);
  }
  return _katex;
}
function MathBlock({ code }: { code: string }): JSX.Element {
  const [html, setHtml] = React.useState<string | null>(null);
  const [failed, setFailed] = React.useState(false);
  React.useEffect(() => {
    let alive = true;
    katexLoad()
      .then((k) => k.renderToString(code, { throwOnError: false, displayMode: true }))
      .then((h) => { if (alive) setHtml(h); })
      .catch(() => { if (alive) setFailed(true); });
    return () => { alive = false; };
  }, [code]);
  if (failed) {
    return (
      <pre className="bg-panel-2 border border-edge rounded-lg p-3 overflow-x-auto text-[0.8125rem]">
        <code>{code}</code>
      </pre>
    );
  }
  if (!html) return <div className="my-1 text-muted text-[0.8125rem]">⏳ формула…</div>;
  return (
    <div className="my-1 overflow-x-auto rounded-lg border border-edge bg-panel-2 px-2 py-1"
         dangerouslySetInnerHTML={{ __html: html }} />
  );
}

/** Инлайн-математика $…$ (T1076): владелец читает формулы прямо в тексте.
 *  Тот же ленивый katex, displayMode=false; при ошибке — фолбэк в `код`. */
function InlineMath({ code }: { code: string }): JSX.Element {
  const [html, setHtml] = React.useState<string | null>(null);
  React.useEffect(() => {
    let alive = true;
    katexLoad()
      .then((k) => k.renderToString(code, { throwOnError: false, displayMode: false }))
      .then((h) => { if (alive) setHtml(h); })
      .catch(() => { if (alive) setHtml(null); });
    return () => { alive = false; };
  }, [code]);
  if (!html) return <code>{code}</code>;
  return <span className="inline-block" dangerouslySetInnerHTML={{ __html: html }} />;
}

/** Плейсхолдеры внутри кода/литералов → исходный markdown-текст
 *  (ссылка внутри `...` должна показываться как [текст](url), не как токен). */
function placeholdersToText(s: string, refs: RefsMap): string {
  return s.replace(/__(?:ref|img)\d+__/g, (tok) => {
    const raw = refs.get(tok);
    if (!raw) return tok;
    const [label, url] = raw.split("\u0000");
    return tok.startsWith("__img") ? `![${label}](${url})` : `[${label}](${url})`;
  });
}

/** Инлайн-рендер с жёсткими переносами: одиночный \n внутри абзаца → <br/>
 *  (в сообщениях чатзона переносы одиночные — HTML иначе схлопывает их в пробел). */
function inlineML(text: string, keyBase = "", fullText?: string): React.ReactNode[] {
  const lines = (text ?? "").split("\n");
  const out: React.ReactNode[] = [];
  lines.forEach((ln, i) => {
    if (i > 0) out.push(<br key={`${keyBase}br${i}`} />);
    out.push(...inline(ln, `${keyBase}l${i}`, fullText));
  });
  return out;
}

function inline(text: string, keyBase = "", fullText?: string, parentRefs?: RefsMap): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const refs: RefsMap = parentRefs ?? new Map();
  const full = fullText ?? text;
  let rest: string = text;
  let k = 0;
  const pushText = (s: string) => {
    if (!s) return;
    nodes.push(<React.Fragment key={`${keyBase}t${k++}`}>{s}</React.Fragment>);
  };
  // 1) картинки ![alt](url)
  rest = rest.replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (_m, alt, url) => {
    const key = `__img${++_refSeq}__`;
    refs.set(key, `${alt ?? ""}\u0000${url}`);
    return key;
  });
  // 2) ссылки [text](url)
  rest = rest.replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (_m, label, url) => {
    const key = `__ref${++_refSeq}__`;
    refs.set(key, `${label.replace(/\0/g, "")}\u0000${url}`);
    return key;
  });
  // разбиваем оставшийся текст на сегменты вокруг URL, плейсхолдеров и id задач
  const parts = rest.split(
    /(\[\[\d+\]\]|__img\d+__|__ref\d+__|\*\*[^*]+\*\*|\*[^*\n]+\*|`[^`\n]+`|~\[[^\]]+\]~|#{2,4}[^#\n]+?#{2,4}|https?:\/\/[^\s<>"']+|\d{4}-\d{2}-\d{2}-T\d+|\$[^\s$](?:[^$\n]*[^\s$])?\$)/g,
  );
  for (const part of parts) {
    if (!part) continue;
    // инлайн-формула $…$ (T1076): не-пробел у границ — «цена $5» не математика
    if (part.startsWith("$") && part.endsWith("$") && part.length > 2) {
      nodes.push(<InlineMath key={`${keyBase}m${k++}`} code={part.slice(1, -1)} />);
      continue;
    }
    if (part.startsWith("__img") && part.endsWith("__")) {
      const raw = refs.get(part);
      if (raw) {
        const [alt, url] = raw.split("\u0000");
        nodes.push(
          <img key={`${keyBase}i${k++}`} src={hrefSafe(url)}
               alt={alt || "изображение"} loading="lazy"
               onClick={clickImg(full, url)}
               title="Открыть в просмотрщике (клик — увеличить)"
               className="my-1 max-w-full rounded cursor-zoom-in" />,
        );
        continue;
      }
      pushText(part); // литеральный текст владельца («__ref297__») — как есть
      continue;
    }
    if (part.startsWith("__ref") && part.endsWith("__")) {
      const raw = refs.get(part);
      if (raw) {
        const [label, url] = raw.split("\u0000");
        if (url.startsWith("#") && url.length > 1) {
          // внутренняя якорная ссылка (оглавление документации, T415):
          // без target=_blank, с плавной прокруткой к заголовку
          nodes.push(
            <a key={keyBase + "a" + k++} href={url}
               onClick={(e) => scrollToAnchor(e, url)} className="text-accent-2 underline
               decoration-accent/40 hover:text-accent-2">
              {label}
            </a>,
          );
          continue;
        }
        if (isPresentationHref(url)) {
          // файл презентации — карточка с кнопкой «Просмотр»
          // (полноэкранный вьюер), уточнение владельца 22.12
          nodes.push(
            <PresentationLink key={`${keyBase}pl${k++}`} href={hrefSafe(url)}
              label={label} />,
          );
          continue;
        }
        nodes.push(
          <a key={`${keyBase}a${k++}`} href={hrefSafe(url)} target="_blank"
             rel="noopener noreferrer" className="text-accent-2 underline
             decoration-accent/40 hover:text-accent-2">
            {label}
          </a>,
        );
        continue;
      }
      pushText(part); // литеральный текст владельца («__ref297__») — как есть
      continue;
    }
    // ##выделение## (T655): парные решётки — артефакт обхода фильтра песочницы
    // (** и ` в payload-командах заменялись на ##). Рендерим как выделение
    // без решёток; двойная пара ####имя#### разбирается той же веткой.
    const hl = part.match(/^#{2,4}([^#\n]+?)#{2,4}$/);
    if (hl && hl[1].trim()) {
      nodes.push(
        <strong key={`${keyBase}h${k++}`} className="bg-accent/15 rounded px-0.5">
          {inline(hl[1], `${keyBase}h${k}`, full, refs)}
        </strong>,
      );
      continue;
    }
    // **жирный** и *курсив* могут СОДЕРЖАТЬ плейсхолдер ссылки
    // (**[текст](url)** → **__refN__**): раньше брался inlineToText и токен
    // светился сырым текстом (баг «__ref297__» в ответах). Рекурсия с той же
    // картой refs разворачивает вложенную ссылку/картинку/форматирование.
    if (part.startsWith("**") && part.endsWith("**") && part.length > 4) {
      nodes.push(
        <strong key={`${keyBase}b${k++}`}>
          {inline(part.slice(2, -2), `${keyBase}b${k}`, full, refs)}
        </strong>,
      );
      continue;
    }
    if (part.startsWith("*") && part.endsWith("*") && part.length > 1) {
      nodes.push(
        <em key={`${keyBase}e${k++}`}>
          {inline(part.slice(1, -1), `${keyBase}e${k}`, full, refs)}
        </em>,
      );
      continue;
    }
    if (part.startsWith("`") && part.endsWith("`") && part.length > 1) {
      nodes.push(
        <code key={`${keyBase}c${k++}`} className="px-1 py-0.5 rounded bg-panel-2
          text-[0.85em] border border-edge">
          {placeholdersToText(part.slice(1, -1), refs)}
        </code>,
      );
      continue;
    }
    if (part.startsWith("~[") && part.endsWith("]~")) {
      const nums = (part.slice(2, -2).match(/-?\d+(?:\.\d+)?/g) || [])
        .map(Number).filter((n) => Number.isFinite(n));
      if (nums.length) {
        nodes.push(<Sparkline key={`${keyBase}sp${k++}`} values={nums} />);
        continue;
      }
    }
    if (TASK_ID_RE.test(part)) {
      // id задачи → перекрёстная ссылка (T826): клик открывает задачу в UI
      // без перезагрузки; href ?task=<id> — запасной путь (откроется при
      // загрузке), в новую вкладку не ведём.
      const id = part.trim();
      nodes.push(
        <a key={`${keyBase}task${k++}`} href={`?task=${encodeURIComponent(id)}`}
           onClick={(e) => { e.preventDefault(); openTaskRef(id); }}
           title="Открыть задачу"
           className="text-accent-2 underline decoration-accent/40 hover:text-accent-2">
          {part}
        </a>,
      );
      continue;
    }
    if (URL_RE_G.test(part)) {
      URL_RE_G.lastIndex = 0;
      const url = part.trim();
      if (IMG_EXT_RE.test(url)) {
        nodes.push(
          <img key={`${keyBase}i${k++}`} src={hrefSafe(url)} alt="изображение"
               loading="lazy" onClick={clickImg(full, url)}
               title="Открыть в просмотрщике (клик — увеличить)"
               className="my-1 max-w-full rounded cursor-zoom-in" />,
        );
        continue;
      }
      if (isPresentationHref(url)) {
        nodes.push(
          <PresentationLink key={`${keyBase}pl${k++}`} href={hrefSafe(url)} />,
        );
        continue;
      }
      nodes.push(
        <a key={`${keyBase}u${k++}`} href={hrefSafe(url)} target="_blank"
           rel="noopener noreferrer" className="text-accent-2 underline
           decoration-accent/40 break-all">
          {url}
        </a>,
      );
      continue;
    }
    pushText(escapeInline(part));
  }
  return groupImages(nodes);
}

function inlineToText(s: string): string {
  return s;
}

interface Block {
  kind: "h1" | "h2" | "h3" | "p" | "ul" | "ol" | "table" | "code" | "quote" | "hr" | "check" | "callout" | "math";
  text?: string;
  /** авторский префикс заметки («[агент] » перед заголовком, T655). */
  tag?: string;
  items?: string[];
  rows?: string[][];
  head?: string[];
  lang?: string;
  /** чек-лист: готовые пункты. */
  checks?: { done: boolean; text: string }[];
  /** callout: тип (info/tip/ok/warn/danger). */
  type?: string;
  /** callout: заголовок после типа (:::details Ответ → «Ответ»). */
  title?: string;
}

/** Внешние стили callout-блоков по типу (ключ — текст после :::). */
const CALLOUTS: Record<string, { icon: string; cls: string }> = {
  info: { icon: "ℹ️", cls: "border-accent/40 bg-panel-2/60 text-text" },
  tip: { icon: "💡", cls: "border-accent-2/40 bg-panel-2/60 text-text" },
  ok: { icon: "✅", cls: "border-ok/40 bg-surface text-text" },
  success: { icon: "✅", cls: "border-ok/40 bg-surface text-text" },
  warn: { icon: "⚠️", cls: "border-warn/50 bg-panel-2/60 text-text" },
  danger: { icon: "⛔", cls: "border-bad/50 bg-panel-2/60 text-text" },
};

/** Slug заголовка для якорей (GitHub-подобный, T415): нижний регистр,
 *  без форматирования/пунктуации, каждый пробел → дефис (без схлопывания:
 *  «4. Workflow — процессы» → «4-workflow--процессы»). Кириллица — буквы
 *  (\p{L}/\p{N}), поэтому «## 1. Задачи» → «1-задачи». */
export function slugify(text: string): string {
  return (text ?? "")
    .toLowerCase()
    .replace(/[`*_[]~()]/g, "")
    .replace(/[^\p{L}\p{N}\s-]/gu, "")
    .trim()
    .replace(/ /g, "-");
}

/** Уникальный id заголовка: повторяющиеся слаги получают суффикс -1, -2… */
function anchorId(text: string, used: Map<string, number>): string {
  const base = slugify(text) || "section";
  const n = used.get(base) ?? 0;
  used.set(base, n + 1);
  return n ? base + "-" + n : base;
}

/** Плавная прокрутка к якорю внутри страницы (оглавление документации).
 *  decodeURIComponent — слаг с кириллицей в href процент-кодируется. */
export function scrollToAnchor(e: React.MouseEvent, url: string): void {
  e.preventDefault();
  const id = decodeURIComponent(url.replace(/^#/, ""));
  const el = document.getElementById(id);
  if (el) el.scrollIntoView({ behavior: "smooth", block: "start" });
}

/** План этапа (:::plan … :::, T2885, уточнение владельца 03.12 15:56): чек-лист
 *  в стиле вкладки «План» — карточка с прогрессом, нумерация путей (1.2),
 *  вложенность отступами, длинные детали пункта — в свёртке <details>. */
type PlanEntry = {
  done: boolean;
  text: string;
  children: PlanEntry[];
  details: string[];
};

/** Разбор тела :::plan: строки «- [x] текст» с отступами — вложенность
 *  (2 пробела = уровень), прочие строки — детали последнего пункта
 *  (рендерятся в свёртке) или вступление до первого пункта. */
function parsePlanBody(body: string): { intro: string; items: PlanEntry[] } {
  const lines = (body ?? "").replace(/\r\n/g, "\n").split("\n");
  const intro: string[] = [];
  const items: PlanEntry[] = [];
  const stack: { indent: number; entry: PlanEntry }[] = [];
  let codeLang = "";
  let codeLines: string[] | null = null;
  const flushCode = () => {
    if (codeLines === null) return;
    const block = "```" + codeLang + "\n" + codeLines.join("\n") + "\n```";
    if (stack.length) stack[stack.length - 1].entry.details.push(block);
    else intro.push(block);
    codeLines = null;
    codeLang = "";
  };
  for (const raw of lines) {
    if (codeLines !== null) {
      if (/^```/.test(raw.trim())) flushCode();
      else codeLines.push(raw);
      continue;
    }
    const t = raw.trim();
    if (t.startsWith("```")) {
      codeLang = t.slice(3).trim();
      codeLines = [];
      continue;
    }
    const m = raw.match(/^(\s*)[-*•]\s+\[([ xX])\]\s+(.*)$/);
    if (m) {
      const indent = Math.floor((m[1] ?? "").replace(/\t/g, "  ").length / 2);
      const entry: PlanEntry = { done: m[2] !== " ", text: m[3], children: [], details: [] };
      while (stack.length && stack[stack.length - 1].indent >= indent) stack.pop();
      if (stack.length) stack[stack.length - 1].entry.children.push(entry);
      else items.push(entry);
      stack.push({ indent, entry });
      continue;
    }
    if (!t) continue;
    if (stack.length) stack[stack.length - 1].entry.details.push(raw);
    else intro.push(raw);
  }
  flushCode();
  return { intro: intro.join("\n"), items };
}

function planTotalsOf(items: PlanEntry[]): { done: number; total: number } {
  let done = 0, total = 0;
  for (const it of items) {
    total += 1;
    if (it.done) done += 1;
    const sub = planTotalsOf(it.children);
    done += sub.done;
    total += sub.total;
  }
  return { done, total };
}

/** Пункт плана этапа: чекбокс + нумерация пути + вложенность — как PlanRow
 *  вкладки «План»; детали пункта (код, длинный текст) — свёртка. */
function PlanCheckRow({ entry, path, full }: { entry: PlanEntry; path: number[]; full: string }) {
  const details = entry.details.join("\n").trim();
  return (
    <div>
      <div className="flex items-start gap-1.5 py-0.5">
        <input type="checkbox" checked={entry.done} readOnly
               className="mt-0.5 accent-emerald-500" />
        <span className="font-mono text-[0.6875rem] text-muted/80 pt-0.5 tabular-nums shrink-0">
          {path.map((i) => i + 1).join(".")}
        </span>
        <span className={"min-w-0 break-words " + (entry.done ? "text-muted" : "text-text")}>
          {inline(entry.text, `pc${path.join("-")}`, full)}
        </span>
      </div>
      {details && (
        <details className="ml-6 mb-1 rounded border border-edge bg-panel/40 px-2 py-1">
          <summary className="cursor-pointer text-muted hover:text-text text-[0.75rem]">детали</summary>
          <div className="mt-1">
            <MarkdownImpl text={details} />
          </div>
        </details>
      )}
      {entry.children.length > 0 && (
        <div className="ml-4 border-l border-edge pl-2">
          {entry.children.map((ch, i) => (
            <PlanCheckRow key={i} entry={ch} path={[...path, i]} full={full} />
          ))}
        </div>
      )}
    </div>
  );
}

/** Карточка плана этапа: заголовок 📋 + прогресс «выполнено X/Y» + чек-лист. */
function PlanCard({ body, title, full }: { body: string; title?: string; full: string }) {
  const { intro, items } = parsePlanBody(body);
  const tot = planTotalsOf(items);
  return (
    <div className="my-1 rounded-lg border border-edge bg-panel-2/60 p-2.5">
      <div className="flex items-center justify-between gap-2 mb-1.5">
        <span className="text-muted font-medium text-[0.8125rem]">
          📋 {title || "План этапа"}
        </span>
        <span className="text-[0.75rem] text-muted tabular-nums">
          выполнено {tot.done}/{tot.total}
        </span>
      </div>
      {intro.trim() && <div className="mb-1.5">{inlineML(intro, "pcintro", full)}</div>}
      <div className="space-y-0.5">
        {items.map((e, i) => (
          <PlanCheckRow key={i} entry={e} path={[i]} full={full} />
        ))}
      </div>
    </div>
  );
}

const BLOCK_RE = /^(#{1,3})\s+(.*)$/;
const UL_RE = /^\s*[-*•]\s+(.*)$/;
const OL_RE = /^\s*\d+[.)]\s+(.*)$/;
const QUOTE_RE = /^\s*>\s?(.*)$/;
const CHECK_RE = /^\s*[-*•]\s+\[([ xX])\]\s+(.*)$/;
const CALLOUT_OPEN_RE = /^:::\s*([a-zA-Z-]+)(?:\s+(.*\S))?\s*$/;

function splitBlocks(src: string): Block[] {
  const lines = src.replace(/\r\n/g, "\n").split("\n");
  const blocks: Block[] = [];
  let i: number;
  let para: string[] = [];
  let ul: string[] | null = null;
  let ol: string[] | null = null;
  let codeLang = "";
  let codeLines: string[] | null = null;
  let quote: string[] = [];
  let chk: { done: boolean; text: string }[] | null = null;
  let calloutType = "info";
  let calloutTitle: string | null = null;
  let callout: string[] | null = null;
  let mathLines: string[] | null = null;

  // таблица: accumulate rows
  let tblHead: string[] | null = null;
  let tblRows: string[][] = [];

  const startPar = () => {
    ul = null; ol = null; chk = null; callout = null; calloutTitle = null; mathLines = null;
    tblHead = null; tblRows = [];
  };
  const endPar = () => {
    if (para.length) {
      blocks.push({ kind: "p", text: para.join("\n") });
      para = [];
    }
    if (ul?.length) {
      blocks.push({ kind: "ul", items: [...ul] });
      ul = null;
    }
    if (ol?.length) {
      blocks.push({ kind: "ol", items: [...ol] });
      ol = null;
    }
    if (chk?.length) {
      blocks.push({ kind: "check", checks: chk });
      chk = null;
    }
    if (mathLines) {
      blocks.push({ kind: "math", text: mathLines.join("\n") });
      mathLines = null;
    }
    if (callout) {
      blocks.push({ kind: "callout", type: calloutType, text: callout.join("\n"), title: calloutTitle ?? undefined });
      callout = null;
      calloutTitle = null;
    }
    if (tblHead) {
      blocks.push({ kind: "table", head: tblHead, rows: tblRows });
      tblHead = null; tblRows = [];
    }
    if (quote.length) {
      blocks.push({ kind: "quote", text: quote.join("\n") });
      quote = [];
    }
  };

  const parseRow = (line: string): string[] =>
    line.trim().replace(/^\||\|$/g, "").split("|").map((c) => c.trim());

  for (i = 0; i < lines.length; i++) {
    let line = lines[i];
    // код-блок тройными обратными кавычками
    if (codeLines !== null) {
      if (/^```/.test(line)) {
        blocks.push({ kind: "code", text: codeLines.join("\n"), lang: codeLang });
        codeLines = null;
        codeLang = "";
      } else {
        codeLines.push(line);
      }
      continue;
    }
    // Разэкранирование (T655, этап 2): агенты обходят фильтр песочницы,
    // экранируя маркеры слешем (\*, \`, \#, \_, \~) — сырой слеш попадал
    // в чат («\* 409 у T652/T658»). Разворачиваем в обычных строках;
    // строки внутри код-блоков не трогаем (ветка выше).
    line = line.replace(/\\([*`#_~])/g, "$1");
    // Авторский префикс заметки перед фенсом (T674): сервер дописывает
    // «[агент] » к тексту заметки; заметка, начинающаяся прямо с clarify-блока,
    // давала «[агент] ```clarify» — фенс не распознавался и интерактивная
    // карточка не рендерилась (владелец видел сырой JSON). Срезаем префикс,
    // фенс парсим штатно.
    line = line.replace(/^(\[[^\]\n]{1,24}\])(?:\s+\1)*\s+(?=```)/, "");
    // Код-фенс внутри callout (T1252, жалоба владельца 19.11: go-тесты из
    // :::details рендерились выше свёртываемой панели): фенс не открывает
    // код-блок верхнего уровня, а собирается в тело callout — рендерит его
    // вложенный разбор (MarkdownImpl в case "details").
    if (callout !== null && /^```/.test(line)) {
      callout.push(line);
      continue;
    }
    if (/^```/.test(line)) {
      endPar();
      codeLang = line.slice(3).trim();
      codeLines = [];
      continue;
    }
    // LaTeX-блок: строки между $$ и $$ (T046)
    if (mathLines !== null) {
      if (/^\$\$/.test(line.trim())) {
        blocks.push({ kind: "math", text: mathLines.join("\n") });
        mathLines = null;
      } else {
        mathLines.push(line);
      }
      continue;
    }
    if (/^\$\$/.test(line.trim())) {
      endPar();
      // однострочный display-математика «$$…$$» (T1076): раньше такая строка
      // только ОТКРЫВАЛА math-блок и глотала все абзацы до следующего $$ —
      // они целиком уходили в katex-error. Замыкание на той же строке — блок.
      const one = line.trim().match(/^\$\$(.+)\$\$$/);
      if (one) {
        blocks.push({ kind: "math", text: one[1] });
        continue;
      }
      mathLines = [];
      continue;
    }
    if (/^\|/.test(line) || /^\s*\|/.test(line)) {
      const cells = parseRow(line);
      if (!tblHead) {
        startPar();
        tblHead = cells;
        continue;
      }
      // разделительная строка |---|---|
      if (/^[\s:|-]+$/.test(line) && /-/.test(line) && tblRows.length === 0) {
        continue; // пропускаем разделитель
      }
      tblRows.push(cells);
      para = []; ul = null; ol = null; chk = null; quote = [];
      continue;
    }
    // закрытие callout-блока одиночным ":::" (T415): раньше не матчило
    // CALLOUT_OPEN_RE и глоталось в тело callout вместе с остатком документа
    if (callout !== null && /^:::\s*$/.test(line)) {
      endPar();
      continue;
    }
    // callout-блок: :::warn … ::: — цветная панель с иконкой
    // Авторский префикс заметки перед ::: (T2885, по образцу T674 для
    // ```-фенса): сервер дописывает «[агент] », план этапа из заметки
    // агента без срезания префикса рендерился сырым текстом.
    const coLine = line.replace(/^(\[[^\]\n]{1,24}\])(?:\s+\1)*\s+(?=:::)/, "");
    const co = coLine.match(CALLOUT_OPEN_RE);
    if (co) {
      endPar();
      if (callout === null) {
        callout = [];
        calloutType = co[1].toLowerCase();
        calloutTitle = co[2] ? co[2].trim() : null;
      } else {
        blocks.push({ kind: "callout", type: calloutType, text: callout.join("\n"), title: calloutTitle ?? undefined });
        callout = null;
        calloutTitle = null;
      }
      continue;
    }
    if (callout !== null) {
      callout.push(line);
      continue;
    }
    if (/^\s*[-*_]{3,}\s*$/.test(line)) {
      endPar();
      blocks.push({ kind: "hr" });
      continue;
    }
    if (/^\s*$/.test(line)) {
      endPar();
      startPar();
      continue;
    }
    // Авторский префикс заметки (T655): сервер дописывает «[агент] » перед
    // текстом заметки агента, заголовок «## Резюме» перестаёт быть в начале
    // строки и рендерится сырыми решётками. Отрезаем префикс в tag,
    // заголовок парсим штатно.
    let work = line;
    let noteTag: string | undefined;
    const tg = work.match(/^(\[[^\]\n]{1,24}\])(?:\s+\1)*\s+(#{1,3}\s+.*)$/);
    if (tg) {
      noteTag = tg[1];
      work = tg[2];
    }
    const hm = work.match(BLOCK_RE);
    if (hm) {
      endPar();
      blocks.push({ kind: hm[1].length === 1 ? "h1" : hm[1].length === 2 ? "h2" : "h3",
                    text: hm[2], tag: noteTag });
      startPar();
      continue;
    }
    const qm = line.match(QUOTE_RE);
    if (qm) {
      quote.push(qm[1]);
      para = []; ul = null; ol = null; chk = null; tblHead = null;
      continue;
    }
    const cm = line.match(CHECK_RE);
    if (cm) {
      endPar();
      if (!chk) chk = [];
      chk.push({ done: cm[1] !== " ", text: cm[2] });
      continue;
    }
    const um = line.match(UL_RE);
    if (um) {
      // Пункт списка: закрываем ЧУЖИЕ накопители (параграф, другой список,
      // чек-лист), но НЕ текущий — иначе каждый пункт становился отдельным
      // <ol>/<ul> из одного элемента и нумерованный список показывал «1.»
      // на каждом пункте (баг T080, 22.10).
      if (para.length || ol?.length || chk?.length || quote.length) endPar();
      if (!ul) ul = [];
      ul.push(um[1]);
      continue;
    }
    const om = line.match(OL_RE);
    if (om) {
      if (para.length || ul?.length || chk?.length || quote.length) endPar();
      if (!ol) ol = [];
      ol.push(om[1]);
      continue;
    }
    if (tblHead) {
      // строка без признаков таблицы после заголовка — всё же парсим как таблицу
      tblRows.push(parseRow(line));
      continue;
    }
    // Обычная строка после списка: сначала сбрасываем накопленный список в
    // блоки, иначе он терялся целиком (ul/ol просто обнулялись ниже).
    if (ul?.length || ol?.length) endPar();
    para.push(line);
    ul = null; ol = null; tblHead = null;
  }
  endPar();
  if (codeLines !== null) {
    blocks.push({ kind: "code", text: codeLines.join("\n"), lang: codeLang });
  }
  return blocks;
}

/** Кнопка «на весь экран» блока (T4040): открывает исходный markdown блока
 *  в полноэкранном просмотрщике MarkdownFullscreen (событие из MdFullscreen).
 *  Родительский блок оборачивается в «group relative» — кнопка видна при
 *  наведении (group-hover), не мешает чтению. */
function BlockFullscreenButton({ src, title }: { src: string; title?: string }): JSX.Element {
  return (
    <button
      onClick={() => openMarkdownFullscreen({ text: src, title })}
      title="На весь экран"
      className="absolute right-1.5 top-1.5 z-10 rounded bg-panel/80 px-1.5 py-0.5
        text-[0.75rem] text-muted shadow-sm opacity-0 transition-opacity
        hover:text-text hover:bg-panel-2 group-hover:opacity-100"
    >
      ⛶
    </button>
  );
}

/** Полный рендер markdown-строки. Обёрнут в memo (T442): чат задачи
 *  перерисовывается на каждом шаге агента — уже отрендеренные отчёты
 *  (десятки КБ маркдауна) не должны парситься заново. */
function MarkdownImpl({ text }: { text?: string }): JSX.Element {
  const full = text ?? "";
  const blocks = splitBlocks(full);
  const usedIds = new Map<string, number>();
  return (
    <div className="space-y-2 text-[0.875rem] leading-relaxed text-text">
      {blocks.map((b, i) => {
        const key = `b${i}`;
        const tagChip = b.tag ? (
          <span key={key + "tag"} className="mr-1.5 align-middle rounded bg-panel-2 px-1 py-0.5
            text-[0.75rem] font-normal text-muted">{b.tag}</span>
        ) : null;
        switch (b.kind) {
          case "h1":
            return <h1 key={key} id={anchorId(b.text || "", usedIds)} className="text-xl font-semibold pt-1">{tagChip}{inline(b.text || "", "", full)}</h1>;
          case "h2":
            return <h2 key={key} id={anchorId(b.text || "", usedIds)} className="text-lg font-semibold pt-1">{tagChip}{inline(b.text || "", "", full)}</h2>;
          case "h3":
            return <h3 key={key} id={anchorId(b.text || "", usedIds)} className="text-base font-semibold">{tagChip}{inline(b.text || "", "", full)}</h3>;
          case "p": {
            const para = b.text || "";
            const imgs = collectParaImages(para);
            if (imgs.length) {
              const rest = para
                .replace(
                  /!\[[^\]]*\]\(([^)\s]+)\)|(https?:\/\/[^\s<>"']+\.(?:png|jpe?g|webp|gif|avif|svg)(?:[?#][^\s<>"']*)?)/gi,
                  "",
                )
                .replace(/\s|\u00A0/g, "");
              if (!rest) return <ImgCarousel key={key} imgs={imgs} full={full} />;
            }
            return <p key={key}>{inlineML(para, key, full)}</p>;
          }
          case "hr":
            return <hr key={key} className="border-edge" />;
          case "quote":
            return (
              <blockquote key={key} className="border-l-2 border-accent/60 pl-3
                text-muted italic">{inlineML(b.text || "", key, full)}</blockquote>
            );
          case "ul":
            return (
              <ul key={key} className="list-disc pl-5 space-y-0.5">
                {(b.items || []).map((it, j) => <li key={j}>{inline(it, `li${j}`, full)}</li>)}
              </ul>
            );
          case "ol":
            return (
              <ol key={key} className="list-decimal pl-5 space-y-0.5">
                {(b.items || []).map((it, j) => <li key={j}>{inline(it, `ol${j}`, full)}</li>)}
              </ol>
            );
          case "code":
            if (b.lang === "threads") {
              return <ThreadRegistry key={key} json={b.text || ""} />;
            }
            if (b.lang === "clarify") {
              // T568: интерактивные уточнения (радио/чекбоксы/текст) —
              // владелец отвечает прямо в чате, ответ уходит заметкой задачи
              return <ClarifyCard key={key} json={b.text || ""} />;
            }
            if (b.lang === "result-blocks") {
              // T1520: интерактивные блоки результата (таблица/diff/chart/
              // approval) — серверная истина, решения владельца сохраняются
              // на сервере; неизвестный тип/ошибка — безопасный фолбэк
              return <ResultBlocks key={key} json={b.text || ""} />;
            }
            if (b.lang === "mermaid") {
              return <MermaidBlock key={key} code={b.text || ""} />;
            }
            return <CodeBlock key={key} lang={b.lang} code={b.text || ""} />;
          case "math":
            return <MathBlock key={key} code={b.text || ""} />;
          case "check": {
            const checks = b.checks || [];
            const doneN = checks.filter((c) => c.done).length;
            return (
              <div key={key} className="rounded-lg border border-edge bg-panel-2/40 p-2">
                <div className="flex items-center justify-between text-[0.75rem] text-muted mb-1">
                  <span>Прогресс</span>
                  <span className="tabular-nums">{doneN}/{checks.length}</span>
                </div>
                <div className="h-1.5 rounded-full bg-panel-2 overflow-hidden mb-2">
                  <div className="h-full bg-accent rounded-full transition-all"
                       style={{ width: checks.length ? `${(doneN / checks.length) * 100}%` : "0%" }} />
                </div>
                <ul className="space-y-0.5">
                  {checks.map((c, j) => (
                    <li key={j} className="flex items-start gap-1.5">
                      <span className={c.done ? "text-accent" : "text-muted"}>
                        {c.done ? "☑" : "☐"}
                      </span>
                      <span className={c.done ? "text-muted line-through" : ""}>
                        {inline(c.text, `chk${j}`, full)}
                      </span>
                    </li>
                  ))}
                </ul>
              </div>
            );
          }
          case "callout": {
            const body = b.text || "";
            // :::details <заголовок> — свёртываемая секция (первая строка —
            // заголовок-саммари, остальное скрыто до раскрытия)
            // :::plan <заголовок> — план этапа в стиле вкладки «План»
            // (T2885): карточка с прогрессом, чекбоксы, нумерация, вложенные
            // пункты, детали — в свёртке
            if (b.type === "plan") {
              const planSrc = ":::plan" + (b.title ? " " + b.title : "") + "\n" + (b.text || "") + "\n:::";
              const planBody = b.text || "";
              return (
                <div key={key} className="group relative">
                  <BlockFullscreenButton src={planSrc} title="План этапа" />
                  <PlanCard body={planBody} title={b.title} full={full} />
                </div>
              );
            }
            if (b.type === "details") {
              const nl = body.indexOf("\n");
              // title теперь приходит из парсера (:::details Ответ);
              // без него — прежнее поведение, первая строка тела
              const title = b.title ?? (nl < 0 ? body : body.slice(0, nl));
              const rest = b.title === undefined ? (nl < 0 ? "" : body.slice(nl + 1)) : body;
              const fsSrc = ":::details " + title.trim() + "\n" + rest + "\n:::";
              const fsTitle = title.trim() || "Подробности";
              return (
                <div key={key} className="group relative">
                  <BlockFullscreenButton src={fsSrc} title={fsTitle} />
                  <details className="rounded-lg border border-edge
                    bg-panel-2/50 p-2 text-[0.8125rem]">
                  <summary className="cursor-pointer text-muted hover:text-text
                    font-medium">
                    {inline(title.trim() || "Подробности", key + "sum", full)}
                  </summary>
                  <div className="mt-2">
                    {rest.trim() ? (
                      <MarkdownImpl text={rest} />
                    ) : (
                      <span className="text-muted">…</span>
                    )}
                  </div>
                </details>
                </div>
              );
            }
            const c = CALLOUTS[b.type || "info"] || CALLOUTS.info;
            const calloutSrc = ":::" + b.type + (b.title ? " " + b.title : "") + "\n" + body + "\n:::";
            const calloutName = "Блок " + (b.type || "info");
            return (
              <div key={key} className="group relative">
                <BlockFullscreenButton src={calloutSrc} title={calloutName} />
              <div key={key} className={"flex gap-2 rounded-lg border p-2.5 text-[0.8125rem] " + c.cls}>
                <span className="shrink-0">{c.icon}</span>
                <div className="min-w-0">
                  {b.title ? (
                    <div className="font-medium mb-0.5">{inline(b.title, key + "ttl", full)}</div>
                  ) : null}
                  {inline(body, "", full)}
                </div>
              </div>
              </div>
            );
          }
          case "table": {
            const head = b.head || [];
            const rows = b.rows || [];
            const tblSrc = "| " + head.join(" | ") + " |\n| " + head.map(() => "---").join(" | ") + " |\n" + rows.map((r) => "| " + r.join(" | ") + " |").join("\n");
            return (
              <div key={key} className="group relative">
                <BlockFullscreenButton src={tblSrc} title="Таблица" />
              <div className="overflow-x-auto max-w-full rounded-lg border border-edge">
                <table className="w-full text-[0.8125rem] border-collapse">
                  <thead>
                    <tr className="bg-panel-2">
                      {head.map((h, j) => (
                        <th key={j} className="px-2 py-1 text-left font-medium border-b
                          border-edge break-words">{inlineToText(h)}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {rows.map((r, j) => (
                      <tr key={j} className={j % 2 ? "bg-panel" : ""}>
                        {r.map((c, m) => (
                          <td key={m} className="px-2 py-1 border-b border-edge align-top break-words">
                            {inline(c, `t${j}-${m}`, full)}
                          </td>
                        ))}
                        {/* выравнивание ширины, если строка короче шапки */}
                        {Array.from({ length: Math.max(0, head.length - r.length) })
                          .map((_, m) => <td key={`pad${m}`} />)}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              </div>
            );
          }
          default:
            return null;
        }
      })}
    </div>
  );
}

/** Инлайн-рендер строки (для лога: ссылки/код подсвечиваются, markdown теги нет). */
export const InlineLog = memo(function InlineLog({ text }: { text: string }): JSX.Element {
  return <span>{inline(text, "lg")}</span>;
});

export default memo(MarkdownImpl);
