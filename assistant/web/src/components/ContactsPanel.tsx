/** Контакты (Relationship Context, промпт 11/30, T1509): поиск контактов и
 * компактная карточка — «Обязательства», «Последние темы», «Открытые
 * вопросы», факты со ссылками на задачи-источники; кнопка «Этот контакт
 * объединён ошибочно» (split). Только факты с источниками, без выводов
 * о личности. */
import { useCallback, useEffect, useState } from "react";
import {
  Contact,
  ContactContextCard,
  createContact,
  getContactContext,
  listContacts,
  splitContact,
} from "../api";
import { fmtMskShort } from "../utils";

const AVAILABILITY_LABEL: Record<string, string> = {
  ok: "",
  stale: "устарел",
  unavailable: "источник удалён",
};

function TaskEntryList({
  items,
  empty,
}: {
  items: ContactTaskEntryList[];
  empty: string;
}) {
  if (!items.length) return <p className="text-sm text-muted">{empty}</p>;
  return (
    <ul className="space-y-1">
      {items.map((t) => (
        <li key={t.task_id} className="text-sm">
          <a
            href="#"
            className="text-link hover:underline"
            onClick={(e) => {
              e.preventDefault();
              window.dispatchEvent(
                new CustomEvent("assistant:open-task", { detail: t.task_id }),
              );
            }}
          >
            {t.title}
          </a>
          <span className="ml-1 text-xs text-muted">
            {t.status} · {fmtMskShort(t.updated)}
          </span>
        </li>
      ))}
    </ul>
  );
}
type ContactTaskEntryList = {
  task_id: string;
  title: string;
  status: string;
  updated: string;
};

