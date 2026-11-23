#!/usr/bin/env python3
"""Учёт потребления LLM-запросов (T620).

Источник данных — логи локального o3-прокси ~/.o3-cli/o3_plugin_agent/proxy*.jsonl:
каждый запрос к модели несёт модель, токены (input/output/cache), CLI
(User-Agent) и launch_id. Привязка к задачам ассистента — по окнам
claim→release из state/runtime/agent-loop-*.log.

Команды:
  summary [days]   — сводка по дням и CLI (по умолчанию 7 дней)
  task <id>        — потребление конкретной задачи (например 2026-11-08-T620)
  today            — последние 24 часа + разбивка по задачам

Примеры:
  python3 scripts/llm-usage.py summary 3
  python3 scripts/llm-usage.py task 2026-11-08-T615
"""
import glob
import json
import os
import re
import sys
from collections import defaultdict
from datetime import datetime, timedelta, timezone

HOME = os.path.expanduser("~")
PROXY_GLOB = os.path.join(HOME, ".o3-cli/o3_plugin_agent/proxy*.jsonl")
RUNTIME = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "state/runtime")  # <assistant>/state/runtime

LLM_PATHS = {"/v1/messages", "/v1/chat/completions", "/openai/v1/responses"}
UA_AGENT = [
    (re.compile(r"claude-cli", re.I), "claude"),
    (re.compile(r"claude-code", re.I), "claude"),
    (re.compile(r"opencode", re.I), "opencode"),
    (re.compile(r"codex", re.I), "codex"),
]
CLAIM_RE = re.compile(r"^(\d\d:\d\d:\d\d) ⚡ взял задачу (\S+)")
DONE_RE = re.compile(r"^(\d\d:\d\d:\d\d) ✔ задача (\S+) завершена")


def detect_agent(ua: str) -> str:
    for rx, name in UA_AGENT:
        if rx.search(ua):
            return name
    return (ua.split("/")[0][:16] if ua else "unknown")


def load_requests():
    """[(dt, agent, model, in_toks, out_toks, cache_toks, status, launch_id)]"""
    reqs = []
    for path in sorted(glob.glob(PROXY_GLOB), key=os.path.getmtime):
        with open(path, errors="replace") as f:
            for line in f:
                try:
                    j = json.loads(line)
                except Exception:
                    continue
                if j.get("msg") != "proxy request":
                    continue
                model = j.get("model_id")
                p = j.get("path")
                if p not in LLM_PATHS and not model:
                    continue  # CONNECT-тоннели, поллинг /models, health — не LLM
                try:
                    dt = datetime.fromisoformat(j["time"])
                    # T620 (09.11): прокси пишет локальное время с офсетом
                    # (+03:00), история задач — наивные строки в UTC. Сводим
                    # всё к наивному UTC, иначе атрибуция сессий к окнам
                    # claim->release расходится на сдвиг часового пояса:
                    # закрытые прогоны (старше пары часов) теряли потребление.
                    if dt.tzinfo is not None:
                        dt = dt.astimezone(timezone.utc).replace(tzinfo=None)
                except Exception:
                    continue
                hdrs = j.get("rq-headers") or {}
                ua = " ".join(hdrs.get("User-Agent", []))
                sess = ""
                # T1166 (18.11): codex шлёт сессию в Session-Id (без X-префикса,
                # дублируется в Thread-Id) — без него сессии codex не
                # атрибутируются и весь их usage падает в unknown cost-модуля
                for k in ("X-Claude-Code-Session-Id", "X-Opencode-Session-Id",
                          "X-Session-Id", "Session-Id"):
                    if hdrs.get(k):
                        sess = hdrs[k][0]
                        break
                # T740 (assistant-013, волна 0): полная стоимость — время
                # модели, кэш-запись, вызовы инструментов и повторы. Неизвестное
                # поле = 0-значение по схеме, но CLI-токены вне атрибуции
                # помечает cost-модуль (unknown), не нулём.
                try:
                    retry_n = int((hdrs.get("X-Stainless-Retry-Count") or ["0"])[0])
                except (ValueError, IndexError):
                    retry_n = 0
                reqs.append({
                    "dt": dt,
                    "agent": detect_agent(ua),
                    "model": model or "?",
                    "in": j.get("input_tokens") or 0,
                    "out": j.get("output_tokens") or 0,
                    "cache": j.get("cache_read_tokens") or 0,
                    "cache_w": j.get("cache_write_tokens") or 0,
                    # T740: поле кэша в записи может отсутствовать (не все
                    # модели прокси его пишут) — тогда кэш «неизвестен»,
                    # cost-модуль покажет это отдельно, а не нулём.
                    "cache_seen": "cache_read_tokens" in j or "cache_write_tokens" in j,
                    "status": j.get("status"),
                    "launch": j.get("launch_id") or "",
                    "session": sess,
                    "duration": float(j.get("duration") or 0.0),
                    "ttfb_ms": float(j.get("ttfb_ms") or 0.0),
                    "tool_calls": int(j.get("tool_calls") or 0),
                    "retry": retry_n,
                })
    return reqs


