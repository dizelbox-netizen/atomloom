import AgentSwitches from "./AgentSwitches";
import { useEffect, useState } from "react";
import Page from "./ui/Page";
import {
  getSettings, saveExec, saveLlm, saveMcp, saveNotify, saveRoles, testNotify, testLlm,
  addEmailAccount, cancelMicrosoftMailLogin, checkEmailAccount, deleteEmailAccount, fetchEmailMessages,
  finishMicrosoftMailLogin, getEmailAccounts, patchEmailAccount, sendEmail, startMicrosoftMailLogin,
} from "../api";
import type { EmailAccount, Settings } from "../api";
import { useChiefSound } from "../hooks/usePrefs";

// Редизайн реестра (апрув владельца 20.11): звук о делах «⏳ готово к вашему
// решению» — опциональный, переключатель в «Подключениях».
function InterfaceSoundSection() {
  const { enabled, setEnabled } = useChiefSound();
  return (
    <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
      <h3 className="text-sm font-medium text-muted">Уведомления интерфейса</h3>
      <label className="block text-sm">
        <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />{" "}
        Звук, когда дело в «Моих делах» готово к вашему решению
      </label>
      <div className="text-xs text-muted">
        Всплывающая карточка и бейдж на «Моих делах» приходят всегда; звук — по этому переключателю.
      </div>
    </section>
  );
}

const EMAIL_PROVIDERS = {
  mailru: "Mail.ru", gmail: "Gmail", custom: "Свой сервер",
  exchange: "Exchange Server", microsoft365: "Microsoft 365",
};
const OZON_EWS = "https://mailsec.o3t.ru/EWS/Exchange.asmx";
const readOnlyMail = (provider: EmailAccount["provider"]) =>
  provider === "exchange" || provider === "microsoft365";

const mailField = "mt-1 block w-full min-w-0 rounded-lg border border-edge bg-panel-2 px-2 py-1.5 text-sm text-text";
const mailButton = "rounded-lg border border-edge bg-panel-2 px-2 py-1 text-xs hover:border-accent disabled:opacity-50";
const validPort = (value: string) => /^\d{1,5}$/.test(value) && Number(value) >= 1 && Number(value) <= 65535;

