import { useEffect, useRef, useState } from "react";
import { chatZoneLogin, type LoginStatus } from "../api";

const messages: Record<LoginStatus, string> = {
  idle: "",
  waiting: "Завершите вход в открывшемся окне браузера.",
  verified: "Вход подтверждён. Проверяем новые сообщения…",
  unverified: "Не удалось подтвердить вход в ChatZone. Попробуйте ещё раз.",
  expired: "Время входа истекло. Откройте новое окно.",
  failed: "Не удалось открыть страницу или завершить вход. Повторите попытку.",
  unavailable: "На этом сервере вход через браузер недоступен.",
};

export default function ChatZoneLogin({ readOnly, onVerified }: {
  readOnly: boolean;
  onVerified: () => void;
}) {
  const [status, setStatus] = useState<LoginStatus>("idle");
  const [opening, setOpening] = useState(false);
  const verified = useRef(onVerified);
  useEffect(() => { verified.current = onVerified; }, [onVerified]);

  useEffect(() => {
    let disposed = false;
    let timer: number;
    async function check() {
      try {
        const value = await chatZoneLogin(false);
        if (disposed) return;
        setStatus(value.status);
        if (value.status === "verified") verified.current();
        if (value.status !== "waiting") return;
      } catch {
        if (disposed) return;
        setStatus("failed");
        return;
      }
      timer = window.setTimeout(check, 2500);
    }
    if (opening) return;
    if (status === "idle") void check();
    if (status === "waiting") timer = window.setTimeout(check, 2500);
    return () => { disposed = true; window.clearTimeout(timer); };
  }, [status, opening]);

  async function start() {
    setOpening(true);
    try {
      const value = await chatZoneLogin(true);
      setStatus(value.status);
      if (value.status === "verified") verified.current();
    } catch {
      setStatus("failed");
    } finally {
      setOpening(false);
    }
  }

  return <div className="flex flex-wrap items-center gap-2 py-1">
    <button type="button" disabled={readOnly || opening || status === "waiting" || status === "unavailable"}
      onClick={() => void start()} className="rounded-md border border-edge bg-panel px-3 py-1.5 text-text hover:border-accent disabled:opacity-60">
      {status === "waiting" ? "Ожидаем вход" : "Войти в ChatZone"}
    </button>
    <span role="status" className="text-muted">{messages[status]}</span>
  </div>;
}
