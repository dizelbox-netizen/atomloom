import { createContext, useContext, useEffect, useId, useMemo, useState } from "react";
import type { TaskPendingClarify } from "../types";
import CodeBlock, { guessLang, splitCodeByFile } from "./CodeBlock";

/**
 * Интерактивные уточнения для владельца (T568) — как в ChatGPT.
 *
 * Рендерится вместо ```clarify-блока в чате задачи. Агент вкладывает в
 * заметку блок:
 *
 *   ```clarify
 *   {"title": "Нужны уточнения", "questions": [
 *     {"text": "Какой вариант?", "type": "single",
 *      "options": ["Вариант А", "Вариант Б"]},
 *     {"text": "Что включить?", "type": "multi",
 *      "options": ["Опция 1", "Опция 2"]},
 *     {"text": "Комментарий", "type": "text"}
 *   ]}
 *   ```
 *
 * Типы вопросов: single (радиокнопки), multi (чекбоксы), text (свободный
 * ввод); question.optional — ответ не обязателен; question.other —
 * показать вариант «Другое…» со свободным вводом. Кнопка «Пропустить все»
 * отправляет незаполненные вопросы как «—». Владелец отвечает прямо
 * в чате: кнопка «Ответить» собирает текст «Ответы на уточнения: …» и
 * отправляет его обычной заметкой задачи (task:clarify-answer ловит
 * TaskDetailPanel — у него есть taskId и статус для resume). Ответ попадает
 * в «## Уточнения» файла задачи — агент читает его штатно, бэкенд не меняется.
 *
 * Отвеченная карточка сворачивается в read-only вид с выбранными ответами;
 * факт ответа берётся из заметок чата (серверная истина, T961, уточнение
 * владельца 14.11): ответ уходит заметкой «Ответы на уточнения: …», и
 * карточка в любом браузере/устройстве сверяется с лентой чата. Дополнительно
 * выбор кэшируется в localStorage по хешу вопросов (работа вне панели задачи).
 *
 * Редактирование ответа (T961): в read-only виде кнопка «Редактировать»
 * возвращает форму с прежними выбранными ответами — они восстанавливаются
 * из заметки-ответа в чате (работает в любом браузере) либо из localStorage;
 * повторная отправка уходит новой заметкой-уточнением с пометкой
 * «(исправлено)» в заголовке — сервер обрабатывает её как обычное уточнение
 * владельца (resume done/blocked, перезапуск решателя циклом) — бэкенд
 * не меняется.
 */

/**
 * Текст clarify-вопроса с секциями (T1158, уточнение владельца 13:42):
 * переносы строк сохраняются (whitespace-pre-wrap), **жирные** метки секций
 * («Сейчас в треде», «Предлагаю») подсвечиваются, inline-бэктики — кодом.
 * Строки, начинающиеся с «>», рендерятся блоком цитаты (уточнение
 * владельца 13:35, задача T2879: текст предполагаемого ответа должен
 * выглядеть цитатой, а не псевдокодом). Фенс-блоки (T3277, жалоба
 * владельца 04.12: дословный текст комментария в ````-обёртке с ```go
 * внутри отображался сырыми бэктиками, «сломанный блок кода») рендерятся
 * CodeBlock'ом; ````-обёртка — рамкой «дословный текст», внутри которой
 * вложенные ```-блоки и inline-код отрисовываются как в чате.
 * Структурированный контент (уточнение владельца 07.12, T3378: заголовок
 * отображался сырыми «#», «битая вёрстка») — заголовки #/##/###
 * стилизованными заголовками, таблицы |…| настоящими таблицами, списки
 * - / 1. списками. Локальный
 * мини-рендер — без импорта Markdown.tsx, который сам импортирует
 * ClarifyCard (цикл).
 */