function ContactCard({
  contact,
  onCloseCard,
  onSplit,
}: {
  contact: Contact;
  onCloseCard: () => void;
  onSplit: (msg: string, ok: boolean) => void;
}) {
  const [card, setCard] = useState<ContactContextCard | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      setCard(await getContactContext(contact.id));
    } catch (e) {
      setError(
        "Не удалось загрузить карточку: " +
          (e instanceof Error ? e.message : String(e)),
      );
    } finally {
      setLoading(false);
    }
  }, [contact.id]);

  useEffect(() => {
    void reload();
  }, [reload]);

  const split = async () => {
    const idents = contact.identifiers.slice(1).length
      ? contact.identifiers.slice(1)
      : contact.identifiers;
    const input = window.prompt(
      "Какие идентификаторы выделить в отдельный контакт? (через запятую)",
      idents.join(", "),
    );
    if (!input) return;
    try {
      await splitContact(
        contact.id,
        input.split(",").map((s) => s.trim()).filter(Boolean),
      );
      onSplit("Контакт разделён: идентификаторы ушли в новый контакт", true);
      onCloseCard();
    } catch (e) {
      onSplit(
        "Разделение не удалось: " +
          (e instanceof Error ? e.message : String(e)),
        false,
      );
    }
  };

  if (loading) return <div role="status" className="p-2 text-sm text-muted">Загружаю карточку…</div>;
  if (error) return <div role="alert" className="p-2 text-sm text-danger">{error}</div>;
  if (!card) return null;

  return (
    <div className="rounded-lg border p-3" data-testid="contact-card">
      <div className="flex items-start justify-between gap-2">
        <div>
          <h3 className="text-base font-semibold">{card.contact.display_name}</h3>
          <p className="text-xs text-muted">
            {card.contact.scope} · {card.contact.identifiers.join(", ")}
          </p>
        </div>
        <div className="flex gap-1">
          <button
            type="button"
            className="rounded border px-2 py-1 text-xs hover:bg-muted"
            onClick={split}
            title="Разделить ошибочно объединённые идентификаторы"
          >
            Этот контакт объединён ошибочно
          </button>
          <button
            type="button"
            className="rounded border px-2 py-1 text-xs hover:bg-muted"
            onClick={onCloseCard}
            aria-label="Закрыть карточку"
          >
            ✕
          </button>
        </div>
      </div>

      <h4 className="mt-3 text-sm font-semibold">Обязательства</h4>
      <TaskEntryList items={card.commitments} empty="Открытых обязательств нет" />

      <h4 className="mt-3 text-sm font-semibold">Последние темы</h4>
      <TaskEntryList items={card.topics} empty="Недавних тем нет" />

      <h4 className="mt-3 text-sm font-semibold">Открытые вопросы</h4>
      <TaskEntryList items={card.questions} empty="Открытых вопросов нет" />

      <h4 className="mt-3 text-sm font-semibold">Подтверждённые факты</h4>
      {!card.facts.length ? (
        <p className="text-sm text-muted">Фактов с источниками нет</p>
      ) : (
        <ul className="space-y-1">
          {card.facts.map((f) => (
            <li key={f.fact_id} className="text-sm">
              {f.text}{" "}
              <a
                href="#"
                className="text-link text-xs hover:underline"
                onClick={(e) => {
                  e.preventDefault();
                  window.dispatchEvent(
                    new CustomEvent("assistant:open-task", {
                      detail: f.source_ref.slice(5),
                    }),
                  );
                }}
              >
                источник
              </a>
              {f.availability && f.availability !== "ok" && (
                <span className="ml-1 text-xs text-warn">
                  {AVAILABILITY_LABEL[f.availability]}
                </span>
              )}
              <span className="ml-1 text-xs text-muted">
                {fmtMskShort(f.observed_at)}
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export default function ContactsPanel({ onClose }: { onClose: () => void }) {
  const [q, setQ] = useState("");
  const [scope, setScope] = useState("");
  const [entries, setEntries] = useState<Contact[]>([]);
  const [enabled, setEnabled] = useState(true);
  const [selected, setSelected] = useState<Contact | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [name, setName] = useState("");
  const [idents, setIdents] = useState("");
  const [creating, setCreating] = useState(false);

  const reload = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const r = await listContacts(q, scope);
      setEntries(r.entries);
      setEnabled(r.enabled);
    } catch (e) {
      setError(
        "Не удалось загрузить контакты: " +
          (e instanceof Error ? e.message : String(e)),
      );
    } finally {
      setLoading(false);
    }
  }, [q, scope]);

  useEffect(() => {
    const t = setTimeout(() => void reload(), 250);
    return () => clearTimeout(t);
  }, [reload]);

  const create = async () => {
    const list = idents.split(",").map((s) => s.trim()).filter(Boolean);
    setCreating(true);
    setNotice("");
    try {
      const r = await createContact({ display_name: name, identifiers: list });
      setName("");
      setIdents("");
      setNotice(`Контакт ${r.contact.display_name} создан`);
      void reload();
    } catch (e) {
      setError(
        "Создание не удалось: " +
          (e instanceof Error ? e.message : String(e)),
      );
    } finally {
      setCreating(false);
    }
  };

  return (
    <div className="flex h-full flex-col overflow-auto p-4" data-testid="contacts-panel">
      <div className="mb-3 flex items-center justify-between gap-2">
        <h2 className="text-lg font-semibold">Контакты</h2>
        <button
          type="button"
          className="rounded border px-2 py-1 text-sm hover:bg-muted"
          onClick={onClose}
          aria-label="Закрыть контакты"
        >
          ✕ Закрыть
        </button>
      </div>

      {notice && (
        <div role="status" className="mb-2 rounded bg-ok/10 p-2 text-sm">
          {notice}
        </div>
      )}
      {error && (
        <div role="alert" className="mb-2 rounded bg-danger/10 p-2 text-sm">
          {error}
        </div>
      )}

      <div className="mb-3 flex gap-2">
        <input
          type="search"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Поиск по имени или email…"
          aria-label="Поиск контактов"
          className="flex-1 rounded border px-2 py-1 text-sm"
        />
        <select
          value={scope}
          onChange={(e) => setScope(e.target.value)}
          aria-label="Фильтр по области"
          className="rounded border px-2 py-1 text-sm"
        >
          <option value="">Все области</option>
          <option value="personal">Личные</option>
          <option value="project">Проектные</option>
          <option value="global">Общие</option>
        </select>
      </div>

      <details className="mb-3 rounded border p-2 text-sm">
        <summary className="cursor-pointer">Новый контакт</summary>
        <div className="mt-2 flex flex-col gap-2">
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Имя (не уникальный ключ)"
            aria-label="Имя контакта"
            className="rounded border px-2 py-1 text-sm"
          />
          <input
            value={idents}
            onChange={(e) => setIdents(e.target.value)}
            placeholder="email:a@b.ru, handle:nick (через запятую)"
            aria-label="Идентификаторы контакта"
            className="rounded border px-2 py-1 text-sm"
          />
          <button
            type="button"
            disabled={creating || !name.trim() || !idents.trim()}
            onClick={() => void create()}
            className="self-start rounded border px-2 py-1 text-sm disabled:opacity-50"
          >
            Создать
          </button>
        </div>
      </details>

      {loading ? (
        <div role="status" className="p-2 text-sm text-muted">Загружаю…</div>
      ) : !enabled ? (
        <div className="p-2 text-sm text-muted">Контакты выключены настройкой</div>
      ) : !entries.length ? (
        <div className="p-2 text-sm text-muted">
          Контактов нет — создайте первый выше
        </div>
      ) : (
        <ul className="mb-3 space-y-1">
          {entries.map((c) => (
            <li key={c.id}>
              <button
                type="button"
                className="w-full rounded px-2 py-1 text-left text-sm hover:bg-muted"
                onClick={() => setSelected(c)}
              >
                {c.display_name}
                <span className="ml-1 text-xs text-muted">
                  {c.identifiers[0]} · {c.scope}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}

      {selected && (
        <ContactCard
          contact={selected}
          onCloseCard={() => setSelected(null)}
          onSplit={(msg, ok) => {
            setNotice(ok ? msg : "");
            if (!ok) setError(msg);
          }}
        />
      )}
    </div>
  );
}
