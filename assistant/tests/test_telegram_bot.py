"""Тесты модульного Telegram-бота (T953): авторизация, меню, списки,
карточки задач, флоу создания/уточнения, навыки, агенты, дедуп обновлений.
Telegram API и локальный API ассистента замоканы — реальная сеть не ходит.
"""
import asyncio

import pytest

from server import config
from server.telegram import auth, client as tg_client, router, state, views


@pytest.fixture()
def tg_env(tmp_path, monkeypatch):
    """Изолированное состояние: META в tmp, ботовские настройки, замоканный
    локальный API. Возвращает dict с реестром вызовов API."""
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    (tmp_path / "meta").mkdir(parents=True, exist_ok=True)
    # голосовой конвейер (T1512) пишет VoiceRequest в state/voice —
    # изолируем, иначе тесты копят запросы (и idempotency-дубли) в боевой state
    monkeypatch.setattr(config, "VOICE", tmp_path / "voice")
    (tmp_path / "voice").mkdir(parents=True, exist_ok=True)
    # F001 (инцидент T893): write_settings пишет в config.SETTINGS_JSON —
    # без патча прогон тестов затирал боевой state/settings.json;
    # apply_settings вдобавок мутирует глобальный конфиг (LLM_DISABLED и др.)
    real_settings = config.SETTINGS_JSON
    monkeypatch.setattr(config, "SETTINGS_JSON", tmp_path / "settings.json")
    monkeypatch.setattr(config, "apply_settings", lambda data: None)
    state.reset_for_tests()
    cfg = dict(notify=dict(telegram=dict(enabled=True, bot_token="t",
                                         chat_id="100")))
    monkeypatch.setattr(auth.settings_mod, "read_settings", lambda: cfg)
    monkeypatch.setattr(tg_client.settings_mod, "read_settings", lambda: cfg)
    calls = []

    async def fake_api(method, path, payload=None):
        calls.append((method, path, payload))
        return api_response(method, path, payload)

    monkeypatch.setattr(views, "api", fake_api)
    monkeypatch.setattr(router.views, "api", fake_api)
    from server import notify as notify_mod
    monkeypatch.setattr(notify_mod, "_api", fake_api)
    yield dict(calls=calls, cfg=cfg, real_settings=real_settings)
    state.reset_for_tests()


def api_response(method, path, payload):
    """Минимальная фейковая модель API ассистента."""
    if method == "GET" and path == "/api/tasks":
        return 200, [
            dict(id="2026-11-13-T893", status="in_progress", title="Аудит",
                 body="тело", priority=0.5, assignee="claude",
                 created="2026-11-13T05:00:00", updated="2026-11-13T06:00:00",
                 plan=[dict(text="шаг 1", done=True, children=[])],
                 result="готово", notes=[dict(text="n1")]),
            dict(id="2026-11-13-T892", status="open", title="Исследование",
                 body="", priority=0.4, assignee="",
                 created="2026-11-13T04:00:00", updated="2026-11-13T05:00:00",
                 plan=[], result="", notes=[]),
            dict(id="2026-11-12-T880", status="blocked", title="Ждёт",
                 body="", priority=0.3, assignee="codex",
                 created="2026-11-12T03:00:00", updated="2026-11-12T04:00:00",
                 plan=[], result="", notes=[]),
        ]
    if method == "GET" and path.startswith("/api/tasks/"):
        return _task_response(path.rsplit("/", 1)[-1])
    if method == "POST" and path == "/api/tasks":
        return 200, dict(id="2026-11-14-T990", status="open", priority=0.5)
    if method == "POST" and path.endswith("/note"):
        return 200, dict(ok=True)
    if method == "POST" and path.endswith("/claim"):
        return 200, dict(ok=True)
    if method == "POST" and path.endswith("/release"):
        return 200, dict(ok=True)
    if method == "GET" and path == "/api/agents":
        return 200, dict(agents=dict(
            claude=dict(enabled=True, active=1, alive_slots=[0, 1],
                        caps=["bash", "mcp"], load=0.5),
            codex=dict(enabled=False, active=0, alive_slots=[], caps=["bash"],
                       load=0.0)))
    if method == "POST" and path.startswith("/api/agents/"):
        return 200, dict(ok=True)
    if method == "GET" and path == "/api/health":
        return 200, dict(ok=True, loop_alive=True,
                         search_index=dict(tasks=853,
                                           by_status=dict(in_progress=1,
                                                          open=4, blocked=0)),
                         code=dict(restart_needed=False),
                         stuck_tasks=dict(total=0))
    if method == "GET" and path == "/api/skills":
        return 200, [dict(name="дежурство", title="Дежурство OMS",
                          enabled=True, inputs=[])]
    if method == "GET" and path.startswith("/api/skills/"):
        return _skill_response(path.rsplit("/", 1)[-1])
    if method == "POST" and path.startswith("/api/skills/") \
            and path.endswith("/run"):
        return 200, dict(id="2026-11-14-T991", status="open", priority=0.5)
    return 404, dict(detail="nope")


def _task_response(tid):
    table = dict()
    table["2026-11-13-T893"] = dict(
        id=tid, status="in_progress", title="Аудит", body="тело",
        priority=0.5, assignee="claude", created="2026-11-13T05:00:00",
        updated="x", plan=[dict(text="шаг 1", done=True, children=[])],
        result="готово", notes=[dict(text="n1")])
    table["2026-11-13-T892"] = dict(
        id=tid, status="open", title="Исследование", body="", priority=0.4,
        assignee="", created="2026-11-13T04:00:00", updated="x",
        plan=[], result="", notes=[])
    table["2026-11-12-T880"] = dict(
        id=tid, status="blocked", title="Ждёт", body="", priority=0.3,
        assignee="codex", created="2026-11-12T03:00:00", updated="x",
        plan=[], result="", notes=[])
    table["2026-11-14-T990"] = dict(
        id=tid, status="open", title="Новая", body="", priority=0.5,
        assignee="", created="2026-11-14T05:00:00", updated="x",
        plan=[], result="", notes=[])
    table["2026-11-14-T991"] = dict(
        id=tid, status="open", title="Навык", body="", priority=0.5,
        assignee="", created="2026-11-14T05:00:00", updated="x",
        plan=[], result="", notes=[])
    data = table.get(tid)
    if data:
        return 200, data
    return 404, dict(detail="not found")


def _skill_response(name):
    if name == "с-параметром":
        return 200, dict(name=name, title="Навык с параметром", text="делай",
                         inputs=[dict(name="город", type="string",
                                      required=True, default=None)])
    return 200, dict(name=name, title="Дежурство OMS", text="дежурь",
                     run_mode="once", schedule_text="", inputs=[])


class FakeClient(tg_client.TgClient):
    """Записывает исходящие сообщения вместо похода в Telegram."""

    def __init__(self):
        super().__init__(token="t")
        self.sent = []
        self.edited = []
        self.answered = []

    async def send_message(self, chat_id, text, kb=None):
        self.sent.append((str(chat_id), text, kb))
        return dict(message_id=len(self.sent) + 10)

    async def edit_message(self, chat_id, message_id, text, kb=None):
        self.edited.append((str(chat_id), int(message_id), text, kb))
        return True

    async def answer_callback(self, callback_id, text=None):
        self.answered.append(callback_id)


