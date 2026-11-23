"""E2E-функциональный набор «от А до Я»: живой сервер (не TestClient).

Поднимает РЕАЛЬНЫЙ uvicorn-подпроцесс на свободном порту с изолированным
state/ (ASSISTANT_STATE_DIR) и гоняет сквозные сценарии через настоящий
HTTP/WebSocket — как это делают веб-морда и агенты. Фоновые циклы-спавнеры
(супервизор, оркестратор, автопилот) выключены переменными окружения:
никаких реальных headless-агентов и внешних сетей; движок решает подзадачу
через локальную заглушку OpenAI-совместимого LLM.

Покрывается: жизненный цикл задачи (create -> plan -> claim -> heartbeat ->
note -> release done/blocked/open/dropped), очередь и приоритеты, аренды
(409 на двойной claim, протухание + sweep), движок с заглушкой LLM и
агрегацией родителя, навыки (шаблон -> preview -> run -> опыт), планировщик,
знания (proposed -> validate), настройки, агенты (enable/disable -> 403),
bridge (exec/fetch/llm/tools/mcp-реестр/audit), WebSocket (hello/pong/
живые события/чужой origin), статика веб-морды, бэкапы, здоровье фоновых
циклов, качество и системные статусы.

Запуск после крупных переработок:  bash scripts/e2e.sh
или напрямую:  .venv/bin/pytest -q tests/test_e2e_functional.py
"""
from __future__ import annotations

import atexit
import json
import os
import shutil
import signal
import socket
import subprocess
import sys
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import httpx
import pytest
from websockets.sync.client import connect as ws_connect

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
sys.path.insert(0, ROOT)

from server import config  # noqa: E402,F401

AGENT = "claude#1"


# ---------------------------------------------------------------- утилиты ---

def _free_port() -> int:
    s = socket.socket()
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
    s.close()
    return port


def poll(fn, timeout=30.0, interval=0.3, desc="условие"):
    """Ждать, пока fn() не станет истинным."""
    deadline = time.monotonic() + timeout
    last = None
    while time.monotonic() < deadline:
        last = fn()
        if last:
            return last
        time.sleep(interval)
    raise AssertionError(f"не дождались: {desc} за {timeout}с (последнее: {last!r})")


class Srv:
    """HTTP-клиент к живому серверу + доступ к служебным полям."""

    def __init__(self, port: int, base_url: str, state_dir, log_path):
        self.port = port
        self.base = base_url
        self.state_dir = state_dir
        self.log_path = log_path
        self.http = httpx.Client(base_url=base_url, timeout=60.0)

    def get(self, path, **kw):
        return self.http.get(path, **kw)

    def post(self, path, json=None, **kw):
        return self.http.post(path, json=json, **kw)

    def patch(self, path, json=None, **kw):
        return self.http.patch(path, json=json, **kw)

    def put(self, path, json=None, **kw):
        return self.http.put(path, json=json, **kw)


