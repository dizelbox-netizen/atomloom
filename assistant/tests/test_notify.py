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
    # T677: RUNTIME тоже в tmp — иначе на машине с собранным tts-venv
    # тесты озвучки уходили бы в реальный сетевой синтез edge-tts
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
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
    from server.telegram import client as tg_client
    monkeypatch.setattr(tg_client, "_shared", None)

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


def test_tg_send_and_tg_call_reuse_shared_client(notify_cfg, monkeypatch):
    """F002 rework T981: tg_send/_tg_call ходят через общий keep-alive
    клиент TgClient — новое соединение не открывается на каждый вызов."""
    from server.telegram import client as tg_client
    made = []

    class _R:
        status_code = 200
        text = "ok"

        def json(self):
            return dict(result=dict(message_id=1))

    class _CL:
        def __init__(self, *a, **kw):
            made.append(1)

        async def __aenter__(self):
            return self

        async def __aexit__(self, *a):
            return False

        async def post(self, *a, **kw):
            return _R()

    monkeypatch.setattr(httpx, "AsyncClient", _CL)
    monkeypatch.setattr(tg_client, "_shared", None)
    monkeypatch.setattr(notify, "_tg_cfg",
                        lambda: dict(enabled=True, bot_token="t", chat_id="1"))
    asyncio.run(notify.tg_send("раз"))
    asyncio.run(notify.tg_send("два"))
    asyncio.run(notify._tg_call(dict(enabled=True, bot_token="t", chat_id="1"),
                                "answerCallbackQuery", dict()))
    assert len(made) == 1  # один клиент на три вызова
    assert tg_client._shared is not None
    asyncio.run(tg_client.drop_shared_client())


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
    assert "Уточнение добавлено" in out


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
    assert "Не понял команду" in out


def test_on_task_event_no_loop_is_silent(notify_cfg):
    # вне asyncio-цикла хук обязан молча выйти, не ронять вызвавший код
    notify.on_task_event({"type": "task:created", "task": {"id": "x"}})


def test_on_task_event_skips_channel_loop(notify_cfg):
    """T911 (поручение владельца 13.11): письма о новых задачах — только
    для задач, созданных через email; telegram/web/агенты — молча."""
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
            # задача из telegram — уведомления нет
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t1", "source": "telegram"}})
            assert captured == []
            # задача из веба — письма тоже нет (T911)
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t2", "source": "web",
                                           "text": "Купить молоко"}})
            assert captured == []
            # email-задача — уведомление запланировано
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t4", "source": "email",
                                           "text": "Купить молоко"}})
            assert len(captured) == 1
            # email-задача без тела (T243: карточка ещё не дочитана) — молча
            notify.on_task_event({"type": "task:created",
                                  "task": {"id": "t3", "source": "email"}})
            assert len(captured) == 1
        finally:
            loop.create_task = old

    asyncio.run(main())


