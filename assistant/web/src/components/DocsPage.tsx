/**
 * Полноценная страница документации (T415): рендерит руководство
 * пользователя из web/public/docs/USER_GUIDE.md (в сборке —
 * статический файл /docs/USER_GUIDE.md, раздаётся сервером).
 * T415v2: рядом с текстом — липкое оглавление (заголовки h2), якоря
 * скроллят плавно (scrollToAnchor из Markdown).
 */
import { useEffect, useMemo, useState } from "react";
import Markdown, { slugify, scrollToAnchor } from "./Markdown";
import Page from "./ui/Page";

export default function DocsPage({ onClose }: { onClose: () => void }) {
  const [text, setText] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    fetch("/docs/USER_GUIDE.md")
      .then((r) =>
        r.ok ? r.text() : Promise.reject(new Error("HTTP " + r.status)),
      )
      .then((t) => {
        if (alive) setText(t);
      })
      .catch(() => {
        if (alive)
          setError(
            "Документация недоступна: файл /docs/USER_GUIDE.md не найден (нужна пересборка фронта).",
          );
      });
    return () => {
      alive = false;
    };
  }, []);

  // Оглавление: заголовки h2 (## N. Название) из текста документа.
  const toc = useMemo(() => {
    if (!text) return [];
    const out: { id: string; title: string }[] = [];
    const used = new Map<string, number>();
    for (const m of text.matchAll(/^##\s+(.+)$/gm)) {
      const title = m[1].trim();
      let id = slugify(title) || "section";
      const n = used.get(id) ?? 0;
      used.set(id, n + 1);
      if (n) id = id + "-" + n;
      out.push({ id, title });
    }
    return out;
  }, [text]);

  return (
    <Page
      title="Документация"
      icon="📖"
      subtitle="Руководство пользователя: задачи, скилы, workflow, исполнители, API"
      onClose={onClose}
    >
      {error ? <p className="p-6 text-sm text-muted">{error}</p> : null}
      {!error && text === null ? (
        <p className="p-6 text-sm text-muted">Загрузка…</p>
      ) : null}
      {text !== null && (
        <div className="mx-auto flex max-w-6xl gap-6 px-4 py-4 sm:px-6">
          {toc.length > 0 && (
            <nav className="hidden w-64 shrink-0 lg:block" aria-label="Оглавление">
              <div className="sticky top-4 max-h-[calc(100vh-2rem)] overflow-y-auto rounded-lg border border-edge bg-panel-2/40 p-3">
                <div className="mb-2 text-[0.75rem] uppercase tracking-wide text-muted">
                  Содержание
                </div>
                <ul className="space-y-0.5 text-[0.8125rem]">
                  {toc.map((t) => {
                    const href = "#" + t.id;
                    return (
                      <li key={t.id}>
                        <a
                          href={href}
                          onClick={(e) => scrollToAnchor(e, href)}
                          className="block rounded px-1.5 py-0.5 text-muted hover:bg-panel-2 hover:text-text"
                        >
                          {t.title}
                        </a>
                      </li>
                    );
                  })}
                </ul>
              </div>
            </nav>
          )}
          <div className="min-w-0 max-w-3xl flex-1">
            <Markdown text={text} />
          </div>
        </div>
      )}
    </Page>
  );
}