@pytest.fixture(scope="module")
def srv():
    """Живой сервер: uvicorn-подпроцесс + изолированный state/."""
    port = _free_port()
    state_dir = os.path.join(
        os.environ.get("TMPDIR", "/tmp"), f"assistant-e2e-{port}")
    log_path = state_dir + ".log"
    os.makedirs(state_dir, exist_ok=True)

    # Наследуем окружение, но: (а) изолируем state, (б) выключаем все
    # фоновые спавнеры реальных агентов и автопилот, (в) убираем рабочие
    # DB-подключения (E2E не ходит в реальные БД), (г) разрешаем fetch на
    # loopback — проверяем мост на собственном инстансе.
    env = dict(os.environ)
    for key in [k for k in env if k.startswith("ASSISTANT_DB_")]:
        env.pop(key)
    env.update(
        ASSISTANT_STATE_DIR=state_dir,
        ASSISTANT_SETTINGS=os.path.join(state_dir, "settings.json"),
        # Полный E2E проверяет sweep/scheduler; replay их намеренно выключает.
        # При этом конфигурация и секреты рабочей машины не загружаются.
        ASSISTANT_EVAL_REPLAY="0",
        ASSISTANT_NO_DOTENV="1",
        ASSISTANT_AUTOPILOT_POLL_S="0",
        ASSISTANT_SCHEDULER_POLL_S="2",
        ASSISTANT_AGENT_LOOP_SUPERVISE_S="0",
        ASSISTANT_AGENT_LOOP_AGENTS="",
        ASSISTANT_ORCHESTRATOR="0",
        ASSISTANT_BACKUP_INTERVAL_S="0",
        ASSISTANT_LEASE_SWEEP_S="2",
        # окно «недавней активности» короче TTL тестовых аренд: claim сам
        # пишет в runtime-лог, и sweep иначе продлевает аренду 120с
        ASSISTANT_LEASE_ACTIVITY_S="1",
        ASSISTANT_LEASE_MAX_ATTEMPTS="3",
        ASSISTANT_EXECUTOR="engine",
        # T618: decompose добавляет штурм-подзадачу — детей может быть 5,
        # лимит параллельности движка в e2e поднимаем (автопилот выключен,
        # «хвостовые» дети иначе никогда не стартуют)
        RUNNER_MAX_CONCURRENT="8",
        BRIDGE_FETCH_ALLOW_PRIVATE="1",
    )
    proc = subprocess.Popen(
        [sys.executable, "-m", "uvicorn", "server.main:app",
         "--host", "127.0.0.1", "--port", str(port)],
        cwd=ROOT, env=env,
        # Своя процессная группа (T619): если pytest убит жёстко (kill -9),
        # обычный finally не выполнится и uvicorn оставался жить как зомби
        # (инцидент 06.11: два сервера с ~44 ч CPU писали бэкапы параллельно).
        # killpg в finally и в atexit снимает ВСЮ группу даже в этом случае.
        stdout=open(log_path, "w"), stderr=subprocess.STDOUT,
        start_new_session=True)

    def _kill_group():
        try:
            os.killpg(os.getpgid(proc.pid), signal.SIGKILL)
        except (ProcessLookupError, PermissionError, OSError):
            pass

    atexit.register(_kill_group)
    base = f"http://127.0.0.1:{port}"
    s = Srv(port, base, state_dir, log_path)
    def _up():
        try:
            return s.get("/api/health").status_code == 200
        except httpx.HTTPError:
            return False  # сервер ещё поднимается
    try:
        poll(_up, timeout=60, desc="health живого сервера")
        yield s
    finally:
        atexit.unregister(_kill_group)
        try:
            proc.terminate()
            try:
                proc.wait(timeout=15)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=10)
        finally:
            _kill_group()  # страховка: снимаем всю группу (дети uvicorn)
        s.http.close()
        shutil.rmtree(state_dir, ignore_errors=True)


# ------------------------------------------------------- заглушка LLM -------

class _StubLLM(BaseHTTPRequestHandler):
    """OpenAI-совместимая заглушка: на chat/completions отвечает вызовом
    инструмента finish — движок завершает задачу с этим результатом."""

    def log_message(self, *a):  # тишина в stderr тестов
        pass

    def do_POST(self):
        n = len(self.server.requests) + 1  # type: ignore[attr-defined]
        self.server.requests.append(n)  # type: ignore[attr-defined]
        length = int(self.headers.get("Content-Length") or 0)
        self.rfile.read(length)
        finish_args = json.dumps(
            {"ok": True, "result": "e2e-заглушка: готово"}, ensure_ascii=False)
        body = json.dumps({
            "id": "stub", "object": "chat.completion", "model": "stub-1",
            "choices": [{
                "index": 0,
                "message": {
                    "role": "assistant",
                    "content": "решаю через заглушку E2E",
                    "tool_calls": [{
                        "id": f"c{n}", "type": "function",
                        "function": {
                            "name": "finish",
                            "arguments": finish_args,
                        },
                    }],
                },
                "finish_reason": "tool_calls",
            }],
            "usage": {"total_tokens": 10},
        }, ensure_ascii=False).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


@pytest.fixture(scope="module")
def stub_llm():
    """Локальный OpenAI-совместимый LLM на свободном порту."""
    srv_ = ThreadingHTTPServer(("127.0.0.1", 0), _StubLLM)
    srv_.requests = []  # type: ignore[attr-defined]
    threading.Thread(target=srv_.serve_forever, daemon=True).start()
    yield srv_
    srv_.shutdown()


def configure_engine(s: Srv, stub) -> None:
    """Назначить заглушку исполнителем движка (через настройки API)."""
    port = stub.server_address[1]
    base = f"http://127.0.0.1:{port}/v1"
    r = s.post("/api/settings/llm", json={
        "provider": "openai", "api_key": "stub-key", "base_url": base})
    assert r.status_code == 200, r.text
    r = s.post("/api/settings/roles", json={
        "role": "exec",
        "providers": [{"provider": "openai", "model": "stub-1"}]})
    assert r.status_code == 200, r.text