def msg(text, chat="100", user="100"):
    m = dict(message_id=1, date=0, text=text, chat=dict(id=int(chat)))
    m["from"] = dict(id=int(user), is_bot=False, first_name="V")
    return m


def upd_message(text, uid=7):
    return dict(update_id=uid, message=msg(text))


def upd_callback(data, uid=8, chat="100"):
    cb = dict(id="cb1", data=data, message=dict(message_id=5,
                                                chat=dict(id=int(chat))))
    cb["from"] = dict(id=100, is_bot=False, first_name="V")
    return dict(update_id=uid, callback_query=cb)


# --- авторизация ---------------------------------------------------------------

def test_start_authed_shows_menu(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("/start"), cl))
    assert cl.answered == []
    assert any("Ассистент" in s[1] and "В работе" in s[1] for s in cl.sent)


def test_unknown_user_rejected(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_message(
        msg("/start", chat="999", user="777"), cl))
    assert cl.sent and "только для владельца" in cl.sent[0][1]


def test_group_chat_rejected(tg_env, monkeypatch):
    cl = FakeClient()
    asyncio.run(router.handle_message(
        msg("/start", chat="-500", user="100"), cl))
    assert not cl.sent or "только для владельца" in cl.sent[0][1]


def test_allowlist_user_even_other_chat(tg_env):
    tg_env["cfg"]["notify"]["telegram"]["allowed_users"] = ["555"]
    cl = FakeClient()
    asyncio.run(router.handle_message(
        msg("/status", chat="999", user="555"), cl))
    assert any("Система" in s[1] for s in cl.sent)


def test_callback_unauth_no_action(tg_env):
    # owner_user закреплён: чужой user_id в доверенном чате не проходит
    tg_env["cfg"]["notify"]["telegram"]["owner_user"] = "100"
    upd = upd_callback("b:menu")
    upd["callback_query"]["from"] = dict(id=777, is_bot=False)
    cl = FakeClient()
    asyncio.run(router.handle_update(upd, cl))
    assert not cl.edited


def test_learn_chat_pins_chat_and_user(tg_env):
    cfg = tg_env["cfg"]["notify"]["telegram"]
    cfg.pop("chat_id", None)
    auth.learn_chat("555", "777")
    assert cfg["chat_id"] == "555" and cfg["owner_user"] == "777"
    # повторный вызов не перезакрепляет владельца
    auth.learn_chat("555", "999")
    assert cfg["owner_user"] == "777"


def test_learn_chat_writes_isolated_settings(tg_env):
    """F001 (инцидент T893): запись настроек из бота не доставает до
    боевого state/settings.json — только в изолированный tmp-путь."""
    import json as _json
    real = tg_env["real_settings"]
    before = real.read_bytes() if real.exists() else b""
    # learn_chat дополняет только пустые поля (см. test_learn_chat_pins_chat_and_user)
    tg_env["cfg"]["notify"]["telegram"].pop("chat_id", None)
    auth.learn_chat("555", "777")
    after = real.read_bytes() if real.exists() else b""
    assert before == after
    written = _json.loads(config.SETTINGS_JSON.read_text(encoding="utf-8"))
    tg_sec = written["notify"]["telegram"]
    assert tg_sec["chat_id"] == "555" and tg_sec["owner_user"] == "777"


def test_allowlist_parsing_string(tg_env):
    tg_env["cfg"]["notify"]["telegram"]["allowed_users"] = "111, 222"
    assert auth.allowed_users() == ["111", "222"]


# --- меню и списки ---------------------------------------------------------------

def test_menu_counters_from_api(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_callback("b:menu"), cl))
    assert cl.answered == ["cb1"]
    text = cl.edited[0][2]
    assert "В работе: <b>1</b>" in text
    assert "В очереди: <b>1</b>" in text
    assert "Ждут решения: <b>1</b>" in text


def test_tasks_list_and_pagination(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("/tasks"), cl))
    text, kb_ = cl.sent[0][1], cl.sent[0][2]
    assert "Активные" in text
    labels = [b["callback_data"] for row in
              kb_["inline_keyboard"] for b in row]
    assert "b:task:2026-11-13-T893" in labels


def test_tasks_category_switch_and_pages(tg_env):
    many = [dict(id=f"2026-11-13-T{i}", status="open", title=f"Задача {i}",
                 body="", priority=0.1, assignee="", created="2026-11-13T05:00:00",
                 updated="2026-11-13T06:00:00", plan=[], result="", notes=[])
            for i in range(12)]
    async def many_api(method, path, payload=None):
        if method == "GET" and path == "/api/tasks":
            return 200, many
        return api_response(method, path, payload)
    views.api = many_api
    try:
        text, kb_ = asyncio.run(views.task_list("open", 0))
        assert "всего: <b>12</b>" in text
        datas = [b["callback_data"] for row in kb_["inline_keyboard"]
                 for b in row]
        assert "b:tasks:open:1" in datas
        text, kb_ = asyncio.run(views.task_list("open", 2))
        datas = [b["callback_data"] for row in kb_["inline_keyboard"]
                 for b in row]
        assert "b:tasks:open:1" in datas  # назад
        assert "b:tasks:open:3" not in datas  # вперёд нет — страница последняя
    finally:
        views.api = api_response


# --- карточка задачи и действия ---------------------------------------------------

def test_task_card_contextual_buttons(tg_env):
    text, kb_ = asyncio.run(views.task_card("2026-11-13-T893"))
    assert "T893" in text and "Выполняется" in text
    assert "План: 1/1" in text and "готово" in text
    datas = [b["callback_data"] for row in kb_["inline_keyboard"]
             for b in row]
    assert "b:task:2026-11-13-T893:note" in datas
    assert "b:task:2026-11-13-T893:done" in datas
    # у завершённой задачи кнопки закрытия нет
    text, kb_ = asyncio.run(views.task_card("2026-11-12-T880"))
    datas = [b["callback_data"] for row in kb_["inline_keyboard"]
             for b in row]
    assert "b:task:2026-11-12-T880:done" in datas     # blocked можно закрыть
    assert "b:task:2026-11-12-T880:open" in datas     # blocked можно вернуть


def test_task_card_shows_chat_tail(tg_env):
    """T1245: хвост чата в карточке — владелец видит, дошло ли уточнение."""
    table = dict()
    table["2026-11-13-T893"] = dict(
        id="2026-11-13-T893", status="in_progress", title="Аудит", body="тело",
        priority=0.5, assignee="claude", created="2026-11-13T05:00:00",
        updated="x", plan=[], result="",
        notes=["2026-11-13T06:00:00: уточнение владельца про фото",
               "2026-11-13T06:01:00: Третья реплика владельца",
               "2026-11-13T06:02:00: [агент] отчёт по задаче",
               "2026-11-13T06:03:00: [агент] сводка"],
        attachments=["paintings/first.jpg", "paintings/second.jpg"])
    table["2026-11-13-T892"] = dict(
        id="2026-11-13-T892", status="open", title="Исследование", body="",
        priority=0.4, assignee="", created="2026-11-13T04:00:00",
        updated="x", plan=[], result="", notes=[])
    async def with_card(method, path, payload=None):
        if method == "GET" and path == "/api/tasks/2026-11-13-T893":
            return 200, table["2026-11-13-T893"]
        return api_response(method, path, payload)
    saved = views.api
    views.api = with_card
    try:
        text, _kb = asyncio.run(views.task_card("2026-11-13-T893"))
        assert "Сообщений в задаче: 4" in text
        assert "🤖 отчёт по задаче" in text
        assert "👤 Третья реплика владельца" in text
        assert "👤 уточнение владельца про фото" in text
        assert "Вложений: 2" in text
        # без заметок хвоста нет
        text, _kb = asyncio.run(views.task_card("2026-11-13-T892"))
        assert "Сообщений в задаче" not in text
    finally:
        views.api = saved


