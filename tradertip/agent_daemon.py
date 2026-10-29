#!/usr/bin/env python3
# agent_daemon.py — реалтайм-торгующий агент поверх /api/agent/* (tradertip).
# Цикл 30 с: скрининг → вход по дисциплине → мгновенная защита (стоп/тейк
# исполняет движок через agentProtects) → ведение (безубыток, time-stop,
# вечерний рез 18:30). Журнал решений — data/agent-daemon.log.
# Дисциплина (TOP-500 + правила системы): композит-гейт, ликвидность,
# RVOL, тренд/HTF, без усреднений, cooldown после убытка, лимит сделок дня.
import json, time, os, sys, urllib.request

BASE = "http://127.0.0.1:8080"
LOG = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data", "agent-daemon.log")
STATE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data", "agent-daemon-state.json")
LOCK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data", "agent-daemon.lock")

# ⛔ KILL-SWITCH (поручение владельца 20–27.10.2026, повторное): торговать должен
# ТОЛЬКО торговый движок tradertip. Демон-агент не стартует, пока существует
# файл-замок: даже если plist вернут в LaunchAgents, демон выйдет сразу и не
# сделает ни одной сделки. Разблокировать может ТОЛЬКО владелец:
#   rm /Users/edudorov/go/src/gitlab.ozon.ru/oms/go/soft/tradertip/data/AGENT-DISABLED.lock
_KILL = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data", "AGENT-DISABLED.lock")
if os.path.exists(_KILL):
    print(f"=== демон-агент ЗАБЛОКИРОВАН: торговля агентом запрещена владельцем "
          f"(торгует только движок tradertip). Замок: {_KILL} — снять может только владелец: rm {_KILL} ===",
          flush=True)
    sys.exit(0)

BUDGET = 35000.0        # ₽ на позицию (~0.24% капитала)
MAX_POS = 2             # одновременные позиции агента
MAX_ENTRIES = 5         # лимит входов за день
COOLDOWN_MIN = 60       # пауза после убытка (мин): per-ticker И ГЛОБАЛЬНАЯ
                        # (разбор 21.10: cooldown никогда не ставился — словарь
                        # cd только чистился; POSI стоп 12:17 → PHOR вошёл
                        # 12:17:40, AKRN 12:40 — 3 стопа за час)
MIN_COMP = 0.30         # минимальный композит входа вне риск-оффа (разбор
                        # 21.10: все 5 входов с комп 0.17–0.46 убыточны;
                        # RAGR 0.17 — вход по одному ИИ-score без подтверждения
                        # стратегий; LSRG +693 20.10 при 0.31 — порог сохраняет)
BREADTH_MIN = 0.35      # риск-офф порог: НИЖЕ — новых входов НЕТ (разбор 15.10:
                        #  лонги в медвежьем дне умирают сползанием: CNRU/SNGSP)
RISKOFF_UNBLOCK = 0.45  # возврат входов после риск-оффа только с 0.45 (гистерезис;
                        # разбор 20.10: breadth флаттерит 0.35↔0.51 — без гистерезиса
                        # вход разрешается каждый второй цикл на самой границе)
RISKOFF_COMP = 0.25     # (устарел, оставлен для совместимости)
STOP_PCT = 0.008        # стоп −0.8%
TAKE_PCT = 0.017        # тейк +1.7% (R:R ≈ 2:1)
BE_PCT = 0.010          # перенос стопа в безубыток от +1%
TS_MIN = 180            # time-stop агента, минут
EOD_HOUR = 18           # час вечернего реза (до закрытия осн. сессии 18:50)
EOD_MIN = 25
NO_ENTRY_HOUR = 18      # НОВЫЕ входы после 18:00 запрещены (разбор 15.10: SMLT
NO_ENTRY_MIN = 0        #  куплен 19:45 и зарезан 19:46 — чистый churn)