# ------------------------------------------------------------ 1. Рёбра ------

def test_01_health_and_static(srv):
    """Живость: health, статика веб-морды, мобильная точка входа."""
    r = srv.get("/api/health")
    assert r.status_code == 200
    h = r.json()
    assert h["ok"] is True
    # фоновые циклы живы (headless-циклы агентов в E2E выключены)
    loops = h.get("loops") or {}
    assert (loops.get("lease_sweep") or {}).get("ok") is True, f"loops: {loops!r}"

    r = srv.get("/")
    assert r.status_code == 200
    assert "text/html" in r.headers.get("content-type", "")

    r = srv.get("/api/mobile/info")
    assert r.status_code == 200


def test_02_task_full_lifecycle(srv):
    """Сквозной цикл задачи: create -> список -> план -> PATCH -> claim ->
    heartbeat -> уточнение -> лог -> поиск -> release done."""
    r = srv.post("/api/tasks", json={"text": "e2e: жизненный цикл",
                                     "importance": "high"})
    assert r.status_code == 200, r.text
    tid = r.json()["id"]
    assert r.json()["status"] == "open"

    # список и полная карточка
    lst = srv.get("/api/tasks").json()
    assert any(t["id"] == tid for t in lst)
    card = srv.get(f"/api/tasks/{tid}").json()
    assert card["text"].startswith("e2e:")

    # план с вложенностью + отметка чекбокса
    r = srv.put(f"/api/tasks/{tid}/plan", json={"plan": [
        {"text": "Шаг раз", "children": [{"text": "подпункт"}]},
        {"text": "Шаг два"},
    ]})
    assert r.status_code == 200
    # сервер сам дополняет план блоком «Проверка результата» (T425)
    plan_full = srv.get(f"/api/tasks/{tid}").json()["plan"]
    assert len(plan_full) >= 2
    assert any("Проверка результата" in p_["text"] for p_ in plan_full)
    r = srv.post(f"/api/tasks/{tid}/plan/toggle", json={"path": [0, 0]})
    assert r.status_code == 200
    plan = srv.get(f"/api/tasks/{tid}").json()["plan"]
    assert plan[0]["children"][0]["done"] is True

    # правка карточки (теги)
    r = srv.patch(f"/api/tasks/{tid}", json={"tags": ["e2e"]})
    assert r.status_code == 200 and "e2e" in r.json()["tags"]

    # claim: атомарный захват, повторный чужой claim — 409
    r = srv.post(f"/api/tasks/{tid}/claim",
                 json={"agent": AGENT, "lease_s": 600})
    assert r.status_code == 200, r.text
    assert r.json()["lease"]["agent"] == AGENT
    run_id = r.json()["lease"]["run_id"]  # fencing (assistant-006)
    r = srv.post(f"/api/tasks/{tid}/claim", json={"agent": "codex#0"})
    assert r.status_code == 409

    # heartbeat: свой продлевает, чужой — 409; без run_id — 409 (fencing)
    r = srv.post(f"/api/tasks/{tid}/heartbeat",
                 json={"agent": AGENT, "run_id": run_id})
    assert r.status_code == 200
    r = srv.post(f"/api/tasks/{tid}/heartbeat", json={"agent": AGENT})
    assert r.status_code == 409
    r = srv.post(f"/api/tasks/{tid}/heartbeat", json={"agent": "codex#0"})
    assert r.status_code == 409

    # уточнение владельца и заметка агента (не возобновляет задачу)
    r = srv.post(f"/api/tasks/{tid}/note", json={"text": "уточнение владельца"})
    assert r.status_code == 200
    r = srv.post(f"/api/tasks/{tid}/note",
                 json={"text": "заметка агента", "actor": "agent"})
    assert r.status_code == 200
    assert len(srv.get(f"/api/tasks/{tid}").json()["notes"]) == 2

    # живой лог
    assert srv.get(f"/api/tasks/{tid}/log").status_code == 200

    # полнотекстовый поиск находит задачу
    data = srv.get("/api/tasks/search", params={"q": "жизненный цикл"}).json()
    items = data.get("results", []) if isinstance(data, dict) else data
    assert any(x["id"] == tid for x in items), f"задача не найдена: {data!r}"

    payload = {"agent": AGENT, "status": "done", "result": "готово", "run_id": run_id}
    r = srv.post(f"/api/tasks/{tid}/release", json=payload)
    assert r.status_code == 409 and r.json()["detail"]["code"] == "owner_updates_changed"
    resume = srv.get(f"/api/tasks/{tid}/resume").json()
    assert resume["owner_updates"][0]["text"] == "уточнение владельца"
    payload["owner_updates_version"] = resume["owner_updates_version"]

    # С актуальными уточнениями применяется проверка невыполненных пунктов.
    r = srv.post(f"/api/tasks/{tid}/release", json=payload)
    assert r.status_code == 409 and r.json()["detail"]["code"] == "owner_clarifications_incomplete"
    for index, item in enumerate(srv.get(f"/api/tasks/{tid}").json()["plan"]):
        if item["text"].startswith("Уточнение владельца: "):
            assert srv.post(f"/api/tasks/{tid}/plan/toggle",
                            json={"path": [index], "done": True}).status_code == 200
    r = srv.post(f"/api/tasks/{tid}/release", json=payload)
    assert r.status_code == 409 and "невыполненных пунктов" in r.text
    # агент отмечает выполненные шаги через toggle
    for i in range(2):
        r = srv.post(f"/api/tasks/{tid}/plan/toggle",
                     json={"path": [i], "done": True})
        assert r.status_code == 200, r.text
    # Остаток технического плана требует явного подтверждения.
    r = srv.post(f"/api/tasks/{tid}/release", json={**payload, "confirm_unchecked_plan": True})
    assert r.status_code == 200, r.text
    card = srv.get(f"/api/tasks/{tid}").json()
    assert card["status"] == "done" and card["result"] == "готово"
    assert not card.get("assignee")