def test_waiting_task_is_listed_and_accepts_clarifications():
    task = {"id": "2026-11-19-T1245", "status": "waits_owner"}
    assert views._cat_tasks([task], "blocked") == [task]
    buttons = [button["callback_data"] for row in views._task_kb(task)["inline_keyboard"]
               for button in row]
    assert f"b:task:{task['id']}:note" in buttons


def test_task_result_full_content_chunks(tg_env):
    """T981: полный контент результата — отчёт из /report, первая часть в
    edit_message, хвост списком для отдельных сообщений."""
    long_report = "\n".join(f"строка отчёта {i} с деталями решения"
                            for i in range(300))
    async def with_report(method, path, payload=None):
        if method == "GET" and path == "/api/tasks/2026-11-13-T893/report":
            return 200, dict(ok=True, text=long_report)
        return api_response(method, path, payload)
    views.api = with_report
    try:
        text, kb_, rest = asyncio.run(views.task_result("2026-11-13-T893"))
    finally:
        views.api = api_response
    assert "часть 1/" in text
    assert "строка отчёта 0" in text
    assert len(rest) >= 1
    assert "строка отчёта 299" in rest[-1]


def test_task_result_escapes_before_chunking(tg_env):
    """F001 rework T981: esc ДО нарезки — раздутые спецсимволы (&, <, >)
    не выталкивают кусок за лимит сообщения и хвост не режется молча."""
    long_report = "\n".join("&" * 100 for _ in range(100))
    async def with_report(method, path, payload=None):
        if method == "GET" and path == "/api/tasks/2026-11-13-T893/report":
            return 200, dict(ok=True, text=long_report)
        return api_response(method, path, payload)
    views.api = with_report
    try:
        text, kb_, rest = asyncio.run(views.task_result("2026-11-13-T893"))
    finally:
        views.api = api_response
    for ch in rest:
        assert len(ch) <= 3800
    joined = text + "".join(rest)
    # каждая из 10 000 экранирована ровно один раз — контент не потерян
    assert joined.count("&amp;") == 100 * 100


def test_task_result_fallback_to_result_field(tg_env):
    # отчёт недоступен (fake_api отдаёт 404 на /report) — фолбэк на result
    text, kb_, rest = asyncio.run(views.task_result("2026-11-13-T893"))
    assert "готово" in text
    assert rest == []
    assert "часть" not in text


def test_task_result_button_sends_rest_via_router(tg_env):
    """Кнопка «Результат»: первая часть редактированием, хвост — сообщениями."""
    long_report = "\n".join(f"деталь решения номер {i}" for i in range(300))
    async def with_report(method, path, payload=None):
        if method == "GET" and path == "/api/tasks/2026-11-13-T893/report":
            return 200, dict(ok=True, text=long_report)
        if method == "GET" and path == "/api/tasks/2026-11-13-T893":
            return 200, dict(id="2026-11-13-T893", status="done",
                             title="Аудит", body="т", priority=0.5,
                             assignee="", created="x", updated="x",
                             plan=[], result="итог", notes=[])
        return api_response(method, path, payload)
    views.api = with_report
    router.views.api = with_report
    try:
        cl = FakeClient()
        asyncio.run(router.handle_update(
            upd_callback("b:task:2026-11-13-T893:result"), cl))
    finally:
        views.api = api_response
        router.views.api = api_response
    assert "часть 1/" in cl.edited[0][2]
    assert len(cl.sent) >= 1
    assert "часть 2/" in cl.sent[0][1]
    assert "деталь решения номер 299" in cl.sent[-1][1]


def test_client_timeout_connect_cap(tg_env):
    """T981: connect-таймаут ограничен 10 c — умирающий прокси не съедает
    весь бюджет long-poll вызова."""
    c = tg_client.TgClient(token="t")
    t = c._timeout(40)
    assert t.connect == 10.0 and t.read == 40
    t2 = c._timeout(5)
    assert t2.connect == 5.0


def test_shared_client_reused_and_reset(tg_env, monkeypatch):
    """T981: общий keep-alive клиент переиспользуется, сбрасывается после
    сбоя и не кэшируется при transport (тесты)."""
    import httpx as hx
    cfg = dict(notify=dict(telegram=dict(enabled=True, bot_token="t",
                                         chat_id="100")))
    monkeypatch.setattr(tg_client.settings_mod, "read_settings",
                        lambda: cfg)
    c = tg_client.tg_cfg()
    a = tg_client._shared_client(c, None, None)
    b = tg_client._shared_client(c, None, None)
    assert a is b and a is not None
    assert tg_client._shared_client(c, hx.MockTransport(
        lambda r: hx.Response(200)), None) is None
    asyncio.run(tg_client.drop_shared_client())
    assert tg_client._shared is None


def _stub_transport(monkeypatch, order, fail_mode):
    """Подменить общий клиент bot_post заглушкой: пишет порядок режимов в
    order, валится на режиме fail_mode (None — прямое, строка — прокси)."""
    import httpx as hx

    class Stub:
        def __init__(self, mode):
            order.append(mode)
            self.mode = mode

        async def post(self, url, json=None, timeout=None):
            if self.mode == fail_mode:
                raise hx.ConnectTimeout("t")
            return hx.Response(200, json={"ok": True})

    async def noop_drop():
        return None

    monkeypatch.setattr(tg_client, "_shared_client",
                        lambda c, transport, mode: Stub(mode))
    monkeypatch.setattr(tg_client, "drop_shared_client", noop_drop)


def test_bot_post_proxy_fallback_to_direct(tg_env, monkeypatch):
    """T1485: при сбое прокси вызов повторяется напрямую; рабочий режим
    запоминается и следующим пробуется первым."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", None)
    order: list = []
    _stub_transport(monkeypatch, order, fail_mode="socks5://p")
    tmo = hx.Timeout(15, connect=10)
    r = asyncio.run(tg_client.bot_post("https://x", dict(), tmo,
                                       token="t", proxy="socks5://p"))
    assert r.status_code == 200
    assert order == ["socks5://p", None]
    assert tg_client._proxy_ok is False
    order.clear()
    r = asyncio.run(tg_client.bot_post("https://x", dict(), tmo,
                                       token="t", proxy="socks5://p"))
    assert r.status_code == 200
    assert order == [None]


def test_bot_post_direct_recovery_to_proxy(tg_env, monkeypatch):
    """T1485: работали напрямую, прямое упало — успех через прокси возвращает
    прокси первым режимом."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", False)
    order: list = []
    _stub_transport(monkeypatch, order, fail_mode=None)
    tmo = hx.Timeout(15, connect=10)
    r = asyncio.run(tg_client.bot_post("https://x", dict(), tmo,
                                       token="t", proxy="socks5://p"))
    assert r.status_code == 200
    assert order == [None, "socks5://p"]
    assert tg_client._proxy_ok is True
    order.clear()
    r = asyncio.run(tg_client.bot_post("https://x", dict(), tmo,
                                       token="t", proxy="socks5://p"))
    assert r.status_code == 200
    assert order == ["socks5://p"]


