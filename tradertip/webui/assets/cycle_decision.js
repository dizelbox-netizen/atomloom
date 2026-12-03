(function () {
  "use strict";

  const number = new Intl.NumberFormat("ru-RU", {maximumFractionDigits: 3});
  const rubles = new Intl.NumberFormat("ru-RU", {style: "currency", currency: "RUB", minimumFractionDigits: 0, maximumFractionDigits: 2});
  const percent = new Intl.NumberFormat("ru-RU", {style: "percent", maximumFractionDigits: 2});
  const time = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow", day: "2-digit", month: "short",
    hour: "2-digit", minute: "2-digit", second: "2-digit"
  });
  const clock = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow", hour: "2-digit", minute: "2-digit", second: "2-digit"
  });
  const candleClock = new Intl.DateTimeFormat("ru-RU", {
    timeZone: "Europe/Moscow", hour: "2-digit", minute: "2-digit"
  });
  const outcomes = {
    agent_owned_entry: "Позиция под управлением агента",
    exit_below_lot: "Остаток меньше биржевого лота",
    exit_retry_halted: "Повторные заявки на выход приостановлены",
    risk_entry_denied: "Вход отклонён риск-контролем",
    order_error_cooldown: "Пауза после ошибок заявок",
    insufficient_funds_cooldown: "Пауза после отказа по средствам",
    accounting_mismatch: "Счёт и учёт движка требуют сверки",
    daily_entry_limit: "Достигнут дневной лимит входов",
    daily_loss_breaker: "Достигнут лимит убыточных закрытий",
    session_entry_denied: "Вход закрыт по расписанию",
    after_loss_cooldown: "Пауза после убыточного выхода",
    loss_recovery_level: "Цена ещё не вернулась к уровню повторного входа",
    ai_confirmation_pending: "Ожидается подтверждение ИИ-сигнала",
    confirmation_next_bar_pending: "Следующая закрытая свеча ещё недоступна",
    confirmation_bar_unavailable: "Нет закрытой свечи для подтверждения входа",
    confirmation_risk_entry_denied: "Риск-контроль остановил подтверждение входа",
    confirmation_policy_unavailable: "Не удалось проверить параметры торгового профиля",
    confirmation_profile_blocked: "Торговый профиль не допускает подтверждение входа",
    confirmation_cycle_cancelled: "Торговый цикл отменён до подтверждения входа",
    confirmation_adaptive_blocked: "Адаптация закрыла вход по этой бумаге",
    confirmation_working_entry: "По этой бумаге уже есть заявка на вход",
    confirmation_decision_missing: "Для подтверждения нет записи об исходном решении",
    confirmation_decision_invalid: "Исходное решение устарело или не прошло проверку",
    confirmation_strategy_missing: "В исходном решении не указана стратегия",
    confirmation_bar_mismatch: "Свеча для подтверждения расходится с данными исходного решения",
    confirmation_bar_regressed: "Источник вернул свечу старше последней проверенной",
    confirmation_strategy_changed: "На новой свече вход предложила другая стратегия",
    confirmation_phase_changed: "Сменилась фаза торгов",
    confirmation_closed_bar_skipped: "В серии пропущена закрытая свеча",
    confirmation_interval_changed: "Сменился интервал свечей",
    confirmation_position_changed: "Изменилось состояние позиции",
    confirmation_entry_not_proposed: "В этом цикле движок не предложил вход для продолжения серии",
    confirmation_signal_reversed: "Сигнал сменил направление",
    confirmation_after_entry_cutoff: "До конца окна входа не хватает времени для подтверждения",
    confirmation_entry_window_closed: "Окно новых входов закрыто",
    confirmation_restart_expired: "Срок подтверждения истёк к проверке после перезапуска",
    confirmation_restart_configuration_changed: "После перезапуска изменились версия или условия подтверждения",
    risk_size_zero: "Допустимый размер позиции равен нулю",
    adaptive_cap_below_minimum: "Лимит при уменьшенном размере ниже минимальной стоимости заявки",
    adaptive_cap_exceeded: "После повторной проверки сумма заявки превышает адаптивный лимит",
    position_below_minimum: "Стоимость позиции ниже установленного минимума",
    risk_cap_zero: "Размер ниже допустимого по лимитам риска",
    cash_reserve_zero: "Недостаточно свободных средств для заявки",
    monte_carlo_audit_unavailable: "Результат расчёта риска отсутствует",
    monte_carlo_lot_unavailable: "Биржевой лот недоступен",
    monte_carlo_binding_unavailable: "Расчёт риска не удалось связать с заявкой",
    proposal_unavailable: "Предложение не опубликовано",
    proposal_published: "Заявка предложена для подтверждения",
    working_order_deduplicated: "Уже есть действующая заявка",
    order_rate_limit: "Сработал лимит частоты заявок",
    reduce_venue_unavailable: "Выход отложен. Брокер не подтвердил доступность бумаги для торгов",
    reduce_read_unavailable: "Выход отложен. Сверка с брокером временно недоступна",
    reduce_order_settled: "Брокер подтвердил итог связанной заявки. Робот пересчитал остаток позиции",
    reduce_not_sent: "Заявка на выход не отправлена. Робот сверит остаток в следующем цикле",
    ai_entry_review_failed: "Вход отклонён проверкой сигнала ИИ и торгового профиля",
    ai_entry_target_costs: "Цель ИИ не покрывает расходы при текущем лимите покупки",
    behavior_entry_review_failed: "Вход отклонён проверкой допуска поведенческого правила",
    experience_entry_review_failed: "Вход отклонён проверкой допуска модели опыта",
    portfolio_profile_restart_required: "Нужен перезапуск движка с выбранным профилем",
    portfolio_entry_scope_mismatch: "Бумага, направление или интервал сигнала не совпадают с заявкой и допуском профиля",
    orb_profile_or_session_unconfirmed: "Для ORB нужен сигнал выбранного профиля и непрерывная сессия с начала утреннего диапазона",
    orb_already_submitted: "Поручение ORB по этой бумаге уже записано в текущей сессии",
    orb_not_sent: "Заявка ORB не отправлена. Повтор возможен, пока действует эта свеча",
    portfolio_cycle_strategy_mismatch: "Цикл использует другой набор стратегий",
    portfolio_cycle_history_mismatch: "Глубина истории отличается от проверенной в профиле",
    portfolio_cycle_threshold_mismatch: "Пороги покупки или продажи отличаются от проверенных в профиле",
    portfolio_cycle_universe_mismatch: "Список или порядок бумаг отличается от проверенного в профиле",
    insufficient_funds_after_placement: "Средств для заявки не хватило",
    placement_refused: "Заявка не прошла проверку или отклонена",
    placement_finished: "Обработка заявки завершена. Результат в списке заявок"
  };
  const gates = {
    "min-score": "Балл ниже порога входа",
    RVOL: "Недостаточный относительный объём",
    "auto-tune": "Ограничение торговой политики",
    "ai-min-rvol": "Для ИИ-сигнала недостаточно объёма",
    "ai-min-композит": "Технический фон не подтвердил ИИ-сигнал",
    "ai-max-vol": "Волатильность выше лимита ИИ-входа",
    "cooldown": "Пауза перед повторным входом",
    "режим": "Рыночный режим ограничил вход",
    "стек-обходов": "Несколько исключений в одном сигнале",
    "конфликт": "Противоположный сигнал другой стратегии",
    "обороты": "Оборот ниже минимума",
    "фильтр-тренд": "Тренд не подтвердил вход",
    "композит-гейт": "Суммарный технический балл ниже порога",
    "гейт": "Сработала проверка сессии или качества цены",
    "дедлайн": "Окно новых входов закрыто"
  };
  const inputIssues = {
    duplicate_ticker_observation: "Получены повторные наблюдения по одной бумаге",
    invalid_strategy_score: "Стратегии вернули некорректный балл",
    entry_source_bar_expired: "Для входа нужна свежая свеча",
    entry_source_bar_unclosed: "Минутная свеча ещё не была закрыта, когда её получили",
    entry_source_response_regressed: "Источник вернул более старые свечи",
    entry_source_candle_read_deadline: "Срок получения свечей истёк",
    entry_source_candle_outside_confirmed_session: "Закрытая свеча выходит за границы текущей фазы торгов",
    entry_source_exchange_unverified: "Источник не подтвердил, что свечи биржевые",
    entry_source_lot_unconfirmed: "Размер лота на время свечи не подтверждён",
    entry_source_volume_receipt_unavailable: "Подтверждение объёма свечей недоступно",
    entry_source_volume_receipt_deadline: "Не хватило времени на запись подтверждения объёма свечей",
    entry_source_volume_receipt_capacity: "Заполнен журнал подтверждений объёма свечей",
    entry_source_sandbox_unavailable: "Sandbox не вернула торговые свечи",
    entry_data_observation_expired: "Котировка последнего расчёта устарела",
    entry_data_from_future: "Время получения котировки ещё не наступило",
    entry_data_time_invalid: "Источник не подтвердил время свечи",
    entry_dependency_read_failed: "Не удалось получить свечи старшего интервала",
    entry_dependency_expired_or_future: "Для расчёта нужны актуальные свечи старшего интервала",
    day_turnover_unavailable_for_order_share_cap: "Нет дневного оборота для расчёта предельного размера заявки",
    turnover_unavailable_for_liquidity_floor: "Нет оборота для проверки минимальной ликвидности",
    source_price_error: "Источник не вернул котировку",
    source_price_invalid: "Источник вернул некорректную цену",
    source_price_sanity_guard: "Резкое изменение цены ещё не подтверждено свечами",
    source_price_time_missing: "Источник не подтвердил время котировки",
    strategy_signal_unavailable: "Стратегии ещё не рассчитали сигнал",
    entry_data_missing: "Источник не вернул свечи"
  };
  const entryRestrictions = {
    INDEPENDENT_BEHAVIOR_PROFILE_REQUIRED: "для акции нужен проверенный профиль с допуском поведенческого правила",
    INDEPENDENT_EXPERIENCE_PROFILE_REQUIRED: "для модели опыта нужен проверенный торговый профиль",
    PORTFOLIO_PROFILE_BLOCKED: "нужно загрузить проверенный торговый профиль",
    PORTFOLIO_PROFILE_OUTSIDE_APPROVAL_WINDOW: "срок допуска загруженного профиля сейчас не действует",
    ENTRY_COOLDOWN_ACTIVE: "ещё действует пауза перед повторным входом",
    ENTRY_COOLDOWN_UNKNOWN: "не подтверждено время предыдущей сделки",
    ENTRY_COOLDOWN_INVALID: "некорректно задана пауза между входами",
    ENTRY_QUOTA_HISTORY_UNKNOWN: "дневная история заявок требует сверки",
    ENTRY_QUOTA_EXHAUSTED: "достигнут дневной лимит входов",
    DAILY_LOSS_CLOCK_BEFORE_HISTORY: "дата учёта убытков опережает текущую сессию",
    DAILY_LOSING_TRADES_LIMIT: "достигнут дневной лимит убыточных сделок",
    ENTRY_WINDOW_CLOSED: "окно новых входов закрыто",
    SESSION_SCHEDULE_CLOSED: "вход закрыт по расписанию биржи",
    INTRADAY_WINDOW_CLOSED: "закрыто внутридневное окно новых входов",
    RISK_ENTRY_HALTED: "блок риска остановил новые входы",
    RISK_MARKET_CLOSED: "рынок закрыт по торговым часам блока риска",
    RISK_BLACKOUT_DATE: "в настройках риска запрещены новые входы на эту дату",
    PROACTIVE_BUDGET_BLOCKED: "дневной бюджет закрыл входы",
    ADAPTIVE_REVIEW_REQUIRED: "адаптивный размер требует проверки",
    CLOSED_TRADE_PUBLICATION_PENDING: "закрытая сделка ожидает записи в историю",
    ENTRY_HISTORY_UNVERIFIED: "история позиции и комиссии требуют сверки",
    ORDER_HISTORY_RECONCILIATION: "история заявок и исполнений требует сверки",
    WORKING_ORDER_SYNC_PENDING: "движок ждёт повторной сверки рабочих заявок",
    ACCOUNTING_RECONCILIATION: "учёт требует сверки с брокером",
    ORDER_OUTCOME_UNCERTAIN: "брокер ещё не подтвердил исход заявки",
    FILL_JOURNAL_BLOCKED: "журнал исполнений требует сверки"
  };
  const admissionReads = new WeakMap();

  function admissionText(state, ticker, now) {
    const captured = Date.parse(state?.at);
    if (state?.schema !== "local-execution-status-v1" || state.ticker !== ticker ||
        state.readOnly !== true || state.executionAuthorized !== false ||
        !Number.isFinite(captured) || Math.abs(now - captured) > 15000 ||
        !Array.isArray(state.restrictions) || state.totalRestrictions !== state.restrictions.length ||
        state.restrictions.some(row => row.scope !== "*" && row.scope !== ticker)) return "";
    const stamp = " · " + clock.format(captured) + " МСК";
    if (state.status === "UNAVAILABLE" && !state.engineAvailable) return "Торговый движок недоступен" + stamp;
    if (state.engineAvailable !== true) return "";
    if (state.status === "PRECHECK_REQUIRED" && state.restrictions.length === 0) {
      return "Перед заявкой нужна проверка исполнения" + stamp;
    }
    if (state.status !== "BLOCKED" || !state.restrictions.length) return "";
    const details = {
      ENTRY_WINDOW_CLOSED: state.entryWindow?.configuredReason,
      SESSION_SCHEDULE_CLOSED: state.entryWindow?.scheduleReason,
      INTRADAY_WINDOW_CLOSED: state.entryWindow?.scheduleReason,
      PROACTIVE_BUDGET_BLOCKED: state.proactiveBudgetReason
    };
    const reasons = [...new Set(state.restrictions.map(row => {
      const detail = Object.hasOwn(details, row.code) && details[row.code];
      return typeof detail === "string" && detail.trim() && detail.length <= 250 ? detail :
        Object.hasOwn(entryRestrictions, row.code) ? entryRestrictions[row.code] : "движок сообщил об ограничении";
    }))];
    return "Новые входы закрыты · " + reasons.join(" · ") + stamp;
  }

  async function checkAdmission(host, ticker, report, refresh) {
    const node = host?.querySelector("[data-cycle-admission]");
    if (!node || !ticker) return;
    const key = ticker + "|" + (report?.completedAt || report?.at || "");
    const previous = admissionReads.get(host);
    const startedAt = Date.now();
    if (previous?.ticker === ticker && (previous.pending || startedAt - previous.startedAt < 5000)) {
      previous.key = key;
      return;
    }
    if (previous?.key === key && !refresh) return;
    previous?.controller.abort();
    const controller = new AbortController();
    const current = {key, ticker, controller, startedAt, pending: true};
    admissionReads.set(host, current);
    node.hidden = false;
    if (previous?.ticker !== ticker) node.textContent = "Проверяем ограничения на новые входы…";
    const timeout = setTimeout(() => controller.abort(), 5000);
    try {
      const response = await fetch("/api/execution/status?" + new URLSearchParams({ticker}), {
        cache: "no-store", signal: controller.signal
      });
      if (!response.ok) throw new Error("execution status unavailable");
      const message = admissionText(await response.json(), ticker, Date.now());
      if (!message) throw new Error("invalid execution status");
      if (admissionReads.get(host) === current && node.textContent !== message) node.textContent = message;
    } catch {
      if (admissionReads.get(host) === current) node.textContent = "Текущие ограничения на вход не подтверждены";
    } finally {
      current.pending = false;
      clearTimeout(timeout);
    }
  }

  function cancelAdmission(host) {
    const current = admissionReads.get(host);
    admissionReads.delete(host);
    current?.controller.abort();
  }

  function signal(value, score) {
    if (!value || !Number.isFinite(score)) return "Сигнал отсутствует";
    return value.toLocaleLowerCase("ru-RU") + " · балл " + number.format(score);
  }

  function action(row) {
    const side = row.isBuy ? "покупка" : "продажа";
    const quantity = row.shares > 0 ? " · " + number.format(row.shares) + " шт." : "";
    const id = row.entryDecisionId;
    const decision = typeof id === "string" && /^[0-9a-f]{64}$/.test(id) ? " · решение входа " + id.slice(0, 12) : "";
    return (row.entry ? "Вход" : "Выход") + " · " + side + quantity + decision;
  }

  function outcome({outcome: code, adaptiveLimit: limit, entryDeadline}) {
    if (Object.hasOwn(outcomes, code)) {
      const text = outcomes[code];
      const cutoff = Date.parse(entryDeadline);
      if (code === "confirmation_after_entry_cutoff" && Number.isFinite(cutoff)) {
        return text + " · входы до " + candleClock.format(cutoff) + " МСК";
      }
      if (code === "confirmation_entry_window_closed" && Number.isFinite(cutoff)) {
        return "Окно новых входов закрылось в " + candleClock.format(cutoff) + " МСК";
      }
      if (code === "confirmation_restart_expired" && Number.isFinite(cutoff)) {
        return "К проверке после перезапуска срок подтверждения истёк в " + candleClock.format(cutoff) + " МСК";
      }
      if ((code === "adaptive_cap_below_minimum" || code === "adaptive_cap_exceeded") &&
          Number.isFinite(limit?.capacityRub) && Number.isFinite(limit?.requiredRub) &&
          limit.capacityRub >= 0 && limit.requiredRub > limit.capacityRub &&
          Number.isFinite(limit.scale) && limit.scale > 0 && limit.scale < 1) {
        return text + " · лимит " + rubles.format(limit.capacityRub) +
          " · требуется " + rubles.format(limit.requiredRub) + " · размер " + percent.format(limit.scale);
      }
      return text;
    }
    if (code?.startsWith("monte_carlo_gate:")) {
      return "Вход отклонён оценкой риска · " + code.slice("monte_carlo_gate:".length);
    }
    return inputIssue(code) || code || "Результат недоступен";
  }

  function gateText(refusal) {
    const reason = refusal.reason;
    return inputIssue(reason) || reason || (Object.hasOwn(gates, refusal.gate) ? gates[refusal.gate] :
      refusal.gate ? "Сработал фильтр «" + refusal.gate + "»" : "Причина отказа не записана");
  }

  function gate(refusal) {
    const direction = refusal.direction === "лонг" ? "Лонг" : refusal.direction === "шорт" ? "Шорт" : "";
    return direction ? direction + " · " + gateText(refusal) : gateText(refusal);
  }

  function inputIssue(code) {
    return Object.hasOwn(inputIssues, code) ? inputIssues[code] : "";
  }

  function longRefusal(row) {
    return row.rejections?.find(item => item?.direction === "лонг" && (item.gate || item.reason));
  }

  function confirmationOutcome(ended, row) {
    const text = outcome(ended);
    if (ended.outcome !== "confirmation_entry_not_proposed") return text;
    const direction = ended.kindRu === "вход в лонг" ? "лонг" : ended.kindRu === "открытие шорта" ? "шорт" : "";
    const refusal = row.rejections?.find(item => item?.direction === direction && (item.gate || item.reason));
    const reason = (refusal && gateText(refusal)) || inputIssue(row.inputsIssue);
    if (reason) return text + " · " + reason;
    return row.adjustedSignal === "НЕ ТОРГОВАТЬ" ? text + " · сигнал «Не торговать»" : text;
  }

  function entryProgress(row, isBuy, showAction = false) {
    const matchingEntry = action => action?.isBuy === isBuy && action?.entry;
    const executed = row.execution?.findLast(matchingEntry);
    if (executed) return outcome(executed) + (showAction ? " · " + action(executed) : "");
    const waitingKind = isBuy ? "enterLong" : "enterShort";
    if (row.awaiting?.some(waiting => waiting?.kind === waitingKind)) {
      return isBuy ? "Ждали подтверждения покупки" : "Ждали подтверждения шорта";
    }
    const kind = isBuy ? "вход в лонг" : "открытие шорта";
    const ended = row.confirmationEnds?.findLast(item => item?.kindRu === kind);
    if (ended) return confirmationOutcome(ended, row);
    if (row.strategyActions?.some(matchingEntry)) return "Стратегия предложила вход. Итог обработки не записан";
    return "";
  }

  function entryResult(row, direction) {
    if (!row || (direction !== 1 && direction !== -1)) return "Итог входа не записан";
    const progress = entryProgress(row, direction === 1, true);
    if (progress) return progress;
    const side = direction === 1 ? "лонг" : "шорт";
    const refusal = row.rejections?.findLast(item => item?.direction === side && (item.gate || item.reason));
    return (refusal && gateText(refusal)) || inputIssue(row.inputsIssue) || "Итог входа не записан";
  }

  function buySignalResult(row) {
    const progress = entryProgress(row, true);
    if (progress) return progress;
    const refusal = longRefusal(row);
    if (refusal) {
      return (refusal.gate === "дедлайн" && refusal.reason) || inputIssue(refusal.reason) ||
        (Object.hasOwn(gates, refusal.gate) ? gates[refusal.gate] : gateText(refusal));
    }
    return inputIssue(row.inputsIssue) || "Заявка на покупку не предложена";
  }

  function buySignalGroups(report) {
    const total = report?.observation?.buySignals;
    if (report?.observation?.state !== "completed" || !Number.isSafeInteger(total) || total < 1 ||
        !Array.isArray(report.symbols)) return null;

    const attributed = report.symbols.some(row => typeof row?.countedBuy === "boolean");
    const tickers = new Set();
    const groups = new Map();
    for (const row of report.symbols) {
      const counted = attributed ? row?.countedBuy === true : row?.adjustedSignal === "ПОКУПАТЬ" && !row.inputsIssue;
      if (!counted || typeof row.ticker !== "string" || !row.ticker || tickers.has(row.ticker)) continue;
      tickers.add(row.ticker);
      const label = buySignalResult(row);
      if (!groups.has(label)) groups.set(label, []);
      groups.get(label).push(row.ticker);
    }
    if (tickers.size > total) return null;
    return {total, recorded: tickers.size, groups: [...groups]
      .map(([label, names]) => [label, names.sort()])
      .sort(([labelA, a], [labelB, b]) => b.length - a.length || labelA.localeCompare(labelB, "ru-RU"))};
  }

  function renderBuySignals(host, report) {
    if (!host) return;
    const result = buySignalGroups(report);
    const signature = result ? JSON.stringify(result) : "";
    host.hidden = !result;
    if (host.dataset.buySignals === signature) return;
    host.dataset.buySignals = signature;
    const summary = host.querySelector("summary");
    const list = host.querySelector("ul");
    summary.textContent = result ? "Решения по сигналам покупки · " + (result.recorded === result.total ? number.format(result.total) :
      `${number.format(result.recorded)} из ${number.format(result.total)} с данными`) : "";
    const fragment = document.createDocumentFragment();
    for (const [label, tickers] of result?.groups || []) {
      const item = document.createElement("li");
      const reason = document.createElement("span");
      reason.className = "fw-semibold";
      reason.textContent = label + " · " + number.format(tickers.length);
      const symbols = document.createElement("div");
      symbols.className = "d-flex flex-wrap gap-2";
      for (const ticker of tickers) {
        const link = document.createElement("a");
        link.href = "/?" + new URLSearchParams({ticker}) + "#marketSec";
        link.dataset.cycleTicker = ticker;
        link.textContent = ticker;
        symbols.append(link);
      }
      item.append(reason, symbols);
      fragment.append(item);
    }
    list.replaceChildren(fragment);
  }

  function confirmationBar(waiting) {
    const at = Date.parse(waiting?.nextBarCloseAt);
    return waiting?.closedBars && Number.isFinite(at) ? "Свеча с закрытием в " + candleClock.format(at) + " МСК" : "";
  }

  function confirmationWindowEnded(waiting, now) {
    const deadline = Date.parse(waiting?.nextBarDeadline);
    return waiting?.closedBars && Number.isFinite(deadline) && now > deadline;
  }

  function summary(report, ticker) {
    const at = Date.parse(report?.completedAt || report?.at);
    if (!Number.isFinite(at) || !Array.isArray(report.symbols)) return null;
    const row = report.symbols.find(item => item.ticker === ticker);
    if (!row) return null;
    const last = row.execution?.at(-1);
    const endedConfirmation = row.confirmationEnds?.at(-1);
    let text = "Сигнал не привёл к заявке";
    if (last) text = outcome(last);
    else if (row.awaiting?.length) {
      const now = Date.now();
      const ended = row.awaiting.every(waiting => confirmationWindowEnded(waiting, now));
      text = report.restored || ended ? "Сигнал ждал подтверждения" : "Ожидается подтверждение сигнала";
      if (!report.restored && !ended && row.awaiting.some(waiting => waiting.resumed)) text += " · серия восстановлена после перезапуска";
      const next = row.awaiting.map(confirmationBar).find(Boolean);
      if (next) text += " · " + next;
    }
    else if (endedConfirmation) text = confirmationOutcome(endedConfirmation, row);
    else if (row.rejections?.length) text = gate(row.rejections[0]);
    else if (row.inputsIssue) text = inputIssue(row.inputsIssue) || "Данные для входа недоступны";
    else if (row.adjustedSignal === "НЕ ТОРГОВАТЬ") text = "Не торговать";
    return {text, at: time.format(at) + " МСК", clock: clock.format(at) + " МСК", restored: report.restored === true};
  }

  function column(label, lines, state = "") {
    const block = document.createElement("div");
    if (state) block.dataset.decisionState = state;
    const term = document.createElement("dt");
    term.className = "small text-body-secondary fw-normal";
    term.textContent = label;
    const detail = document.createElement("dd");
    detail.className = "mb-0 small text-break";
    for (const [index, line] of lines.entries()) {
      const value = document.createElement("div");
      if (index === 0 && state) value.className = "cycle-decision-primary";
      value.textContent = line;
      detail.append(value);
    }
    block.append(term, detail);
    return block;
  }

  function currentNote(activity, hasDecision) {
    if (activity?.readFailed) {
      return hasDecision ? "Не удалось обновить состояние. Показано сохранённое решение." : "Не удалось прочитать состояние торгового цикла.";
    }
    if (activity?.observation?.state === "completed" || typeof activity?.message !== "string") return "";
    const message = activity.message.trim();
    return message ? message[0].toLocaleUpperCase("ru-RU") + message.slice(1) : "";
  }

  function marketLines(row, closedSandboxCandles) {
    const lines = [];
    const bars = Array.isArray(row.marketBars) ? row.marketBars : [];
    for (const [index, bar] of bars.entries()) {
      const begin = Date.parse(bar?.barBegin), received = Date.parse(bar?.observedAt);
      const interval = bar?.intervalMinutes;
      if (!Number.isFinite(begin) || !Number.isFinite(received) || begin > received ||
          !Number.isSafeInteger(interval) || interval < 1 || interval > 1440) continue;
      if (index === 0 && row.inputsIssue === "entry_source_bar_expired" && closedSandboxCandles && interval === 5) {
        const step = interval * 60 * 1000;
        const closedAt = begin + step;
        const expiredAt = Date.parse(row.freshM5ExpiredAt);
        if (Number.isFinite(expiredAt) && closedAt <= received && received <= expiredAt) {
          lines.push("Последняя M5 закрылась " + time.format(closedAt) + " МСК");
          lines.push("Свеча получена в " + clock.format(received) + " МСК");
          lines.push("Срок для входа истёк в " + clock.format(expiredAt) + " МСК до решения");
          continue;
        }
        const expected = Math.floor(received / step) * step;
        if (begin % step === 0 && closedAt < expected) {
          lines.push("Последняя M5 закрылась " + time.format(closedAt) + " МСК");
          lines.push("К " + clock.format(received) + " МСК Sandbox не вернула M5 с закрытием в " + clock.format(expected));
          continue;
        }
      }
      const timeframe = interval === 1440 ? "D1" : interval % 60 === 0 ? "H" + interval / 60 : "M" + interval;
      const role = index === 0 ? "Рабочая свеча " : "Контекст ";
      lines.push(role + timeframe + " · начало " + time.format(begin) + " · получена " + time.format(received) + " МСК");
    }
    return lines.length ? lines : ["Время исходной свечи недоступно"];
  }

  function renderAIComponents(host, row) {
    const panel = host.querySelector("[data-cycle-ai]");
    if (!panel) return;
    panel.hidden = !row;
    const list = panel.querySelector("ul");
    list.replaceChildren();
    if (!row) return;
    for (const component of row.aiComponents || []) {
      const item = document.createElement("li");
      const descriptions = {
        not_configured: "Вне торгового набора",
        not_evaluated: inputIssue(row.inputsIssue) || "Цикл не получил расчёт по бумаге",
        unavailable: component.issue || "Источник недоступен"
      };
      const result = component.status === "evaluated"
        ? signal(component.signal, component.score)
        : descriptions[component.status] || "Статус расчёта неизвестен";
      item.textContent = component.name + " · " + result;
      list.append(item);
    }
    const archive = panel.querySelector("p");
    archive.hidden = list.childElementCount > 0;
  }

  function render(host, report, ticker, activity) {
    const renderedAt = report?.completedAt || report?.at;
    const at = Date.parse(renderedAt);
    const restored = report?.restored === true;
    const stamp = Number.isFinite(at) ? renderedAt + "|" + ticker + "|" + restored : "";
    const note = host.querySelector("time");
    const grid = host.querySelector("dl");
    const state = host.querySelector("[data-cycle-note]");
    const row = stamp && Array.isArray(report.symbols) && report.symbols.find(item => item.ticker === ticker);
    const status = currentNote(activity, Boolean(row));
    const fallback = stamp && ticker ? ticker + " отсутствует в последнем завершённом цикле." : "Нет данных завершённого торгового цикла.";
    const message = row ? status : [fallback, status].filter(Boolean).join(" ");
    if (state.textContent !== message) state.textContent = message;
    state.hidden = !message;
    if (host.dataset.snapshot === stamp) return;
    host.dataset.snapshot = stamp;
    grid.replaceChildren();
    const title = restored ? "Сохранённый цикл" : "Последний завершённый цикл";
    note.textContent = stamp ? title + " · " + time.format(at) + " МСК" : "";
    if (stamp) note.dateTime = renderedAt;
    else note.removeAttribute("datetime");
    grid.hidden = !row;
    renderAIComponents(host, row);
    if (!row) return;

    const baseline = [row.inputsIssue
      ? (inputIssue(row.inputsIssue) || "Рыночные данные для входа недоступны")
      : signal(row.signal, row.score)];
    if (!row.inputsIssue && row.adjustedSignal &&
        (row.adjustedSignal !== row.signal || row.adjustedScore !== row.score)) {
      baseline.push("С учётом поправок · " + signal(row.adjustedSignal, row.adjustedScore));
    }
    if (row.strategy) baseline.push(row.strategy);
    if (row.regime) baseline.push(row.regime);
    const decisions = row.strategyActions || [];
    const refusals = row.rejections || [];
    const adjusted = [];
    const explained = new Set();
    for (const decision of decisions) {
      adjusted.push(decision.reason ? action(decision) + " · " + decision.reason : action(decision));
      if (decision.reason) explained.add(decision.reason);
    }
    let decisionState = "proposed";
    if (!decisions.length) {
      if (refusals.length) {
        decisionState = "blocked";
        const entry = refusals.every(refusal => refusal.direction === "лонг" || refusal.direction === "шорт");
        adjusted.push(entry ? "Вход отклонён" : "Действие отклонено");
      } else {
        decisionState = "idle";
        adjusted.push(row.inputsIssue ? "Данных для решения недостаточно" : "Заявка не предложена");
      }
    }
    for (const rejection of refusals) adjusted.push(gate(rejection));

    const execution = (row.execution || []).map(item =>
      action(item) + (item.reason && !explained.has(item.reason) ? " · " + item.reason : "") + " · " + outcome(item));
    for (const ended of row.confirmationEnds || []) {
      const bar = Date.parse(ended.lastBar);
      const basis = ended.strategy ? " · " + ended.strategy : "";
      const source = Number.isFinite(bar) ? " · начало последней свечи " + time.format(bar) + " МСК" : "";
      execution.push(ended.kindRu + basis + " · подтверждение остановлено на " + ended.streak + " из " + ended.need +
        source + " · " + confirmationOutcome(ended, row));
    }
    for (const waiting of row.awaiting || []) {
      const unit = waiting.closedBars ? " закрытых свечей" : " циклов";
      const next = confirmationBar(waiting) || (waiting.waitingForBar
        ? (restored ? "Ожидалась следующая свеча" : "Ждём следующую свечу") : "");
      const basis = waiting.strategy ? " · " + waiting.strategy : "";
      const resumed = waiting.resumed && !restored ? " · серия восстановлена после перезапуска" : "";
      execution.push(waiting.kindRu + basis + " · " + waiting.streak + " из " + waiting.need + unit + resumed + (next ? " · " + next : ""));
    }
    if (!execution.length) execution.push(decisions.length
      ? "Исход исполнения не записан"
      : "В этом цикле заявка не сформирована");
    grid.append(column("Рыночные данные", marketLines(row, report.observation?.closedSandboxCandles === true)), column("Сигнал стратегий", baseline),
      column("Решение после фильтров", adjusted, decisionState), column("Передача в исполнение", execution));
  }

  window.TraderTipCycleDecision = {render, summary, inputIssue, checkAdmission, cancelAdmission, renderBuySignals, confirmationBar, entryResult};
})();