def test_03_queue_next_priority_and_release_states(srv):
    """Очередь: next берёт более приоритетную; release open/blocked/dropped."""
    lo = srv.post("/api/tasks", json={"text": "e2e: низкий приоритет",
                                      "importance": "low"}).json()
    time.sleep(1.1)  # сортировка списка по updated (точность — секунды)
    hi = srv.post("/api/tasks", json={"text": "e2e: высокий приоритет",
                                      "importance": "high"}).json()
    lo_id = lo["id"]
    hi_id = hi["id"]

    r = srv.get("/api/tasks/next", params={"agent": AGENT, "caps": "bash,web"})
    assert r.status_code == 200, r.text
    got = r.json()
    assert got["id"] == hi_id, "next должен взять более приоритетную"
    assert got["lease"]["agent"] == AGENT
    hi_run = got["lease"]["run_id"]
    assert srv.get(f"/api/tasks/{hi_id}").json()["status"] == "in_progress"

    # вернуть в очередь: снова open, можно взять заново
    r = srv.post(f"/api/tasks/{hi_id}/release",
                 json={"agent": AGENT, "status": "open", "run_id": hi_run})
    assert r.status_code == 200
    assert srv.get(f"/api/tasks/{hi_id}").json()["status"] == "open"

    # blocked с причиной (новый claim - новый run_id, fencing assistant-006)
    rr = srv.post(f"/api/tasks/{hi_id}/claim", json={"agent": AGENT})
    assert rr.status_code == 200
    hi_run = rr.json()["lease"]["run_id"]
    r = srv.post(f"/api/tasks/{hi_id}/release",
                 json={"agent": AGENT, "status": "blocked",
                       "result": "нужен доступ: X", "run_id": hi_run})
    assert r.status_code == 200
    assert srv.get(f"/api/tasks/{hi_id}").json()["status"] == "blocked"

    # dropped (отмена владельцем)
    rr = srv.post(f"/api/tasks/{lo_id}/claim", json={"agent": AGENT})
    assert rr.status_code == 200
    r = srv.post(f"/api/tasks/{lo_id}/release",
                 json={"agent": AGENT, "status": "dropped",
                       "run_id": rr.json()["lease"]["run_id"]})
    assert r.status_code == 200
    assert srv.get(f"/api/tasks/{lo_id}").json()["status"] == "dropped"

    # пустая очередь — 404 (peek без захвата)
    r = srv.get("/api/tasks/next", params={"agent": AGENT, "peek": "1"})
    assert r.status_code == 404


