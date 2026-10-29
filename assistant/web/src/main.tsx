import React from "react";
import ReactDOM from "react-dom/client";
import App from "./App";
import "./index.css";

/** Граница ошибок на корне приложения: ошибка рендера одной карточки/панели
 *  не должна гасить ВЕСЬ экран в «чёрный лист» (инцидент T300 28.10 — фильтр
 *  «Ждёт решения» падал на битой записи без tags и уносил всё приложение).
 *  Показываем читаемую панель с текстом ошибки и кнопкой перезагрузки. */
class RootErrorBoundary extends React.Component<
  { children: React.ReactNode },
  { error: Error | null }
> {
  state = { error: null as Error | null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  componentDidCatch(error: Error, info: React.ErrorInfo) {
    console.error("RootErrorBoundary:", error, info.componentStack);
  }

  render() {
    if (this.state.error) {
      return (
        <div className="min-h-screen flex items-center justify-center p-6 bg-panel text-text">
          <div className="max-w-lg w-full rounded-xl border border-edge bg-panel-2 p-5 space-y-3">
            <h1 className="text-lg font-semibold text-rose-300">
              Ошибка интерфейса
            </h1>
            <p className="text-sm text-muted break-all font-mono">
              {String(this.state.error.message || this.state.error)}
            </p>
            <p className="text-xs text-muted">
              Приложение восстановлено после сбоя рендера. Данные на сервере не
              пострадали — попробуйте перезагрузить страницу.
            </p>
            <button
              onClick={() => location.reload()}
              className="px-4 py-2 rounded-xl bg-accent/15 border border-accent/30 text-accent-2 text-sm hover:bg-accent/25"
            >
              ⟳ Перезагрузить
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <RootErrorBoundary>
      <App />
    </RootErrorBoundary>
  </React.StrictMode>,
);
