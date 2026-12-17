"""Голосовой конвейер (T1512, промпт 13/30): валидация загрузки, интенты,
идемпотентность подтверждения, изоляция акторов, retention.

Telegram API замокан, STT замокан — реальная сеть и whisper не ходят.
"""
import asyncio
import json

import pytest
from fastapi.testclient import TestClient

from server import config, main, store, voice
from server.telegram import router, state


@pytest.fixture()
def voice_env(tmp_path, monkeypatch):
    """Изолированный state и настройки voice_input."""
    monkeypatch.setattr(config, "STATE", tmp_path)
    for name in ("TASKS", "META", "RUNTIME", "LEASES", "RESULTS", "ARTIFACTS",
                 "RESULT_BLOCKS", "KNOWLEDGE", "CONTEXT", "SKILLS", "INBOX",
                 "VOICE"):
        path = tmp_path / name.lower()
        path.mkdir()
        monkeypatch.setattr(config, name, path)
    cfg = {"notify": {"telegram": {"enabled": True, "bot_token": "t",
                                   "chat_id": "100"}},
           "voice_input": {"enabled": True, "consent": True,
                           "retention_days": 7}}
    monkeypatch.setattr(__import__("server.settings", fromlist=["x"]),
                        "read_settings", lambda: cfg)
    state.reset_for_tests()
    return dict(cfg=cfg, tmp=tmp_path)


class FakeClient:
    def __init__(self):
        self.sent = []

    async def send_message(self, chat, text, kb=None):
        self.sent.append((chat, text, kb))
        return dict(message_id=len(self.sent) + 10)

    async def edit_message(self, chat, message_id, text, kb=None):
        self.sent.append((chat, text, kb))
        return dict(ok=True)

    async def answer_callback(self, cb_id, text=None):
        return dict(ok=True)

    async def get_file(self, file_id):
        return "voice.ogg", b"ogg-bytes"


# --- валидация загрузки ------------------------------------------------------

def fake_stt(text):
    """Замена async stt.transcribe."""
    async def _t(data, suffix=".ogg"):
        return text
    return _t


def test_validate_media_limits():
    with pytest.raises(voice.VoiceError) as e:
        voice.validate_media(voice.MAX_UPLOAD_BYTES + 1, 10, "audio/ogg", "")
    assert e.value.status == 413
    with pytest.raises(voice.VoiceError) as e:
        voice.validate_media(100, voice.MAX_DURATION_S + 1, "audio/ogg", "")
    assert e.value.status == 413
    with pytest.raises(voice.VoiceError) as e:
        voice.validate_media(100, 10, "application/zip", ".ogg")
    assert e.value.status == 415
    with pytest.raises(voice.VoiceError) as e:
        voice.validate_media(100, 10, "", "")
    assert e.value.status == 415
    media = voice.validate_media(2048, 5.5, "audio/ogg; codecs=opus", ".ogg")
    assert media["suffix"] == ".ogg" and media["duration"] == 5.5


# --- интенты -----------------------------------------------------------------

def test_classify_intent_only_allowed_kinds():
    i = voice.classify_intent("Создай задачу проверить метрики сервиса")
    assert i["kind"] == "new_task"
    assert i["parameters"]["text"] == "проверить метрики сервиса"
    assert i["requires_confirmation"] is True
    i = voice.classify_intent("заметка T1234: поправь отчёт")
    assert i["kind"] == "add_note" and i["parameters"]["task_id"] == "T1234"
    i = voice.classify_intent("статус задачи T1234")
    assert i["kind"] == "show_status"
    assert i["requires_confirmation"] is False
    i = voice.classify_intent("набросай ответ заказчику про сроки")
    assert i["kind"] == "draft_response"
    # свободный текст — новая задача с обязательным подтверждением
    i = voice.classify_intent("Погода в Шарм-эль-Шейхе по часам")
    assert i["kind"] == "new_task" and i["requires_confirmation"] is True


# --- конвейер ----------------------------------------------------------------

def test_create_request_disabled_503(voice_env, monkeypatch):
    voice_env["cfg"]["voice_input"]["enabled"] = False
    with pytest.raises(voice.VoiceError) as e:
        voice.create_request(source="api", actor="owner",
                             media=voice.validate_media(10, 1, "audio/ogg",
                                                        ".ogg"))
    assert e.value.status == 503


