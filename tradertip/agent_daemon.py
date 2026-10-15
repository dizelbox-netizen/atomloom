#!/usr/bin/env python3
# agent_daemon.py — реалтайм-торгующий агент поверх /api/agent/* (tradertip).
# Цикл 30 с: скрининг → вход по дисциплине → мгновенная защита (стоп/тейк
# исполняет движок через agentProtects) → ведение (безубыток, time-stop,
# вечерний рез 18:30). Журнал решений — data/agent-daemon.log.
# Дисциплина (TOP-500 + правила системы): композит-гейт, ликвидность,
# RVOL, тренд/HTF, без усреднений, cooldown после убытка, лимит сделок дня.
import json, time, os, urllib.request

BASE = "http://127.0.0.1:8080"
LOG = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data", "agent-daemon.log")
STATE = os.path.join(os.path.dirname(os.path.abspath(__file__)), "data", "agent-daemon-state.json")

BUDGET = 35000.0        # ₽ на позицию (~0.24% капитала)
MAX_POS = 2             # одновременные позиции агента
MAX_ENTRIES = 5         # лимит входов за день
COOLDOWN_MIN = 60       # пауза после убытка по тикеру
BREADTH_MIN = 0.35      # риск-офф порог
RISKOFF_COMP = 0.15     # в риск-офф нужен композит выше
STOP_PCT = 0.008        # стоп −0.8%
TAKE_PCT = 0.017        # тейк +1.7% (R:R ≈ 2:1)
BE_PCT = 0.010          # перенос стопа в безубыток от +1%
TS_MIN = 180            # time-stop агента, минут
EOD_HOUR = 18           # час вечернего реза
EOD_MIN = 30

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
                and comp >= (RISKOFF_COMP if breadth < BREADTH_MIN else 0.10)):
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
        be = round(avg * 1.002, 2)
        api("/api/agent/protect", {"ticker": tk, "stop": be, "take": round(avg * (1 + TAKE_PCT), 2)})
        log(f"БЕЗУБЫТОК {tk}: стоп → {be} (P/L {pnl_pct*100:+.2f}%)")

def main():
    log("=== демон-агент запущен (цикл 30 с) ===")
    st = load_state()
    if st.get("day") != day_key():
        st = {"day": day_key(), "entries": {day_key(): 0}, "cooldown": {}}
        save_state(st)
    while True:
        st = load_state()
        if st.get("day") != day_key():
            st = {"day": day_key(), "entries": {day_key(): 0}, "cooldown": {}}
        pos = agent_positions()
        for p in pos: manage(p, st)
        pos = agent_positions()  # после резов
        breadth, cands = screen()
        if cands is None:
            time.sleep(30); continue
        held = {p["ticker"] for p in pos}
        now = time.time()
        cd = {t: v for t, v in st.get("cooldown", {}).items() if now - v < COOLDOWN_MIN * 60}
        st["cooldown"] = cd; save_state(st)
        if len(pos) < MAX_POS and st["entries"].get(day_key(), 0) < MAX_ENTRIES:
            for x, comp in cands[:3]:
                if x["ticker"] in held or x["ticker"] in cd: continue
                enter(x, comp, breadth, st)
                break
        time.sleep(30)

if __name__ == "__main__":
    main()