def test_on_task_event_done_channels_split(notify_cfg, monkeypatch, caplog):
    """T893 (уточнение владельца 13.11): Telegram — НЕ рассылка «по каждому
    чиху»: done/blocked уходят в телеграм только для задач с source=telegram.
    T898 (поручение владельца 13.11): короткое email-письмо о завершении —
    только фолбэк для email-задач без галки email_result (полное письмо для
    галки шлёт send_task_result, T227). T911 (поручение владельца 13.11):
    blocked-письмо — тоже только для email-задач. Сбой канала
    виден в логе и не роняет хук (_safe-обёртки)."""
    import logging
    tg_calls, em_calls = [], []

    async def fake_tg(text):
        tg_calls.append(text)
        if len(tg_calls) == 1:
            raise RuntimeError("канал недоступен")

    async def fake_em(*a, **kw):
        em_calls.append(a)

    monkeypatch.setattr(notify, "tg_send", fake_tg)
    monkeypatch.setattr(notify, "email_send", fake_em)

    async def run(ev):
        loop = asyncio.get_running_loop()
        scheduled = []
        old = loop.create_task
        loop.create_task = lambda coro: scheduled.append(coro)
        try:
            notify.on_task_event(ev)
        finally:
            loop.create_task = old
        for coro in scheduled:
            await coro

    # web-задача без галки email_result: писем нет ни в один канал
    # (T898, поручение владельца 13.11: письма о завершении — только для
    # задач из почты или с галкой «результат на email»)
    asyncio.run(run({"type": "task:status", "status": "done",
                     "task_id": "t9", "result": "итог",
                     "task": {"id": "t9", "source": "web"}}))
    assert tg_calls == []
    assert em_calls == []

    # web-задача с галкой email_result: короткое письмо-дубль не шлём —
    # полный результат уходит через send_task_result (T227)
    asyncio.run(run({"type": "task:status", "status": "done",
                     "task_id": "t13", "result": "итог",
                     "task": {"id": "t13", "source": "web",
                              "email_result": True}}))
    assert tg_calls == []
    assert em_calls == []

    # email-задача без галки (фолбэк): короткое письмо уходит
    asyncio.run(run({"type": "task:status", "status": "done",
                     "task_id": "t14", "result": "итог",
                     "task": {"id": "t14", "source": "email"}}))
    assert len(em_calls) == 1
    assert "t14" in str(em_calls[0]) and "итог" in str(em_calls[0])

    # telegram-задача: телеграм, email — по фильтру T898 (галки нет — нет)
    asyncio.run(run({"type": "task:status", "status": "done",
                     "task_id": "t10", "result": "из телеграма",
                     "task": {"id": "t10", "source": "telegram"}}))
    assert len(tg_calls) == 1 and "t10" in tg_calls[0]
    assert len(em_calls) == 1        # не вырос

    # blocked: T911 — письмо только для email-задач, web-задача молчит
    asyncio.run(run({"type": "task:status", "status": "blocked",
                     "task_id": "t11", "result": "причина",
                     "task": {"id": "t11", "source": "web"}}))
    assert len(tg_calls) == 1        # не вырос
    assert len(em_calls) == 1        # не вырос

    # У технической блокировки и запроса ответа разные темы письма.
    asyncio.run(run({"type": "task:status", "status": "blocked",
                     "task_id": "t15", "result": "нужно уточнение",
                     "task": {"id": "t15", "source": "email"}}))
    assert len(em_calls) == 2
    assert "t15" in str(em_calls[1]) and "уточнение" in str(em_calls[1])
    assert em_calls[1][0] == "Работа приостановлена · t15"
    asyncio.run(run({"type": "task:status", "status": "waits_owner",
                     "task_id": "t16", "task": {"id": "t16", "source": "email"}}))
    assert em_calls[-1][0] == "Нужен ваш ответ · t16"

    # сбой канала поглощается _safe и виден в логе
    with caplog.at_level(logging.WARNING, logger="notify"):
        asyncio.run(run({"type": "task:status", "status": "done",
                         "task_id": "t12", "result": "x",
                         "task": {"id": "t12", "source": "telegram"}}))
    assert len(tg_calls) == 2 and len(em_calls) == 3
    assert any("notify" in r.message and "канал недоступен" in r.message
               for r in caplog.records)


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
    assert calls == [("Требуется ручное действие по задаче Тэ 415", "Светлана", 200)]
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
    """Без секции voice в настройках: включено, голос Milena (T684)."""
    from server import bridge
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: dict())
    calls = []
    monkeypatch.setattr(bridge, "_spawn_say",
                        lambda text, voice, rate: calls.append((text, voice, rate)))
    notify._voice_last.clear()
    assert notify.speak_owner_action("2026-11-04-T42") is True
    assert calls == [("Требуется ручное действие по задаче Тэ 42", "Milena", 200)]


def test_speak_neural_male_fallback_ostap(notify_cfg, monkeypatch):
    """T684: Дмитрий выборочно отклоняется Microsoft (NoAudioReceived на
    отдельных текстах, ретраи не помогают) — уведомление уходит мужским
    запасным нейроголосом Остап (укр. голос читает русский текст)."""
    import subprocess as sp
    import pathlib as pl

    def fake_run(cmd, **kwargs):
        if cmd[0] == "afplay":
            return sp.CompletedProcess(cmd, 0)
        voice = cmd[cmd.index("--voice") + 1]
        media = cmd[cmd.index("--write-media") + 1]
        if voice == "ru-RU-DmitryNeural":
            return sp.CompletedProcess(cmd, 1)
        pl.Path(media).write_bytes(b"mp3-bytes")
        return sp.CompletedProcess(cmd, 0)

    edge = config.RUNTIME / "tts-venv" / "bin" / "edge-tts"
    edge.parent.mkdir(parents=True, exist_ok=True)
    edge.write_text("#!/bin/sh\n")
    monkeypatch.setattr(sp, "run", fake_run)
    notify._speak_neural("проверка фолбэка", "ru-RU-DmitryNeural")