def test_transcribe_failure_no_fake_transcript(voice_env, monkeypatch):
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt(None))
    req = voice.create_request(source="api", actor="owner",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"))
    req = asyncio.run(voice.transcribe_request(req, b"ogg"))
    assert req["status"] == "failed"
    assert req["error"] == "stt_unavailable_or_failed"
    assert req["transcript"] == ""


def test_confirm_idempotent_no_second_task(voice_env, monkeypatch):
    """Повторное подтверждение не создаёт вторую задачу (п.7 ТЗ)."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Проверить метрики"))
    req = voice.create_request(source="api", actor="owner",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"),
                               idempotency_key="tg-update:99")
    req = asyncio.run(voice.transcribe_request(req, b"ogg"))
    assert req["status"] == "transcribed"
    first = voice.confirm(req["request_id"], "owner")
    assert first["status"] == "confirmed" and first["task_id"]
    second = voice.confirm(req["request_id"], "owner")
    assert second["result"].get("already_done") is True
    assert second["task_id"] == first["task_id"]
    tasks = list((voice_env["tmp"] / "tasks").rglob("*.md"))
    assert len(tasks) == 1
    # повторная доставка апдейта возвращает тот же запрос, а не новый
    dup = voice.create_request(source="api", actor="owner",
                               media=req["media"],
                               idempotency_key="tg-update:99")
    assert dup["request_id"] == req["request_id"]


def test_confirm_actor_mismatch_403(voice_env, monkeypatch):
    """Чужой voice не работает с задачей другого владельца (п.7 ТЗ)."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Чужая задача"))
    req = voice.create_request(source="telegram", actor="telegram:100",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"))
    req = asyncio.run(voice.transcribe_request(req, b"ogg"))
    with pytest.raises(voice.VoiceError) as e:
        voice.confirm(req["request_id"], "telegram:999")
    assert e.value.status == 403


def test_add_note_binds_to_task(voice_env, monkeypatch):
    """Речь-уточнение привязывается к конкретной задаче, не в произвольную."""
    task_id = store.create_task(text="Аудит сервиса")["id"]
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("добавь сроки до пятницы"))
    req = voice.create_request(source="telegram", actor="telegram:100",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"))
    req = asyncio.run(voice.transcribe_request(req, b"ogg"))
    req["intent"] = voice.classify_intent(
        f"уточнение {task_id}: добавить сроки",
        task_id=task_id)
    voice._write(req)
    done = voice.confirm(req["request_id"], "telegram:100")
    assert done["status"] == "confirmed" and done["task_id"] == task_id
    task = store.read_task(task_id)
    notes = json.dumps(task.get("notes") or [], ensure_ascii=False)
    assert "добавь сроки до пятницы" in notes
    assert "[голос/telegram:100]" in notes


def test_purge_removes_old_keeps_task_text(voice_env):
    """Удаление аудио/запросов по retention не удаляет подтверждённый
    текст задачи (п.7 ТЗ)."""
    task_id = store.create_task(text="Задача из голоса "
                                     "проверить метрики")["id"]
    voice_env["cfg"]["voice_input"]["retention_days"] = 1
    req = voice.create_request(source="api", actor="owner",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"))
    req["status"] = "confirmed"
    req["task_id"] = task_id
    # состарим запрос за пределы retention
    req["created_at"] = "2020-01-01T00:00:00"
    voice._write(req)
    removed = voice.purge_expired()
    assert removed == 1
    assert not (voice_env["tmp"] / "voice" / f"{req['request_id']}.json").exists()
    task = store.read_task(task_id)
    assert task["title"].startswith("Задача из голоса")


def test_low_confidence_forces_confirmation(voice_env, monkeypatch):
    """Низкая уверенность STT — подтверждение обязательно даже для
    show_status (ревью T1512, находка 4)."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("статус задачи T1234"))
    req = voice.create_request(source="api", actor="owner",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"))
    req = asyncio.run(voice.transcribe_request(req, b"ogg", confidence=0.3))
    assert req["confidence"] == 0.3
    assert req["uncertainties"]
    assert req["intent"]["kind"] == "show_status"
    assert req["intent"]["requires_confirmation"] is True


def test_idempotency_beyond_list_limit(voice_env):
    """Ключ идемпотентности находится даже когда запросов больше лимита
    списка (ревью T1512, находка 2)."""
    for i in range(120):
        voice._write({
            "request_id": f"{i:012x}",
            "created_at": "2026-11-30T10:00:00",
            "idempotency_key": f"tg-update:{i}",
            "status": "confirmed",
        })
    dup = voice.create_request(source="api", actor="owner",
                               media=voice.validate_media(10, 1, "audio/ogg",
                                                          ".ogg"),
                               idempotency_key="tg-update:5")
    assert dup["request_id"] == "000000000005"
    assert voice.find_by_idempotency("tg-update:119")["request_id"] \
        == f"{119:012x}"


def test_list_requests_newest_first(voice_env):
    for i, ts in enumerate(("2026-11-28T10:00:00", "2026-11-30T12:00:00",
                            "2026-11-29T08:00:00")):
        voice._write({"request_id": f"{i + 1:012x}", "created_at": ts,
                      "status": "confirmed"})
    ids = [r["request_id"] for r in voice.list_requests()]
    assert ids == ["000000000002", "000000000003", "000000000001"]


def test_retention_loop_runs_purge(voice_env, monkeypatch):
    """retention_loop вызывает purge_expired (ревью T1512, находка 1)."""
    calls = []

    def fake_purge():
        calls.append(1)
        return 0

    monkeypatch.setattr(voice, "purge_expired", fake_purge)

    async def run():
        t = voice.spawn_bg(voice.retention_loop(interval_s=3600))
        await asyncio.sleep(0.05)
        t.cancel()
        try:
            await t
        except asyncio.CancelledError:
            pass

    asyncio.run(run())
    assert calls


# --- Telegram-интеграция -----------------------------------------------------

def upd_voice(uid=14, chat="100"):
    m = dict(message_id=2, date=0,
             voice=dict(file_id="fv1", duration=3, mime_type="audio/ogg"),
             chat=dict(id=int(chat)))
    m["from"] = dict(id=100, is_bot=False, first_name="V")
    return dict(update_id=uid, message=m)


def upd_callback(data, uid=20, chat="100"):
    m = dict(message_id=77, date=0, chat=dict(id=int(chat)))
    m["from"] = dict(id=100, is_bot=False, first_name="V")
    return dict(update_id=uid, callback_query=dict(id="cb1", data=data,
                                                   message=m, **{"from": dict(id=100)}))


def test_voice_update_twice_no_duplicate_task(voice_env, monkeypatch):
    """Повторное голосовое Update не создаёт вторую задачу (п.7 ТЗ)."""
    monkeypatch.setattr(voice.stt, "stt_command", lambda: "whisper -f {in}")
    async def fake_file(self, file_id):
        return "voice.ogg", b"ogg-bytes"
    monkeypatch.setattr(FakeClient, "get_file", fake_file)
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Погода в Сочи по часам"))
    cl = FakeClient()
    upd = upd_voice(uid=15)
    asyncio.run(router.handle_update(upd, cl))
    asyncio.run(router.handle_update(upd_callback("b:confirm", uid=16), cl))
    tasks = list((voice_env["tmp"] / "tasks").rglob("*.md"))
    assert len(tasks) == 1
    # потеря offset (рестарт с утраченным state-файлом) — та же доставка:
    # дубля нет, голосовой запрос возвращается как уже обработанный
    (voice_env["tmp"] / "meta" / "telegram-state.json").unlink(missing_ok=True)
    state.reset_for_tests()
    asyncio.run(router.handle_update(upd, cl))
    tasks = list((voice_env["tmp"] / "tasks").rglob("*.md"))
    assert len(tasks) == 1
    assert any("уже обработано" in t for _c, t, _k in cl.sent)


def test_voice_disabled_honest_message(voice_env, monkeypatch):
    voice_env["cfg"]["voice_input"]["enabled"] = False
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_voice(), cl))
    assert "отключён" in cl.sent[0][1]


def test_voice_oversize_rejected(voice_env, monkeypatch):
    monkeypatch.setattr(voice.stt, "stt_command", lambda: "whisper -f {in}")
    async def fake_file(self, file_id):
        return "voice.ogg", b"x" * (voice.MAX_UPLOAD_BYTES + 1)
    monkeypatch.setattr(FakeClient, "get_file", fake_file)
    cl = FakeClient()
    asyncio.run(router.handle_update(upd_voice(uid=30), cl))
    assert "Пришлите текстом" in cl.sent[-1][1]
    assert not list((voice_env["tmp"] / "voice").glob("*.json"))


# --- HTTP API ----------------------------------------------------------------

@pytest.fixture()
def client(voice_env, monkeypatch):
    return TestClient(main.app)


def test_api_transcribe_interpret_confirm(client, monkeypatch):
    """Сквозной сценарий: файл -> транскрипт -> интент -> confirm -> задача."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Создай задачу проверить метрики сервиса"))
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.ogg", b"ogg-bytes", "audio/ogg")},
                    data={"actor": "owner", "wait": "true"})
    assert r.status_code == 200
    req = r.json()
    assert req["schema_version"] == voice.SCHEMA_VERSION
    assert req["status"] == "transcribed"
    assert req["intent"]["kind"] == "new_task"
    assert req["media"]["size"] == len(b"ogg-bytes")
    rid = req["request_id"]
    r = client.get(f"/api/voice/requests/{rid}")
    assert r.status_code == 200 and r.json()["transcript"]
    r = client.post("/api/voice/interpret", json={"request_id": rid})
    assert r.json()["intent"]["kind"] == "new_task"
    r = client.post("/api/voice/confirm",
                    json={"request_id": rid, "actor": "owner"})
    assert r.json()["request"]["status"] == "confirmed"
    tid = r.json()["request"]["task_id"]
    assert store.read_task(tid)
    r = client.post("/api/voice/confirm",
                    json={"request_id": rid, "actor": "owner"})
    assert r.json()["request"]["result"]["already_done"] is True


