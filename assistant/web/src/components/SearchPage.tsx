import { useEffect, useRef, useState } from "react";
import { readContext, searchContext } from "../api";
import Markdown from "./Markdown";
import Page from "./ui/Page";
import { cleanMd, hl, SEARCH_GROUPS } from "./ContextSidebar";

/**
 * Поиск как полноценная страница (T407v4, уточнение владельца: «сделать поиск
 * полноценной страницей, как в Google»). Большое поле по центру с автофокусом,
 * честные состояния (ищем / ошибка + повторить / пусто / нужно >=2 символов),
 * группировка результатов по типам, подсветка совпадений <mark> и предпросмотр
 * содержимого файлов-хитов прямо под найденной карточкой.
 */
export default function SearchPage({
  seed,
  onOpenTask,
  onClose,
}: {
  seed: string;
  /** Хит-задача: открыть просмотр задачи (страница закрывается). */
  onOpenTask: (id: string) => void;
  onClose: () => void;
}) {
  const [query, setQuery] = useState(seed);
  const [hits, setHits] = useState<Awaited<ReturnType<typeof searchContext>>>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [retry, setRetry] = useState(0);
  // Safari/IME: не трогаем value посреди композиции ввода (кириллица, T048)
  const composingRef = useRef(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const previewRead = useRef(0);
  // Раскрытый предпросмотр файла (T048): клик по хиту — аккордеон под карточкой
  const [preview, setPreview] = useState<{
    title: string;
    kind: string;
    path: string;
    content: string;
  } | null>(null);

  useEffect(() => {
    inputRef.current?.focus();
  }, []);

  useEffect(() => setQuery(seed), [seed]);
  useEffect(() => () => { previewRead.current += 1; }, []);

  // Дебаунс 250 мс: запрос уходит после паузы в наборе, а не на каждый символ
  useEffect(() => {
    const q = query.trim();
    previewRead.current += 1;
    let active = true;
    const controller = new AbortController();
    setPreview(null);
    setHits([]);
    setError(null);
    if (!q || q.length < 2) {
      setBusy(false);
      return;
    }
    setBusy(true);
    const t = window.setTimeout(() => {
      searchContext(q, 30, { signal: controller.signal })
        .then((r) => {
          if (!active) return;
          setHits(r);
          setError(null);
        })
        .catch((e) => {
          if (!active) return;
          setHits([]);
          setError(String((e as Error)?.message || e).slice(0, 120));
        })
        .finally(() => { if (active) setBusy(false); });
    }, 250);
    return () => {
      active = false;
      controller.abort();
      window.clearTimeout(t);
    };
  }, [query, retry]);

  const q = query.trim();

  return (
    <Page
      icon="🔎"
      title="Поиск"
      subtitle="Задачи, скилы, знания, дайджесты и файлы — на одной странице"
      onClose={onClose}
    >
      <div className="mx-auto w-full max-w-3xl px-4 py-8 sm:py-12">
        {/* Большое поле, как в Google: крупный ввод, автофокус, очистка */}
        <div className="relative">
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => {
              if (composingRef.current) return;
              setQuery(e.target.value);
            }}
            onCompositionStart={() => {
              composingRef.current = true;
            }}
            onCompositionEnd={(e) => {
              composingRef.current = false;
              setQuery((e.target as HTMLInputElement).value);
            }}
            onKeyDown={(e) => {
              // Esc: сначала очищает запрос, на пустом — закрывает страницу
              if (e.key === "Escape") {
                if (query) setQuery("");
                else onClose();
              }
            }}
            placeholder="Найти задачу, знание, скил или файл…"
            aria-label="Поиск по задачам, результатам, контексту и знаниям"
            className="w-full rounded-2xl border border-edge bg-surface px-5 py-3.5 pr-12 text-base shadow-pop placeholder:text-muted/70 focus:border-accent sm:text-lg"
          />
          {query && (
            <button
              onClick={() => {
                setQuery("");
                inputRef.current?.focus();
              }}
              title="Очистить"
              aria-label="Очистить поиск"
              className="absolute right-4 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded-full border border-edge bg-surface text-xs leading-none text-muted hover:border-accent-2/60 hover:text-text"
            >
              ✕
            </button>
          )}
        </div>
        <div className="mt-2 text-[0.75rem] text-muted">
          «редиз» найдёт «редизайн» — префиксы и опечатки работают; клик по задаче
          открывает её, по файлу — содержимое под карточкой
        </div>

        {/* Честные состояния */}
        {busy && <div className="mt-6 text-sm text-muted">⏳ ищем…</div>}
        {error && (
          <div className="mt-6 flex items-center gap-3 rounded-xl border border-rose-500/40 bg-rose-500/10 p-3 text-sm text-bad">
            <span className="min-w-0 flex-1 truncate">✖ поиск не сработал: {error}</span>
            <button
              onClick={() => setRetry((n) => n + 1)}
              className="shrink-0 rounded-lg border border-rose-500/40 px-2 py-1 text-bad hover:bg-rose-500/10"
            >
              повторить
            </button>
          </div>
        )}
        {!busy && !error && q.length > 0 && q.length < 2 && (
          <div className="mt-6 text-sm text-muted">— нужно не меньше 2 символов —</div>
        )}
        {!busy && !error && q.length >= 2 && hits.length === 0 && (
          <div className="mt-6 rounded-xl border border-edge bg-panel-2/50 p-6 text-center">
            <div className="mb-1 text-2xl" aria-hidden="true">🧭</div>
            <div className="text-sm text-text">Ничего не нашлось</div>
            <div className="mt-1 text-xs text-muted">
              Поиск идёт по задачам, скилам, знаниям, дайджестам и файлам.
              Попробуйте короче или другими словами.
            </div>
          </div>
        )}
        {q.length === 0 && (
          <div className="mt-10 text-center text-sm text-muted">
            Начните набирать — результаты появятся здесь. Поиск смотрит в задачи,
            скилы, знания, дайджесты и файлы ассистента.
          </div>
        )}
        {q.length >= 2 && hits.length > 0 && (
          <div className="mt-4 text-xs text-muted">
            Найдено: <span className="font-semibold text-text">{hits.length}</span>
          </div>
        )}

        {/* Группы результатов: задачи, скилы, знания, контекст, файлы */}
        {hits.length > 0 &&
          SEARCH_GROUPS.map(([kind, label]) => {
            const group = hits.filter((h) => h.kind === kind);
            if (group.length === 0) return null;
            return (
              <section key={kind} className="mt-6">
                <h2 className="mb-2 text-xs uppercase tracking-wider text-muted">{label}</h2>
                <div className="space-y-1.5">
                  {group.map((hit) => {
                    const open = preview?.path === hit.path;
                    return (
                      <div key={hit.path}>
                        <button
                          onClick={() => {
                            const readId = ++previewRead.current;
                            if (hit.kind === "task" && hit.task_id) {
                              onOpenTask(hit.task_id);
                              return;
                            }
                            if (open) {
                              setPreview(null);
                              return;
                            }
                            setPreview({
                              title: hit.title,
                              kind: hit.kind,
                              path: hit.path,
                              content: "⏳ читаю…",
                            });
                            readContext(hit.path)
                              .then((r) => {
                                if (previewRead.current !== readId) return;
                                setPreview((pv) =>
                                  pv && pv.path === hit.path
                                    ? { ...pv, content: r.content || "«нет содержимого»" }
                                    : pv,
                                );
                              })
                              .catch(() => {
                                if (previewRead.current !== readId) return;
                                setPreview((pv) =>
                                  pv && pv.path === hit.path
                                    ? { ...pv, content: hit.snippet || "не удалось прочитать" }
                                    : pv,
                                );
                              });
                          }}
                          title={
                            hit.kind === "task"
                              ? "Клик — открыть просмотр задачи"
                              : open
                                ? "Клик — свернуть содержимое"
                                : "Клик — показать содержимое"
                          }
                          className={
                            "block w-full rounded-xl border p-3 text-left transition-colors " +
                            (hit.kind === "task"
                              ? "border-sky-400/30 bg-sky-500/10 hover:border-sky-400/60"
                              : open
                                ? "border-accent bg-panel-2"
                                : "border-edge bg-surface/50 hover:border-accent-2/40")
                          }
                        >
                          <div className="truncate text-[0.9375rem]">
                            {hit.kind === "task"
                              ? "📋"
                              : hit.kind === "knowledge"
                                ? "🧠"
                                : hit.kind === "skill"
                                  ? "🧩"
                                  : "📄"}{" "}
                            {hl(hit.title, hit.matched)}
                          </div>
                          <div
                            className="overflow-hidden break-words text-xs text-muted"
                            style={{
                              display: "-webkit-box",
                              WebkitLineClamp: 2,
                              WebkitBoxOrient: "vertical",
                              maxHeight: "2.7em",
                              lineHeight: "1.35",
                              wordBreak: "break-word",
                            }}
                          >
                            {hl(cleanMd(hit.snippet) || hit.title, hit.matched)}
                          </div>
                          <div className="mt-0.5 truncate text-[0.75rem] text-muted/80">{hit.path}</div>
                        </button>
                        {open && (
                          <div className="mt-1 max-h-[60vh] overflow-auto rounded-xl border border-edge bg-surface/60 p-3 text-[0.8125rem] text-text">
                            <Markdown text={preview.content} />
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </section>
            );
          })}
      </div>
    </Page>
  );
}