def test_speak_neural_female_keeps_voice(notify_cfg, monkeypatch):
    """T684: женский голос при полном провале фолбэкит на say (не на Остапа)."""
    import subprocess as sp

    used = []

    def fake_run(cmd, **kwargs):
        if cmd[0] == "afplay":
            return sp.CompletedProcess(cmd, 0)
        voice = cmd[cmd.index("--voice") + 1]
        used.append(voice)
        return sp.CompletedProcess(cmd, 1, stderr=b"NoAudioReceived")

    edge = config.RUNTIME / "tts-venv" / "bin" / "edge-tts"
    edge.parent.mkdir(parents=True, exist_ok=True)
    edge.write_text("#!/bin/sh\n")
    monkeypatch.setattr(sp, "run", fake_run)
    with pytest.raises(RuntimeError):
        notify._speak_neural("проверка", "ru-RU-SvetlanaNeural")
    assert used == ["ru-RU-SvetlanaNeural"] * notify._NEURAL_TTS_ATTEMPTS


def test_speak_owner_action_prefers_neural(notify_cfg, monkeypatch):
    """T677: уведомление озвучивается тем же нейроголосом, что читает чат
    (voice.neural); say остаётся запасным каналом и не вызывается."""
    from server import bridge
    cfg = dict(voice=dict(enabled=True, name="Светлана", rate=200,
                          neural="ru-RU-DmitryNeural"))
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)
    neural_calls = []
    say_calls = []
    monkeypatch.setattr(notify, "_speak_neural",
                        lambda text, voice: neural_calls.append((text, voice)))
    monkeypatch.setattr(bridge, "_spawn_say",
                        lambda text, voice, rate: say_calls.append((text, voice, rate)))
    notify._voice_last.clear()
    assert notify.speak_owner_action("2026-11-11-T677") is True
    assert neural_calls == [("Требуется ручное действие по задаче Тэ 677",
                             "ru-RU-DmitryNeural")]
    assert say_calls == []


def test_speak_owner_action_neural_fallback_to_say(notify_cfg, monkeypatch):
    """T677: нейроголос недоступен (нет venv/сеть) — системный say."""
    from server import bridge
    cfg = dict(voice=dict(enabled=True, name="Светлана",
                          neural="ru-RU-SvetlanaNeural"))
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)

    def boom(text, voice):
        raise FileNotFoundError("нет edge-tts")
    monkeypatch.setattr(notify, "_speak_neural", boom)
    calls = []
    monkeypatch.setattr(bridge, "_spawn_say",
                        lambda text, voice, rate: calls.append((text, voice, rate)))
    notify._voice_last.clear()
    assert notify.speak_owner_action("2026-11-04-T415") is True
    assert calls == [("Требуется ручное действие по задаче Тэ 415", "Светлана", 200)]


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


# --- inline-кнопки (T893, уточнение владельца 19:33 13.11) -----------------------

def test_menu_kb_structure():
    rows = notify.MENU_KB["inline_keyboard"]
    assert [b["callback_data"] for b in rows[0]] == ["a:list"]
    assert [b["callback_data"] for b in rows[1]] == ["a:new", "a:help"]
    for row in rows:
        for b in row:
            assert len(b["callback_data"]) <= 64  # лимит Telegram


def test_handle_callback_menu_help_cancel():
    text, kb = asyncio.run(notify.handle_callback("a:menu", "telegram"))
    assert "Ассистент" in text and kb == notify.MENU_KB
    text, kb = asyncio.run(notify.handle_callback("a:help", "telegram"))
    assert "/list" in text and kb == notify.MENU_KB
    text, kb = asyncio.run(notify.handle_callback("a:cancel", "telegram", chat="42"))
    assert "отменил" in text and kb == notify.MENU_KB


def test_handle_callback_new_sets_pending():
    text, kb = asyncio.run(notify.handle_callback("a:new", "telegram", chat="42"))
    assert "текст задачи" in text
    assert kb["inline_keyboard"][0][0]["callback_data"] == "a:cancel"
    assert notify._tg_pending_new["42"] > 0
    notify._tg_pending_new.clear()


def test_handle_callback_list_builds_rows():
    async def fake_api(method, path, payload=None):
        return 200, [
            {"id": "2026-11-13-T001", "status": "open", "body": "первая"},
            {"id": "2026-11-13-T002", "status": "in_progress", "body": "вторая"},
        ]

    notify._api = fake_api
    text, kb = asyncio.run(notify.handle_callback("a:list", "telegram"))
    assert "Очередь" in text
    cbs = [b["callback_data"] for row in kb["inline_keyboard"] for b in row]
    assert "a:view:2026-11-13-T001" in cbs
    assert "a:view:2026-11-13-T002" in cbs
    assert "a:done:2026-11-13-T001" in cbs  # ✅ рядом с каждой задачей