def test_04_lease_expiry_and_sweep(srv):
    """Протухшая аренда снимается sweep'ом, задача возвращается в open."""
    t = srv.post("/api/tasks", json={"text": "e2e: аренда протухнет"}).json()
    tid = t["id"]
    r = srv.post(f"/api/tasks/{tid}/claim",
                 json={"agent": AGENT, "lease_s": 3})
    assert r.status_code == 200
    # пока lease жив — чужой claim отклоняется
    r = srv.post(f"/api/tasks/{tid}/claim", json={"agent": "codex#0"})
    assert r.status_code == 409
    # sweep (каждые 2с, TTL 3с) вернёт задачу в open
    poll(lambda: srv.get(f"/api/tasks/{tid}").json()["status"] == "open",
         timeout=25, desc="sweep вернул задачу в open")
    health = srv.get("/api/health").json()
    assert tid not in (health.get("leases") or {})


# ------------------------------------------------------- 2. Движок ---------

def test_05_engine_solves_subtask_via_stub_llm(srv, stub_llm):
    """Движок: decompose автоматически запускает подзадачи через runner с
    заглушкой LLM; результат агрегируется в родителя; явный POST /run тоже
    решает подзадачу движком."""
    configure_engine(srv, stub_llm)
    health = srv.get("/api/health").json()
    assert health["engine_ready"] is True

    body = "\n\n".join(
        f"## Часть {i}\n" + ("Сделать осмысленный шаг проверки, " * 40)
        for i in range(3))
    body += ("\n\nВыполни массово и параллельно по всем частям, каждая "
             "часть независимо.")
    r = srv.post("/api/tasks",
                 json={"text": f"e2e: большая задача\n\n{body}",
                       "decompose": True})
    assert r.status_code == 200, r.text
    parent = r.json()
    parent_id = parent["id"]
    children = parent.get("children") or []
    assert len(children) >= 2, "большая задача должна разбиться на части"

    cid = children[0]
    child = srv.get(f"/api/tasks/{cid}").json()
    assert child["parent"] == parent_id
    # исполнитель подзадачи назначен из роли exec
    assert (child.get("executor") or {}).get("provider") == "openai"

    # родитель сам на исполнение не берётся
    assert srv.post(f"/api/tasks/{parent_id}/run").status_code == 409

    # подзадачи запустились автоматически (_launch_subtasks) и решаются
    # движком через заглушку
    for c in children:
        poll(lambda c=c: srv.get(f"/api/tasks/{c}").json()["status"] == "done",
             timeout=90, desc=f"подзадача {c} решена движком")
        assert "e2e-заглушка" in (srv.get(f"/api/tasks/{c}").json()
                                  .get("result") or "")
    # все дети закрыты -> родитель агрегирован; T618 (мера 4): бета-гейт —
    # статус beta, done только после подтверждения владельца
    poll(lambda: srv.get(f"/api/tasks/{parent_id}").json()["status"] == "beta",
         timeout=60, desc="родитель агрегирован (бета-гейт)")
    parent_card = srv.get(f"/api/tasks/{parent_id}").json()
    assert "e2e-заглушка" in (parent_card.get("result") or "")
    # подтверждение владельцем закрывает бету
    r = srv.post(f"/api/tasks/{parent_id}/confirm", json={})
    assert r.status_code == 200, r.text
    assert srv.get(f"/api/tasks/{parent_id}").json()["status"] == "done"

    # явный «Решать» на подзадаче тоже идёт движку: снимаем роль (дети не
    # стартуют сами), создаём вторую большую задачу, возвращаем роль
    r = srv.post("/api/settings/roles", json={"role": "exec", "providers": []})
    assert r.status_code == 200
    r = srv.post("/api/tasks",
                 json={"text": f"e2e: вторая большая задача\n\n{body}",
                       "decompose": True})
    assert r.status_code == 200, r.text
    parent2 = r.json()
    children2 = parent2.get("children") or []
    assert children2, "вторая задача должна разбиться"
    # без роли исполнителя дети не стартовали (остались open)
    assert srv.get(f"/api/tasks/{children2[0]}").json()["status"] == "open"
    r = srv.post("/api/settings/roles", json={
        "role": "exec",
        "providers": [{"provider": "openai", "model": "stub-1"}]})
    assert r.status_code == 200
    r = srv.post(f"/api/tasks/{children2[0]}/run")
    assert r.status_code == 200, r.text
    assert r.json()["executor"] == "engine"
    poll(lambda: srv.get(f"/api/tasks/{children2[0]}").json()["status"]
         == "done", timeout=90, desc="явный /run решён движком")
    assert "e2e-заглушка" in (srv.get(f"/api/tasks/{children2[0]}").json()
                              .get("result") or "")
    # заглушка реально вызывалась
    assert len(stub_llm.requests) >= len(children) + 1

    # мост LLM работает через ту же заглушку
    r = srv.post("/api/bridge/llm", json={
        "provider": "openai", "model": "stub-1",
        "messages": [{"role": "user", "content": "проверка моста"}]})
    assert r.status_code == 200, r.text
    assert "заглушку" in r.json().get("text", "")


