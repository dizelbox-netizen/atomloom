"""Тесты каналов уведомлений (notify.py): парсер команд, фильтрация событий,
дедуп почты, безопасность отправки. Модуль долго был без покрытия (383 строки),
хотя пропущенное уведомление = пропущенная задача (поручение 23.10)."""
import asyncio

import httpx
import pytest

from server import config, notify


@pytest.fixture()
def notify_cfg(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    for d in (config.TASKS, config.META):
        d.mkdir(parents=True, exist_ok=True)
    return tmp_path


def test_tg_cfg_requires_enabled_token_chat(notify_cfg, monkeypatch):
    cfg = {"notify": {"telegram": {"enabled": True}}}
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)
    assert notify._tg_cfg() == {}          # нет токена/чата — канал молчит
    cfg["notify"]["telegram"].update({"bot_token": "t", "chat_id": "1"})
    assert notify._tg_cfg().get("bot_token") == "t"
    cfg["notify"]["telegram"]["enabled"] = False
    assert notify._tg_cfg() == {}


def test_tg_send_disabled_is_noop(notify_cfg, monkeypatch):
    monkeypatch.setattr(notify, "_tg_cfg", lambda: {})
    asyncio.run(notify.tg_send("привет"))  # не падает и не ходит в сеть


def test_tg_send_http_error_does_not_raise(notify_cfg, monkeypatch):
    monkeypatch.setattr(notify, "_tg_cfg",
                        lambda: {"enabled": True, "bot_token": "t", "chat_id": "1"})

    class _R:
        status_code = 400
        text = "bad"

    async def _fake_post(*a, **kw):
        return _R()

    class _CL:
        def __init__(self, *a, **kw):
            pass

        async def __aenter__(self):
            return self

        async def __aexit__(self, *a):
            return False

        async def post(self, *a, **kw):
            return await _fake_post(*a, **kw)

    monkeypatch.setattr(notify.httpx, "AsyncClient", _CL)
    asyncio.run(notify.tg_send("текст"))   # warning, не exception


def test_handle_command_help_and_ping():
    assert "/list" in asyncio.run(notify.handle_command("/help", "telegram"))
    assert "pong" in asyncio.run(notify.handle_command("/ping", "telegram"))


def test_handle_command_note_shortcut():
    seen = {}

    async def fake_api(method, path, payload=None):
        seen["method"], seen["path"], seen["payload"] = method, path, payload
        return 200, {}

    notify._api = fake_api
    out = asyncio.run(notify.handle_command(
        "2026-10-23-T001: поправь отчёт", "telegram"))
    assert seen["path"] == "/api/tasks/2026-10-23-T001/note"
    assert "уточнение добавлено" in out


def test_handle_command_new_task():
    seen = {}

    async def fake_api(method, path, payload=None):
        seen["method"], seen["path"], seen["payload"] = method, path, payload
        if method == "POST" and path == "/api/tasks":
            return 200, {"id": "2026-10-23-T002"}
        return 200, {}

    notify._api = fake_api
    out = asyncio.run(notify.handle_command("/new сделать дашборд", "telegram"))
    assert seen["payload"]["source"] == "telegram"
    assert "2026-10-23-T002" in out


def test_handle_command_done_claims_then_releases():
    calls = []

    async def fake_api(method, path, payload=None):
        calls.append((method, path, payload))
        return 200, {}

    notify._api = fake_api
    out = asyncio.run(notify.handle_command("/done 2026-10-23-T003", "telegram"))
    methods = [(m, p) for m, p, _ in calls]
    assert ("POST", "/api/tasks/2026-10-23-T003/claim") in methods
    assert ("POST", "/api/tasks/2026-10-23-T003/release") in methods
    assert "✅" in out


def test_handle_command_open_respects_foreign_lease():
    async def fake_api(method, path, payload=None):
        if method == "GET":
            return 200, {"id": "2026-10-23-T004", "lease": {"agent": "claude"}}
        return 200, {}

    notify._api = fake_api
    out = asyncio.run(notify.handle_command("/open 2026-10-23-T004", "telegram"))
    assert "в работе у «claude»" in out


def test_handle_command_unknown():
    out = asyncio.run(notify.handle_command("/ночь", "telegram"))
    assert "не понял команду" in out


def test_on_task_event_no_loop_is_silent(notify_cfg):
    # вне asyncio-цикла хук обязан молча выйти, не ронять вызвавший код
    notify.on_task_event({"type": "task:created", "task": {"id": "x"}})


def test_on_task_event_skips_channel_loop(notify_cfg):
    captured = []

    def fake_create_task(coro):
        captured.append(coro)
        coro.close()  # не запускаем — только фиксируем факт
        return None

    async def main():
        loop = asyncio.get_running_loop()
        monkey_loop = lambda coro: fake_create_task(coro)
        old = loop.create_task
        loop.create_task = monkey_loop
        try:
            # задача из telegram — петля, уведомления нет
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t1", "source": "telegram"}})
            assert captured == []
            # обычная задача — уведомление запланировано
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t2", "source": "web",
                                           "text": "Купить молоко"}})
            assert len(captured) == 1
            # задача без тела (T243: карточка ещё не дочитана) — молча пропущена
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t3", "source": "web"}})
            assert len(captured) == 1
        finally:
            loop.create_task = old

    asyncio.run(main())