def test_handle_callback_view_and_done_route():
    seen = []

    async def fake_api(method, path, payload=None):
        seen.append((method, path))
        if method == "GET" and path == "/api/tasks/2026-11-13-T003":
            return 200, {"id": "2026-11-13-T003", "status": "open",
                         "body": "тело задачи", "result": "", "priority": 0.5}
        return 200, {}

    notify._api = fake_api
    text, kb = asyncio.run(
        notify.handle_callback("a:view:2026-11-13-T003", "telegram"))
    assert "тело задачи" in text
    cbs = [b["callback_data"] for row in kb["inline_keyboard"] for b in row]
    assert "a:done:2026-11-13-T003" in cbs
    assert "a:open:2026-11-13-T003" in cbs
    # done через кнопки идёт тем же официальным циклом claim/release
    text, _ = asyncio.run(
        notify.handle_callback("a:done:2026-11-13-T003", "telegram"))
    methods = [p for m, p in seen]
    assert "/api/tasks/2026-11-13-T003/claim" in methods
    assert "/api/tasks/2026-11-13-T003/release" in methods
    assert "закрыта" in text


def test_handle_callback_unknown_button():
    text, kb = asyncio.run(notify.handle_callback("a:???", "telegram"))
    assert "Не понял кнопку" in text and kb == notify.MENU_KB


def test_tg_pending_new_flow():
    notify._tg_pending_new.clear()
    notify._tg_pending_add("42")
    assert notify._tg_pending_take("42", "сделай дашборд") is True
    assert notify._tg_pending_take("42", "снова") is False  # одноразово
    # слэш-команда отменяет ожидание текста задачи
    notify._tg_pending_add("43")
    assert notify._tg_pending_take("43", "/list") is False
    assert "43" not in notify._tg_pending_new
    # протухший pending (>10 мин) не срабатывает
    notify._tg_pending_new["44"] = 0
    assert notify._tg_pending_take("44", "текст") is False
    assert "44" not in notify._tg_pending_new
    # чат без pending не затрагивается
    assert notify._tg_pending_take("99", "текст") is False


def test_short_id():
    assert notify._short_id("2026-11-13-T893") == "T893"
    assert notify._short_id("weird") == "weird"


def test_on_task_event_done_gated_by_pending_review(notify_cfg, monkeypatch):
    """T960 (владелец, 14.11, инцидент T957): промежуточный done задачи
    с авто-ревью НЕ уведомляет владельца — единственное уведомление шлёт
    notify_final_answer после завершения цикла ревью. Неeligible задачи
    уведомляются как раньше."""
    tg_calls = []

    async def fake_tg(text):
        tg_calls.append(text)

    monkeypatch.setattr(notify, "tg_send", fake_tg)

    async def run(ev):
        loop = asyncio.get_running_loop()
        scheduled = []
        old = loop.create_task
        loop.create_task = lambda coro: scheduled.append(coro)
        try:
            notify.on_task_event(ev)
        finally:
            loop.create_task = old
        for coro in scheduled:
            await coro

    # eligible (тег audit) — промежуточный done молчит
    asyncio.run(run({"type": "task:status", "status": "done",
                     "task_id": "t20", "result": "черновик",
                     "task": {"id": "t20", "source": "telegram",
                              "tags": ["audit"]}}))
    assert tg_calls == []
    # неeligible — уведомление как раньше
    asyncio.run(run({"type": "task:status", "status": "done",
                     "task_id": "t21", "result": "итог",
                     "task": {"id": "t21", "source": "telegram"}}))
    assert len(tg_calls) == 1 and "t21" in tg_calls[0]


def test_split_chunks_line_boundaries():
    """T981: нарезка по строкам, куски в лимите, содержимое не теряется.
    Хелпер общий с ботом (views.split_chunks)."""
    from server.telegram.views import split_chunks
    text = "\n".join("аб" * 30 for _ in range(200))  # ~12 000 знаков
    chunks = split_chunks(text)
    assert len(chunks) >= 2
    assert all(len(c) <= 3800 for c in chunks)
    assert "".join(chunks) == text
    assert split_chunks("коротко") == ["коротко"]
    assert split_chunks("") == []