def test_api_transcribe_background_poll(client, monkeypatch):
    """wait=false: 202 + poll статуса (транскрипция не держит HTTP)."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Статус задачи T1"))
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.ogg", b"ogg-bytes", "audio/ogg")})
    assert r.status_code == 202
    rid = r.json()["request_id"]
    for _ in range(50):
        req = client.get(f"/api/voice/requests/{rid}").json()
        if req["status"] in ("transcribed", "failed"):
            break
        import time
        time.sleep(0.05)
    assert req["status"] == "transcribed"


def test_api_rejects_bad_upload(client):
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.zip", b"zip", "application/zip")})
    assert r.status_code == 415
    r = client.post("/api/voice/confirm", json={"request_id": "nope"})
    assert r.status_code == 400
    r = client.post("/api/voice/confirm",
                    json={"request_id": "a" * 12})
    assert r.status_code == 404


def test_api_rejects_long_duration(client):
    """duration из формы проверяется тем же лимитом 300 с (ревью T1512,
    находка 3)."""
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.ogg", b"ogg-bytes", "audio/ogg")},
                    data={"duration": str(voice.MAX_DURATION_S + 1)})
    assert r.status_code == 413
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.ogg", b"ogg-bytes", "audio/ogg")},
                    data={"duration": "5.5"})
    assert r.status_code == 202
    assert r.json()["media"]["duration"] == 5.5


def test_api_request_invalid_id_400_not_500(client):
    """Некорректный request_id — 400 (не 500): интеграционный аудит T2212."""
    r = client.get("/api/voice/requests/not-a-valid-id!")
    assert r.status_code == 400
    r = client.get("/api/voice/requests/ffffffffffff")
    assert r.status_code == 404


# --- S5: серверная проверка полномочий confirm (аудит T2212) ----------------

def test_api_confirm_rejects_agent(voice_env, client, monkeypatch):
    """Агент (X-Assistant-Agent) не может подтвердить голосовой запрос —
    даже с actor=owner в payload (S5: actor клиента не доверяется)."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Создай задачу проверить метрики"))
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.ogg", b"ogg-bytes", "audio/ogg")},
                    data={"actor": "owner", "wait": "true"})
    assert r.status_code == 200, r.text
    rid = r.json()["request_id"]
    r = client.post("/api/voice/confirm",
                    json=dict(request_id=rid, actor="owner"),
                    headers={"X-Assistant-Agent": "claude"})
    assert r.status_code == 403, r.text
    # запрос не исполнен: остался в transcribed без задачи
    req = client.get(f"/api/voice/requests/{rid}").json()
    assert req["status"] == "transcribed"
    assert req["task_id"] == ""


