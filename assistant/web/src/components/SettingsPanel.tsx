import { useEffect, useState } from "react";
import {
  getSettings, saveExec, saveLlm, saveMcp, saveNotify, saveRoles, testNotify, testLlm,
  addEmailAccount, checkEmailAccount, deleteEmailAccount, fetchEmailMessages,
  getEmailAccounts, patchEmailAccount, sendEmail,
} from "../api";
import type { EmailAccount, Settings } from "../api";

/** Блок «Почта» (T226): подключение ящиков (mail.ru / Gmail / свой IMAP+SMTP)
 *  с галочками «собирать почту» и «отправлять»; просмотр входящих и отправка. */
function EmailSection() {
  const [accs, setAccs] = useState<EmailAccount[] | null>(null);
  const [status, setStatus] = useState("");
  const [msgs, setMsgs] = useState<Record<string, { from: string; subject: string; date: string }[]>>({});
  const [form, setForm] = useState({ label: "", provider: "mailru", login: "", password: "",
    imap_host: "imap.mail.ru", smtp_host: "smtp.mail.ru", collect: true, send: false });
  const [compose, setCompose] = useState<{ acc: string; to: string; subject: string; body: string } | null>(null);
  const load = () => getEmailAccounts().then((r) => setAccs(r.accounts)).catch((e) => setStatus("ошибка: " + e));
  useEffect(() => { load(); }, []);
  const act = (p: Promise<unknown>, okText = "готово ✓") => {
    setStatus("…");
    p.then(() => { setStatus(okText); load(); })
      .catch((e) => setStatus("ошибка: " + e));
  };
  const preset = (prov: string) => {
    const map: Record<string, [string, string]> = {
      mailru: ["imap.mail.ru", "smtp.mail.ru"],
      gmail: ["imap.gmail.com", "smtp.gmail.com"],
      custom: ["", ""],
    };
    setForm((f) => ({ ...f, provider: prov, imap_host: map[prov][0], smtp_host: map[prov][1] }));
  };
  return (
    <section className="rounded-xl border border-edge bg-panel p-4 space-y-3">
      <h3 className="text-sm font-medium text-muted">✉ Почта (email-аккаунты)</h3>
      <div className="text-xs text-muted">
        Подключите ящики (mail.ru / Gmail — нужен «пароль приложения»: mail.ru → Безопасность →
        Пароли для внешних приложений; Gmail → 2FA + App Password). Галочками выберите,
        с каких ящиков собирать почту и с каких отправлять. Пароли не отображаются.
      </div>
      {!accs && <div className="text-xs text-muted">загрузка… (или секция появится после рестарта сервиса)</div>}
      {accs && accs.length === 0 && <div className="text-xs text-muted">аккаунтов пока нет — добавьте ниже</div>}
      {accs && accs.map((a) => (
        <div key={a.id} className="rounded-lg border border-edge p-3 space-y-2">
          <div className="flex items-center gap-2 flex-wrap">
            <span className="text-sm font-medium">{a.label}</span>
            <span className="text-[11px] px-1.5 py-0.5 rounded bg-edge text-muted">{a.provider}</span>
            <span className="text-[11px] text-muted">{a.login}</span>
            <label className="flex items-center gap-1 text-xs ml-2">
              <input type="checkbox" checked={a.collect}
                     onChange={(e) => act(patchEmailAccount(a.id, { collect: e.target.checked }), "сохранено ✓")} />
              собирать почту
            </label>
            <label className="flex items-center gap-1 text-xs">
              <input type="checkbox" checked={a.send}
                     onChange={(e) => act(patchEmailAccount(a.id, { send: e.target.checked }), "сохранено ✓")} />
              отправлять
            </label>
            <div className="ml-auto flex gap-1">
              <button onClick={() => act(checkEmailAccount(a.id).then((r) => {
                setStatus(r.ok ? "подключение ok ✓ (IMAP+SMTP)" : "ошибка: " + (r.errors || []).join("; "));
              }))}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel">проверить</button>
              <button onClick={() => fetchEmailMessages(a.id).then((r) => setMsgs((m) => ({
                ...m, [a.id]: r.messages.map((x) => ({ from: x.from_addr, subject: x.subject, date: x.date })) }))).catch((e) => setStatus("ошибка: " + e))}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel">письма</button>
              {a.send && <button onClick={() => setCompose({ acc: a.id, to: "", subject: "", body: "" })}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel">написать</button>}
              <button onClick={() => { if (confirm(`Удалить ${a.label}?`)) act(deleteEmailAccount(a.id), "удалено ✓"); }}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel">удалить</button>
            </div>
          </div>
          {msgs[a.id] && (
            <div className="text-[11px] text-muted space-y-0.5 border-t border-edge/60 pt-1">
              {msgs[a.id].map((x, i) => (
                <div key={i}>✉ {x.date} · {x.from} — {x.subject || "(без темы)"}</div>
              ))}
            </div>
          )}
          {compose && compose.acc === a.id && (
            <div className="space-y-1.5 border-t border-edge/60 pt-2">
              <input placeholder="кому (email)" value={compose.to}
                     onChange={(e) => setCompose({ ...compose, to: e.target.value })}
                     className="w-full px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm" />
              <input placeholder="тема" value={compose.subject}
                     onChange={(e) => setCompose({ ...compose, subject: e.target.value })}
                     className="w-full px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm" />
              <textarea placeholder="текст письма" rows={4} value={compose.body}
                        onChange={(e) => setCompose({ ...compose, body: e.target.value })}
                        className="w-full px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm" />
              <div className="flex gap-2">
                <button onClick={() => act(sendEmail(a.id, compose).then(() => setCompose(null)), "отправлено ✓")}
                        className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[12px] hover:bg-panel">отправить</button>
                <button onClick={() => setCompose(null)}
                        className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[12px] hover:bg-panel">отмена</button>
              </div>
            </div>
          )}
        </div>
      ))}
      <div className="rounded-lg border border-edge p-3 space-y-2">
        <div className="text-sm font-medium">Добавить ящик</div>
        <div className="flex flex-wrap gap-2 items-center">
          <select value={form.provider} onChange={(e) => preset(e.target.value)}
                  className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm">
            <option value="mailru">Mail.ru</option>
            <option value="gmail">Gmail</option>
            <option value="custom">Свой сервер</option>
          </select>
          <input placeholder="название (например «личный»)" value={form.label}
                 onChange={(e) => setForm({ ...form, label: e.target.value })}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
          <input placeholder="адрес (user@mail.ru)" value={form.login}
                 onChange={(e) => setForm({ ...form, login: e.target.value })}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
          <input type="password" placeholder="пароль приложения" value={form.password}
                 onChange={(e) => setForm({ ...form, password: e.target.value })}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
        </div>
        {form.provider === "custom" && (
          <div className="flex flex-wrap gap-2">
            <input placeholder="imap_host" value={form.imap_host}
                   onChange={(e) => setForm({ ...form, imap_host: e.target.value })}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
            <input placeholder="smtp_host" value={form.smtp_host}
                   onChange={(e) => setForm({ ...form, smtp_host: e.target.value })}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
          </div>
        )}
        <div className="flex gap-3 items-center">
          <label className="flex items-center gap-1 text-xs">
            <input type="checkbox" checked={form.collect}
                   onChange={(e) => setForm({ ...form, collect: e.target.checked })} /> собирать почту
          </label>
          <label className="flex items-center gap-1 text-xs">
            <input type="checkbox" checked={form.send}
                   onChange={(e) => setForm({ ...form, send: e.target.checked })} /> отправлять
          </label>
          <button onClick={() => {
              setStatus("добавление…");
              addEmailAccount(form).then(() => { setStatus("добавлено ✓"); setForm({ ...form, login: "", password: "" }); load(); })
                .catch((e) => setStatus("ошибка: " + e));
            }}
                  className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[12px] hover:bg-panel">добавить</button>
        </div>
      </div>
      {status && <div className="text-xs text-accent-2">{status}</div>}
    </section>
  );
}

/** Блок «Уведомления и управление» (T040): Telegram-бот + Email — уведомления
 *  о задачах и управление ассистентом командами (/list, /new, /note, /done). */
function NotifySection({ s, onSaved }: { s: Settings; onSaved: (s: Settings) => void }) {
  const n = s.notify;
  const [tok, setTok] = useState("");
  const [chatId, setChatId] = useState("");
  // Форма предзаполняется значениями с сервера (баг 24.10: инициализировалась
  // пустыми строками — владелец видел «ничего не заполнено», а повторное
  // «сохранить» пустой формы затирало сохранённые настройки пустыми паролями).
  const [em, setEm] = useState<any>(() => ({ imap_pass: "", smtp_pass: "", ...(n?.email as any) || {} }));
  useEffect(() => {
    setEm((p: any) => ({ imap_pass: p.imap_pass, smtp_pass: p.smtp_pass, ...((n?.email as any) || {}) }));
  }, [n?.email]);
  const [status, setStatus] = useState("");
  if (!n) {
    return (
      <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
        <h3 className="text-sm font-medium text-muted">Уведомления и управление (Telegram / Email)</h3>
        <div className="text-xs text-muted">Секция появится после рестарта сервиса (обновление бэкенда).</div>
      </section>
    );
  }
  const effChatId = chatId || n.telegram.chat_id;
  const saveEmail = () => {
    // Пустые пароли не отправляем: бэкенд трактует пустую строку как «очистить»,
    // а форма не показывает сохранённые пароли (has_pass) — повторное «сохранить»
    // иначе стирало бы пароль без ведома владельца.
    const { imap_pass, smtp_pass, has_pass, has_smtp_pass, ...rest } = em;
    const payload: any = { ...rest };
    if ((imap_pass || "").trim()) payload.imap_pass = imap_pass;
    if ((smtp_pass || "").trim()) payload.smtp_pass = smtp_pass;
    save({ email: payload });
  };
  const save = (payload: Parameters<typeof saveNotify>[0]) => {
    setStatus("сохранение…");
    saveNotify(payload)
      .then((upd) => { onSaved(upd); setStatus("сохранено ✓"); setTok(""); setEm((p: any) => ({ ...p, imap_pass: "", smtp_pass: "" })); })
      .catch((e) => setStatus("ошибка: " + e));
  };
  const test = (channel: "telegram" | "email") => {
    setStatus("отправка теста…");
    testNotify(channel)
      .then((r) => setStatus(r.ok ? "тест отправлен ✓" : "ошибка: " + (r.error || "?")))
      .catch((e) => setStatus("ошибка: " + e));
  };
  return (
    <section className="rounded-xl border border-edge bg-panel p-4 space-y-3">
      <h3 className="text-sm font-medium text-muted">Уведомления и управление (Telegram / Email)</h3>
      <div className="text-xs text-muted">
        Уведомления о новых задачах и завершениях + команды в ответ:
        <code className="ml-1">/list</code>, <code>/new &lt;текст&gt;</code>, <code>/note &lt;id&gt; &lt;текст&gt;</code>,
        {" "}<code>/done &lt;id&gt;</code>, <code>/open &lt;id&gt;</code>, <code>&quot;ID: текст&quot;</code>.
      </div>
      <div className="rounded-lg border border-edge p-3 space-y-2">
        <div className="flex items-center gap-2">
          <input type="checkbox" checked={n.telegram.enabled}
                 onChange={(e) => save({ telegram: { enabled: e.target.checked } })} />
          <span className="text-sm font-medium">Telegram-бот</span>
          <span className={"text-[11px] " + (n.telegram.has_token ? "text-accent-2" : "text-muted")}>
            {n.telegram.has_token ? "токен задан" : "токен не задан"}
          </span>
          <button onClick={() => test("telegram")}
                  className="ml-auto px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel">
            тест
          </button>
        </div>
        <div className="flex flex-wrap gap-2 items-center">
          <input type="password" placeholder="bot token (из @BotFather)" value={tok}
                 onChange={(e) => setTok(e.target.value)} className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm font-mono" />
          <input placeholder="chat_id" value={effChatId}
                 onChange={(e) => setChatId(e.target.value)} className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-40 min-w-0" />
          <button onClick={() => save({ telegram: { bot_token: tok || undefined, chat_id: chatId || undefined } })}
                  className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[12px] hover:bg-panel">
            сохранить
          </button>
        </div>
      </div>
      <div className="rounded-lg border border-edge p-3 space-y-2">
        <div className="flex items-center gap-2">
          <input type="checkbox" checked={n.email.enabled}
                 onChange={(e) => save({ email: { enabled: e.target.checked } })} />
          <span className="text-sm font-medium">Email (IMAP/SMTP)</span>
          <span className={"text-[11px] " + ((n.email.imap_host || n.email.imap_user) ? "text-accent-2" : "text-muted")}>
            {n.email.imap_host || n.email.imap_user
              ? `настроен: ${n.email.imap_user || n.email.imap_host}${n.email.has_pass ? "" : " · нет пароля"}`
              : "не настроен"}
          </span>
          <button onClick={() => test("email")}
                  className="ml-auto px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel">
            тест
          </button>
        </div>
        <div className="grid grid-cols-2 gap-2">
          {([["imap_host", "IMAP-сервер"], ["imap_port", "порт (993)"], ["imap_user", "логин"],
             ["imap_pass", "пароль приложения"], ["smtp_host", "SMTP-сервер"], ["smtp_port", "порт (587)"],
             ["smtp_user", "SMTP-логин"], ["smtp_pass", "SMTP-пароль"],
             ["poll_s", "опрос почты, сек (60)"]] as const).map(([k, ph]) => (
            <input key={k} placeholder={ph} value={(em as any)[k]}
                   onChange={(e) => setEm((p: any) => ({ ...p, [k]: e.target.value }))}
                   type={k.includes("pass") ? "password" : "text"}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm" />
          ))}
          <input placeholder="управление только с адресов (через запятую)" value={em.allow_from}
                 onChange={(e) => setEm((p: any) => ({ ...p, allow_from: e.target.value }))}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm col-span-2" />
          <input placeholder="Куда слать результат задачи (через пробел/запятую/точку с запятой)" value={(em as any).task_result_recipients || ""}
                 onChange={(e) => setEm((p: any) => ({ ...p, task_result_recipients: e.target.value }))}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm col-span-2" />
        </div>
        <button onClick={saveEmail}
                className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[12px] hover:bg-panel">
          сохранить email
        </button>
        <div className="text-[11px] text-muted">
          Новое письмо с адреса из списка → задача ассистенту; ответ приходит письмом.
          Для отправки результата задачи по галочке можно указать получателей «Куда слать результат задачи».
          Пароли хранятся в state/settings.json (chmod 600) и не отображаются.
        </div>
      </div>
      {status && <div className="text-xs text-accent-2">{status}</div>}
    </section>
  );
}

/** Блок «Мобильная версия» (T038): QR со ссылкой на сайт ассистента в
 *  локальной сети (с токеном моста — полный функционал с телефона).
 *  QR-картинка рендерит сам сервер (модуль qrcode, /api/mobile/qr.svg). */
function MobileQr() {
  const [info, setInfo] = useState<{ url: string | null; bind_all: boolean } | null>(null);
  const [qrUrl, setQrUrl] = useState<string | null>(null);
  useEffect(() => {
    fetch("/api/mobile/info").then((r) => r.json()).then(setInfo).catch(() => setInfo({ url: null, bind_all: false }));
    fetch("/api/mobile/qr").then((r) => (r.ok ? r.json() : null)).then((d) => setQrUrl(d?.url ?? null)).catch(() => {});
  }, []);
  if (!info) return <div className="text-xs text-muted">Загрузка…</div>;
  if (!info.bind_all) {
    return (
      <div className="text-xs text-muted">
        Сервер слушает только локальный интерфейс. Перезапустите сервис
        (<code>! bash scripts/fix-net.sh</code>) — после этого появится QR для телефона.
      </div>
    );
  }
  if (!info.url) {
    return <div className="text-xs text-muted">LAN-адрес не определён (нет сети?).</div>;
  }
  return (
    <div className="flex items-start gap-3">
      <img
        src="/api/mobile/qr.svg"
        alt="QR мобильной версии"
        className="w-28 h-28 rounded bg-white p-1 shrink-0"
      />
      <div className="text-xs text-muted space-y-1 min-w-0">
        <div>
          Отсканируйте камерой телефона — откроется сайт ассистента с полным
          функционалом (токен моста внутри ссылки).
        </div>
        <div className="break-all font-mono text-[11px] text-text/80">{qrUrl ?? info.url}</div>
        <div>Этап 1 — локальная сеть Wi-Fi. Доступ извне (через интернет) — следующий этап.</div>
      </div>
    </div>
  );
}

const PROVIDER_LABEL: Record<string, string> = {
  omniroute: "OmniRoute (локальный шлюз)",
  openai: "OpenAI",
  anthropic: "Anthropic",
  yandex: "GigaChat (Яндекс)",
  ollama: "Ollama (локальная)",
};

export default function SettingsPanel({ onClose }: { onClose: () => void }) {
  const [s, setS] = useState<Settings | null>(null);
  const [error, setError] = useState("");
  const [keys, setKeys] = useState<Record<string, string>>({});
  const [clientId, setClientId] = useState<Record<string, string>>({});
  const [clientSecret, setClientSecret] = useState<Record<string, string>>({});
  const [status, setStatus] = useState<Record<string, string>>({});
  // Множественный выбор ролей: roleSel[role] — выбранные провайдеры,
  // roleModel[role][provider] — модель каждого выбранного исполнителя.
  const [roleSel, setRoleSel] = useState<Record<string, string[]>>({});
  const [roleModel, setRoleModel] = useState<Record<string, Record<string, string>>>({});

  const load = () =>
    getSettings()
      .then((upd) => {
        setS(upd);
        // инициализируем мультиселект текущим набором ролей из объекта.
        const sel: Record<string, string[]> = { exec: [], adviser: [] };
        const models: Record<string, Record<string, string>> = { exec: {}, adviser: {} };
        (["exec", "adviser"] as const).forEach((role) => {
          const provs = upd.roles?.[role]?.providers ?? [];
          sel[role] = provs.map((p) => p.provider);
          provs.forEach((p) => {
            models[role][p.provider] = p.model;
          });
        });
        setRoleSel(sel);
        setRoleModel(models);
      })
      .catch((e) => setError(String(e)));

  useEffect(() => {
    load();
  }, []);

  const save = (provider: string, extra: Record<string, unknown> = {}) => {
    setStatus((p) => ({ ...p, [provider]: "сохранение…" }));
    // пустой ввод ключа = «не менять» (сервер умеет очищать, но UI его не зовёт вслепую)
    const payload: Record<string, unknown> = { provider, ...extra };
    const key = (keys[provider] ?? "").trim();
    if (key) payload.api_key = key;
    // GigaChat OAuth: пустой ввод = «не менять» (очистка — правкой settings.json)
    const cid = (clientId[provider] ?? "").trim();
    const csec = (clientSecret[provider] ?? "").trim();
    if (cid) payload.client_id = cid;
    if (csec) payload.client_secret = csec;
    saveLlm(payload as Parameters<typeof saveLlm>[0])
      .then((upd) => {
        setS(upd);
        setStatus((p) => ({ ...p, [provider]: "сохранено ✓" }));
      })
      .catch((e) => setStatus((p) => ({ ...p, [provider]: "ошибка: " + e })));
  };

  const test = (provider: string, model?: string) => {
    setStatus((p) => ({ ...p, [provider]: "проверка…" }));
    testLlm({ provider, model })
      .then((r) => setStatus((p) => ({
        ...p, [provider]: r.ok ? "подключено ✓" + (r.text ? " · " + r.text : "")
                                 : "ошибка: " + (r.error ?? "нет ответа"),
      })))
      .catch((e) => setStatus((p) => ({ ...p, [provider]: "ошибка: " + e })));
  };

  // Статус сохранения роли: roleStatus.role — "saved" | "saving" | ошибка
  const [roleStatus, setRoleStatus] = useState<Record<string, string>>({});

  /** Сохраняет выбранный набор роли на сервер (автосохранение при изменении).
   * Пустой список не сохраняется — роль просто остаётся как была. */
  const saveRolesMulti = (role: "exec" | "adviser", sel?: string[]) => {
    const providers = (sel ?? roleSel[role] ?? []).map((p) => ({
      provider: p,
      model: (roleModel[role]?.[p] ?? "").trim(),
    }));
    if (!providers.length) {
      setRoleStatus((p) => ({ ...p, [role]: "" }));
      setError("");
      return; // пустой выбор не стирает роль — ждём, пока пользователь выберет
    }
    setRoleStatus((p) => ({ ...p, [role]: "сохранение…" }));
    saveRoles({ role, providers })
      .then((upd) => {
        setS(upd);
        // синхронизируем чекбоксы и модели с тем, что реально принял сервер
        const provs = upd.roles?.[role]?.providers ?? [];
        setRoleSel((prev) => ({ ...prev, [role]: provs.map((q) => q.provider) }));
        setRoleModel((prev) => {
          const m: Record<string, string> = {};
          provs.forEach((q) => { m[q.provider] = q.model; });
          return { ...prev, [role]: m };
        });
        setRoleStatus((p) => ({ ...p, [role]: "сохранено ✓" }));
        setError("");
      })
      .catch((e) => {
        setRoleStatus((p) => ({ ...p, [role]: "ошибка: " + e }));
        setError(String(e));
      });
  };

  const toggleRoleProvider = (role: "exec" | "adviser", provider: string) => {
    const cur = roleSel[role] ?? [];
    const next = cur.includes(provider)
      ? cur.filter((p) => p !== provider)
      : [...cur, provider];
    setRoleSel((prev) => ({ ...prev, [role]: next }));
    // автосохранение: изменили выбор — сразу сохраняем на сервер
    saveRolesMulti(role, next);
  };

  const changeRoleModel = (role: "exec" | "adviser", provider: string, value: string) => {
    setRoleModel((m) => ({ ...m, [role]: { ...(m[role] ?? {}), [provider]: value } }));
  };
  /** Сохранение модели (по потере фокуса — чтобы не слать запрос на каждый символ). */
  const saveRoleModel = (role: "exec" | "adviser", provider: string) => {
    if ((roleSel[role] ?? []).includes(provider)) saveRolesMulti(role);
  };

  // --- MCP-серверы: галочки вкл/выкл (по умолчанию все включены) ---
  const [mcpStatus, setMcpStatus] = useState("");
  const toggleMcp = (payload: { name?: string; all?: boolean; enabled: boolean }) => {
    setMcpStatus("сохранение…");
    saveMcp(payload)
      .then((upd) => {
        setS(upd);
        setMcpStatus("сохранено ✓");
      })
      .catch((e) => setMcpStatus("ошибка: " + e));
  };

  /** Краткое описание каждого MCP-сервера (T038, уточнение 18.08) — что даёт агенту. */
  const MCP_DESC: Record<string, string> = {
    "fetch": "выкачивание веб-страниц в markdown",
    "filesystem": "файлы в пределах assistant/ (безопасно)",
    "git": "репозитории: статус, диффы, лог, ветки",
    "memory": "долговременная память-граф фактов",
    "memory-ump": "память o3 (UMP) между сессиями",
    "playwright": "полноценный браузер: клики, формы, скриншоты",
    "sequential-thinking": "пошаговое рассуждение для сложных задач",
    "time": "часовые пояса и календари",
    "codegraph": "граф кода проиндексированного репозитория",
    "chatzone": "корпоративный мессенджер: каналы, треды, отправка",
    "confluence": "вики-документация Ozon: чтение и правка",
    "jit": "JIT-задачи: спринты, борды, комментарии",
    "jira": "Jira-задачи: поиск, переходы, комментарии",
    "itm": "IT Manager: проекты техкомов, метрики, структура",
    "maint": "плановые работы и maintenance-окна",
    "texter": "анонсы в каналы Чатзона по расписанию",
    "gitlab": "MR, пайплайны, коммиты, проекты GitLab",
    "proto-registry": "поиск и просмотр proto/gRPC-контрактов",
    "ozi": "UI-кит @fe/ozi: компоненты, пропсы, примеры",
    "itc": "каталог сервисов, команд и инфраструктуры",
    "alerts": "срабатывающие алерты и конфигурация алертов",
    "monitoring": "метрики PromQL, дашборды Grafana",
    "logging": "логи сервисов: поиск, гистограммы, error-groups",
    "tracing": "распределённые трейсы: цепочки вызовов, RCA",
    "profiling": "непрерывные профили CPU/памяти/горутин",
    "stability": "анализ стабильности сервисов по SLI/SLO",
    "metrics-registry": "какие метрики у сервиса и что они значат",
    "overload": "нагрузочные тесты: поиск, конфиги, результаты",
    "republic": "релизы REpublic: очередь, деплои, TTM",
    "rating": "рейтинги сервисов и проваленные проверки",
    "context7": "документация библиотек (нужен бесплатный API-ключ)",
    "desktop-commander": "терминал, файлы и процессы на машине (~25 инструментов)",
    "everything": "тестовый полигон протокола MCP (16 инструментов)",
    "markitdown": "конвертация PDF/DOCX/XLSX → markdown (Microsoft)",
    "pandoc": "конвертация документов между форматами (нужен pandoc)",
  };

  /** Группировка MCP-серверов в «Подключениях» (T038): локальные инструменты
   *  отдельно, ozon-шлюзовые — по назначению. Порядок групп фиксированный. */
  const MCP_GROUPS: { title: string; hint?: string; match: (n: string) => boolean }[] = [
    { title: "Локальные инструменты", hint: "stdio и localhost", match: (n) =>
      ["fetch", "filesystem", "git", "memory", "memory-ump", "playwright", "sequential-thinking", "time", "codegraph",
       "desktop-commander", "everything", "markitdown", "pandoc"].includes(n) },
    { title: "Ozon · коммуникации и задачи", match: (n) =>
      ["chatzone", "confluence", "jit", "jira", "itm", "maint", "texter"].includes(n) },
    { title: "Ozon · код и платформа", match: (n) =>
      ["gitlab", "proto-registry", "ozi"].includes(n) },
    { title: "Ozon · инфраструктура и наблюдаемость", match: (n) =>
      ["itc", "alerts", "monitoring", "logging", "tracing", "profiling", "stability", "metrics-registry", "overload"].includes(n) },
    { title: "Ozon · релизы и качество", match: (n) =>
      ["republic", "rating"].includes(n) },
  ];
  const groupedMcp = () => {
    const all = s?.mcp?.servers ?? [];
    const used = new Set<string>();
    const groups = MCP_GROUPS
      .map((g) => {
        const items = all.filter((m) => g.match(m.name));
        items.forEach((m) => used.add(m.name));
        return { ...g, items };
      })
      .filter((g) => g.items.length > 0);
    const rest = all.filter((m) => !used.has(m.name));
    if (rest.length) groups.push({ title: "Прочее", match: () => false, items: rest });
    return groups;
  };

  if (!s) {
    return (
      <div className="modal-root fixed inset-0 z-50 bg-black/60 backdrop-blur-sm overflow-auto overflow-x-hidden">
        <div className="max-w-3xl mx-auto my-8 p-6">{error || "Загрузка…"}</div>
      </div>
    );
  }

  return (
    <div className="modal-root fixed inset-0 z-50 bg-black/60 backdrop-blur-sm overflow-auto overflow-x-hidden">
      <div className="max-w-3xl mx-auto my-8 bg-surface rounded-2xl border border-edge p-6 space-y-6">
        <div className="flex items-center justify-between">
          <h2 className="text-xl font-semibold">Подключения</h2>
          <button onClick={onClose} className="text-muted hover:text-text">✕ Закрыть</button>
        </div>

        <section className="space-y-3">
          <h3 className="text-sm font-medium text-muted">LLM-провайдеры</h3>
          {Object.keys(s.providers).map((name) => {
            const p = s.providers[name];
            return (
              <div key={name} className="rounded-xl border border-edge bg-panel p-4 space-y-2">
                <div className="flex items-center justify-between">
                  <div>
                    <div className="font-medium">{PROVIDER_LABEL[name] ?? name}</div>
                    <div className="text-xs text-muted">
                      {p.has_key ? "ключ задан" : "ключ не задан"}
                      {p.model ? ` · модель ${p.model}` : ""}
                    </div>
                  </div>
                  <div className="flex items-center gap-2">
                    <button
                      onClick={() => test(name, p.model)}
                      className="px-2.5 py-1 rounded-lg bg-panel-2 border border-edge text-xs hover:bg-panel"
                    >
                      Проверить
                    </button>
                    <button
                      onClick={() => save(name)}
                      className="px-2.5 py-1 rounded-lg bg-accent text-white text-xs hover:bg-accent-2"
                    >
                      Сохранить
                    </button>
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-2 text-sm">
                  <input
                    type="text"
                    placeholder="API ключ (пусто — не менять)"
                    value={keys[name] ?? ""}
                    onChange={(e) => setKeys((k) => ({ ...k, [name]: e.target.value }))}
                    className="col-span-2 w-full min-w-0"
                  />
                  <input
                    type="text"
                    placeholder="Базовый URL"
                    className="w-full min-w-0"
                    defaultValue={p.base_url}
                    onBlur={(e) => {
                      if (e.target.value.trim() && e.target.value.trim() !== p.base_url)
                        save(name, { base_url: e.target.value.trim() });
                    }}
                  />
                  <input
                    type="text"
                    placeholder="Модель"
                    className="w-full min-w-0"
                    defaultValue={p.model}
                    onBlur={(e) => {
                      if (e.target.value.trim() && e.target.value.trim() !== p.model)
                        save(name, { model: e.target.value.trim() });
                    }}
                  />
                </div>
                {name === "yandex" && (
                  <>
                    <div className="grid grid-cols-2 gap-2 text-sm">
                      <input
                        type="text"
                        placeholder="Client ID (OAuth)"
                        className="w-full min-w-0"
                        value={clientId[name] ?? ""}
                        onChange={(e) => setClientId((c) => ({ ...c, [name]: e.target.value }))}
                      />
                      <input
                        type="password"
                        placeholder="Client Secret (OAuth)"
                        className="w-full min-w-0"
                        value={clientSecret[name] ?? ""}
                        onChange={(e) => setClientSecret((c) => ({ ...c, [name]: e.target.value }))}
                      />
                    </div>
                    <button
                      onClick={() => save(name)}
                      className="px-2.5 py-1 rounded-lg bg-panel-2 border border-edge text-xs hover:bg-panel"
                    >
                      Сохранить креды
                    </button>
                    <div className="text-xs text-muted">
                      {p.has_client_id && p.has_client_secret
                        ? "OAuth: заданы — токен GigaChat добывается автоматически"
                        : "OAuth: не заданы — используется access_token из поля «API ключ»"}
                      {p.has_client_id !== p.has_client_secret
                        ? " (задан только один из пары!)"
                        : ""}
                    </div>
                  </>
                )}
                {status[name] && (
                  <div className="text-xs text-accent-2">{status[name]}</div>
                )}
              </div>
            );
          })}
        </section>

        <section className="space-y-3">
          <h3 className="text-sm font-medium text-muted">
            Роли движка — можно выбрать несколько исполнителей и советников
          </h3>
          <div className="grid grid-cols-1 lg:grid-cols-2 gap-2">
            {(["exec", "adviser"] as const).map((role) => (
              <div key={role} className="rounded-xl border border-edge bg-panel p-3 space-y-2">
                <div className="flex items-center justify-between">
                  <div className="text-xs font-medium">
                    {role === "exec" ? "Исполнители (движок)" : "Советники"}
                  </div>
                  <div className="flex items-center gap-2">
                    <span className="text-[11px] text-muted">
                      выбрано: {(roleSel[role] ?? []).length}
                    </span>
                    {roleStatus[role] && (
                      <span className={"text-[11px] " +
                        (roleStatus[role].startsWith("ошибка")
                          ? "text-bad" : "text-accent-2")}>
                        {roleStatus[role]}
                      </span>
                    )}
                  </div>
                </div>
                <div className="text-[11px] text-muted -mt-1">
                  {role === "exec"
                    ? "Большие задачи разбиваются на подзадачи — каждая решается своим исполнителем параллельно."
                    : "Советники консультируют в сложных случаях; недоступный провайдер пропускается."}
                </div>
                <div className="space-y-1">
                  {Object.keys(s.providers).map((name) => {
                    const checked = (roleSel[role] ?? []).includes(name);
                    return (
                      <div key={name} className="flex items-center gap-2">
                        <input
                          type="checkbox"
                          checked={checked}
                          onChange={() => toggleRoleProvider(role, name)}
                          className="shrink-0"
                        />
                        <span className="text-sm flex-1">
                          {PROVIDER_LABEL[name] ?? name}
                        </span>
                        {checked && (
                          <input
                            type="text"
                            placeholder="модель"
                            value={roleModel[role]?.[name] ?? ""}
                            onChange={(e) => changeRoleModel(role, name, e.target.value)}
                            onBlur={() => saveRoleModel(role, name)}
                            className="w-36 text-xs"
                          />
                        )}
                      </div>
                    );
                  })}
                </div>
                <button
                  onClick={() => saveRolesMulti(role)}
                  className="px-2.5 py-1 rounded-lg bg-accent text-white text-xs hover:bg-accent-2"
                >
                  Сохранить роли
                </button>
                <div className="text-[11px] text-muted">
                  Выбор и модели сохраняются автоматически при изменении.
                </div>
              </div>
            ))}
          </div>
          <div className="text-xs text-muted">
            Текущий исполнитель по умолчанию: {s.roles.exec.provider}/{s.roles.exec.model || "—"} ·
            советник: {s.roles.adviser.provider}/{s.roles.adviser.model || "—"}.
          </div>
        </section>

        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <h3 className="text-sm font-medium text-muted">📱 Мобильная версия (локальная сеть)</h3>
          <MobileQr />
        </section>

        <NotifySection s={s} onSaved={setS} />

        <EmailSection />

        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-sm font-medium text-muted">MCP-серверы (мост инструментов)</h3>
            <div className="flex items-center gap-2">
              {s.mcp && (
                <span className="text-[11px] text-muted">
                  включено {s.mcp.servers.filter((m) => m.enabled).length}/{s.mcp.servers.length}
                </span>
              )}
              <button
                onClick={() => toggleMcp({ all: true, enabled: true })}
                className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel"
              >
                Все вкл
              </button>
              <button
                onClick={() => toggleMcp({ all: true, enabled: false })}
                className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[11px] hover:bg-panel"
              >
                Все выкл
              </button>
            </div>
          </div>
          {!s.mcp && (
            <div className="text-xs text-muted">
              Секция появится после рестарта сервиса (обновление бэкенда).
            </div>
          )}
          {s.mcp?.error && <div className="text-xs text-bad">✖ {s.mcp.error}</div>}
          <div className="space-y-3">
            {groupedMcp().map((g) => {
              const allOn = g.items.every((m) => m.enabled);
              return (
                <div key={g.title} className="rounded-lg border border-edge overflow-hidden">
                  <div className="flex items-center justify-between px-2.5 py-1.5 bg-panel-2/60 border-b border-edge">
                    <span className="text-[11px] uppercase tracking-wide text-muted font-medium">
                      {g.title}
                      <span className="ml-2 normal-case tracking-normal">
                        {g.items.filter((m) => m.enabled).length}/{g.items.length}
                      </span>
                      {g.hint && (
                        <span className="ml-2 normal-case tracking-normal text-muted/70">{g.hint}</span>
                      )}
                    </span>
                    <button
                      onClick={() => g.items.forEach((m) =>
                        toggleMcp({ name: m.name, enabled: !allOn }))}
                      className="px-2 py-0.5 rounded bg-panel-2 border border-edge text-[10px] text-muted hover:bg-panel hover:text-text"
                    >
                      {allOn ? "все выкл" : "все вкл"}
                    </button>
                  </div>
                  <div className="px-2.5 py-1.5 space-y-1">
                    {g.items.map((m) => (
                      <label key={m.name} className="flex items-center gap-2 text-sm">
                        <input
                          type="checkbox"
                          checked={m.enabled}
                          onChange={(e) => toggleMcp({ name: m.name, enabled: e.target.checked })}
                          className="shrink-0"
                        />
                        <span className="flex-1">
                          {m.name}
                          {MCP_DESC[m.name] && (
                            <span className="ml-2 text-[11px] text-muted/80 normal-case">{MCP_DESC[m.name]}</span>
                          )}
                        </span>
                        <span className="px-1.5 py-0.5 rounded bg-panel-2 border border-edge text-[10px] text-muted">
                          {m.transport}
                        </span>
                        <span className={"w-14 text-right text-[11px] " +
                          (m.enabled ? "text-accent-2" : "text-muted")}>
                          {m.enabled ? "включён" : "выключен"}
                        </span>
                      </label>
                    ))}
                  </div>
                </div>
              );
            })}
          </div>
          {mcpStatus && <div className="text-xs text-accent-2">{mcpStatus}</div>}
          <div className="text-xs text-muted">
            По умолчанию включены все серверы из .mcp.json. Выключенные скрыты от
            агентов (мост /api/bridge/mcp) — переключение применяется сразу,
            без перезапуска.
          </div>
        </section>

        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <h3 className="text-sm font-medium text-muted">Консоль и файлы (мост exec)</h3>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              checked={s.exec.enabled}
              onChange={(e) =>
                saveExec({ enabled: e.target.checked }).then(setS).catch((x) => setError(String(x)))
              }
            />
            Разрешить /api/bridge/exec
          </label>
          <div className="text-xs text-muted">
            Таймаут: {s.exec.max_timeout_s} с · лимит вывода: {s.exec.max_bytes} байт
          </div>
          <div className="flex flex-wrap gap-1">
            {s.bridge_tools.map((t) => (
              <span key={t} className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs">
                {t}
              </span>
            ))}
          </div>
        </section>

        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <h3 className="text-sm font-medium text-muted">Внешние интеграции</h3>
          <div className="flex items-center gap-2 text-sm">
            <span className={"h-2 w-2 rounded-full " + (s.omniroute.alive ? "bg-emerald-400" : "bg-rose-400")} />
            OmniRoute: {s.omniroute.alive ? "жив — http://127.0.0.1:20128" : "недоступен"}
            {s.omniroute.alive && (
              <a href="http://127.0.0.1:20128" target="_blank" rel="noreferrer" className="text-accent-2 hover:underline">
                открыть дашборд
              </a>
            )}
          </div>
          <div className="flex flex-wrap gap-1">
            {s.integrations.map((i) => (
              <span key={i.name} className="px-2 py-0.5 rounded-md bg-panel-2 border border-edge text-xs">
                {i.name} · {i.status}
              </span>
            ))}
          </div>
          <div className="text-xs text-muted">
            Внешние о3-системы управляются через свои плагины — здесь только индикация.
          </div>
        </section>

        {error && <div className="text-xs text-bad">✖ {error}</div>}
      </div>
    </div>
  );
}