def load_task_windows():
    """{task_id: [(agent_base, start, end_or_None)]} — из истории задач
    (state/tasks/**.md, frontmatter history): claim и терминальные события
    датированы, actor = агент (возможно с #слотом)."""
    windows = defaultdict(list)
    root = os.path.join(os.path.dirname(RUNTIME), "tasks")
    files = glob.glob(os.path.join(root, "*.md")) + \
        glob.glob(os.path.join(root, "*", "*", "*", "*.md"))
    for path in files:
        try:
            head = open(path, errors="replace").read(4096)
        except Exception:
            continue
        if not head.startswith("---"):
            continue
        m = re.search(r"^history:\s*(\[.*\])\s*$", head, re.M)
        if not m:
            continue
        try:
            hist = json.loads(m.group(1))
        except Exception:
            continue
        tid = os.path.basename(path)[:-3]
        for ev in hist:
            actor = ev.get("actor", "")
            base = re.sub(r"#.*$", "", actor)
            if base not in {"claude", "codex", "opencode"}:
                continue
            try:
                t = datetime.fromisoformat(ev["at"]).replace(tzinfo=None)
            except Exception:
                continue
            if ev.get("reason") == "claim":
                windows[tid].append([base, t, None])
            elif ev.get("to") in {"done", "blocked", "open", "dropped"}:
                # закрываем последнее открытое окно этого агента
                for w in reversed(windows[tid]):
                    if w[0] == base and w[2] is None:
                        w[2] = t
                        break
    now = datetime.now(timezone.utc).replace(tzinfo=None)
    for tid, wins in windows.items():
        for w in wins:
            if w[2] is None:
                w[2] = min(w[1] + timedelta(hours=6), now + timedelta(minutes=5))
    return {tid: [tuple(w) for w in wins] for tid, wins in windows.items()}


def load_claims():
    """[(agent_base, dt, task_id)] — все claim-события всех слотов."""
    claims = []
    for tid, wins in load_task_windows().items():
        for agent_base, w_start, _ in wins:
            claims.append((agent_base, w_start, tid))
    return claims


def launch_starts(reqs):
    """{launch_id: первый dt запроса этого launch}"""
    starts = {}
    for r in reqs:
        lid = r["launch"]
        if lid:
            starts.setdefault(lid, r["dt"])
    return starts


def assign_tasks(reqs, windows, starts=None, claims=None):
    """Атрибуция по CLI-сессиям: у каждого прогона свой session id
    (X-Claude-Code-Session-Id / X-Session-Id). Сессия → задача по времени
    первого запроса сессии (самое узкое окно claim→release того же CLI).
    Сессии без подходящего окна — личное потребление владельца."""
    sess_first, sess_agent = {}, {}
    for r in reqs:
        s = r["session"]
        if s:
            sess_agent.setdefault(s, r["agent"])
            if s not in sess_first or r["dt"] < sess_first[s]:
                sess_first[s] = r["dt"]
    sess_task = {}
    for s, t0 in sess_first.items():
        near = None   # окно, чей claim совпал со стартом сессии (±90 c) — точное
        best = None   # иначе самое узкое содержащее окно
        for tid, wins in windows.items():
            for agent_base, w_start, w_end in wins:
                if agent_base != sess_agent[s]:
                    continue
                if w_end < t0 or w_start > t0 + timedelta(minutes=11):
                    continue  # окно началось слишком поздно или уже закрылось
                dur = (w_end - w_start).total_seconds()
                if best is None or dur < best[1]:
                    best = (tid, dur)
                # сессия может стартовать с pre-claim пробы агента (до 10 мин
                # до claim) или чуть позже claim'а
                d = (t0 - w_start).total_seconds()
                if -600 <= d <= 90 and (near is None or abs(d) < abs(near[1])):
                    near = (tid, d)
        sess_task[s] = (near or best or ("",))[0]
    for r in reqs:
        r["task"] = sess_task.get(r["session"], "") if r["session"] else ""