def test_api_confirm_actor_from_payload_not_trusted(voice_env, client, monkeypatch):
    """Серверно выведенный actor: подмена actor в payload не даёт ни
    чужого подтверждения, ни отказа своему (до S5 несовпадение давало 403)."""
    monkeypatch.setattr(voice.stt, "transcribe", fake_stt("Создай задачу проверить метрики"))
    r = client.post("/api/voice/transcribe",
                    files={"file": ("v.ogg", b"ogg-bytes", "audio/ogg")},
                    data={"actor": "owner", "wait": "true"})
    assert r.status_code == 200, r.text
    rid = r.json()["request_id"]
    # подделанный actor игнорируется: владелец подтверждает свой запрос
    r = client.post("/api/voice/confirm",
                    json=dict(request_id=rid, actor="impersonator"))
    assert r.status_code == 200, r.text
    assert r.json()["request"]["status"] == "confirmed"


def test_confirm_function_still_rejects_foreign_actor(voice_env):
    """Прямой вызов confirm() (доверенный код, телеграм-флоу): чужой actor
    по-прежнему получает 403 — серверная проверка на уровне API поверх."""
    req = voice.create_request(
        source="api", actor="alice",
        media=voice.validate_media(10, 5.0, "audio/ogg", ".ogg"))
    with pytest.raises(voice.VoiceError) as ei:
        voice.confirm(req["request_id"], "owner", "confirm")
    assert ei.value.status == 403
    # чужой владелец-актор отменить не может, alice — может
    with pytest.raises(voice.VoiceError) as ei2:
        voice.confirm(req["request_id"], "owner", "cancel")
    assert ei2.value.status == 403
    assert voice.confirm(req["request_id"], "alice", "cancel")["status"] == "rejected"