def test_tg_send_long_sends_full_report(notify_cfg, monkeypatch):
    """T981: полный отчёт (>400 знаков) уходит кусками; короткий не
    дублируется — он уже виден в уведомлении."""
    cfg = {"notify": {"telegram": {"enabled": True, "bot_token": "t",
                                   "chat_id": "1"}}}
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)
    calls = []

    async def fake_tg(text):
        calls.append(text)

    monkeypatch.setattr(notify, "tg_send", fake_tg)
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    report = "\n".join(f"пункт решения {i}" for i in range(400))
    (config.RUNTIME / "trep-report.md").write_text(report, encoding="utf-8")
    sent = asyncio.run(notify.tg_send_long("trep"))
    assert sent >= 2
    assert "пункт решения 0" in calls[0]
    assert "пункт решения 399" in calls[-1]
    (config.RUNTIME / "tshort-report.md").write_text("короткий итог",
                                                     encoding="utf-8")
    assert asyncio.run(notify.tg_send_long("tshort")) == 0
    assert asyncio.run(notify.tg_send_long("нет-такой")) == 0


def test_tg_send_long_escapes_before_chunking(notify_cfg, monkeypatch):
    """F001 rework T981 (round 2): экранирование ДО нарезки в tg_send_long —
    кусок из спецсимволов не превышает лимит 4096 после esc (patтерн
    test_task_result_escapes_before_chunking) и esc применён ровно один раз."""
    cfg = {"notify": {"telegram": {"enabled": True, "bot_token": "t",
                                   "chat_id": "1"}}}
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)
    calls = []

    async def fake_tg(text):
        calls.append(text)

    monkeypatch.setattr(notify, "tg_send", fake_tg)
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    (config.RUNTIME / "escp-report.md").write_text("&" * 10000,
                                                   encoding="utf-8")
    sent = asyncio.run(notify.tg_send_long("escp"))
    assert sent >= 3
    joined = "".join(calls)
    assert joined.count("&amp;") == 10000  # esc ровно один раз
    assert all(len(c) <= 4096 for c in calls)  # лимит Telegram не превышен
    (config.RUNTIME / "escp-report.md").unlink()


def test_notify_final_answer_sends_full_report(notify_cfg, monkeypatch):
    """T981: уведомление об итоговом ответе тянет за собой полный контент
    решения (отчёт кусками) — в боте чат задачи не открыть."""
    cfg = {"notify": {"telegram": {"enabled": True, "bot_token": "t",
                                   "chat_id": "1"}}}
    monkeypatch.setattr(notify.settings_mod, "read_settings", lambda: cfg)
    tg_calls, em_calls = [], []

    async def fake_tg(text):
        tg_calls.append(text)

    async def fake_em(*a, **kw):
        em_calls.append(a)

    monkeypatch.setattr(notify, "tg_send", fake_tg)
    monkeypatch.setattr(notify, "email_send", fake_em)
    config.RUNTIME.mkdir(parents=True, exist_ok=True)
    report = "\n".join(f"финальный пункт {i}" for i in range(400))
    (config.RUNTIME / "t40-report.md").write_text(report, encoding="utf-8")
    notify.notify_final_answer({"id": "t40", "source": "telegram",
                                "result": "кратко"})
    assert "Итоговый ответ готов" in tg_calls[0]
    assert "финальный пункт 399" in tg_calls[-1]
    assert len(tg_calls) >= 2 and em_calls == []


def test_notify_final_answer_channels(tmp_path, monkeypatch):
    """Итоговое уведомление (T960): telegram — только для задач из
    телеграма, письмо — фолбэк для email-задач без галки."""
    tg_calls, em_calls = [], []

    async def fake_tg(text):
        tg_calls.append(text)

    async def fake_em(*a, **kw):
        em_calls.append(a)

    monkeypatch.setattr(notify, "tg_send", fake_tg)
    monkeypatch.setattr(notify, "email_send", fake_em)

    notify.notify_final_answer({"id": "t30", "source": "telegram",
                                "result": "готово"})
    assert len(tg_calls) == 1 and "t30" in tg_calls[0]
    assert em_calls == []

    notify.notify_final_answer({"id": "t31", "source": "email",
                                "result": "готово"})
    assert len(tg_calls) == 1 and len(em_calls) == 1

    notify.notify_final_answer({"id": "t32", "source": "web",
                                "result": "готово"})
    assert len(tg_calls) == 1 and len(em_calls) == 1