def acquire_lock():
    """Замок одного экземпляра (зеркало py-run.lock ИИ2): PID + время. Второй
    демон на том же счёте двоит заявки (инцидент 16.10.2026 VSEH/GAZP: два
    экземпляра продали 434 шт шесть раз и вошли в GAZP дважды). Замок с мёртвым
    PID или старше 3 ч перехватывается."""
    now = time.time()
    try:
        txt = open(LOCK).read()
        pid_s, _, ts_s = txt.partition("|")
        pid = int(pid_s.strip() or 0); ts = float(ts_s.strip() or 0)
        alive = pid > 0
        if alive:
            try: os.kill(pid, 0)
            except OSError: alive = False
        if alive and now - ts < 3 * 3600:
            print(f"демон-агент уже запущен (PID {pid}) — выхожу", flush=True)
            sys.exit(0)
    except (ValueError, OSError):
        pass
    with open(LOCK, "w") as f:
        f.write(f"{os.getpid()}|{now}")


def log(msg):
    line = f"{time.strftime('%H:%M:%S')} {msg}"
    print(line, flush=True)
    try:
        with open(LOG, "a") as f: f.write(line + "\n")
    except OSError: pass

def api(path, body=None):
    try:
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(BASE + path, data=data,
            headers={"Content-Type": "application/json"} if body else {})
        with urllib.request.urlopen(req, timeout=8) as r:
            return json.loads(r.read())
    except urllib.error.HTTPError as e:
        try: body = e.read().decode()[:120]
        except Exception: body = ""
        log(f"ОШИБКА API {path}: HTTP {e.code} {body}")
        return None
    except Exception as e:
        log(f"ОШИБКА API {path}: {e}")
        return None

def load_state():
    try:
        return json.load(open(STATE))
    except Exception:
        return {"entries": {}, "cooldown": {}}

def save_state(st):
    try: json.dump(st, open(STATE, "w"))
    except OSError: pass

def day_key(): return time.strftime("%Y-%m-%d")

def agent_positions():
    d = api("/api/agent/positions") or {}
    return [p for p in d.get("positions", []) if p.get("owner") == "agent"]

def screen():
    u = api("/api/agent/universe")
    m = api("/api/agent/market")
    if not u or not m: return None, None
    breadth = m.get("breadth", 0)
    cands = []
    for x in u.get("universe", []):
        if (x.get("error") or x.get("tradeBlocked") or x.get("signal") != "ПОКУПАТЬ"
                or x.get("position", 0) != 0 or x.get("price", 0) < 20):
            continue
        sm = x.get("strats") or {}
        comp = sm.get("композит", 0)
        if (x.get("score", 0) >= 0.75 and x.get("rvol", 0) >= 1.3
                and x.get("turnover", 0) >= 50000 and x.get("trendOK") and x.get("htfOK")
                and comp >= (max(RISKOFF_COMP, MIN_COMP) if breadth < BREADTH_MIN else MIN_COMP)):
            cands.append((x, comp))
    cands.sort(key=lambda t: -t[0].get("score", 0))
    return breadth, cands

def enter(x, comp, breadth, st):
    tk = x["ticker"]; price = x["price"]
    pc = api("/api/agent/precheck", {"ticker": tk, "side": "buy", "budget": BUDGET})
    qty = (pc or {}).get("suggestedQty", 0)
    if not pc or not pc.get("ok") or qty <= 0:
        log(f"{tk}: precheck отклонил {(pc or {}).get('reasons')}")
        return
    r = api("/api/agent/order", {"ticker": tk, "side": "buy", "qty": qty, "price": round(price, 2),
        "reason": f"демон-агент: score {x.get('score'):.2f}, композит {comp:.2f}, RVOL {x.get('rvol'):.1f}, "
                  f"обор {x.get('turnover',0)/1e3:.0f}k/мин, breadth {breadth:.2f}, тренд/HTF вверх"})
    if r and r.get("ok"):
        avg = r.get("price") or price
        stop = round(avg * (1 - STOP_PCT), 2); take = round(avg * (1 + TAKE_PCT), 2)
        time.sleep(2)
        p = api("/api/agent/protect", {"ticker": tk, "stop": stop, "take": take})
        st["entries"][day_key()] = st["entries"].get(day_key(), 0) + 1
        save_state(st)
        log(f"ВХОД {tk} {qty} шт @ {avg} (комп {comp:.2f}, rvol {x.get('rvol'):.1f}) "
            f"→ защита stop {stop}/take {take}: {p and p.get('ok')}")