def test_notify_all_gathers_both_channels(notify_cfg, monkeypatch):
    sent = []
    monkeypatch.setattr(notify, "tg_send", lambda text: sent.append(("tg", text)) or asyncio.sleep(0))
    monkeypatch.setattr(notify, "email_send",
                        lambda subj, body: sent.append(("em", subj)) or asyncio.sleep(0))
    asyncio.run(notify.notify_all("итог"))
    assert ("tg", "итог") in sent and ("em", "Ассистент") in sent


def test_em_poll_allow_from_filter(notify_cfg, monkeypatch):
    """Почта не из allow_from не выполняется как команда (защита от инъекций
    через письмо)."""
    import email as email_lib
    from email.mime.text import MIMEText

    class _Completed:
        """Минимальный аналог concurrent Future: fut.result(timeout) = await корутина."""
        def __init__(self, coro):
            self.coro = coro

        def result(self, timeout=None):
            return asyncio.run(self.coro)

    msg = MIMEText("/new взломать всех", "plain", "utf-8")
    msg["Subject"] = "привет"
    msg["From"] = "stranger@evil.example"
    msg["Message-ID"] = "<m1@evil>"

    seen = []

    class FakeIMAP:
        def __init__(self, *a, **kw):
            pass

        def login(self, *a):
            pass

        def select(self, *a):
            return ("OK", [b"1"])

        def search(self, *a):
            return ("OK", [b"1"])

        def fetch(self, num, spec):
            import imaplib
            return ("OK", [(b"1", msg.as_bytes())])

        def store(self, *a):
            pass

        def logout(self):
            pass

    monkeypatch.setattr(notify.imaplib, "IMAP4_SSL", FakeIMAP)
    cfg = {"imap_host": "x", "imap_user": "u", "allow_from": "owner@ok.example"}

    async def fake_handle(text, agent):
        seen.append((text, agent))
        return "ок"

    monkeypatch.setattr(notify, "handle_command", fake_handle)
    # run_coroutine_threadsafe ждёт живой цикл в другом потоке; в тесте —
    # просто выполняем корутину синхронно
    monkeypatch.setattr(notify.asyncio, "run_coroutine_threadsafe",
                        lambda coro, loop: _Completed(coro))
    notify._em_poll_once(cfg)
    assert seen == []            # чужой адрес отфильтрован
    # письмо владельца выполняется
    msg.replace_header("From", "owner@ok.example")
    notify._seen_mail.clear()
    notify._em_poll_once(cfg)
    assert len(seen) == 1 and seen[0][1] == notify.AGENT_EMAIL


def test_speak_owner_action_voice_dedup_and_toggle(notify_cfg, monkeypatch):
    """Голос «Требуется ручное действие по задаче T номер» (T415 20:22):
    дефолт Светлана, дедуп 60 с, выключение в настройках."""
    from server import bridge
    cfg = dict(voice=dict(enabled=True, name="Светлана", rate=200))
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)
    calls = []
    monkeypatch.setattr(bridge, "_spawn_say",
                        lambda text, voice, rate: calls.append((text, voice, rate)))
    notify._voice_last.clear()
    assert notify.speak_owner_action("2026-11-04-T415") is True
    assert calls == [("Требуется ручное действие по задаче Т 415", "Светлана", 200)]
    # дедуп: повтор в пределах 60 с молчит
    assert notify.speak_owner_action("2026-11-04-T415") is False
    assert len(calls) == 1
    # другая задача — озвучивается
    assert notify.speak_owner_action("2026-11-04-T500") is True
    # выключено в настройках — тишина
    cfg["voice"]["enabled"] = False
    assert notify.speak_owner_action("2026-11-04-T777") is False
    assert len(calls) == 2


def test_speak_owner_action_defaults(notify_cfg, monkeypatch):
    """Без секции voice в настройках: включено, голос Светлана."""
    from server import bridge
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: dict())
    calls = []
    monkeypatch.setattr(bridge, "_spawn_say",
                        lambda text, voice, rate: calls.append((text, voice, rate)))
    notify._voice_last.clear()
    assert notify.speak_owner_action("2026-11-04-T42") is True
    assert calls == [("Требуется ручное действие по задаче Т 42", "Светлана", 200)]


def test_speak_owner_action_say_failure_is_silent(notify_cfg, monkeypatch):
    """say недоступен — функция не роняет вызывающий поток."""
    from server import bridge
    cfg = dict(voice=dict(enabled=True, name="Светлана"))
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)

    def boom(text, voice, rate):
        raise OSError("no say")
    monkeypatch.setattr(bridge, "_spawn_say", boom)
    notify._voice_last.clear()
    assert notify.speak_owner_action("2026-11-04-T1") is False