def test_bot_post_all_modes_fail_raises(tg_env, monkeypatch):
    """T1485: полный отказ (прокси и прямое) — исключение после всех трёх
    попыток [прокси, прямо, прокси]; поллер поймает и повторит по бэкоффу."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", None)
    order: list = []

    class Stub:
        def __init__(self, mode):
            order.append(mode)

        async def post(self, url, json=None, timeout=None):
            raise hx.ConnectTimeout("t")

    async def noop_drop():
        return None

    monkeypatch.setattr(tg_client, "_shared_client",
                        lambda c, transport, mode: Stub(mode))
    monkeypatch.setattr(tg_client, "drop_shared_client", noop_drop)
    with pytest.raises(hx.ConnectTimeout):
        asyncio.run(tg_client.bot_post(
            "https://x", dict(), hx.Timeout(15, connect=10),
            token="t", proxy="socks5://p"))
    assert order == ["socks5://p", None, "socks5://p"]


def test_bot_post_no_proxy_single_retry(tg_env, monkeypatch):
    """T1485: без прокси поведение T981 сохранено — один повтор на свежем
    соединении, никаких переключений режимов."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", None)
    order: list = []

    class Flaky:
        """Первый post валится, второй (свежее соединение) проходит."""

        def __init__(self, mode):
            order.append(mode)

        async def post(self, url, json=None, timeout=None):
            if len(order) == 1:
                raise hx.ConnectTimeout("t")
            return hx.Response(200, json={"ok": True})

    async def noop_drop():
        return None

    monkeypatch.setattr(tg_client, "_shared_client",
                        lambda c, transport, mode: Flaky(mode))
    monkeypatch.setattr(tg_client, "drop_shared_client", noop_drop)
    r = asyncio.run(tg_client.bot_post("https://x", dict(),
                                       hx.Timeout(15, connect=10),
                                       token="t", proxy=None))
    assert r.status_code == 200
    assert order == [None, None]


def test_bot_post_proxy_error_falls_back(tg_env, monkeypatch):
    """T1485 rework F001: ProxyError/ReadError/WriteError — тоже транспортные
    сбои; при ProxyError на прокси вызов повторяется напрямую, а не падает
    с первой попытки."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", None)
    order: list = []

    class ProxyDead:
        def __init__(self, mode):
            order.append(mode)
            self.mode = mode

        async def post(self, url, json=None, timeout=None):
            if self.mode:
                raise hx.ProxyError("403 Forbidden")
            return hx.Response(200, json=dict(ok=True))

    async def noop_drop():
        return None

    monkeypatch.setattr(tg_client, "_shared_client",
                        lambda c, transport, mode: ProxyDead(mode))
    monkeypatch.setattr(tg_client, "drop_shared_client", noop_drop)
    r = asyncio.run(tg_client.bot_post("https://x", dict(),
                                       hx.Timeout(15, connect=10),
                                       token="t", proxy="socks5://p"))
    assert r.status_code == 200
    assert order == ["socks5://p", None]
    assert tg_client._proxy_ok is False


def test_get_file_http_error_switches_mode(tg_env, monkeypatch):
    """T1485 rework F002: HTTP-ошибка скачивания через прокси — пробуется
    прямое; прокси запоминается рабочим только после фактического успеха
    (раньше _remember_mode стоял до проверки статуса)."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", None)
    responses = [hx.Response(500), hx.Response(200, content=b"voice")]
    modes_used: list = []

    class FakeHttp:
        """Подмена AsyncClient в get_file: помнит режим, отдаёт ответы."""
        def __init__(self, timeout=None, proxy=None, transport=None):
            modes_used.append(proxy)

        async def __aenter__(self):
            return self

        async def __aexit__(self, *a):
            return False

        async def get(self, url):
            return responses.pop(0)

    monkeypatch.setattr(tg_client.httpx, "AsyncClient", FakeHttp)
    cl = tg_client.TgClient(token="t", proxy="socks5://p")

    async def fake_call(method, payload=None, timeout=15.0):
        return 200, dict(result=dict(file_path="voice/msg.ogg"))

    monkeypatch.setattr(cl, "call", fake_call)
    name, data = asyncio.run(cl.get_file("fid"))
    assert name == "msg.ogg" and data == b"voice"
    assert modes_used == ["socks5://p", None]
    assert not responses
    assert tg_client._proxy_ok is False


def test_get_file_http_error_both_modes_fail(tg_env, monkeypatch):
    """T1485 rework F002: HTTP-ошибки в обоих режимах — (None, None), режим
    не запомнен вовсе (ни прокси, ни прямое)."""
    import httpx as hx
    monkeypatch.setattr(tg_client, "_proxy_ok", None)
    responses = [hx.Response(500), hx.Response(502)]
    modes_used: list = []

    class FakeHttp:
        def __init__(self, timeout=None, proxy=None, transport=None):
            modes_used.append(proxy)

        async def __aenter__(self):
            return self

        async def __aexit__(self, *a):
            return False

        async def get(self, url):
            return responses.pop(0)

    monkeypatch.setattr(tg_client.httpx, "AsyncClient", FakeHttp)
    cl = tg_client.TgClient(token="t", proxy="socks5://p")

    async def fake_call(method, payload=None, timeout=15.0):
        return 200, dict(result=dict(file_path="voice/msg.ogg"))

    monkeypatch.setattr(cl, "call", fake_call)
    name, data = asyncio.run(cl.get_file("fid"))
    assert name is None and data is None
    assert modes_used == ["socks5://p", None]
    assert not responses
    assert tg_client._proxy_ok is None