def manage(pos, st):
    tk = pos["ticker"]; avg = pos["avgPrice"]; price = pos.get("price") or 0
    qty = pos["qty"]; held = pos.get("held", "")
    if price <= 0 or avg <= 0: return
    pnl_pct = (price / avg - 1) * (1 if qty > 0 else -1)
    mins = 0
    try:
        h, m = held.replace("s", "").split("h")
        if "m" in h: h, m = h.split("m")
        mins = int(h) * 60 + int(m)
    except Exception: pass
    now = time.localtime()
    eod = (now.tm_hour > EOD_HOUR) or (now.tm_hour == EOD_HOUR and now.tm_min >= EOD_MIN)
    if eod and pnl_pct * 100 < 0.3:
        api("/api/agent/order", {"ticker": tk, "side": "sell" if qty > 0 else "buy", "qty": abs(qty),
            "reason": "демон-агент: вечерний рез 18:30 — не держим минус/флэт на ночь"})
        log(f"EOD-рез {tk}: P/L {pnl_pct*100:+.2f}% — выход")
        return
    if mins >= TS_MIN and pnl_pct * 100 < 0:
        api("/api/agent/order", {"ticker": tk, "side": "sell" if qty > 0 else "buy", "qty": abs(qty),
            "reason": f"демон-агент: time-stop {mins} мин в минусе ({pnl_pct*100:+.2f}%) — выход"})
        log(f"TIME-STOP {tk} ({mins} мин, {pnl_pct*100:+.2f}%) — выход")
        return
    if pnl_pct * 100 >= BE_PCT * 100:  # перенос стопа в безубыток
        # RU-комментарий: безубыток блокирует +0.6%, а не +0.2% (разбор октября:
        # средний плюс +131₽ против среднего минуса −510₽ — стоп на avg*1.002
        # срезал позиции, выросшие на +1%, почти в ноль при первом откате).
        be = round(avg * 1.006, 2)
        api("/api/agent/protect", {"ticker": tk, "stop": be, "take": round(avg * (1 + TAKE_PCT), 2)})
        log(f"БЕЗУБЫТОК {tk}: стоп → {be} (P/L {pnl_pct*100:+.2f}%)")