# --- Озвучивание результата без отправки в Telegram и без запуска плеера ------

def test_speech_reuses_only_same_voice_and_text(client, monkeypatch):
    from server import speech_output
    calls = []

    def synthesize(text, voice):
        calls.append((text, voice))
        return b"audio:" + voice.encode()

    monkeypatch.setattr(speech_output, "_synthesize", synthesize)
    for voice in [speech_output.LOCAL, speech_output.LOCAL, "piper-irina", "ru-RU-DmitryNeural"]:
        response = client.post("/api/voice/speech", json={"text": " Пример ", "voice": voice})
        assert response.status_code == 200
        assert response.headers["x-speech-voice"] == voice
        assert "no-store" in response.headers["cache-control"]
        assert response.headers["content-type"] == ("audio/wav" if voice in speech_output.LOCAL_MODELS else "audio/mpeg")
        assert response.content == b"audio:" + voice.encode()
    assert calls == [("Пример", speech_output.LOCAL), ("Пример", "piper-irina"), ("Пример", "ru-RU-DmitryNeural")]


@pytest.mark.parametrize("text,voice", [("", "piper-dmitri"), (" ", "piper-dmitri"),
                                         ("а" * 701, "piper-dmitri"), ("Пример", "unknown")])
def test_speech_rejects_bad_input(client, monkeypatch, text, voice):
    from server import speech_output
    monkeypatch.setattr(speech_output, "_synthesize", lambda *_: pytest.fail("unexpected synthesis"))
    r = client.post("/api/voice/speech", json={"text": text, "voice": voice})
    assert r.status_code == 422


def test_speech_requires_owner(client, monkeypatch):
    from server import speech_output
    monkeypatch.setattr(speech_output, "_synthesize", lambda *_: pytest.fail("unexpected synthesis"))
    r = client.post("/api/voice/speech", json={"text": "Пример", "voice": "ru-RU-DmitryNeural"},
                    headers={"X-Assistant-Agent": "codex"})
    assert r.status_code == 403


def test_speech_broken_wav_is_not_cached(client, monkeypatch):
    from pathlib import Path
    from subprocess import CompletedProcess
    from server import speech_output
    models = config.MODELS / "speech"
    models.mkdir(parents=True, exist_ok=True)
    (models / "ru_RU-dmitri-medium.onnx").touch()
    (models / "ru_RU-dmitri-medium.onnx.json").touch()
    payload = {"text": "Тест: $100, 'кавычки'", "voice": speech_output.LOCAL}
    files = []

    def run(argv, **kwargs):
        assert isinstance(argv, list) and not kwargs.get("shell")
        assert kwargs["input"] == payload["text"].encode() and payload["text"] not in " ".join(argv)
        assert kwargs["timeout"] > 0
        files.append(Path(argv[-1]))
        files[-1].write_bytes(b"" if len(files) == 1 else b"not a wav" * 120)
        return CompletedProcess(argv, 0)

    monkeypatch.setattr(speech_output.subprocess, "run", run)
    for _ in range(2):
        response = client.post("/api/voice/speech", json=payload)
        assert response.status_code == 503
        assert payload["text"] not in response.text
    assert len(files) == 2 and not any(p.exists() for p in files)


