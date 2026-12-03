/* Local robot conditions bound to the currently observed position. */
(function (root) {
  "use strict";
  const issues = Object.freeze({
    position_unconfirmed: "Позиция изменилась — обновите портфель",
    accounting_unconfirmed: "Защита не подтверждена: требуется сверка учёта",
    local_stop_unavailable: "Действующий стоп робота не подтверждён",
    sizing_stop_inconsistent: "Защита не согласована с риском при входе"
  });
  function html(view, current, format, escape) {
    const p = view && view.protection;
    if (!current || !p || p.state !== "local_stop" || !Number.isFinite(p.stopPrice) || p.stopPrice <= 0) {
      const reason = current && p ? issues[p.issue] : "Обновите подтверждённое состояние позиции";
      return '<span class="text-secondary position-stop-unknown" title="' + escape(reason || issues.local_stop_unavailable) + '">—</span>';
    }
    const label = Number.isFinite(p.sizingStop) && p.sizingStop > 0
      ? "Граница при входе: " + format(p.sizingStop)
      : "Исходный риск не подтверждён";
    return '<span class="position-stop-price fw-semibold text-nowrap" title="' +
      escape("Условие выхода, которое отслеживает программа. Цена исполнения не гарантирована. " + label) + '">' +
      escape(format(p.stopPrice)) + '</span>';
  }
  function exitHTML(view, current, escape) {
    const exit = view && view.exit;
    if (!exit) return "";
    if (!current || (exit.state !== "continuing" && exit.state !== "suspended") ||
        !Number.isSafeInteger(exit.remaining) || exit.remaining <= 0) {
      return '<small class="d-block text-warning-emphasis position-exit">Автовыход требует сверки</small>';
    }
    const state = exit.state === "suspended" ? "Автовыход приостановлен" : "Автовыход начат";
    const reason = exit.reason ? '<span class="d-block text-body-secondary text-break">' + escape(exit.reason) + '</span>' : "";
    return '<small class="d-block position-exit">' +
      escape(state + " · осталось " + exit.remaining + " шт.") + reason + '</small>';
  }
  root.TraderTipPositionProtection = Object.freeze({html, exitHTML});
})(typeof window === "undefined" ? globalThis : window);