def main():
    acquire_lock()
    log("=== демон-агент запущен (цикл 30 с, сборка 21.10: глобальный cooldown после убытка, мин. композит 0.30) ===")
    st = load_state()
    if st.get("day") != day_key():
        st = {"day": day_key(), "entries": {day_key(): 0}, "cooldown": {}}
        save_state(st)
    while True:
        st = load_state()
        if st.get("day") != day_key():
            st = {"day": day_key(), "entries": {day_key(): 0}, "cooldown": {}}
        pos = agent_positions()
        # RU-комментарий: риск-офф с гистерезисом — блокируем ниже 0.35,
        # снимаем только с 0.45 (st["riskoff_logged"] = "в риск-оффе").
        in_riskoff = bool(st.get("riskoff_logged"))
        for p in pos: manage(p, st)
        pos = agent_positions()  # после резов
        breadth, cands = screen()
        if cands is None:
            time.sleep(30); continue
        held = {p["ticker"] for p in pos}
        now = time.time()
        cd = {t: v for t, v in st.get("cooldown", {}).items() if now - v < COOLDOWN_MIN * 60}
        st["cooldown"] = cd; save_state(st)
        lt = time.localtime()
        no_entry_window = (lt.tm_hour > NO_ENTRY_HOUR) or (lt.tm_hour == NO_ENTRY_HOUR and lt.tm_min >= NO_ENTRY_MIN)
        if breadth is not None and breadth < BREADTH_MIN and not no_entry_window:
            if not st.get("riskoff_logged"):
                log(f"РИСК-ОФФ: breadth {breadth:.2f} < {BREADTH_MIN} — новые входы закрыты до улучшения фона")
                st["riskoff_logged"] = True; save_state(st)
        elif no_entry_window:
            if not st.get("noentry_logged"):
                log("НОВЫЕ ВХОДЫ ЗАКРЫТЫ до 10:00 (после 18:00 только ведение позиций)")
                st["noentry_logged"] = True; save_state(st)
        # дневной стоп: реализованный P/L агента за сегодня ≤ −1500₽ → не торгуем до завтра
        day_pnl = 0.0
        h = None  # RU-комментарий: если API упал ниже, h должен существовать (иначе NameError убивает цикл)
        try:
            h = api("/api/agent/history?limit=50") or {}
            for t in h.get("trades", []):
                if (t.get("strategy") == "ИИ-агент" and (t.get("exitTime") or "")[:10] == day_key()):
                    day_pnl += t.get("pnl", 0)
        except Exception:
            pass
        # ГЛОБАЛЬНЫЙ cooldown после убытка (разбор 21.10): реализованный P/L
        # дня просел → только что закрылся стоп/минус — пауза ВСЕМ входам на
        # COOLDOWN_MIN, не только пострадавшему тикеру. Раньше cd только
        # чистился и НИКОГДА не наполнялся: POSI стоп 12:17 → PHOR 12:17:40.
        prev_pnl = st.get("day_pnl", day_pnl)
        if day_pnl < prev_pnl - 1.0:  # новый реализованный минус (порог — погрешность копеек)
            cd["*"] = now
            for t in (h or {}).get("trades", []):
                if (t.get("strategy") == "ИИ-агент" and (t.get("exitTime") or "")[:10] == day_key()
                        and t.get("pnl", 0) < 0):
                    cd[t.get("ticker")] = now
            log(f"COOLDOWN: реализован убыток ({day_pnl:+.0f}₽) — пауза входам {COOLDOWN_MIN} мин")
            st["cooldown"] = cd; save_state(st)
        st["day_pnl"] = day_pnl; save_state(st)
        if day_pnl <= -1500:
            if not st.get("dailystop_logged"):
                log(f"ДНЕВНОЙ СТОП: реализовано {day_pnl:+.0f}₽ — новые входы закрыты до завтра (позиции ведутся)")
                st["dailystop_logged"] = True; save_state(st)
        elif breadth is not None:
            if st.get("riskoff_logged") and breadth >= RISKOFF_UNBLOCK:
                st["riskoff_logged"] = False; save_state(st)
            if st.get("noentry_logged") and not no_entry_window:
                st["noentry_logged"] = False; save_state(st)
            # БЛОКИРУЮЩИЕ проверки (инцидент 16.10.2026: no_entry_window
            # только логировался, и демон покупал после 18:00 — SMLT 19:45
            # зарезан 19:46, SIBN/BANEP/GAZP/VSEH/MGNT до 21:00 — чистый churn;
            # инцидент 20.10.2026: risk-off тоже только логировался — DOMRF
            # куплен при breadth 0.21 < 0.35 в медвежьем дне).
            riskoff = (breadth is not None and breadth < BREADTH_MIN) or \
                      (in_riskoff and breadth is not None and breadth < RISKOFF_UNBLOCK)
            if (not no_entry_window and not riskoff and len(pos) < MAX_POS
                    and st["entries"].get(day_key(), 0) < MAX_ENTRIES):
                for x, comp in cands[:3]:
                    if x["ticker"] in held or x["ticker"] in cd or "*" in cd: continue
                    enter(x, comp, breadth, st)
                    break
        time.sleep(30)

if __name__ == "__main__":
    main()