def test_06_task_stop(srv):
    """Кнопка «Остановить» возвращает решающуюся задачу в open."""
    t = srv.post("/api/tasks", json={"text": "e2e: остановка"}).json()
    tid = t["id"]
    assert srv.post(f"/api/tasks/{tid}/claim",
                    json={"agent": AGENT}).status_code == 200
    r = srv.post(f"/api/tasks/{tid}/stop")
    assert r.status_code == 200 and r.json()["ok"] is True
    assert srv.get(f"/api/tasks/{tid}").json()["status"] == "open"
    assert "Остановлено" in srv.get(f"/api/tasks/{tid}/log").text


# ------------------------------------------------------- 3. Навыки ---------

def test_07_skill_lifecycle(srv):
    """Навык: шаблон -> список -> preview -> run (429 debounce) -> экземпляр
    -> опыт -> PATCH -> версии -> метрики/evals/improvements."""
    r = srv.post("/api/skills", json={
        "name": "e2e-навык", "text": "Проверить e2e-сценарий навыка",
        "importance": "normal"})
    assert r.status_code == 200, r.text
    name = r.json()["name"]

    assert any(s["name"] == name for s in srv.get("/api/skills").json())

    r = srv.post(f"/api/skills/{name}/preview")
    assert r.status_code == 200
    assert "e2e-сценарий" in r.json().get("text", "")

    # первый запуск создаёт экземпляр-задачу
    r = srv.post(f"/api/skills/{name}/run")
    assert r.status_code == 200, r.text
    inst = r.json()
    assert inst["skill"] == name

    # повторный запуск раньше debounce — 429 (дубль не создан)
    assert srv.post(f"/api/skills/{name}/run").status_code == 429

    # экземпляр решается штатно: claim -> release done -> результат в опыт
    iid = inst["id"]
    rr = srv.post(f"/api/tasks/{iid}/claim", json={"agent": AGENT})
    assert rr.status_code == 200
    assert srv.post(f"/api/tasks/{iid}/release", json={
        "agent": AGENT, "status": "done",
        "result": "опыт e2e-навыка зафиксирован",
        "run_id": rr.json()["lease"]["run_id"]}).status_code == 200
    sk = srv.get(f"/api/skills/{name}").json()
    assert "опыт e2e-навыка" in (sk.get("experience") or "")

    # force-запуск после закрытия первого экземпляра (max_concurrent=1):
    # второй экземпляр создан; снова 400, пока активный экземпляр не закрыт
    r = srv.post(f"/api/skills/{name}/run", json={"force": True})
    assert r.status_code == 200, r.text
    inst2 = r.json()
    assert inst2["id"] != iid
    r = srv.post(f"/api/skills/{name}/run", json={"force": True})
    assert r.status_code == 400, "второй активный экземпляр не должен запускаться"
    # закрыть второй экземпляр, чтобы не влиял на финальные проверки
    rr = srv.post(f"/api/tasks/{inst2['id']}/claim", json={"agent": AGENT})
    assert rr.status_code == 200
    assert srv.post(f"/api/tasks/{inst2['id']}/release", json={
        "agent": AGENT, "status": "done", "result": "второй запуск",
        "run_id": rr.json()["lease"]["run_id"]}).status_code == 200

    # дополнение опыта вручную
    assert srv.post(f"/api/skills/{name}/experience",
                    json={"text": "дополнительный урок"}).status_code == 200

    # правка шаблона и версии
    r = srv.patch(f"/api/skills/{name}", json={"title": "E2E навык"})
    assert r.status_code == 200 and r.json()["title"] == "E2E навык"
    r = srv.get(f"/api/skills/{name}/versions")
    assert r.status_code == 200 and r.json()["versions"]

    assert srv.get(f"/api/skills/{name}/metrics").status_code == 200
    assert srv.get(f"/api/skills/{name}/evals").status_code == 200
    assert srv.get(f"/api/skills/{name}/improvements").status_code == 200