def test_task_card_missing_shows_stale_message(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:task:2026-11-01-T001"), cl))
    assert "не найдена" in cl.edited[0][2]
    assert "устаревшая кнопка" in cl.edited[0][2]


def test_done_requires_confirmation(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:task:2026-11-13-T893:done"), cl))
    text = cl.edited[0][2]
    assert "Закрыть задачу" in text
    datas = [b["callback_data"] for row in
             cl.edited[0][3]["inline_keyboard"] for b in row]
    assert "b:task:2026-11-13-T893:done:ok" in datas


def test_done_ok_claims_and_releases(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:task:2026-11-13-T893:done:ok"), cl))
    calls = tg_env["calls"]
    claim = [c for c in calls if c[1].endswith("/claim")]
    release = [c for c in calls if c[1].endswith("/release")]
    assert claim and release
    assert release[0][2]["status"] == "done"
    assert release[0][2]["agent"] == "telegram"
    assert "закрыта" in cl.edited[0][2]


def test_done_ok_stale_confirmation_rejected(tg_env):
    # кнопка нажата, но задача уже закрыта — подтверждение не должно работать
    async def stale(method, path, payload=None):
        if method == "GET" and path.endswith("2026-11-13-T893"):
            return 200, dict(id="2026-11-13-T893", status="done", title="Аудит",
                             body="", priority=0.5, assignee="",
                             created="x", updated="x", plan=[], result="",
                             notes=[])
        return api_response(method, path, payload)
    views.api = stale
    try:
        cl = FakeClient()
        asyncio.run(router.handle_update(
            upd_callback("b:task:2026-11-13-T893:done:ok"), cl))
        calls = tg_env["calls"]
        assert not [c for c in calls if c[1].endswith("/release")]
        assert "подтверждение устарело" in cl.sent[-1][1]
    finally:
        views.api = api_response


def test_open_returns_to_queue(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:task:2026-11-12-T880:open"), cl))
    release = [c for c in tg_env["calls"] if c[1].endswith("/release")]
    assert release and release[0][2]["status"] == "open"
    assert "возвращена в очередь" in cl.edited[0][2]


# --- создание задач и уточнения ----------------------------------------------------

def test_new_task_flow_via_button(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_callback("b:new"), cl))
    # бот попросил текст
    assert "Новая задача" in cl.sent[0][1]
    asyncio.run(router.handle_update(upd_message("Сделай отчёт", uid=9), cl))
    created = [c for c in tg_env["calls"]
               if c[0] == "POST" and c[1] == "/api/tasks"]
    assert created and created[0][2]["source"] == "telegram"
    assert created[0][2]["text"] == "Сделай отчёт"
    assert "T990" in cl.sent[-1][1]
    datas = [b["callback_data"] for row in
             cl.sent[-1][2]["inline_keyboard"] for b in row]
    assert "b:task:2026-11-14-T990" in datas


def test_new_task_slash_command_with_text(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("/new Прогреть кэш"), cl))
    created = [c for c in tg_env["calls"]
               if c[0] == "POST" and c[1] == "/api/tasks"]
    assert created and created[0][2]["text"] == "Прогреть кэш"


def test_note_flow_via_button(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:task:2026-11-13-T893:note"), cl))
    assert "Уточнение" in cl.sent[0][1]
    asyncio.run(router.handle_update(upd_message("Добавь метрики", uid=9), cl))
    notes = [c for c in tg_env["calls"] if c[1].endswith("/note")]
    assert notes and notes[0][2]["resume"] is True
    assert notes[0][2]["text"] == "Добавь метрики"


def test_reply_id_colon_creates_note(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_message("2026-11-13-T893: поправь отчёт"), cl))
    notes = [c for c in tg_env["calls"] if c[1].endswith("/note")]
    assert notes and "поправь отчёт" in notes[0][2]["text"]


def test_cancel_clears_pending(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_callback("b:new"), cl))
    asyncio.run(router.handle_update(upd_message("/cancel", uid=9), cl))
    assert state.get("100").get("mode") is None
    # после отмены обычный текст снова считается новой задачей (ТЗ п.8.1)
    asyncio.run(router.handle_update(upd_message("обычный текст", uid=11), cl))
    created = [c for c in tg_env["calls"]
               if c[0] == "POST" and c[1] == "/api/tasks"]
    assert created and created[0][2]["text"] == "обычный текст"


def test_plain_text_creates_task(tg_env):
    """ТЗ п.8.1 (уточнение владельца 14.11): прислал текст -> задача создана,
    без меню-угадайки."""
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_message("Погода в Шарм-эль-Шейхе по часам", uid=12), cl))
    created = [c for c in tg_env["calls"]
               if c[0] == "POST" and c[1] == "/api/tasks"]
    assert created and created[0][2]["text"] == "Погода в Шарм-эль-Шейхе по часам"
    assert created[0][2]["source"] == "telegram"
    assert "Задача создана" in cl.sent[0][1]


def test_plain_text_creation_failure_reports(tg_env, monkeypatch):
    async def fail_api(method, path, payload=None):
        if method == "POST" and path == "/api/tasks":
            return 500, dict(detail="boom")
        return api_response(method, path, payload)
    monkeypatch.setattr(router.views, "api", fail_api)
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("текст задачи", uid=13), cl))
    assert "Не удалось создать" in cl.sent[0][1]


# --- дедупликация и восстановление -------------------------------------------------

def test_duplicate_update_processed_once(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("Сделай отчёт", uid=50), cl))
    n_after_first = len([c for c in tg_env["calls"] if c[1] == "/api/tasks"])
    asyncio.run(router.handle_update(upd_message("Сделай отчёт", uid=50), cl))
    n_after_second = len([c for c in tg_env["calls"] if c[1] == "/api/tasks"])
    assert n_after_first == n_after_second


def test_offset_survives_restart(tg_env):
    state.set_offset(77)
    state.reset_for_tests()          # имитация перезапуска: кэш сброшен
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("/status", uid=70), cl))
    assert not cl.sent               # update уже обрабатывался до рестарта
    asyncio.run(router.handle_update(upd_message("/status", uid=80), cl))
    assert cl.sent


def test_pending_mode_survives_restart(tg_env):
    state.set("100", mode="new_task")
    state.reset_for_tests()
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("Задача после рестарта", uid=90), cl))
    created = [c for c in tg_env["calls"]
               if c[0] == "POST" and c[1] == "/api/tasks"]
    assert created and created[0][2]["text"] == "Задача после рестарта"


def test_state_ttl_clears_stale_input(tg_env):
    import time
    state.set("100", mode="new_task")
    d = state.load()
    d["chats"]["100"]["updated"] = time.time() - 7200
    state.save()
    state.reset_for_tests()
    assert state.get("100").get("mode") is None


# --- навыки ------------------------------------------------------------------------

def test_skills_list_and_card(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("/skills"), cl))
    assert "Дежурство OMS" in cl.sent[0][1]
    asyncio.run(router.handle_update(
        upd_callback("b:skill:дежурство"), cl))
    assert "дежурь" in cl.edited[0][2]