def test_speech_network_error_never_switches_voice(client, monkeypatch):
    from subprocess import CompletedProcess
    from server import speech_output
    calls = []

    def run(argv, **kwargs):
        assert argv[1:] == ["--voice", "ru-RU-SvetlanaNeural", "--file", "-", "--no-progress"]
        calls.append(argv)
        return CompletedProcess(argv, 0, stdout=b"bad response" * 100)

    monkeypatch.setattr(speech_output.subprocess, "run", run)
    response = client.post("/api/voice/speech", json={"text": "Проверка", "voice": "ru-RU-SvetlanaNeural"})
    assert response.status_code == 503
    assert len(calls) == 2


def test_edge_timeout_reconnects_once_with_same_voice_and_discards_partial_audio(client, monkeypatch):
    from subprocess import CompletedProcess, TimeoutExpired
    from server import speech_output
    calls = []
    audio = b"ID3" + b"A" * 700

    def run(argv, **kwargs):
        calls.append((argv, kwargs["input"]))
        assert kwargs["timeout"] <= 10
        if len(calls) == 1:
            raise TimeoutExpired(argv, kwargs["timeout"], output=b"ID3" + b"bad" * 400)
        return CompletedProcess(argv, 0, stdout=audio)

    monkeypatch.setattr(speech_output.subprocess, "run", run)
    payload = {"text": "Проверка", "voice": "ru-RU-SvetlanaNeural"}
    r = client.post("/api/voice/speech", json=payload)
    assert r.status_code == 200 and r.content == audio
    assert len(calls) == 2 and calls[0] == calls[1]
    assert r.headers["x-speech-voice"] == payload["voice"]


def test_edge_timeout_is_reported_and_does_not_take_local_slots(client, monkeypatch):
    from subprocess import TimeoutExpired
    from server import speech_output

    def run(argv, **kwargs):
        raise TimeoutExpired(argv, kwargs["timeout"])

    monkeypatch.setattr(speech_output.subprocess, "run", run)
    payload = {"text": "Проверка", "voice": "ru-RU-SvetlanaNeural"}
    r = client.post("/api/voice/speech", json=payload)
    assert r.status_code == 503 and "Microsoft" in r.json()["detail"]
    with speech_output._edge_slots, speech_output._edge_slots:
        monkeypatch.setattr(speech_output, "_synthesize", lambda *_: b"wav")
        r = client.post("/api/voice/speech", json={**payload, "voice": "piper-irina"})
        assert r.status_code == 200 and r.headers["x-speech-voice"] == "piper-irina"


def test_voice_list_requires_executable_model_and_config(client):
    executable = config.RUNTIME / "tts-venv" / "bin" / "python"
    executable.parent.mkdir(parents=True)
    executable.touch()
    models = config.MODELS / "speech"
    models.mkdir(parents=True, exist_ok=True)
    (models / "ru_RU-irina-medium.onnx").touch()
    assert client.get("/api/voice/voices").json() == {"local": []}
    (models / "ru_RU-irina-medium.onnx.json").touch()
    assert client.get("/api/voice/voices").json() == {"local": ["piper-irina"]}


@pytest.mark.parametrize("speaker", ["irina", "denis"])
def test_offline_voice_uses_its_own_model_and_stdin(client, monkeypatch, speaker):
    from pathlib import Path
    from subprocess import CompletedProcess
    from server import speech_output
    model = config.MODELS / "speech" / f"ru_RU-{speaker}-medium.onnx"
    model.parent.mkdir(parents=True, exist_ok=True)
    model.touch()
    Path(f"{model}.json").touch()
    payload = {"text": "Проверка", "voice": f"piper-{speaker}"}

    def run(argv, **kwargs):
        assert Path(argv[-2]) == model
        assert kwargs["input"] == payload["text"].encode()
        Path(argv[-1]).write_bytes(b"RIFF" + bytes(4) + b"WAVE" + bytes(64))
        return CompletedProcess(argv, 0)

    monkeypatch.setattr(speech_output.subprocess, "run", run)
    r = client.post("/api/voice/speech", json=payload)
    assert r.status_code == 200 and r.headers["content-type"] == "audio/wav"
    assert r.headers["x-speech-voice"] == payload["voice"]
