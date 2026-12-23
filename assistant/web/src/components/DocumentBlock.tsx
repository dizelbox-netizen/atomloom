/**
 * «Живой» документ (уточнение владельца 23.12: word/excel просматривать
 * не картинками, а как живой документ, как текстовые): блоки текста и
 * таблиц из /deck-роутов (server/office_deck.py, kind: "document")
 * рендерятся сплошной прокруткой — заголовки, абзацы, таблицы.
 */
import React from "react";

export type DocBlock =
  | { t: "h"; level: number; text: string }
  | { t: "p"; text: string }
  | { t: "table"; rows: string[][] };

export type DocData = {
  title: string;
  kind: "document";
  blocks: DocBlock[];
};

export function normalizeDoc(data: unknown): DocData | null {
  if (!data || typeof data !== "object") return null;
  const d = data as Record<string, unknown>;
  if (d.kind !== "document" || !Array.isArray(d.blocks)) return null;
  const title = typeof d.title === "string" ? d.title.trim() : "";
  const blocks: DocBlock[] = [];
  for (const b of d.blocks) {
    if (!b || typeof b !== "object") continue;
    const r = b as Record<string, unknown>;
    if (r.t === "h" && typeof r.text === "string") {
      const level = typeof r.level === "number" ? Math.min(6, Math.max(1, r.level)) : 2;
      blocks.push({ t: "h", level, text: r.text });
    } else if (r.t === "p" && typeof r.text === "string") {
      blocks.push({ t: "p", text: r.text });
    } else if (r.t === "table" && Array.isArray(r.rows)) {
      const rows = r.rows
        .filter((row): row is string[] => Array.isArray(row))
        .map((row) => row.map((c) => (typeof c === "string" ? c : "")));
      if (rows.length) blocks.push({ t: "table", rows });
    }
  }
  if (!title || !blocks.length) return null;
  return { title, kind: "document", blocks };
}

const HEADING_CLS: Record<number, string> = {
  1: "text-[1.6rem] font-semibold mt-6 mb-2",
  2: "text-[1.3rem] font-semibold mt-5 mb-2",
  3: "text-[1.1rem] font-semibold mt-4 mb-1.5",
  4: "text-[1rem] font-semibold mt-3 mb-1",
  5: "text-[0.95rem] font-semibold mt-3 mb-1",
  6: "text-[0.9rem] font-semibold mt-3 mb-1",
};

function DocBlockView({ block }: { block: DocBlock }): JSX.Element {
  if (block.t === "h") {
    return <h3 className={HEADING_CLS[block.level] || HEADING_CLS[2]}>{block.text}</h3>;
  }
  if (block.t === "table") {
    return (
      <div className="my-3 overflow-x-auto">
        <table className="w-full border-collapse text-[0.8125rem]">
          <tbody>
            {block.rows.map((row, i) => (
              <tr key={i} className={i === 0 ? "bg-neutral-100 font-medium" : ""}>
                {row.map((cell, j) => (
                  <td key={j} className="border border-neutral-300 px-2 py-1 align-top">
                    {cell || "\u00A0"}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    );
  }
  return <p className="my-2 leading-relaxed">{block.text}</p>;
}

/** Сплошной «лист» документа: белая страница с прокруткой, как живой документ. */
export default function DocumentView({ doc }: { doc: DocData }): JSX.Element {
  return (
    <div data-testid="document-view"
      className="mx-auto my-4 max-w-3xl flex-1 rounded-lg bg-white px-8 py-6
      text-neutral-900 shadow-xl">
      {doc.blocks.map((b, i) => <DocBlockView key={i} block={b} />)}
    </div>
  );
}