def test_skill_run_without_params(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:skillrun:дежурство"), cl))
    runs = [c for c in tg_env["calls"] if c[1].endswith("/run")]
    assert runs
    assert "T991" in cl.edited[0][2]


def test_skill_run_with_required_param_prompts(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:skillrun:с-параметром"), cl))
    runs = [c for c in tg_env["calls"] if c[1].endswith("/run")]
    assert not runs                    # сначала запрос параметра
    assert "город" in cl.sent[0][1]
    assert state.get("100").get("mode") == "skill"
    asyncio.run(router.handle_update(upd_message("Москва", uid=9), cl))
    runs = [c for c in tg_env["calls"] if c[1].endswith("/run")]
    assert runs and runs[0][2]["inputs"] == dict(город="Москва")
    assert "T991" in cl.sent[-1][1]


def test_skill_input_invalid_number_reprompts(tg_env):
    runs = []

    async def num_skill(method, path, payload=None):
        if method == "GET" and path == "/api/skills/число":
            return 200, dict(name="число", title="Числовой", text="",
                             inputs=[dict(name="лимит", type="integer",
                                          required=True, default=None)])
        if method == "POST" and path == "/api/skills/число/run":
            runs.append(payload)
        return api_response(method, path, payload)
    views.api = num_skill
    try:
        cl = FakeClient()
        asyncio.run(router.handle_update(
            upd_callback("b:skillrun:число"), cl))
        asyncio.run(router.handle_update(upd_message("двадцать", uid=9), cl))
        assert "Нужно число" in cl.sent[-1][1]
        assert not [c for c in tg_env["calls"] if c[1].endswith("/run")]
        asyncio.run(router.handle_update(upd_message("42", uid=10), cl))
        assert runs and runs[0]["inputs"] == dict(лимит=42)
    finally:
        views.api = api_response


def test_skill_run_429_debounce_message(tg_env):
    async def deb(method, path, payload=None):
        if method == "POST" and path == "/api/skills/дежурство/run":
            return 429, dict(detail="debounce")
        return api_response(method, path, payload)
    views.api = deb
    try:
        cl = FakeClient()
        asyncio.run(router.handle_update(
            upd_callback("b:skillrun:дежурство"), cl))
        assert "защита от дубля" in cl.edited[0][2]
    finally:
        views.api = api_response


# --- агенты и система ----------------------------------------------------------------

def test_agents_view_states(tg_env):
    text, kb_ = asyncio.run(views.agents_view())
    assert "работает (1)" in text
    assert "отключён" in text
    datas = [b["callback_data"] for row in kb_["inline_keyboard"]
             for b in row]
    assert "b:agent:codex" in datas


def test_agent_off_requires_confirmation(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:agentoff:claude"), cl))
    text = cl.edited[0][2]
    assert "Отключить" in text and "дорешается" in text
    asyncio.run(router.handle_update(
        upd_callback("b:agentoff:claude:ok", uid=9), cl))
    offs = [c for c in tg_env["calls"]
            if c[1] == "/api/agents/claude/enabled"]
    assert offs and offs[0][2]["enabled"] is False


def test_agent_on(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(
        upd_callback("b:agenton:codex:ok"), cl))
    ons = [c for c in tg_env["calls"]
           if c[1] == "/api/agents/codex/enabled"]
    assert ons and ons[0][2]["enabled"] is True


def test_system_view(tg_env):
    text, kb_ = asyncio.run(views.system_view())
    assert "работает" in text
    assert "Всего задач: 853" in text
    assert "неприменённые правки" not in text


def test_settings_view_shows_chat(tg_env):
    text, kb_ = asyncio.run(views.settings_view())
    assert "включён" in text and "100" in text


# --- совместимость и клиент ---------------------------------------------------------

def test_legacy_callback_prefix_routed(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_callback("a:help"), cl))
    assert cl.edited and "Команды" in cl.edited[0][2]


def test_legacy_commands_still_work(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_message("/list"), cl))
    assert "Активные" in cl.sent[0][1]
    asyncio.run(router.handle_update(
        upd_message("/task 2026-11-13-T893"), cl))
    assert "T893" in cl.sent[-1][1]


def test_unknown_callback_shows_menu_button(tg_env):
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_callback("b:never:heard"), cl))
    assert "Не понял кнопку" in cl.edited[0][2]


def test_client_sends_and_parses_fallback(tg_env):
    """HTML-сбой parse_mode -> повтор сырым текстом; 429 -> retry_after."""
    import httpx as hx

    def handler(request):
        payload = request.read()
        if b"parse_mode" in payload and b"bad<" in payload:
            return hx.Response(400, json=dict(
                description="Bad Request: can't parse entities"))
        return hx.Response(200, json=dict(ok=True, result=dict(message_id=1)))

    transport = hx.MockTransport(handler)
    c = tg_client.TgClient(token="t", transport=transport)
    ok = asyncio.run(c.send_message("100", "bad< текст"))
    assert ok and ok["message_id"] == 1


def test_client_429_retries_after(tg_env):
    import httpx as hx
    tries = []

    def handler(request):
        tries.append(1)
        if len(tries) == 1:
            return hx.Response(429, json=dict(
                parameters=dict(retry_after=0)))
        return hx.Response(200, json=dict(ok=True))

    c = tg_client.TgClient(token="t", transport=hx.MockTransport(handler))
    st, data = asyncio.run(c.call("sendMessage", dict(chat_id="1", text="x")))
    assert st == 200 and len(tries) == 2


def test_set_my_commands_payload(tg_env):
    import httpx as hx
    seen = []

    def handler(request):
        import json as json_mod
        seen.append(json_mod.loads(request.read()))
        return hx.Response(200, json=dict(ok=True))

    c = tg_client.TgClient(token="t", transport=hx.MockTransport(handler))
    assert asyncio.run(c.set_commands()) is True
    cmds = seen[0]["commands"]
    names = [x["command"] for x in cmds]
    for expected in ("start", "menu", "new", "tasks", "skills", "agents",
                     "status", "settings", "help", "cancel"):
        assert expected in names


def test_empty_category_list_renders(tg_env):
    async def empty(method, path, payload=None):
        if method == "GET" and path == "/api/tasks":
            return 200, []
        return api_response(method, path, payload)
    views.api = empty
    try:
        text, kb_ = asyncio.run(views.task_list("active", 0))
        assert "Пусто" in text
        datas = [b["callback_data"] for row in kb_["inline_keyboard"]
                 for b in row]
        assert all(d for d in datas)  # пустых рядов кнопок нет
    finally:
        views.api = api_response


def test_task_list_result_button_on_done(tg_env):
    # завершённая задача: «Результат» и «Уточнить» есть, «Закрыть» — нет
    # (уточнение по done возвращает задачу в работу — main.py note/resume)
    async def done_only(method, path, payload=None):
        if method == "GET" and path == "/api/tasks/2026-11-13-T893":
            return 200, dict(id="2026-11-13-T893", status="done",
                             title="Аудит", body="т", priority=0.5,
                             assignee="", created="x", updated="x",
                             plan=[], result="итог", notes=[])
        return api_response(method, path, payload)
    views.api = done_only
    try:
        text, kb_ = asyncio.run(views.task_card("2026-11-13-T893"))
        datas = [b["callback_data"] for row in kb_["inline_keyboard"]
                 for b in row]
        assert "b:task:2026-11-13-T893:result" in datas
        assert "b:task:2026-11-13-T893:note" in datas
        assert "b:task:2026-11-13-T893:done" not in datas
    finally:
        views.api = api_response


def test_note_flow_on_done_task_reopens(tg_env):
    """Уточнение по завершённой задаче (владелец 14.11, T983): кнопка
    «Уточнить» на done-карточке принимает текст и шлёт note с resume=True —
    сервер сам возвращает задачу в очередь."""
    calls = tg_env["calls"]
    async def done_only(method, path, payload=None):
        calls.append((method, path, payload))
        if method == "GET" and path == "/api/tasks/2026-11-13-T893":
            return 200, dict(id="2026-11-13-T893", status="done",
                             title="Аудит", body="т", priority=0.5,
                             assignee="", created="x", updated="x",
                             plan=[], result="итог", notes=[])
        return api_response(method, path, payload)
    views.api = done_only
    router.views.api = done_only
    try:
        cl = FakeClient()
        asyncio.run(router.handle_update(
            upd_callback("b:task:2026-11-13-T893:note"), cl))
        assert "Уточнение" in cl.sent[0][1]
        asyncio.run(router.handle_update(
            upd_message("перепроверь пункт 3", uid=9), cl))
        notes = [c for c in calls if c[1].endswith("/note")]
        assert notes and notes[0][2]["resume"] is True
        assert notes[0][2]["text"] == "перепроверь пункт 3"
    finally:
        views.api = api_response
        router.views.api = api_response

# --- голосовые сообщения и reply (уточнения владельца 14.11) -----------------------