def test_08_scheduler_creates_instance(srv):
    """Планировщик: задача с интервалом порождает экземпляры open."""
    r = srv.post("/api/tasks", json={"text": "e2e: повторяющаяся",
                                     "interval_s": 2})
    assert r.status_code == 200, r.text
    t = r.json()
    tid = t["id"]
    assert t["status"] == "scheduled"

    def instance_appeared():
        lst = srv.get("/api/tasks").json()
        return any(x["id"] != tid and x.get("status") == "open"
                   and "повторяющаяся" in (x.get("text") or "")
                   for x in lst)
    poll(instance_appeared, timeout=30, desc="планировщик породил экземпляр")
    # шаблон закрываем, чтобы не плодить экземпляры до конца прогона
    srv.patch(f"/api/tasks/{tid}", json={"status": "done"})


# ------------------------------------------------------ 4. Знания ----------

def test_09_knowledge_lifecycle(srv):
    """Знание: proposed -> список -> валидация владельцем."""
    r = srv.post("/api/knowledge/entries", json={
        "scope": "global", "kind": "reference",
        "title": "E2E знание", "body": "проверка жизненного цикла знаний"})
    assert r.status_code == 200, r.text
    e = r.json()["entry"]
    kid = e["id"]
    assert e["status"] == "proposed"

    lst = srv.get("/api/knowledge/entries").json()["entries"]
    assert any(x["id"] == kid for x in lst)

    r = srv.post("/api/knowledge/entries/item/decision",
                 params={"kid": kid},
                 json={"decision": "validate", "by": "owner"})
    assert r.status_code == 200
    assert r.json()["entry"]["status"] == "validated"

    assert srv.get("/api/knowledge/entries/item",
                   params={"kid": kid}).status_code == 200


# ------------------------------------------------- 5. Агенты и настройки ---

def test_10_agents_enable_disable(srv):
    """Выключенный агент не берёт новые задачи (403), системные статусы."""
    assert srv.get("/api/agents").status_code == 200

    r = srv.post("/api/agents/claude/enabled", json={"enabled": False})
    assert r.status_code == 200
    r = srv.get("/api/tasks/next", params={"agent": "claude#0",
                                           "caps": "bash,web"})
    assert r.status_code == 403, "выключенный агент не должен брать задачи"

    r = srv.post("/api/agents/claude/enabled", json={"enabled": True})
    assert r.status_code == 200

    assert srv.get("/api/orchestrator/status").status_code == 200
    assert srv.get("/api/system/status").status_code == 200


def test_11_settings_roundtrip(srv):
    """Настройки: чтение, exec-лимиты, voice, notify-тест без конфига."""
    r = srv.get("/api/settings")
    assert r.status_code == 200
    assert "llm" in r.json()

    r = srv.post("/api/settings/exec",
                 json={"enabled": True, "max_timeout_s": 120})
    assert r.status_code == 200
    r = srv.post("/api/settings/voice", json={"enabled": False, "rate": 200})
    assert r.status_code == 200

    # тест уведомлений без настроенного канала — внятный отказ, не 500
    r = srv.post("/api/settings/notify/test", json={"channel": "telegram"})
    assert r.status_code == 200 and r.json()["ok"] is False

    assert srv.get("/api/agent-profiles").status_code == 200
    assert srv.get("/api/harness").status_code == 200


# ------------------------------------------------------- 6. Мост -----------