export function EmailSection({ connector = false }: { connector?: boolean }) {
  const [accs, setAccs] = useState<EmailAccount[] | null>(null);
  const [status, setStatus] = useState("");
  const [checking, setChecking] = useState("");
  const [report, setReport] = useState<{ id: string; text: string } | null>(null);
  const [passwordEdit, setPasswordEdit] = useState<{ id: string; value: string } | null>(null);
  const [msgs, setMsgs] = useState<Record<string, { from: string; subject: string; date: string }[]>>({});
  const [form, setForm] = useState({
    label: "", provider: (connector ? "custom" : "mailru") as EmailAccount["provider"], login: "", password: "",
    imap_host: connector ? "" : "imap.mail.ru", smtp_host: connector ? "" : "smtp.mail.ru",
    imap_port: "993", smtp_port: "465", collect: !connector, send: false,
    ews_url: "", tenant: "", client_id: "",
  });
  const [device, setDevice] = useState<{ login_id: string; user_code: string } | null>(null);
  const [connecting, setConnecting] = useState(false);
  const [compose, setCompose] = useState<{ acc: string; to: string; subject: string; body: string } | null>(null);
  const load = () => getEmailAccounts().then((r) => setAccs(r.accounts))
    .catch(() => setStatus("Не удалось загрузить список ящиков. Попробуйте ещё раз."));
  useEffect(() => { load(); }, []);
  const act = (p: Promise<unknown>, okText = "готово ✓") => {
    setStatus("…");
    p.then(() => { setStatus(okText); load(); })
      .catch(() => setStatus("Не удалось выполнить действие. Проверьте настройки ящика."));
  };
  const check = async (account: EmailAccount) => {
    setChecking(account.id);
    setReport(null);
    try {
      const result = await checkEmailAccount(account.id);
      const text = readOnlyMail(account.provider)
        ? result.ok ? `${EMAIL_PROVIDERS[account.provider]} подключён. Входящие доступны.` : "Не удалось войти. Подключите ящик заново."
        : [result.imap ? "IMAP подключён" : "Не удалось подключиться к IMAP",
           account.smtp_host && (result.smtp ? "SMTP подключён" : "Не удалось подключиться к SMTP"),
           !result.ok && "Проверьте адреса серверов, порты и пароль"].filter(Boolean).join(". ");
      setReport({ id: account.id, text });
    } catch {
      setReport({ id: account.id, text: "Не удалось проверить подключение. Повторите проверку позже." });
    } finally {
      setChecking("");
    }
  };
  const updatePassword = async (id: string) => {
    if (passwordEdit?.id !== id || !passwordEdit.value.trim()) return;
    setConnecting(true);
    try {
      await patchEmailAccount(id, { password: passwordEdit.value });
      setReport({ id, text: "Пароль сохранён. Проверьте подключение." });
    } catch {
      setReport({ id, text: "Не удалось сохранить пароль. Введите его заново." });
    } finally {
      setPasswordEdit(null);
      setConnecting(false);
    }
  };
  const preset = (provider: EmailAccount["provider"], existing?: EmailAccount) => {
    const hosts: Partial<Record<EmailAccount["provider"], [string, string]>> = {
      mailru: ["imap.mail.ru", "smtp.mail.ru"],
      gmail: ["imap.gmail.com", "smtp.gmail.com"],
    };
    const [imap_host, smtp_host] = hosts[provider] ?? ["", ""];
    setForm((f) => ({
      ...f, provider, imap_host, smtp_host, password: "", ews_url: "", tenant: "", client_id: "",
      imap_port: "993", smtp_port: "465",
      collect: !connector && !readOnlyMail(provider) && (f.collect || readOnlyMail(f.provider)),
      send: !connector && !readOnlyMail(provider) && f.send,
      ...(existing && { login: existing.login, label: existing.label, ews_url: existing.ews_url || "" }),
    }));
    setPasswordEdit(null);
    setStatus("");
  };
  const isReadOnly = readOnlyMail(form.provider);
  const isOzon = form.login.trim().toLowerCase().endsWith("@ozon.ru");
  const replacing = isReadOnly && accs?.find((a) =>
    a.login.toLowerCase() === form.login.trim().toLowerCase());
  const connect = async () => {
    if (!form.login.trim() || (form.provider !== "microsoft365" && !form.password.trim())) {
      setStatus("Укажите почтовый адрес и данные для входа.");
      return;
    }
    if (form.provider === "custom" && !form.imap_host.trim()) {
      setStatus("Укажите сервер входящей почты IMAP.");
      return;
    }
    if (!validPort(form.imap_port) || !validPort(form.smtp_port)) {
      setStatus("Укажите целое число от 1 до 65535 для каждого порта.");
      return;
    }
    setConnecting(true);
    setStatus(isReadOnly ? "Проверяю подключение…" : "Сохраняю ящик…");
    const label = form.label || (replacing ? replacing.label : "");
    const replaceId = replacing ? replacing.id : undefined;
    try {
      if (form.provider === "microsoft365") {
        const flow = await startMicrosoftMailLogin({
          label, login: form.login, tenant: form.tenant, client_id: form.client_id,
          replace_id: replaceId,
        });
        setDevice(flow);
        setStatus("");
        return;
      }
      const { provider, login, password, imap_host, smtp_host, collect, send } = form;
      await addEmailAccount({
        label, provider, login, password, imap_host, smtp_host, collect, send,
        imap_port: Number(form.imap_port), smtp_port: Number(form.smtp_port),
        ews_url: provider === "exchange" ? form.ews_url || (isOzon ? OZON_EWS : "") : undefined,
        replace_id: replaceId,
      });
      setForm((f) => ({ ...f, label: "", login: "", password: "", ews_url: "" }));
      setStatus(isReadOnly ? "Входящие доступны ✓" : "Ящик сохранён. Нажмите «Проверить подключение» рядом с его названием.");
      load();
    } catch (error) {
      setForm((f) => ({ ...f, password: "" }));
      setStatus((error as { status?: number })?.status === 409
        ? "Ящик с таким адресом уже подключён. Проверьте его в списке выше."
        : "Не удалось подключить ящик. Проверьте данные для входа и настройки сервера.");
    } finally {
      setConnecting(false);
    }
  };
  const completeMicrosoftLogin = async () => {
    if (!device) return;
    setConnecting(true);
    try {
      const result = await finishMicrosoftMailLogin(device.login_id);
      if (result.pending) {
        setStatus(`Подтвердите вход в Microsoft и повторите через ${result.retry_after} с.`);
        return;
      }
      setDevice(null);
      setForm((f) => ({ ...f, login: "", client_id: "" }));
      setStatus("Microsoft 365 подключён. Входящие доступны ✓");
      load();
    } catch {
      setDevice(null);
      setStatus("Microsoft не подтвердил вход. Проверьте адрес и начните вход заново.");
    } finally {
      setConnecting(false);
    }
  };
  return (
    <section className={connector ? "space-y-3" : "rounded-xl border border-edge bg-panel p-4 space-y-3"}>
      <h3 className="text-sm font-medium">Почтовые ящики{accs?.length ? ` · ${accs.length}` : ""}</h3>
      <p className="text-xs text-muted">
        {connector
          ? "Проверка соединения не отправляет писем. Для новых ящиков сбор и отправка выключены. Изменить это можно в настройках почты."
          : "Выберите, с каких ящиков собирать почту и отправлять письма. Для Gmail и Mail.ru нужен пароль приложения."}
      </p>
      {!accs && !status && <p role="status" className="text-xs text-muted">Загружаю список ящиков…</p>}
      {!accs && status && <button type="button" className={mailButton} onClick={() => void load()}>Повторить загрузку</button>}
      {accs?.length === 0 && <p className="text-xs text-muted">Добавьте первый ящик ниже.</p>}
      {accs?.map((a) => (
        <div key={a.id} className="rounded-lg border border-edge p-3 space-y-2 break-words">
          <div className="flex items-center gap-2 flex-wrap">
            <span className="text-sm font-medium">{a.label}</span>
            <span className="text-xs px-1.5 py-0.5 rounded bg-edge text-muted">{EMAIL_PROVIDERS[a.provider]}</span>
            <span className="text-xs text-muted">{a.login}</span>
            {readOnlyMail(a.provider) ? <span className="text-xs text-muted">только чтение</span> : !connector && <>
              <label className="flex items-center gap-1 text-xs ml-2">
                <input type="checkbox" checked={a.collect}
                       onChange={(e) => act(patchEmailAccount(a.id, { collect: e.target.checked }), "сохранено ✓")} />
                собирать почту
              </label>
              <label className="flex items-center gap-1 text-xs">
                <input type="checkbox" checked={a.send} disabled={!a.smtp_host}
                       onChange={(e) => act(patchEmailAccount(a.id, { send: e.target.checked }), "сохранено ✓")} />
                отправлять
              </label>
            </>}
          </div>
          {a.imap_host && <p className="text-xs text-muted">
            IMAP · {a.imap_host}:{a.imap_port} · TLS
            {a.smtp_host && <> ／ SMTP · {a.smtp_host}:{a.smtp_port} · TLS</>}
          </p>}
          {a.ews_url && <p className="text-xs text-muted break-all">{a.ews_url}</p>}
          <div className="flex flex-wrap gap-2">
            <button type="button" disabled={connecting || !!checking} className={mailButton} onClick={() => void check(a)}>
              {checking === a.id ? "Проверяю…" : "Проверить подключение"}
            </button>
            {readOnlyMail(a.provider) ?
              <button type="button" className={mailButton} disabled={connecting || !!device} onClick={() => preset(a.provider, a)}>
                Подключить заново
              </button>
              : <button type="button" className={mailButton} disabled={connecting || !!checking}
                        onClick={() => { setPasswordEdit({ id: a.id, value: "" }); setReport(null); }}>
                  Обновить пароль
                </button>}
            {!connector && <>
              <button onClick={() => fetchEmailMessages(a.id).then((r) => setMsgs((m) => ({
                ...m, [a.id]: r.messages.map((x) => ({ from: x.from_addr, subject: x.subject, date: x.date })) }))).catch(() => setStatus("Не удалось загрузить письма."))}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">письма</button>
              {a.send && !readOnlyMail(a.provider) && <button onClick={() => setCompose({ acc: a.id, to: "", subject: "", body: "" })}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">написать</button>}
              <button onClick={() => { if (confirm(`Удалить ${a.label}?`)) act(deleteEmailAccount(a.id), "удалено ✓"); }}
                      className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">удалить</button>
            </>}
          </div>
          {passwordEdit?.id === a.id && <div className="flex flex-wrap gap-2 items-end">
            <label className="min-w-0 flex-1 text-xs">Новый пароль приложения
              <input type="password" autoComplete="new-password" className={mailField} value={passwordEdit.value}
                     onChange={(e) => setPasswordEdit({ id: a.id, value: e.target.value })} />
            </label>
            <button type="button" className={mailButton} disabled={connecting || !passwordEdit.value.trim()}
                    onClick={() => void updatePassword(a.id)}>Сохранить пароль</button>
            <button type="button" className={mailButton} disabled={connecting} onClick={() => setPasswordEdit(null)}>Отмена</button>
          </div>}
          {report?.id === a.id && <p className="text-xs" role="status">{report.text}</p>}
          {!connector && msgs[a.id] && (
            <div className="text-[0.75rem] text-muted space-y-0.5 border-t border-edge/60 pt-1">
              {msgs[a.id].map((x, i) => (
                <div key={i}>✉ {x.date} · {x.from} — {x.subject || "(без темы)"}</div>
              ))}
            </div>
          )}
          {!connector && compose && compose.acc === a.id && (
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
                        className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">отправить</button>
                <button onClick={() => setCompose(null)}
                        className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">отмена</button>
              </div>
            </div>
          )}
        </div>
      ))}
      <div className="rounded-lg border border-edge p-3 space-y-2">
        <div className="text-sm font-medium">{replacing ? "Подключить ящик заново" : "Добавить ящик"}</div>
        <fieldset disabled={connecting || !!device} className="grid min-w-0 gap-2 text-xs sm:grid-cols-2">
          <label className="min-w-0">Тип почты
          <select aria-label="Тип почты" value={form.provider}
                  onChange={(e) => preset(e.target.value as EmailAccount["provider"])}
                  className={mailField}>
            <option value="mailru">Mail.ru</option>
            <option value="gmail">Gmail</option>
            <option value="custom">Свой сервер</option>
            <optgroup label="Exchange / Microsoft 365">
              <option value="exchange">Exchange Server (EWS)</option>
              <option value="microsoft365">Microsoft 365 (вход через Microsoft)</option>
            </optgroup>
          </select></label>
          <label className="min-w-0">Название ящика
            <input placeholder="Например, Рабочая почта" value={form.label}
                   onChange={(e) => setForm({ ...form, label: e.target.value })} className={mailField} />
          </label>
          <label className="min-w-0">Логин · почтовый адрес
            <input placeholder="почтовый адрес" type="email" autoComplete="username" value={form.login}
                   onChange={(e) => setForm({ ...form, login: e.target.value })} className={mailField} />
          </label>
          {form.provider !== "microsoft365" && <label className="min-w-0">Пароль приложения
            <input type="password" autoComplete="new-password" value={form.password}
                   placeholder={form.provider === "exchange" && isOzon ? "код приложения:доменный пароль" : "пароль приложения"}
                   onChange={(e) => setForm({ ...form, password: e.target.value })} className={mailField} />
          </label>}
          {form.provider === "exchange" && <>
            <input aria-label="Адрес Exchange Web Services" placeholder="https://сервер/EWS/Exchange.asmx"
                   value={form.ews_url || (isOzon ? OZON_EWS : "")}
                   onChange={(e) => setForm({ ...form, ews_url: e.target.value })}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
            {isOzon && <p className="text-xs text-muted">
              Для Ozon нужен код от @mail-bot и доменный пароль в одном поле через двоеточие.{" "}
              <a href="https://confluence.o3.ru/pages/viewpage.action?pageId=505941913"
                 target="_blank" rel="noreferrer" className="underline">Инструкция Ozon</a>
            </p>}
          </>}
          {form.provider === "microsoft365" && <>
            <input placeholder="Application (client) ID" value={form.client_id}
                   onChange={(e) => setForm({ ...form, client_id: e.target.value })}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
            <input placeholder="Tenant ID или домен организации (необязательно)" value={form.tenant}
                   onChange={(e) => setForm({ ...form, tenant: e.target.value })}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-full min-w-0" />
            <p className="text-xs text-muted">Нужен идентификатор приложения Microsoft Entra с разрешениями
              Mail.Read и User.Read и включённым входом для публичных клиентов.</p>
          </>}
        </fieldset>
        {replacing && <p className="text-xs text-muted">
          После проверки входа новое подключение заменит существующее для {replacing.login}.
        </p>}
        {form.provider === "custom" && (
          <fieldset disabled={connecting} className="grid min-w-0 grid-cols-[minmax(0,1fr)_6rem] gap-2 text-xs">
            <label>Входящая почта · сервер IMAP
              <input className={mailField} placeholder="imap.example.com" value={form.imap_host}
                     onChange={(e) => setForm({ ...form, imap_host: e.target.value })} />
            </label>
            <label>Порт IMAP · TLS
              <input className={mailField} type="number" min={1} max={65535} value={form.imap_port}
                     onChange={(e) => setForm({ ...form, imap_port: e.target.value })} />
            </label>
            <label>Исходящая почта · сервер SMTP (необязательно)
              <input className={mailField} placeholder="smtp.example.com" value={form.smtp_host}
                     onChange={(e) => setForm({ ...form, smtp_host: e.target.value })} />
            </label>
            <label>Порт SMTP · TLS
              <input className={mailField} type="number" min={1} max={65535} value={form.smtp_port}
                     onChange={(e) => setForm({ ...form, smtp_port: e.target.value })} />
            </label>
          </fieldset>
        )}
        <div className="flex flex-wrap gap-3 items-center">
          {!connector && !isReadOnly && <>
          <label className="flex items-center gap-1 text-xs">
            <input type="checkbox" checked={form.collect}
                   onChange={(e) => setForm({ ...form, collect: e.target.checked })} /> собирать почту
          </label>
          <label className="flex items-center gap-1 text-xs">
            <input type="checkbox" checked={form.send}
                   onChange={(e) => setForm({ ...form, send: e.target.checked })} /> отправлять
          </label>
          </>}
          {!device && <button type="button" onClick={connect} disabled={connecting || !accs}
                  className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm hover:bg-panel">
            {form.provider === "microsoft365" ? "Войти через Microsoft" : isReadOnly ? "Подключить Exchange" : "Сохранить ящик"}
          </button>}
        </div>
        {device && <div className="space-y-2 text-sm">
          <p>Откройте <a href="https://microsoft.com/devicelogin" target="_blank" rel="noreferrer"
                         className="underline">страницу входа Microsoft</a> и введите код <strong>{device.user_code}</strong>.</p>
          <div className="flex gap-2">
            <button type="button" onClick={completeMicrosoftLogin} disabled={connecting}
                    className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm">Завершить вход</button>
            <button type="button" onClick={() => {
                cancelMicrosoftMailLogin(device.login_id).catch(() => setStatus("Не удалось отменить вход. Попробуйте позже."));
                setDevice(null);
                setStatus("");
              }} disabled={connecting}
                    className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm">Отмена</button>
          </div>
        </div>}
      </div>
      {status && <div role="status" className="text-xs text-accent-2">{status}</div>}
    </section>
  );
}

/** Блок «Уведомления и управление» (T040): Telegram-бот + Email — уведомления
 *  о задачах и управление ассистентом командами (/list, /new, /note, /done). */
function NotifySection({ s, onSaved }: { s: Settings; onSaved: (s: Settings) => void }) {
  const n = s.notify;
  const [tok, setTok] = useState("");
  const [chatId, setChatId] = useState("");
  // socks5-прокси Telegram (T893 13.11): "socks5://host:port", пусто = напрямую
  const [tgProxy, setTgProxy] = useState("");
  // Форма предзаполняется значениями с сервера (баг 24.10: инициализировалась
  // пустыми строками — владелец видел «ничего не заполнено», а повторное
  // «сохранить» пустой формы затирало сохранённые настройки пустыми паролями).
  const [em, setEm] = useState(() => ({ imap_pass: "", smtp_pass: "", ...n?.email }));
  useEffect(() => {
    setEm(p => ({ imap_pass: p.imap_pass, smtp_pass: p.smtp_pass, ...n?.email }));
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
  const effTgProxy = tgProxy || n.telegram.proxy || "";
  const saveEmail = () => {
    // Пустые пароли не отправляем: бэкенд трактует пустую строку как «очистить»,
    // а форма не показывает сохранённые пароли (has_pass) — повторное «сохранить»
    // иначе стирало бы пароль без ведома владельца.
    const { imap_pass, smtp_pass, ...rest } = em;
    const payload: Record<string, unknown> = { ...rest };
    if ((imap_pass || "").trim()) payload.imap_pass = imap_pass;
    if ((smtp_pass || "").trim()) payload.smtp_pass = smtp_pass;
    save({ email: payload });
  };
  const save = (payload: Parameters<typeof saveNotify>[0]) => {
    setStatus("сохранение…");
    saveNotify(payload)
      .then((upd) => { onSaved(upd); setStatus("сохранено ✓"); setTok(""); setEm(p => ({ ...p, imap_pass: "", smtp_pass: "" })); })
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
          <span className={"text-[0.75rem] " + (n.telegram.has_token ? "text-accent-2" : "text-muted")}>
            {n.telegram.has_token ? "токен задан" : "токен не задан"}
          </span>
          <button onClick={() => test("telegram")}
                  className="ml-auto px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">
            тест
          </button>
        </div>
        <div className="flex flex-wrap gap-2 items-center">
          <input type="password" placeholder="bot token (из @BotFather)" value={tok}
                 onChange={(e) => setTok(e.target.value)} className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm font-mono" />
          <input placeholder="chat_id" value={effChatId}
                 onChange={(e) => setChatId(e.target.value)} className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm w-40 min-w-0" />
          <input placeholder="socks5-прокси (необязательно)" value={effTgProxy}
                 onChange={(e) => setTgProxy(e.target.value)} className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm font-mono w-56 min-w-0" />
          <button onClick={() => save({ telegram: { bot_token: tok || undefined, chat_id: chatId || undefined, proxy: tgProxy || undefined } })}
                  className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">
            сохранить
          </button>
        </div>
      </div>
      <div className="rounded-lg border border-edge p-3 space-y-2">
        <div className="flex items-center gap-2">
          <input type="checkbox" checked={n.email.enabled}
                 onChange={(e) => save({ email: { enabled: e.target.checked } })} />
          <span className="text-sm font-medium">Email (IMAP/SMTP)</span>
          <span className={"text-[0.75rem] " + ((n.email.imap_host || n.email.imap_user) ? "text-accent-2" : "text-muted")}>
            {n.email.imap_host || n.email.imap_user
              ? `настроен: ${n.email.imap_user || n.email.imap_host}${n.email.has_pass ? "" : " · нет пароля"}`
              : "не настроен"}
          </span>
          <button onClick={() => test("email")}
                  className="ml-auto px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">
            тест
          </button>
        </div>
        <div className="grid grid-cols-2 gap-2">
          {([["imap_host", "IMAP-сервер"], ["imap_port", "порт (993)"], ["imap_user", "логин"],
             ["imap_pass", "пароль приложения"], ["smtp_host", "SMTP-сервер"], ["smtp_port", "порт (587)"],
             ["smtp_user", "SMTP-логин"], ["smtp_pass", "SMTP-пароль"],
             ["poll_s", "опрос почты, сек (60)"]] as const).map(([k, ph]) => (
            <input key={k} placeholder={ph} value={em[k] ?? ""}
                   onChange={(e) => setEm(p => ({ ...p, [k]: e.target.value }))}
                   type={k.includes("pass") ? "password" : "text"}
                   className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm" />
          ))}
          <input placeholder="управление только с адресов (через запятую)" value={em.allow_from ?? ""}
                 onChange={(e) => setEm(p => ({ ...p, allow_from: e.target.value }))}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm col-span-2" />
          <input placeholder="Куда слать результат задачи (через пробел/запятую/точку с запятой)" value={em.task_result_recipients || ""}
                 onChange={(e) => setEm(p => ({ ...p, task_result_recipients: e.target.value }))}
                 className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-sm col-span-2" />
        </div>
        <button onClick={saveEmail}
                className="px-2 py-1 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel">
          сохранить email
        </button>
        <div className="text-[0.75rem] text-muted">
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
        <div className="break-all font-mono text-[0.75rem] text-text/80">{qrUrl ?? info.url}</div>
        <div>Этап 1 — локальная сеть Wi-Fi. Доступ извне (через интернет) — следующий этап.</div>
      </div>
    </div>
  );
}

const PROVIDER_LABEL: Record<string, string> = {
  openai: "OpenAI",
  anthropic: "Anthropic",
  ollama: "Ollama (локальная)",
};

export default function SettingsPanel({ onClose }: { onClose: () => void }) {
  const [s, setS] = useState<Settings | null>(null);
  const tabs = ["Модели", "Агенты", "Почта", "Уведомления", "Инструменты", "Телефон"] as const;
  const [tab, setTab] = useState<typeof tabs[number]>(()=>new URLSearchParams(location.search).get("tab")==="agents"?"Агенты":"Модели");
  const [error, setError] = useState("");
  const [keys, setKeys] = useState<Record<string, string>>({});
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
   * Пустой список отправляется как есть — сервер трактует его как явную
   * очистку роли («исполнители не выбраны» — решает ИИ-агент). */
  const saveRolesMulti = (role: "exec" | "adviser", sel?: string[]) => {
    const providers = (sel ?? roleSel[role] ?? []).map((p) => ({
      provider: p,
      model: (roleModel[role]?.[p] ?? "").trim(),
    }));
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
      <Page id="settings" onClose={onClose}
      >
        <div className="p-6 text-sm text-muted">{error || "Загрузка…"}</div>
      </Page>
    );
  }

  return (
    <Page id="settings" onClose={onClose}
      bodyClass="flex min-h-0 flex-1 flex-col"
    >
      <div role="group" aria-label="Категории подключений" className="settings-tabs">
        {tabs.map(t => <button key={t} aria-pressed={t === tab} onClick={() => setTab(t)}>{t}</button>)}
      </div>
      {error && <div role="alert" className="px-4 py-2 text-sm text-bad">{error}</div>}
      <div className="min-h-0 flex-1 overflow-y-auto" ref={el => {
        if (el && el.dataset.tab !== tab) { el.dataset.tab = tab; el.scrollTop = 0; }
      }}>
      <div className="settings-inner p-6">
        {tab==="Агенты" && <AgentSwitches/>}
        <div hidden={tab !== "Модели"} className="space-y-6">
        <section className="space-y-3">
          <h3 className="text-sm font-medium text-muted">Модели и ключи доступа</h3>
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
                    <span className="text-[0.75rem] text-muted">
                      выбрано: {(roleSel[role] ?? []).length}
                    </span>
                    {roleStatus[role] && (
                      <span className={"text-[0.75rem] " +
                        (roleStatus[role].startsWith("ошибка")
                          ? "text-bad" : "text-accent-2")}>
                        {roleStatus[role]}
                      </span>
                    )}
                  </div>
                </div>
                <div className="text-[0.75rem] text-muted -mt-1">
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
                <div className="text-[0.75rem] text-muted">
                  Выбор и модели сохраняются автоматически при изменении.
                </div>
              </div>
            ))}
          </div>
          <div className="text-xs text-muted">
            Текущий исполнитель по умолчанию:{" "}
            {(s.roles.exec.providers?.length ?? 0) > 0
              ? `${s.roles.exec.provider}/${s.roles.exec.model || "—"}`
              : "не выбран (движок не исполняет — задачи решают ИИ-агенты)"}{" "}
            · советник:{" "}
            {(s.roles.adviser.providers?.length ?? 0) > 0
              ? `${s.roles.adviser.provider}/${s.roles.adviser.model || "—"}`
              : "не настроен"}.
          </div>
        </section>

        </div>
        <div hidden={tab !== "Телефон"}>
          {tab === "Телефон" && <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
            <h3>Подключение телефона в локальной сети</h3>
            <MobileQr />
          </section>}
        </div>
        <div hidden={tab !== "Уведомления"} className="space-y-6">
          <InterfaceSoundSection />
          <NotifySection s={s} onSaved={setS} />
        </div>
        {tab === "Почта" && <EmailSection />}
        <div hidden={tab !== "Инструменты"} className="space-y-6">
        <section className="rounded-xl border border-edge bg-panel p-4 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <h3 className="text-sm font-medium text-muted">MCP-серверы (мост инструментов)</h3>
            <div className="flex items-center gap-2">
              {s.mcp && (
                <span className="text-[0.75rem] text-muted">
                  включено {s.mcp.servers.filter((m) => m.enabled).length}/{s.mcp.servers.length}
                </span>
              )}
              <button
                onClick={() => toggleMcp({ all: true, enabled: true })}
                className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel"
              >
                Все вкл
              </button>
              <button
                onClick={() => toggleMcp({ all: true, enabled: false })}
                className="px-2 py-0.5 rounded-lg bg-panel-2 border border-edge text-[0.75rem] hover:bg-panel"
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
                    <span className="text-[0.75rem] uppercase tracking-wide text-muted font-medium">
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
                      className="px-2 py-0.5 rounded bg-panel-2 border border-edge text-[0.6875rem] text-muted hover:bg-panel hover:text-text"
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
                            <span className="ml-2 text-[0.75rem] text-muted/80 normal-case">{MCP_DESC[m.name]}</span>
                          )}
                        </span>
                        <span className="px-1.5 py-0.5 rounded bg-panel-2 border border-edge text-[0.6875rem] text-muted">
                          {m.transport}
                        </span>
                        <span className={"w-14 text-right text-[0.75rem] " +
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

        </div>
      </div>
      </div>
    </Page>
  );
}