def upd_voice(uid=14, chat="100"):
    m = dict(message_id=2, date=0, voice=dict(file_id="fv1", duration=3),
             chat=dict(id=int(chat)))
    m["from"] = dict(id=100, is_bot=False, first_name="V")
    return dict(update_id=uid, message=m)


def test_voice_without_stt_replies_hint(tg_env, monkeypatch):
    monkeypatch.setattr(router.stt, "stt_command", lambda: "")
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_voice(), cl))
    assert not [c for c in tg_env["calls"]
                if c[0] == "POST" and c[1] == "/api/tasks"]
    assert "не распознаю" in cl.sent[0][1] or "STT" in cl.sent[0][1]
    assert "текстом" in cl.sent[0][1]


def test_voice_with_stt_confirms_then_creates(tg_env, monkeypatch):
    monkeypatch.setattr(router.stt, "stt_command",
                        lambda: "whisper-cli -f {in}")
    async def fake_file(self, file_id):
        return "voice.ogg", b"ogg-bytes"
    monkeypatch.setattr(FakeClient, "get_file", fake_file)
    async def fake_transcribe(data, suffix=".ogg"):
        assert suffix == ".ogg"
        return "Погода в Шарм-эль-Шейхе по часам"
    monkeypatch.setattr(router.stt, "transcribe", fake_transcribe)
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_voice(uid=15), cl))
    # показан распознанный текст, задача ещё НЕ создана (ТЗ п.19: подтверждение)
    assert "Распознаю" in cl.sent[0][1]
    assert "Распознано" in cl.sent[1][1]
    assert not [c for c in tg_env["calls"]
                if c[0] == "POST" and c[1] == "/api/tasks"]
    asyncio.run(router.handle_update(upd_callback("b:confirm", uid=16), cl))
    # T1512: подтверждение исполняется через голосовой конвейер
    # (store.create_task), а не POST /api/tasks — проверяем факт создания
    from server import store as store_mod
    tasks = [t for p in config.TASKS.rglob("*.md")
             if (t := store_mod.read_task(p.stem))]
    assert len(tasks) == 1
    assert tasks[0]["title"].startswith("Погода в Шарм-эль-Шейхе")


def test_voice_stt_failure_reports(tg_env, monkeypatch):
    monkeypatch.setattr(router.stt, "stt_command",
                        lambda: "whisper-cli -f {in}")
    async def fake_file(self, file_id):
        return "voice.ogg", b"ogg-bytes"
    monkeypatch.setattr(FakeClient, "get_file", fake_file)
    async def fail_transcribe(data, suffix=".ogg"):
        return None
    monkeypatch.setattr(router.stt, "transcribe", fail_transcribe)
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_voice(uid=17), cl))
    assert "Распознаю" in cl.sent[0][1]
    assert "Не получилось распознать" in cl.sent[1][1]


def test_reply_to_notification_adds_note(tg_env):
    from server.telegram import state as tg_state
    tg_state.bind_message("100", 77, "2026-11-13-T893")
    cl = FakeClient()
    m = msg("поправь отчёт к вечеру")
    m["reply_to_message"] = dict(message_id=77)
    asyncio.run(router.handle_update(dict(update_id=18, message=m), cl))
    notes = [c for c in tg_env["calls"] if c[1].endswith("/note")]
    assert notes and notes[0][1] == "/api/tasks/2026-11-13-T893/note"
    assert notes[0][2]["text"] == "поправь отчёт к вечеру"
    assert notes[0][2]["resume"] is True


def test_reply_to_unknown_message_not_guessing(tg_env):
    cl = FakeClient()
    m = msg("просто ответ не на уведомление")
    m["reply_to_message"] = dict(message_id=999)
    asyncio.run(router.handle_update(dict(update_id=19, message=m), cl))
    # неизвестный reply: текст без «ID:» — создаётся задача (ТЗ п.8.1)
    created = [c for c in tg_env["calls"]
               if c[0] == "POST" and c[1] == "/api/tasks"]
    assert created


def test_msgmap_pruned(tg_env):
    from server.telegram import state as tg_state
    for i in range(tg_state.MSGMAP_MAX + 20):
        tg_state.bind_message("100", i, "2026-11-13-T893")
    mm = tg_state.load().get("msgmap", dict()).get("100", dict())
    assert len(mm) <= tg_state.MSGMAP_MAX



def test_bot_post_retries_once_on_transient(tg_env, monkeypatch):
    """Уточнение владельца 14.11: транс-сбой (прокси не принял новое
    соединение, ConnectTimeout с пустым сообщением) -> ОДИН повтор на
    свежем соединении; нажатие кнопки больше не теряется молча."""
    import httpx as hx

    class FlakyShared:
        def __init__(self):
            self.calls = 0

        async def post(self, url, json=None, timeout=None):
            self.calls += 1
            if self.calls == 1:
                raise hx.ConnectTimeout("")
            return hx.Response(200, json=dict(ok=True, result=dict()))

    flaky = FlakyShared()
    monkeypatch.setattr(tg_client, "_shared_client", lambda *a, **k: flaky)
    tmo = hx.Timeout(15, connect=10)
    r = asyncio.run(tg_client.bot_post("https://api.telegram.org/botT/getMe",
                                       dict(), tmo, token="t"))
    assert r.status_code == 200 and flaky.calls == 2


def test_bot_post_raises_after_second_failure(tg_env, monkeypatch):
    """Оба attempts упали — исключение поднимается (клиент сброшен)."""
    import httpx as hx

    class DeadShared:
        async def post(self, url, json=None, timeout=None):
            raise hx.ConnectError("")

    monkeypatch.setattr(tg_client, "_shared_client", lambda *a, **k: DeadShared())
    with pytest.raises(hx.ConnectError):
        asyncio.run(tg_client.bot_post("https://x", dict(),
                                       hx.Timeout(5), token="t"))
    assert tg_client._shared is None


def test_callback_failure_answers_with_error(tg_env, monkeypatch):
    """Уточнение владельца 14.11: сбой handler на нажатии кнопки — спиннер
    останавливается fallback-ответом «Ошибка, попробуйте ещё раз» (раньше
    нажатие терялось молча с висящими часами)."""
    class RecordingClient(FakeClient):
        def __init__(self):
            super().__init__()
            self.answered_full = []

        async def answer_callback(self, callback_id, text=None):
            self.answered.append(callback_id)
            self.answered_text = text

    async def boom(cb, cl):
        raise RuntimeError("edit failed")

    monkeypatch.setattr(router, "handle_callback", boom)
    cl = RecordingClient()
    asyncio.run(router.handle_update(upd_callback("b:menu"), cl))
    assert cl.answered == ["cb1"]
    assert cl.answered_text == "Ошибка, попробуйте ещё раз"


# --- фото от владельца (бага T1245: фото терялись молча) -----------------------

class FakeFilesClient(FakeClient):
    """FakeClient + замоканное скачивание файлов из Telegram."""

    def __init__(self, files=None):
        super().__init__()
        self.files = files or dict()

    async def get_file(self, file_id):
        got = self.files.get(file_id)
        if got is None:
            return None, None
        return got