def test_12_bridge(srv):
    """Мост инструментов: exec, fetch (loopback/SSRF), db-подключения без
    секретов, реестр инструментов, аудит, реестр MCP-серверов."""
    r = srv.post("/api/bridge/exec", json={"cmd": "echo e2e-ok",
                                           "timeout_s": 10})
    assert r.status_code == 200, r.text
    assert r.json()["exit_code"] == 0 and "e2e-ok" in r.json()["stdout"]

    # fetch на собственный health (BRIDGE_FETCH_ALLOW_PRIVATE=1 у инстанса)
    r = srv.post("/api/bridge/fetch",
                 json={"url": f"{srv.base}/api/health", "timeout_s": 10})
    assert r.status_code == 200, r.text
    body = r.json()
    assert body.get("ok") is True and '"ok"' in body.get("body", "")

    # metadata-хост блокируется всегда, даже с разрешённым приватным
    r = srv.post("/api/bridge/fetch",
                 json={"url": "http://metadata.google.internal/computeMetadata",
                       "timeout_s": 5})
    body = r.json()
    assert body.get("ok") is False and body.get("error") == "blocked_by_security"

    # DB-подключения: псевдонимы с ЗАМАСКИРОВАННЫМ паролем (pgdb.connections
    # отдаёт dsn вида postgres://user:***@host/db — сам DSN нужен агенту для
    # диагностики, секрет в нём отсутствует)
    r = srv.get("/api/bridge/db/connections")
    assert r.status_code == 200
    conns = r.json()["connections"]
    for c in conns:
        dsn = str(c.get("dsn") or "")
        if "://" in dsn:
            assert ":***@" in dsn, \
                f"пароль DSN не замаскирован: {c.get('alias')}"

    # реестр инструментов движка и аудит
    r = srv.get("/api/bridge/tools")
    assert r.status_code == 200
    tool_names = [t["name"] for t in r.json()["tools"]]
    assert "finish" in tool_names and "log" in tool_names

    assert srv.get("/api/bridge/audit").status_code == 200
    assert srv.get("/api/bridge/mcp/servers").status_code == 200


def test_13_upload_and_inbox(srv):
    """Загрузка файлов в inbox и чтение обратно."""
    r = srv.post("/api/upload", files=[
        ("files", ("e2e.txt", b"e2e-inbox-data", "text/plain"))])
    assert r.status_code == 200, r.text
    rel = r.json()["files"][0]
    r = srv.get(f"/api/inbox/{rel}")
    assert r.status_code == 200 and b"e2e-inbox-data" in r.content


def test_14_backup_and_quality(srv):
    """Ручной бэкап state/ появляется в списке; качество/события/контекст."""
    r = srv.post("/api/backups")
    assert r.status_code == 200, r.text
    r = srv.get("/api/backups")
    assert r.status_code == 200
    items = r.json()
    rows = items if isinstance(items, list) else items.get("backups", [])
    assert rows, "после ручного бэкапа список не пуст"

    assert srv.get("/api/quality/dashboard").status_code == 200
    assert srv.get("/api/events/recent").status_code == 200
    assert srv.get("/api/context").status_code == 200
    assert srv.get("/api/knowledge").status_code == 200


# ----------------------------------------------------- 7. WebSocket --------

def _ws(url, origin=None):
    headers = {"Origin": origin} if origin else None
    return ws_connect(url, additional_headers=headers, open_timeout=10)


def test_15_websocket_events(srv):
    """WS-канал: hello, ping/pong, живое событие task:created, чужой origin
    отклоняется (CSWSH-защита)."""
    ws = _ws(f"ws://127.0.0.1:{srv.port}/ws/tasks")
    try:
        assert json.loads(ws.recv(timeout=10))["type"] == "hello"

        ws.send("ping")
        assert ws.recv(timeout=10) == "pong"

        # создание задачи транслируется живым событием
        t = srv.post("/api/tasks", json={"text": "e2e: ws-событие"}).json()
        tid = t["id"]
        got = None
        for _ in range(20):
            ev = json.loads(ws.recv(timeout=10))
            if (ev.get("type") == "task:created"
                    and (ev.get("task") or {}).get("id") == tid):
                got = ev
                break
        assert got, "событие task:created не получено"
    finally:
        ws.close()

    # чужой origin — отказ handshake или закрытие соединения
    rejected = False
    try:
        ws = _ws(f"ws://127.0.0.1:{srv.port}/ws/tasks",
                 origin="https://evil.example")
        try:
            ws.recv(timeout=5)
        except Exception:
            rejected = True
        finally:
            try:
                ws.close()
            except Exception:
                pass
    except Exception:
        rejected = True  # отказ на этапе handshake — тоже валидный исход
    assert rejected, "чужой origin должен отклоняться"


# --------------------------------------------- 8. Итоговое здоровье --------

def test_16_final_health_loops_alive(srv):
    """После всех сценариев: фоновые циклы живы и без сбоев, ничего не висит
    в in_progress."""
    def healthy():
        h = srv.get("/api/health").json()
        loops = (h.get("loops") or {})
        watched = ["scheduler", "lease_sweep", "self_probe"]
        ok = all(loops[k].get("ok") for k in watched if k in loops)
        if loops and ok and h.get("in_progress") == 0:
            return h
        return None
    h = poll(healthy, timeout=30, desc="фоновые циклы здоровы, очередь пуста")