def fmt(n):
    if n >= 1e9:
        return f"{n/1e9:.2f}B"
    if n >= 1e6:
        return f"{n/1e6:.1f}M"
    if n >= 1e3:
        return f"{n/1e3:.0f}k"
    return str(n)


def summary(reqs, days):
    now = datetime.now(timezone.utc).replace(tzinfo=None)
    cut = now - timedelta(days=days)
    per = defaultdict(lambda: [0, 0, 0, 0, 0])  # (day, agent) -> req_ok, req_err, in, out, cache
    for r in reqs:
        if r["dt"] < cut.replace(tzinfo=None):
            continue
        day = r["dt"].strftime("%m-%d")
        k = (day, r["agent"])
        ok = r["status"] == 200
        per[k][0 if ok else 1] += 1
        per[k][2] += r["in"]
        per[k][3] += r["out"]
        per[k][4] += r["cache"]
    print(f"| День | CLI | Запросы OK | Ошибки | Input ток. | Output ток. | Кэш RD |")
    print(f"|---|---|---|---|---|---|---|")
    days_seen = sorted({d for d, _ in per}, reverse=True)
    for day in days_seen:
        agents = sorted({a for d, a in per if d == day})
        for a in agents:
            v = per[(day, a)]
            print(f"| {day} | {a} | {v[0]} | {v[1]} | {fmt(v[2])} | {fmt(v[3])} | {fmt(v[4])} |")
    tot_ok = sum(v[0] for v in per.values())
    tot_err = sum(v[1] for v in per.values())
    tot_in = sum(v[2] for v in per.values())
    tot_out = sum(v[3] for v in per.values())
    print(f"| **Итого** | — | **{tot_ok}** | **{tot_err}** | **{fmt(tot_in)}** | **{fmt(tot_out)}** | — |")


def per_task_table(reqs, cut):
    per = defaultdict(lambda: [0, 0, 0, 0])
    for r in reqs:
        if r["dt"] < cut or not r.get("task"):
            continue
        v = per[r["task"]]
        v[0] += 1
        v[1] += r["in"]
        v[2] += r["out"]
        v[3] += r["cache"]
    rows = sorted(per.items(), key=lambda x: -x[1][1])
    print("| Задача | Запросы | Input | Output | Кэш |")
    print("|---|---|---|---|---|")
    for tid, v in rows[:25]:
        print(f"| {tid} | {v[0]} | {fmt(v[1])} | {fmt(v[2])} | {fmt(v[3])} |")


def task_report(reqs, windows, task_id):
    wins = windows.get(task_id)
    if not wins:
        print(f"Нет окон claim→release для задачи {task_id} в agent-loop логах")
        return
    per = defaultdict(lambda: [0, 0, 0, 0])
    matched = 0
    for r in reqs:
        if r.get("task") == task_id:
            matched += 1
            v = per[(r["agent"], r["model"])]
            v[0] += 1
            v[1] += r["in"]
            v[2] += r["out"]
            v[3] += r["cache"]
    for (agent, w_start, w_end) in wins:
        print(f"Окно прогона ({agent}): {w_start:%d.%m %H:%M:%S} → {w_end:%H:%M:%S}")
    if matched == 0:
        print("Запросов из окон не найдено (возможно, launch_id не сопоставился)")
        return
    print("| CLI | Модель | Запросы | Input | Output | Кэш |")
    print("|---|---|---|---|---|---|")
    for (a, m), v in sorted(per.items(), key=lambda x: -x[1][1]):
        print(f"| {a} | {m} | {v[0]} | {fmt(v[1])} | {fmt(v[2])} | {fmt(v[3])} |")


def main():
    cmd = sys.argv[1] if len(sys.argv) > 1 else "summary"
    reqs = load_requests()
    windows = load_task_windows()
    assign_tasks(reqs, windows)
    if cmd == "summary":
        summary(reqs, int(sys.argv[2]) if len(sys.argv) > 2 else 7)
    elif cmd == "task":
        if len(sys.argv) < 3:
            sys.exit("usage: llm-usage.py task <task_id>")
        task_report(reqs, windows, sys.argv[2])
    elif cmd == "today":
        cut = datetime.now(timezone.utc).replace(tzinfo=None) - timedelta(hours=24)
        summary(reqs, 1)
        print()
        per_task_table(reqs, cut)
    else:
        sys.exit(__doc__)


if __name__ == "__main__":
    main()