def photo_msg(chat="100", caption=None, sizes=None, reply_to=None):
    m = dict(message_id=3, date=0, chat=dict(id=int(chat)),
             photo=sizes or [dict(file_id="ph_small", width=90, height=90),
                             dict(file_id="ph_big", width=1280, height=960)])
    if caption:
        m["caption"] = caption
    if reply_to:
        m["reply_to_message"] = dict(message_id=reply_to)
    m["from"] = dict(id=100, is_bot=False, first_name="V")
    return m


def _saved_rel(tmp_path, monkeypatch):
    inbox = tmp_path / "inbox"
    monkeypatch.setattr(config, "INBOX", inbox)
    return inbox


def test_photo_in_note_mode_attaches_to_task(tg_env, tmp_path, monkeypatch):
    inbox = _saved_rel(tmp_path, monkeypatch)
    state.set("100", mode="note", task_id="2026-11-13-T893")
    cl = FakeFilesClient(dict(ph_big=("painting.jpg", b"JPEGDATA")))
    asyncio.run(router.handle_message(photo_msg(), cl))
    saved = list(inbox.rglob("painting.jpg"))
    assert len(saved) == 1
    rel = str(saved[0].relative_to(inbox))
    notes = [c for c in tg_env["calls"]
             if c[0] == "POST" and c[1].endswith("/note")]
    assert len(notes) == 1
    tid, payload = notes[0][1].rsplit("/", 1)[0], notes[0][2]
    assert tid == "/api/tasks/2026-11-13-T893"
    assert payload["attachments"] == [rel]
    assert "/api/inbox/" + rel in payload["text"]
    assert any("добавлено к" in s[1] for s in cl.sent)


def test_photo_uses_largest_size(tg_env, tmp_path, monkeypatch):
    inbox = _saved_rel(tmp_path, monkeypatch)
    state.set("100", mode="note", task_id="2026-11-13-T893")
    cl = FakeFilesClient(dict(ph_small=("s.jpg", b"SMALL"),
                              ph_big=("b.jpg", b"BIGDATA")))
    asyncio.run(router.handle_message(photo_msg(), cl))
    saved = list(inbox.rglob("b.jpg"))
    assert len(saved) == 1 and saved[0].read_bytes() == b"BIGDATA"
    assert not list(inbox.rglob("s.jpg"))


def test_photo_reply_binds_to_task(tg_env, tmp_path, monkeypatch):
    _saved_rel(tmp_path, monkeypatch)
    state.bind_message("100", 42, "2026-11-13-T893")
    cl = FakeFilesClient(dict(ph_big=("p.jpg", b"D")))
    asyncio.run(router.handle_message(photo_msg(reply_to=42), cl))
    notes = [c for c in tg_env["calls"]
             if c[0] == "POST" and c[1].endswith("/note")]
    assert len(notes) == 1
    assert "2026-11-13-T893" in notes[0][1]


def test_photo_album_and_followup_keep_the_task_context(tg_env, tmp_path, monkeypatch):
    tid = "2026-11-13-T893"
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    cl = FakeFilesClient({"ph_big": ("painting.jpg", b"JPEGDATA")})
    asyncio.run(router.handle_callback(upd_callback(f"b:task:{tid}:note")["callback_query"], cl))
    first = photo_msg()
    first["media_group_id"] = "42"
    asyncio.run(router.handle_message(first, cl))
    asyncio.run(router.handle_message(upd_message("Это дедушкина картина")["message"], cl))
    asyncio.run(router.handle_callback(
        upd_callback(f"b:task:{tid}:note_done")["callback_query"], cl))
    second = photo_msg()
    second["media_group_id"] = "42"
    asyncio.run(router.handle_message(second, cl))
    notes = [c for c in tg_env["calls"] if c[1].endswith("/note")]
    assert [c[1] for c in notes] == [f"/api/tasks/{tid}/note"] * 3
    assert notes[1][2]["text"] == "Это дедушкина картина"
    assert len({notes[0][2]["attachments"][0], notes[2][2]["attachments"][0]}) == 2
    assert not any(c[0] == "POST" and c[1] == "/api/tasks" for c in tg_env["calls"])


def test_photo_with_caption_creates_task_with_attachment(
        tg_env, tmp_path, monkeypatch):
    inbox = _saved_rel(tmp_path, monkeypatch)
    cl = FakeFilesClient(dict(ph_big=("pic.jpg", b"D")))
    asyncio.run(router.handle_message(photo_msg(caption="Повесь картину"), cl))
    created = [c for c in tg_env["calls"] if c == ("POST", "/api/tasks", None)]
    tasks = [c for c in tg_env["calls"] if c[0] == "POST" and c[1] == "/api/tasks"]
    assert len(tasks) == 1
    payload = tasks[0][2]
    assert payload["text"] == "Повесь картину"
    rel = str((list(inbox.rglob("pic.jpg"))[0]).relative_to(inbox))
    assert payload["attachments"] == [rel]


def test_photo_in_new_task_mode_stashes_until_text(tg_env, tmp_path,
                                                   monkeypatch):
    inbox = _saved_rel(tmp_path, monkeypatch)
    state.set("100", mode="new_task")
    cl = FakeFilesClient(dict(ph_big=("pic.jpg", b"D")))
    asyncio.run(router.handle_message(photo_msg(), cl))
    assert not [c for c in tg_env["calls"] if c[1] == "/api/tasks"]
    assert "текст задачи" in cl.sent[-1][1]
    st_ = state.get("100")
    rel = str((list(inbox.rglob("pic.jpg"))[0]).relative_to(inbox))
    assert st_["files"] == [rel]
    asyncio.run(router.handle_message(msg("Разберись с картинами"), cl))
    tasks = [c for c in tg_env["calls"] if c[0] == "POST" and c[1] == "/api/tasks"]
    assert len(tasks) == 1 and tasks[0][2]["attachments"] == [rel]


def test_bare_photo_without_context_hints(tg_env, tmp_path, monkeypatch):
    _saved_rel(tmp_path, monkeypatch)
    cl = FakeFilesClient(dict(ph_big=("pic.jpg", b"D")))
    asyncio.run(router.handle_message(photo_msg(), cl))
    assert not [c for c in tg_env["calls"] if c[0] == "POST"]
    assert "сохранено" in cl.sent[-1][1]


def test_photo_download_failure_reports(tg_env, tmp_path, monkeypatch):
    _saved_rel(tmp_path, monkeypatch)
    state.set("100", mode="note", task_id="2026-11-13-T893")
    cl = FakeFilesClient()  # file_id неизвестен -> (None, None)
    asyncio.run(router.handle_message(photo_msg(), cl))
    assert not [c for c in tg_env["calls"] if c[0] == "POST"]
    assert "Не удалось скачать" in cl.sent[-1][1]


def test_image_document_treated_like_photo(tg_env, tmp_path, monkeypatch):
    _saved_rel(tmp_path, monkeypatch)
    state.set("100", mode="note", task_id="2026-11-13-T893")
    m = dict(message_id=4, date=0, chat=dict(id=100),
             document=dict(file_id="doc1", mime_type="image/jpeg",
                           file_name="painting.jpg"))
    m["from"] = dict(id=100, is_bot=False, first_name="V")
    cl = FakeFilesClient(dict(doc1=("painting.jpg", b"D")))
    asyncio.run(router.handle_message(m, cl))
    notes = [c for c in tg_env["calls"]
             if c[0] == "POST" and c[1].endswith("/note")]
    assert len(notes) == 1 and notes[0][2]["attachments"]
