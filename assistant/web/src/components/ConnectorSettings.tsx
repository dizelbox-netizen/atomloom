import { lazy, Suspense, useId, useState } from "react";
import { btn } from "../loom";

const MailAccounts = lazy(() => import("./SettingsPanel").then(({ EmailSection }) => ({ default: EmailSection })));

function MailConnection() {
  const [open, setOpen] = useState(false);
  const id = useId();
  return (
    <section className="space-y-2 rounded-lg border border-edge p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-medium">Почтовые аккаунты</span>
        <button type="button" className={btn} aria-expanded={open} aria-controls={id}
                onClick={() => setOpen(!open)}>
          {open ? "Скрыть аккаунты" : "Настроить почту"}
        </button>
      </div>
      <p className="text-xs text-muted">
        Аккаунты хранятся в настройках ассистента. Выбор профиля не отправляет письма.
        Пароли и токены в формулу не попадают.
      </p>
      <div id={id}>
        {open && <Suspense fallback={<p role="status">Загружаю настройки почты…</p>}>
          <MailAccounts connector />
        </Suspense>}
      </div>
    </section>
  );
}

export default function ConnectorSettings({ kind }: { kind?:string; connector:string }) {
  return kind === "smtp" ? <MailConnection /> : null;
}