function renderPlain(text: string): JSX.Element {
  const parts = text.split(/(\*\*[^*]+\*\*|`[^`\n]+`)/g);
  return (
    <span className="whitespace-pre-wrap">
      {parts.map((p, j) =>
        p.startsWith("**") && p.endsWith("**") && p.length > 4
          ? <strong key={j}>{p.slice(2, -2)}</strong>
          : p.length > 2 && p.startsWith("`") && p.endsWith("`")
            ? <code key={j} className="px-0.5 rounded bg-panel-2 border border-edge
                font-mono text-[0.9em]">{p.slice(1, -1)}</code>
            : <span key={j}>{p}</span>,
      )}
    </span>
  );
}

type QTextSeg =
  | { kind: "text" | "quote"; lines: string[] }
  | { kind: "code"; fence: number; lang: string; lines: string[] }
  | { kind: "heading"; level: number; text: string }
  | { kind: "list"; ordered: boolean; items: string[] }
  | { kind: "table"; head: string[]; rows: string[][] };

const QTEXT_FENCE_OPEN_RE = /^\s*(`{3,})([A-Za-z0-9_-]*)\s*$/;
const QTEXT_FENCE_CLOSE_RE = /^\s*(`{3,})\s*$/;
const QTEXT_HEADING_RE = /^(#{1,3})\s+(.*)$/;
const QTEXT_UL_RE = /^\s*[-*•]\s+(.*)$/;
const QTEXT_OL_RE = /^\s*\d+[.)]\s+(.*)$/;
const QTEXT_ROW_RE = /^\s*\|/;
const QTEXT_SEP_RE = /^[\s:|-]+$/;

/** Разбор текста вопроса на сегменты: абзацы, цитаты («>») и фенс-блоки
 *  кода. Закрывающий фенс — только бэктики без языка (CommonMark):
 *  иначе строка «```go» закрыла бы блок на строке открытия. */
function parseQText(text: string): QTextSeg[] {
  const segs: QTextSeg[] = [];
  let fence = 0;
  let fenceLang = "";
  let codeLines: string[] | null = null;
  for (const line of text.split("\n")) {
    if (codeLines !== null) {
      const close = line.match(QTEXT_FENCE_CLOSE_RE);
      if (close && close[1].length >= fence) {
        segs.push({ kind: "code", fence, lang: fenceLang, lines: codeLines });
        codeLines = null;
      } else {
        codeLines.push(line);
      }
      continue;
    }
    const open = line.match(QTEXT_FENCE_OPEN_RE);
    if (open) {
      fence = open[1].length;
      fenceLang = open[2] ?? "";
      codeLines = [];
      continue;
    }
    const hm = line.match(QTEXT_HEADING_RE);
    if (hm) {
      segs.push({ kind: "heading", level: hm[1].length, text: hm[2].trim() });
      continue;
    }
    if (QTEXT_ROW_RE.test(line)) {
      // таблица: первая строка — шапка, разделитель |---| пропускается
      const cells = line.trim().replace(/^\|/, "").replace(/\|$/, "")
        .split("|").map((c) => c.trim());
      const last = segs[segs.length - 1];
      if (last?.kind === "table") {
        if (QTEXT_SEP_RE.test(line) && line.includes("-") && last.rows.length === 0) continue;
        last.rows.push(cells);
      } else {
        segs.push({ kind: "table", head: cells, rows: [] });
      }
      continue;
    }
    const ulm = line.match(QTEXT_UL_RE);
    const olm = line.match(QTEXT_OL_RE);
    if (ulm || olm) {
      const ordered = Boolean(olm);
      const item = (ulm ?? olm)![1];
      const last = segs[segs.length - 1];
      if (last?.kind === "list" && last.ordered === ordered) last.items.push(item);
      else segs.push({ kind: "list", ordered, items: [item] });
      continue;
    }
    const isQuote = line.trimStart().startsWith(">");
    const body = isQuote ? line.replace(/^\s*>\s?/, "") : line;
    const last = segs[segs.length - 1];
    if (isQuote && last?.kind === "quote") last.lines.push(body);
    else segs.push({ kind: isQuote ? "quote" : "text", lines: [body] });
  }
  // незакрытый фенс — не прячем текст: остаток уходит в код-блок
  if (codeLines !== null) {
    segs.push({ kind: "code", fence, lang: fenceLang, lines: codeLines });
  }
  return segs;
}

function renderQSegments(segs: QTextSeg[], depth: number): JSX.Element {
  return (
    <span>
      {segs.map((seg, k) => {
        if (seg.kind === "code") {
          const content = seg.lines.join("\n");
          if (seg.fence >= 4 && depth < 2) {
            // ````-обёртка дословного текста (T3277): внутри — цельный
            // текст с ```-блоками и inline-кодом, рендерим вложенно
            return (
              <span key={k} className="block my-1 border-l-2 border-edge pl-3">
                {renderQSegments(parseQText(content), depth + 1)}
              </span>
            );
          }
          return (
            <span key={k} className="block my-1">
              <CodeBlock lang={seg.lang || guessLang(content)} code={content} />
            </span>
          );
        }
        if (seg.kind === "heading") {
          const size = seg.level === 1
            ? "text-[0.9375rem]"
            : seg.level === 2 ? "text-[0.875rem]" : "text-[0.8125rem]";
          return (
            <span key={k} className={size + " block font-semibold mt-1.5 mb-0.5"}>
              {renderPlain(seg.text)}
            </span>
          );
        }
        if (seg.kind === "list") {
          return (
            <span key={k} className="block my-0.5 pl-3">
              {seg.items.map((it, j) => (
                <span key={j} className="block">
                  {seg.ordered ? String(j + 1) + ". " : "• "}{renderPlain(it)}
                </span>
              ))}
            </span>
          );
        }
        if (seg.kind === "table") {
          const head = seg.head;
          return (
            <span key={k} className="block my-1 overflow-x-auto max-w-full rounded-lg border border-edge">
              <table className="w-full text-[0.8125rem] border-collapse">
                <thead>
                  <tr className="bg-panel-2">
                    {head.map((h, j) => (
                      <th key={j} className="px-2 py-1 text-left font-medium border-b
                        border-edge break-words">{renderPlain(h)}</th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {seg.rows.map((r, j) => (
                    <tr key={j} className={j % 2 ? "bg-panel" : ""}>
                      {r.map((c, m) => (
                        <td key={m} className="px-2 py-1 border-b border-edge align-top break-words">
                          {renderPlain(c)}
                        </td>
                      ))}
                      {Array.from({ length: Math.max(0, head.length - r.length) })
                        .map((_, m) => <td key={head.length + m} />)}
                    </tr>
                  ))}
                </tbody>
              </table>
            </span>
          );
        }
        if (seg.kind === "quote") {
          return (
            <span key={k} className="block my-1 border-l-2 border-accent/60 pl-3 text-muted italic">
              {seg.lines.map((ln, j) => <span key={j} className="block">{renderPlain(ln)}</span>)}
            </span>
          );
        }
        return <span key={k} className="block">{renderPlain(seg.lines.join("\n"))}</span>;
      })}
    </span>
  );
}

function QuestionText({ text }: { text: string }): JSX.Element {
  return renderQSegments(parseQText(text), 0);
}

export type ClarifyQuestion = {
  /** служебный id — в текст ответа не попадает (вопрос цитируется целиком) */
  id?: string;
  text: string;
  /** single (по умолчанию) | multi | text */
  type?: "single" | "multi" | "text";
  options?: string[];
  placeholder?: string;
  /** ответ не обязателен — кнопка активна и без него */
  optional?: boolean;
  /** показать вариант «Другое…» со свободным вводом (single/multi) */
  other?: boolean;
  /** предлагаемый код правки (T1232): в текст вопроса НЕ вставляется —
   *  рендерится плашкой «Показать предлагаемый код», код открывается
   *  во всплывающем окне со скроллом и подсветкой; правка из нескольких
   *  файлов передаётся маркерами «// file: путь/файл.go» (или «# file: ...»,
   *  «=== путь ===») перед кодом каждого файла — UI рендерит отдельный
   *  блок с именем файла (T1235); единый unified diff делится по
   *  diff --git автоматически */
  code?: string;
};

/** Маркер выбора «Другое…» в answers (в текст ответа подставляется ввод владельца). */
export const OTHER = "__other__";

export type ClarifyPayload = {
  title?: string;
  questions: ClarifyQuestion[];
};

/** Данные исполнителя проверяются одинаково в чате и в диалоге задачи. */
export function parseClarifyPayload(json: string): ClarifyPayload | null {
  try {
    const p = JSON.parse(json) as ClarifyPayload;
    if (!p || typeof p !== "object" || Array.isArray(p)
        || (p.title !== undefined && typeof p.title !== "string")
        || !Array.isArray(p.questions) || !p.questions.length) return null;
    const valid = p.questions.every((q) => {
      if (!q || typeof q !== "object" || Array.isArray(q)
          || typeof q.text !== "string" || !q.text.trim()) return false;
      if (q.type !== undefined && !["single", "multi", "text"].includes(q.type)) return false;
      if (q.options !== undefined && (!Array.isArray(q.options)
          || !q.options.every((option) => typeof option === "string" && option.trim()))) return false;
      for (const key of ["id", "placeholder", "code"] as const) {
        if (q[key] !== undefined && typeof q[key] !== "string") return false;
      }
      for (const key of ["optional", "other"] as const) {
        if (q[key] !== undefined && typeof q[key] !== "boolean") return false;
      }
      return true;
    });
    return valid ? p : null;
  } catch {
    return null;
  }
}

/** Короткий стабильный ключ карточки: djb2 по нормализованному JSON вопросов.
 *  Одинаковые наборы вопросов в разных заметках считаются разными карточками
 *  только если различаются вопросы — дубль одного блока в чате отвечает
 *  синхронно, что и нужно (одно уточнение = один ответ). */
export function clarifyKey(json: string): string {
  const s = (json || "").replace(/\s+/g, " ").trim();
  let h = 5381;
  for (let i = 0; i < s.length; i++) h = ((h << 5) + h + s.charCodeAt(i)) | 0;
  return (h >>> 0).toString(36);
}

const LS_KEY = "assistant-clarify-answers";

/** Сохранённый ответ карточки: текст заметки + выборы для редактирования.
 *  answers/otherText могут отсутствовать у ответов старого формата. */
export type SavedAnswer = {
  text: string;
  answers?: Record<number, string | string[]>;
  otherText?: Record<number, string>;
};

/** Карта отвеченных карточек из localStorage (без неё — пусто). Ответы
 *  старого формата (просто строка текста) нормализуются — редактировать
 *  их можно, но прежние выборы не восстановятся. */
function readAnswered(): Record<string, SavedAnswer> {
  try {
    const raw = JSON.parse(localStorage.getItem(LS_KEY) || "{}") as
      Record<string, string | SavedAnswer>;
    const map: Record<string, SavedAnswer> = {};
    for (const [k, v] of Object.entries(raw)) {
      map[k] = typeof v === "string" ? { text: v } : v;
    }
    return map;
  } catch {
    return {};
  }
}

function writeAnswered(map: Record<string, SavedAnswer>): void {
  try {
    localStorage.setItem(LS_KEY, JSON.stringify(map));
  } catch {
    /* приватный режим/переполнение — отвеченность не переживёт перезагрузку */
  }
}

/** Текст ответа-заметки: нумерованный список «вопрос — ответ», читается
 *  агентом в «## Уточнения» без дополнительных структур. Маркер OTHER
 *  подменяется на свободный ввод владельца (или «Другое», если пусто).
 *  edited — повторная отправка после правки: к заголовку добавляется
 *  «(исправлено)», чтобы агент видел, что это обновление прежних ответов. */
export function composeAnswerText(
  payload: ClarifyPayload,
  answers: Record<number, string | string[]>,
  otherText?: Record<number, string>,
  edited?: boolean,
): string {
  const other = (i: number): string => (otherText?.[i] ?? "").trim() || "Другое";
  const base = payload.title?.trim() || "Ответы на уточнения:";
  const title = edited
    ? base.replace(/:\s*$/, "") + " (исправлено):"
    : base;
  const lines = [title];
  payload.questions.forEach((q, i) => {
    const a = answers[i];
    const val = Array.isArray(a)
      ? a.map((x) => (x === OTHER ? other(i) : x)).join("; ")
      : typeof a === "string" && a === OTHER
        ? other(i)
        : typeof a === "string" && a.trim()
          ? a.trim()
          : "—";
    lines.push(`${i + 1}. ${q.text} — ${val}`);
  });
  return lines.join("\n");
}

/** Тексты заметок чата задачи (по времени, как в ленте) — серверный источник
 *  истины для отвеченности карточки (T961, уточнение владельца 14.11):
 *  ответ уходит заметкой «Ответы на уточнения: …», и карточка в ЛЮБОМ
 *  браузере/устройстве видит себя отвеченной, не полагаясь на localStorage
 *  (тот привязан к origin: ответ с другого устройства/браузера или с адреса
 *  localhost вместо IP — и кнопки «Редактировать» не было). Провайдер
 *  ставит TaskDetailPanel вокруг ленты чата; вне чата (null) карточка
 *  работает по localStorage, как раньше. */
export const AnswerNotesContext = createContext<string[] | null>(null);
export const ClarifyRoundContext = createContext<{ json: string; id: string } | null>(null);

export function noteInfo(note: string) {
  let text = note.replace(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}:\s*/, "")
    .replace(/\s+\(изменено \d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\)$/, "")
    .replace(/\s*⏎\s*/g, "\n").replace(/\r\n/g, "\n").trim();
  const agent = text.startsWith("[агент]");
  const owner = !agent && !text.includes("[registry:") && !text.startsWith("[rework]");
  const marker = /^\[(статус|обсуждение|отмена|объём|решение)\](?:\s|$)/.exec(text);
  if (owner && marker) text = text.slice(marker[0].length).trim();
  return { text, agent, owner, kind: marker?.[1] };
}

function answerTitle(text: string): string {
  return text.trim().replace(/\s+\(исправлено\):?$/, "").replace(/:$/, "").trim();
}

function payloadSignature(payload: ClarifyPayload): string {
  const stable = (value: unknown): unknown => {
    if (Array.isArray(value)) return value.map(stable);
    if (value && typeof value === "object") return Object.fromEntries(
      Object.entries(value).sort(([a], [b]) => a.localeCompare(b)).map(([key, item]) => [key, stable(item)]));
    return value;
  };
  return JSON.stringify(stable(payload));
}

function clarifyBlocks(text: string): string[] {
  let lines: string[] | null = null;
  let language = "";
  const blocks: string[] = [];
  for (const raw of text.split("\n")) {
    if (lines === null) {
      const line = raw.replace(/^\[[^\]\n]{1,24}\]\s+(?=```)/, "");
      if (line.startsWith("```")) {
        language = line.slice(3).trim();
        lines = [];
      }
    } else if (raw.startsWith("```")) {
      if (language === "clarify" && /^`{3,}[ \t]*$/.test(raw)) blocks.push(lines.join("\n").trim());
      lines = null;
    } else lines.push(raw);
  }
  return blocks;
}

/** Заметка-ответ этой карточки: содержит строки «N. <вопрос> — <ответ>» для
 *  каждого вопроса (их собирает composeAnswerText). */
export function isAnswerNote(note: string, payload: ClarifyPayload): boolean {
  if (!note) return false;
  // Заголовок карточки — первая строка заметки-ответа (composeAnswerText).
  // Одинаковые вопросы («Как поступаем?») встречаются в разных карточках
  // (oms-audit-flow): без сверки заголовков новая карточка наследует старый
  // ответ и рендерится «Ответ отправлен» — владелец не видит опций и кнопки
  // (T1092, уточнение владельца 17.11, скрин из T788 13:02). Карточки
  // с разными заголовками — разные уточнения; «(исправлено)» содержит
  // исходный заголовок, поэтому match по подстроке его покрывает.
  const info = noteInfo(note);
  if (!info.owner || ["статус", "обсуждение", "отмена"].includes(info.kind || "")) return false;
  const title = answerTitle(payload.title || "");
  if (title && answerTitle(info.text.split("\n", 1)[0]) !== title) return false;
  return payload.questions.every((q, i) => info.text.includes(`${i + 1}. ${q.text} — `));
}

/** Последняя (свежайшая) заметка-ответ этой карточки; notes — хронологические. */
export function pickLatestAnswerNote(
  notes: string[],
  payload: ClarifyPayload,
): string | null {
  for (let i = notes.length - 1; i >= 0; i--) {
    if (isAnswerNote(notes[i], payload)) return notes[i];
  }
  return null;
}

/** Пинг/отчёт не отвечают на вопрос; новое поручение заменяет старую развилку. */
export function findPendingClarifyState(notes: string[]): TaskPendingClarify | null {
  const owners = notes.map((note, index) => ({ note, index })).filter(({ note }) => noteInfo(note).owner);
  const latest = new Map<string, { note_index: number; key: string }>();
  const cards = new Map<number, Array<TaskPendingClarify & { payload: ClarifyPayload }>>();
  notes.forEach((note, index) => {
    const info = noteInfo(note);
    if (!info.agent) return;
    const report = info.text.includes("[registry:final-answer]")
      || /^\[агент\]\s*(?:\[review\]\s*)?(?:✅\s*)?(?:\*\*)?Итоговый ответ/i.test(info.text);
    clarifyBlocks(info.text).forEach((raw, ordinal) => {
      const payload = parseClarifyPayload(raw);
      if (!payload) return;
      const signature = payloadSignature(payload);
      let origin = report ? latest.get(signature) : undefined;
      if (!origin) {
        origin = { note_index: index, key: `${index}:${ordinal}:${clarifyKey(note)}` };
        latest.set(signature, origin);
      }
      cards.set(index, [...(cards.get(index) ?? []), { ...origin, json: raw, payload }]);
    });
  });
  for (let i = notes.length - 1; i >= 0; i--) {
    const info = noteInfo(notes[i]);
    if (info.owner) {
      if (["статус", "обсуждение"].includes(info.kind || "") || /(?:^|\n)\d+\. .+ — /.test(info.text)) continue;
      return null;
    }
    const batch = cards.get(i) ?? [];
    for (let j = batch.length - 1; j >= 0; j--) {
      const card = batch[j];
      const later = owners.filter(({ index }) => index > card.note_index).map(({ note }) => note);
      if (pickLatestAnswerNote(later, card.payload)) continue;
      if (later.some((note) => {
        const owner = noteInfo(note);
        return !["статус", "обсуждение"].includes(owner.kind || "") && !/(?:^|\n)\d+\. .+ — /.test(owner.text);
      })) continue;
      return { json: card.json, key: card.key, note_index: card.note_index };
    }
  }
  return null;
}

export function findPendingClarify(notes: string[]): string | null {
  return findPendingClarifyState(notes)?.json ?? null;
}

/** Восстановить выборы из текста заметки-ответа (T961, уточнение 14.11):
 *  правка работает и в браузере, где ответ не отправлялся. Формат строки —
 *  «N. <вопрос> — <значение>» (composeAnswerText); multi разбирается по «;»,
 *  значение вне списка вариантов при other:true — это «Другое…». */
export function parseAnswerNote(
  note: string,
  payload: ClarifyPayload,
): { answers: Record<number, string | string[]>; otherText: Record<number, string> } {
  const answers: Record<number, string | string[]> = {};
  const otherText: Record<number, string> = {};
  const lines = noteInfo(note || "").text.split("\n");
  payload.questions.forEach((q, i) => {
    const prefix = `${i + 1}. ${q.text} — `;
    const at = lines.findIndex((l) => l.startsWith(prefix));
    if (at < 0) return;
    let rest = lines[at].slice(prefix.length);
    // продолжение многострочного ответа — до следующего нумерованного пункта
    for (let j = at + 1; j < lines.length; j++) {
      if (/^\d+\.\s/.test(lines[j])) break;
      rest += "\n" + lines[j];
    }
    rest = rest.trim();
    if (!rest || rest === "—") return;
    const type = q.type ?? "single";
    if (type === "multi") {
      answers[i] = rest.split(";").map((s) => s.trim()).filter(Boolean);
      return;
    }
    if ((q.options ?? []).includes(rest)) answers[i] = rest;
    else if (q.other) {
      answers[i] = OTHER;
      otherText[i] = rest;
    } else answers[i] = rest; // текстовый вопрос или ответ вне списка
  });
  return { answers, otherText };
}

function isAnswered(
  q: ClarifyQuestion,
  a: string | string[] | undefined,
): boolean {
  if (q.optional) return true;
  if (Array.isArray(a)) return a.length > 0;
  return Boolean(a && a.trim());
}

export default function ClarifyCard({ json, cardId }: { json: string; cardId?: string }): JSX.Element {
  const payload = useMemo(() => parseClarifyPayload(json), [json]);
  const round = useContext(ClarifyRoundContext);
  const activeRound = useMemo(() => {
    const active = round && parseClarifyPayload(round.json);
    return active && payload && payloadSignature(active) === payloadSignature(payload) ? round : null;
  }, [round, payload]);
  const cardKey = cardId || activeRound?.id || clarifyKey(json);
  const rid = useId();
  const [answers, setAnswers] = useState<Record<number, string | string[]>>({});
  const [otherText, setOtherText] = useState<Record<number, string>>({});
  const [sentText, setSentText] = useState<string | null>(null);
  const [editing, setEditing] = useState(false);
  // T1232: какой вопрос показывает своё окно с предлагаемым кодом (null — закрыто)
  const [codeQ, setCodeQ] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  // Серверная истина (T961): заметки чата от TaskDetailPanel — ответ виден
  // в любом браузере; localStorage остаётся фолбэком вне ленты чата.
  const noteTexts = useContext(AnswerNotesContext);
  const noteAnswer = useMemo(
    () => (noteTexts && payload && !activeRound ? pickLatestAnswerNote(noteTexts, payload) : null),
    [noteTexts, payload, activeRound],
  );

  // Отвеченность: из localStorage на монтировании + событие подтверждения
  // от TaskDetailPanel (после успешной отправки заметки).
  useEffect(() => {
    const saved = readAnswered()[cardKey];
    if (saved) setSentText(saved.text);
    const onDone = (e: Event) => {
      const d = (e as CustomEvent<{ cardKey?: string; text?: string }>).detail;
      if (d?.cardKey !== cardKey || !d.text) return;
      const map = readAnswered();
      map[cardKey] = {
        text: d.text,
        answers,
        otherText,
      };
      writeAnswered(map);
      setSentText(d.text);
      setEditing(false);
      setBusy(false);
    };
    const onFail = (e: Event) => {
      const d = (e as CustomEvent<{ cardKey?: string }>).detail;
      if (d?.cardKey !== cardKey) return;
      setBusy(false);
    };
    window.addEventListener("task:clarify-answered", onDone);
    window.addEventListener("task:clarify-answer-failed", onFail);
    return () => {
      window.removeEventListener("task:clarify-answered", onDone);
      window.removeEventListener("task:clarify-answer-failed", onFail);
    };
    // answers/otherText в зависимостях: onDone сохраняет последние выборы
  }, [cardKey, answers, otherText]);

  // Окно кода закрывается Esc (T1232)
  useEffect(() => {
    if (codeQ === null) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setCodeQ(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [codeQ]);

  if (!payload) {
    // Битый clarify-блок не должен прятать содержимое от владельца —
    // показываем исходник как код.
    return (
      <pre className="my-1 rounded-lg border border-edge bg-panel-2 p-3
        overflow-x-auto text-[0.8125rem] text-muted">
        <code>{json}</code>
      </pre>
    );
  }

  const allDone =
    payload.questions.every((q, i) => isAnswered(q, answers[i])) &&
    payload.questions.every((q, i) => {
      const a = answers[i];
      const otherPicked =
        a === OTHER || (Array.isArray(a) && a.includes(OTHER));
      return !otherPicked || Boolean((otherText[i] ?? "").trim());
    });
  const hasText = payload.questions.some((q) => (q.type ?? "single") === "text");

  // Код правки, разбитый по файлам (T1235): у правки из нескольких
  // файлов во всплывающем окне — отдельный блок на каждый файл.
  const codeSections = codeQ !== null && payload.questions[codeQ]?.code
    ? splitCodeByFile(payload.questions[codeQ].code)
    : [];

  /** Вернуться к редактированию уже отправленного ответа (T961): форма
   *  восстанавливает прежние выборы из localStorage (а после отправки в этой
   *  сессии — из текущего состояния). */
  const startEdit = () => {
    if (busy) return;
    if (noteAnswer) {
      // выборы из заметки-ответа чата — работает в любом браузере (T957)
      const parsed = parseAnswerNote(noteAnswer, payload);
      setAnswers(parsed.answers);
      setOtherText(parsed.otherText);
    } else {
      const saved = readAnswered()[cardKey];
      if (saved?.answers) setAnswers(saved.answers);
      if (saved?.otherText) setOtherText(saved.otherText);
    }
    setEditing(true);
  };

  const cancelEdit = () => {
    if (busy) return;
    setEditing(false);
  };

  const answered = noteAnswer ?? sentText;
  if (answered && !editing) {
    return (
      <div className="my-1 rounded-lg border border-ok/40 bg-ok/5 p-2.5 text-[0.8125rem]">
        <div className="text-ok font-medium mb-1">✓ Ответ отправлен</div>
        <div className="text-text whitespace-pre-wrap leading-snug">{answered}</div>
        <button
          type="button"
          onClick={startEdit}
          title="Изменить ответ и отправить повторно — задача вернётся в работу"
          className="mt-2 px-2.5 py-1 rounded-lg text-[0.75rem] text-accent-2
            border border-edge hover:bg-panel-2"
        >
          ✎ Редактировать
        </button>
      </div>
    );
  }

  const submitWith = (ans: Record<number, string | string[]>) => {
    if (busy) return;
    setBusy(true);
    setAnswers(ans);
    window.dispatchEvent(
      new CustomEvent("task:clarify-answer", {
        detail: {
          cardKey,
          text: composeAnswerText(payload, ans, otherText, editing),
        },
      }),
    );
    // подтверждение/отказ придут событием task:clarify-answered[-failed];
    // если панель задачи не смонтирована (чат открыт вне панели), кнопку
    // разблокирует таймаут — сообщение можно отправить повторно
    window.setTimeout(() => setBusy((b) => (readAnswered()[cardKey] ? b : false)), 10_000);
  };

  const submit = () => {
    if (!allDone || busy) return;
    submitWith(answers);
  };

  const skipAll = () => {
    if (busy) return;
    // «Пропустить все»: незаполненные (в т.ч. обязательные) уходят как «—»
    const ans = { ...answers };
    payload.questions.forEach((q, i) => {
      if (!isAnswered(q, ans[i])) ans[i] = "—";
    });
    submitWith(ans);
  };

  return (
    <div className="my-1 rounded-lg border border-accent/40 bg-panel-2/50 p-2.5 space-y-2">
      <div className="text-[0.8125rem] font-medium text-accent-2">
        ❔ {payload.title?.trim() || "Нужны уточнения"}
      </div>
      {payload.questions.map((q, i) => {
        const type = q.type ?? "single";
        const a = answers[i];
        const showOther = q.other === true && (type === "single" || type === "multi");
        const otherPicked =
          a === OTHER || (Array.isArray(a) && a.includes(OTHER));
        return (
          <div key={q.id ?? i} className="rounded-md border border-edge bg-surface/60 p-2">
            <div className="text-[0.8125rem] leading-snug mb-1.5">
              {i + 1}. <QuestionText text={q.text} />
              {q.optional && <span className="text-muted"> (необязательно)</span>}
            </div>
            {q.code && (
              <button
                type="button"
                onClick={() => setCodeQ(i)}
                title="Показать предлагаемый код правки во всплывающем окне"
                className="mb-1.5 inline-flex items-center gap-1 px-2 py-0.5 rounded-md
                  text-[0.75rem] text-accent-2 border border-edge bg-panel
                  hover:bg-panel-2"
              >
                ‹/› Показать предлагаемый код
              </button>
            )}
            {(type === "single" || type === "multi") && ((q.options ?? []).length > 0 || showOther) ? (
              <div className="space-y-1">
                {(q.options ?? []).map((opt, j) => {
                  const checked =
                    type === "multi"
                      ? Array.isArray(a) && a.includes(opt)
                      : a === opt;
                  return (
                    <label
                      key={j}
                      className="flex items-start gap-2 text-[0.8125rem] cursor-pointer
                        rounded px-1 py-0.5 hover:bg-accent/10"
                    >
                      <input
                        type={type === "multi" ? "checkbox" : "radio"}
                        name={`${rid}-q${i}`}
                        checked={checked}
                        onChange={() => {
                          setAnswers((prev) => {
                            if (type === "multi") {
                              const cur = Array.isArray(prev[i]) ? [...(prev[i] as string[])] : [];
                              const idx = cur.indexOf(opt);
                              if (idx >= 0) cur.splice(idx, 1);
                              else cur.push(opt);
                              return { ...prev, [i]: cur };
                            }
                            return { ...prev, [i]: opt };
                          });
                        }}
                        className="mt-0.5 w-4 h-4 shrink-0 accent-accent"
                      />
                      <span className="min-w-0 break-words"><QuestionText text={opt} /></span>
                    </label>
                  );
                })}
                {showOther && (
                  <>
                    <label
                      className="flex items-start gap-2 text-[0.8125rem] cursor-pointer
                        rounded px-1 py-0.5 hover:bg-accent/10"
                    >
                      <input
                        type={type === "multi" ? "checkbox" : "radio"}
                        name={`${rid}-q${i}`}
                        checked={otherPicked}
                        onChange={() => {
                          setAnswers((prev) => {
                            if (type === "multi") {
                              const cur = Array.isArray(prev[i]) ? [...(prev[i] as string[])] : [];
                              const idx = cur.indexOf(OTHER);
                              if (idx >= 0) cur.splice(idx, 1);
                              else cur.push(OTHER);
                              return { ...prev, [i]: cur };
                            }
                            return { ...prev, [i]: OTHER };
                          });
                        }}
                        className="mt-0.5 w-4 h-4 shrink-0 accent-accent"
                      />
                      <span className="min-w-0 break-words">Другое…</span>
                    </label>
                    {otherPicked && (
                      <input
                        type="text"
                        value={otherText[i] ?? ""}
                        placeholder="Ваш вариант…"
                        onChange={(e) =>
                          setOtherText((prev) => ({ ...prev, [i]: e.target.value }))
                        }
                        className="w-full rounded-md border border-edge bg-panel
                          px-2 py-1 text-[0.8125rem] outline-none focus:border-accent
                          placeholder:text-muted"
                      />
                    )}
                  </>
                )}
              </div>
            ) : (
              <textarea
                value={typeof a === "string" ? a : ""}
                placeholder={q.placeholder || "Ваш ответ…"}
                onChange={(e) => setAnswers((prev) => ({ ...prev, [i]: e.target.value }))}
                rows={2}
                className="w-full resize-y rounded-md border border-edge bg-panel
                  px-2 py-1 text-[0.8125rem] outline-none focus:border-accent
                  placeholder:text-muted"
              />
            )}
          </div>
        );
      })}
      <div className="flex items-center gap-2">
        <button
          type="button"
          onClick={submit}
          disabled={!allDone || busy}
          title={allDone
            ? editing
              ? "Отправить исправленные ответы агенту"
              : "Отправить ответы агенту"
            : "Ответьте на все обязательные вопросы"}
          className="px-3 py-1.5 rounded-lg text-[0.8125rem] font-medium bg-accent
            text-white hover:bg-accent-2 disabled:opacity-40
            disabled:cursor-not-allowed"
        >
          {busy ? "отправляется…" : editing ? "Отправить исправление" : "Ответить"}
        </button>
        {!allDone && !busy && (
          <button
            type="button"
            onClick={skipAll}
            title="Отправить без ответов на незаполненные вопросы (в ответе будет «—»)"
            className="px-2.5 py-1.5 rounded-lg text-[0.8125rem] text-muted
              border border-edge hover:bg-panel-2 disabled:opacity-40
              disabled:cursor-not-allowed"
          >
            Пропустить все
          </button>
        )}
        {editing && answered && !busy && (
          <button
            type="button"
            onClick={cancelEdit}
            title="Вернуться к отправленному ответу без изменений"
            className="px-2.5 py-1.5 rounded-lg text-[0.8125rem] text-muted
              border border-edge hover:bg-panel-2"
          >
            Отмена
          </button>
        )}
        {!allDone && !hasText && (
          <span className="text-[0.75rem] text-muted">отметьте варианты — ответы уйдут агенту одной заметкой</span>
        )}
      </div>
      {codeQ !== null && payload.questions[codeQ] && payload.questions[codeQ].code && (
        <div
          className="fixed inset-0 z-[60] flex items-center justify-center bg-black/60 p-4"
          onClick={() => setCodeQ(null)}
        >
          <div
            role="dialog"
            aria-modal="true"
            aria-label="Предлагаемый код"
            className="w-full max-w-[min(95vw,100rem)] max-h-[85vh] flex flex-col rounded-2xl border
              border-edge bg-surface shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-start justify-between gap-2 px-4 py-2.5 border-b border-edge">
              <div className="min-w-0 text-[0.8125rem] font-medium text-text leading-snug">
                {codeQ + 1}. {payload.questions[codeQ].text}
              </div>
              <button
                type="button"
                onClick={() => setCodeQ(null)}
                title="Закрыть (Esc)"
                className="shrink-0 px-2 py-1 rounded-lg text-muted border border-edge
                  hover:bg-panel-2 text-sm"
              >
                ✕
              </button>
            </div>
            <div className="flex-1 min-h-0 overflow-auto px-4 py-3 bg-panel-2/40">
              {codeSections.map((sec, i) => {
                const secLang = sec.lang ?? guessLang(sec.code);
                const gap = i > 0 ? "mt-2" : undefined;
                return (
                  <div key={sec.title ?? i} className={gap}>
                    <CodeBlock lang={secLang} code={sec.code} title={sec.title} />
                  </div>
                );
              })}
            </div>
            <div className="flex justify-end px-4 py-2 border-t border-edge">
              <button
                type="button"
                onClick={() => setCodeQ(null)}
                className="px-3 py-1.5 rounded-lg text-[0.8125rem] font-medium bg-accent
                  text-white hover:bg-accent-2"
              >
                Закрыть и ответить
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
