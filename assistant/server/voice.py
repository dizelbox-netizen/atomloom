"""Голосовой конвейер (T1512, промпт 13/30 «Голосовое управление отовсюду»).

Единая серверная логика голосового ввода: приём аудио с валидацией,
транскрипция через существующий адаптер server.telegram.stt (не дублируем),
классификация интента только из разрешённого перечня и идемпотентное
исполнение через штатный Task API.

Безопасность:
- аудио-байты на диске НЕ хранятся (только метаданные и транскрипт);
  временные файлы STT чистятся адаптером;
- лимиты: 10 МБ, 300 с, белый список MIME/суффиксов, имена файлов генерирует
  сервер (path traversal исключён);
- повторный confirm не создаёт вторую задачу (idempotency_key + статус);
- чужой actor не работает с чужим запросом (403);
- подтверждение через API — решение владельца (S5, аудит T2212):
  require_owner_decision (агентам запрещено, не-loopback — только с
  owner-токеном), actor из payload не доверяется;
- хранение настраивается settings.voice_input (enabled/consent/
  retention_days), устаревшие запросы чистятся purge_expired.
"""
from __future__ import annotations

import asyncio
import json
import logging
import re
import threading
import time
import uuid
from pathlib import Path

from server import config, security
from server.telegram import stt

log = logging.getLogger("voice")

SCHEMA_VERSION = 1
MAX_UPLOAD_BYTES = 10 * 1024 * 1024
MAX_DURATION_S = 300
# белый список аудио-форматов (Telegram voice = ogg/opus; остальное — запас)
ALLOWED_MIME = ("audio/ogg", "audio/opus", "audio/mpeg", "audio/mp4",
                "audio/x-m4a", "audio/wav", "audio/x-wav", "audio/aac")
ALLOWED_SUFFIXES = (".ogg", ".oga", ".opus", ".mp3", ".m4a", ".wav", ".aac")
# низкая уверенность STT — подтверждение обязательно
LOW_CONFIDENCE = 0.6

KINDS = ("new_task", "add_note", "show_status", "draft_response", "unknown")
STATUSES = ("received", "transcribing", "transcribed", "failed",
            "confirmed", "rejected")
DEFAULT_RETENTION_DAYS = 7

_ID_RE = re.compile(r"[a-f0-9]{12}")
_TASK_RE = re.compile(r"\b(\d{4}-\d{2}-\d{2}-T\d+|T\d{2,})\b", re.IGNORECASE)
_LOCK = threading.RLock()


class VoiceError(ValueError):
    """Ошибка конвейера с HTTP-статусом (400/403/404/409/413/415/503)."""

    def __init__(self, status: int, message: str):
        super().__init__(message)
        self.status = status
        self.message = message


def _voice_dir() -> Path:
    return config.VOICE


def voice_settings() -> dict:
    """Настройки voice_input: enabled, consent, retention_days."""
    try:
        from server import settings as settings_mod
        data = (settings_mod.read_settings() or {}).get("voice_input") or {}
    except Exception:
        data = {}
    return {
        "enabled": bool(data.get("enabled", True)),
        "consent": bool(data.get("consent", True)),
        "retention_days": int(data.get("retention_days",
                                       DEFAULT_RETENTION_DAYS) or 0),
    }


def _req_path(request_id: str) -> Path:
    if not _ID_RE.fullmatch(str(request_id or "")):
        raise VoiceError(400, "некорректный request_id")
    return _voice_dir() / f"{request_id}.json"


def _read(request_id: str) -> dict | None:
    p = _req_path(request_id)
    if not p.exists():
        return None
    try:
        return json.loads(p.read_text(encoding="utf-8"))
    except Exception as e:
        log.warning("voice: чтение %s: %s", request_id, e)
        return None


def _write(req: dict) -> None:
    _voice_dir().mkdir(parents=True, exist_ok=True)
    p = _req_path(req["request_id"])
    req["updated_at"] = time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime())
    tmp = p.with_suffix(".tmp")
    tmp.write_text(json.dumps(req, ensure_ascii=False, indent=1),
                   encoding="utf-8")
    tmp.replace(p)


# --- валидация загрузки ------------------------------------------------------

def validate_media(size: int, duration: float | None, mime: str | None,
                   suffix: str | None) -> dict:
    """Проверка файла: размер/длительность/тип. Возвращает метаданные media."""
    if size <= 0 or size > MAX_UPLOAD_BYTES:
        raise VoiceError(413, f"размер файла {size} байт вне лимита "
                              f"1..{MAX_UPLOAD_BYTES}")
    if duration is not None:
        try:
            duration = float(duration)
        except (TypeError, ValueError):
            duration = None
        if duration <= 0 or duration > MAX_DURATION_S:
            raise VoiceError(413, f"длительность {duration} c вне лимита "
                                  f"1..{MAX_DURATION_S}")
    mime = (mime or "").split(";")[0].strip().lower()
    suffix = (suffix or "").lower()
    if mime and mime not in ALLOWED_MIME:
        raise VoiceError(415, f"MIME {mime!r} не в белом списке")
    if suffix and not mime and suffix not in ALLOWED_SUFFIXES:
        raise VoiceError(415, f"суффикс {suffix!r} не в белом списке")
    if not mime and not suffix:
        raise VoiceError(415, "не указан тип аудио")
    return {"size": size, "duration": duration, "mime": mime,
            "suffix": suffix or ".ogg"}


# --- интенты -----------------------------------------------------------------

_NEW_TASK_RE = re.compile(
    r"^\s*(созда(й|ть)|поставь|заведи|добавь задачу|новая задача)\b", re.I)
_LEAD_CMD_RE = re.compile(
    r"^\s*(созда(й|ть)\s+задач[уи]|поставь\s+задач[уи]|заведи\s+задач[уи]|"
    r"добавь\s+задачу|новая\s+задача)[\s,:-]*", re.I)
_NOTE_RE = re.compile(
    r"^\s*(заметк|уточнени|комментари|добавь (заметку|уточнение|комментарий))",
    re.I)
_STATUS_RE = re.compile(
    r"^\s*(статус|покажи статус|что по задаче|что по задаче)", re.I)
_DRAFT_RE = re.compile(
    r"^\s*(черновик|набросай|составь ответ|ответ(ь|ь на)|draft)\b", re.I)


def classify_intent(text: str, task_id: str = "") -> dict:
    """IntentResult: kind/parameters/requires_confirmation.

    Разрешены только 4 команды; свободный текст — новая задача с
    подтверждением (консервативный дефолт).
    """
    text = (text or "").strip()
    m = _TASK_RE.search(text)
    found_task = (m.group(1) if m else "") or task_id
    if _STATUS_RE.match(text) and found_task:
        intent = {"kind": "show_status", "parameters": {"task_id": found_task},
                  "requires_confirmation": False}
    elif _NOTE_RE.match(text) and found_task:
        intent = {"kind": "add_note", "parameters": {"task_id": found_task},
                  "requires_confirmation": True}
    elif _DRAFT_RE.match(text):
        intent = {"kind": "draft_response", "parameters": {},
                  "requires_confirmation": True}
        if found_task:
            intent["parameters"]["task_id"] = found_task
    elif _NEW_TASK_RE.match(text):
        kind_text = _LEAD_CMD_RE.sub("", text).strip(" .,:;-")
        intent = {"kind": "new_task",
                  "parameters": {"text": kind_text or text},
                  "requires_confirmation": True}
    else:
        # свободный текст трактуем как задачу, но только после выбора владельца
        intent = {"kind": "new_task", "parameters": {"text": text},
                  "requires_confirmation": True}
    return intent


# --- конвейер ----------------------------------------------------------------

def new_request_id() -> str:
    return uuid.uuid4().hex[:12]


def create_request(*, source: str, actor: str, media: dict,
                   chat: str = "", lang: str = "ru",
                   idempotency_key: str = "") -> dict:
    cfg = voice_settings()
    if not cfg["enabled"]:
        raise VoiceError(503, "голосовой ввод отключён настройкой "
                              "voice_input.enabled")
    req = {
        "schema_version": SCHEMA_VERSION,
        "request_id": new_request_id(),
        "created_at": time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime()),
        "source": str(source or "api")[:32],
        "actor": str(actor or "owner")[:128],
        "chat": str(chat or "")[:64],
        "media": media,
        "lang": str(lang or "ru")[:8],
        "transcript": "",
        "confidence": None,
        "status": "received",
        "intent": None,
        "task_id": "",
        "idempotency_key": str(idempotency_key or "")[:128],
        "consent": cfg["consent"],
        "retention": {"keep_audio": False},
        "error": "",
        "result": None,
    }
    if req["idempotency_key"]:
        dup = find_by_idempotency(req["idempotency_key"])
        if dup:
            return dup
    _write(req)
    return req


def find_by_idempotency(key: str) -> dict | None:
    """Повторная доставка (re-delivered update) не должна создавать дубль.

    Полный проход по каталогу (не list_requests с лимитом): retention
    ограничивает объём, а пропуск из-за лимита сломал бы идемпотентность
    повторной доставки (ревью T1512, находка 2).
    """
    if not key:
        return None
    d = _voice_dir()
    if not d.exists():
        return None
    for p in d.glob("*.json"):
        try:
            req = json.loads(p.read_text(encoding="utf-8"))
        except Exception:
            continue
        if req.get("idempotency_key") == key:
            return req
    return None


def list_requests(limit: int = 100) -> list[dict]:
    d = _voice_dir()
    if not d.exists():
        return []
    items = []
    for p in d.glob("*.json"):
        try:
            items.append((p, json.loads(p.read_text(encoding="utf-8"))))
        except Exception:
            continue
    # свежие первыми: сортировка по created_at (fallback — mtime файла),
    # имя файла (случайный hex) порядок не задаёт
    items.sort(key=lambda it: str(it[1].get("created_at") or ""),
               reverse=True)
    return [req for _p, req in items[:max(1, int(limit))]]


async def transcribe_request(req: dict, data: bytes,
                             confidence: float | None = None) -> dict:
    """Дополнить запрос транскриптом и интентом. STT недоступен/сбой —
    status=failed, транскрипт НЕ выдумывается."""
    req["status"] = "transcribing"
    _write(req)
    text = await stt.transcribe(data, suffix=req["media"].get("suffix")
                                or ".ogg")
    if not text:
        req["status"] = "failed"
        req["error"] = "stt_unavailable_or_failed"
        _write(req)
        return req
    req["transcript"] = text[:20000]
    req["confidence"] = confidence  # текущий STT confidence не отдаёт (None)
    if confidence is not None and float(confidence) < LOW_CONFIDENCE:
        # низкая уверенность — подтверждение обязательно даже для show_status
        req["uncertainties"] = [f"низкая уверенность STT: {confidence:.2f}"]
    req["status"] = "transcribed"
    req["intent"] = classify_intent(text)
    if req.get("uncertainties") and req["intent"].get("parameters"):
        req["intent"]["requires_confirmation"] = True
    _write(req)
    return req


def confirm(request_id: str, actor: str,
            action: str = "confirm") -> dict:
    """Идемпотентное исполнение подтверждённого интента.

    Повторный confirm возвращает прежний результат (второй задачи нет);
    чужой actor получает 403; отмена — status=rejected.
    """
    with _LOCK:
        req = _read(request_id)
        if not req:
            raise VoiceError(404, f"запрос {request_id} не найден")
        if str(actor or "") != str(req.get("actor") or ""):
            raise VoiceError(403, "чужой голосовой запрос: актор не совпадает")
        if action == "cancel":
            if req["status"] in ("confirmed", "rejected"):
                return req
            req["status"] = "rejected"
            _write(req)
            return req
        if req["status"] == "confirmed":
            # идемпотентность: не создаём вторую задачу
            if not (req.get("result") or {}).get("already_done"):
                req["result"] = dict(req.get("result") or {},
                                     already_done=True)
                _write(req)
            return req
        if req["status"] != "transcribed":
            raise VoiceError(409, f"запрос в статусе {req['status']!r} — "
                                  "подтверждение невозможно")
        intent = req.get("intent") or classify_intent(req.get("transcript")
                                                      or "")
        kind = intent.get("kind")
        params = intent.get("parameters") or {}
        result = _execute_intent(req, kind, params)
        req["intent"] = intent
        req["status"] = "confirmed"
        req["result"] = result
        req["task_id"] = str(result.get("task_id") or "")
        _write(req)
        return req


def _execute_intent(req: dict, kind: str, params: dict) -> dict:
    """Исполнение через штатные функции store (не в обход Task API)."""
    from server import store
    if kind == "new_task":
        text = str(params.get("text") or req.get("transcript") or "").strip()
        if not text:
            raise VoiceError(400, "пустой текст задачи")
        task = store.create_task(text=text, source="voice",
                                 allow_duplicate=False)
        return {"task_id": task["id"], "kind": kind}
    if kind == "add_note":
        task_id = str(params.get("task_id") or "")
        real = store.find_task_by_short_id(task_id) or (
            task_id if store.read_task(task_id) else "")
        if not real:
            raise VoiceError(404, f"задача {task_id!r} не найдена")
        # уточнение привязывается к конкретной задаче и актору запроса
        store.append_note(real, f"[голос/{req.get('actor') or 'voice'}] "
                                + str(req.get("transcript") or "").strip())
        return {"task_id": real, "kind": kind}
    if kind == "show_status":
        task_id = str(params.get("task_id") or "")
        task = store.read_task(task_id) or store.read_task(
            store.find_task_by_short_id(task_id) or "")
        if not task:
            raise VoiceError(404, f"задача {task_id!r} не найдена")
        return {"kind": kind, "task_id": task["id"],
                "status": task.get("status"), "title": task.get("title")}
    if kind == "draft_response":
        if params.get("task_id"):
            task_id = store.find_task_by_short_id(params["task_id"]) \
                or params["task_id"]
            store.append_note(task_id,
                              f"[draft/{req.get('actor') or 'voice'}] "
                              + str(req.get("transcript") or ""))
            return {"task_id": task_id, "kind": kind}
        raise VoiceError(400, "черновик ответа в MVP требует task_id — "
                              "внешние отправки запрещены")
    raise VoiceError(400, f"интент {kind!r} не разрешён")


def purge_expired() -> int:
    """Удалить запросы старше retention_days (аудио и метаданные).
    Подтверждённый текст в задачах не зависит от этого хранилища."""
    cfg = voice_settings()
    days = cfg["retention_days"]
    if days <= 0:
        return 0
    cutoff = time.time() - days * 86400
    removed = 0
    d = _voice_dir()
    if not d.exists():
        return 0
    for p in d.glob("*.json"):
        try:
            created = time.mktime(time.strptime(
                json.loads(p.read_text(encoding="utf-8"))["created_at"],
                "%Y-%m-%dT%H:%M:%S"))
        except Exception:
            created = p.stat().st_mtime
        if created < cutoff:
            p.unlink(missing_ok=True)
            removed += 1
    return removed


# фоновые задачи конвейера (ревью T1512, находка 5): ссылка хранится,
# иначе задача может быть собрана GC до завершения, а исключение — потеряно
_BG_TASKS: set[asyncio.Task] = set()


def spawn_bg(coro) -> asyncio.Task:
    task = asyncio.create_task(coro)
    _BG_TASKS.add(task)
    task.add_done_callback(_BG_TASKS.discard)
    return task


async def retention_loop(interval_s: int = 3600) -> None:
    """Раз в час чистит устаревшие VoiceRequest (retention_days).

    Запускается из lifespan main.py: без него purge_expired — мёртвый код
    (ревью T1512, находка 1). Сначала чистит сразу, потом цикл.
    """
    while True:
        try:
            removed = await asyncio.to_thread(purge_expired)
            if removed:
                log.info("voice: retention удалил %d устаревших запросов",
                         removed)
        except Exception:
            log.warning("voice: purge_expired failed", exc_info=True)
        await asyncio.sleep(max(60, int(interval_s)))


# --- HTTP API ----------------------------------------------------------------

from fastapi import APIRouter, File, Form, HTTPException, Request, Response, UploadFile
from pydantic import BaseModel, Field
from server import speech_output

router = APIRouter(prefix="/api/voice", tags=["voice"])


def _http(e: VoiceError) -> HTTPException:
    return HTTPException(e.status, e.message)


class SpeechRequest(BaseModel):
    text: str = Field(min_length=1, max_length=700)
    voice: str = Field(max_length=64)


@router.get("/voices")
def api_voices():
    """Локальные голоса, для которых установлены движок, модель и её описание."""
    return {"local": speech_output.installed_voices()}


@router.post("/speech")
def api_speech(payload: SpeechRequest, request: Request):
    """Один фрагмент для плеера владельца. Сеть используется только для голосов Microsoft."""
    security.require_owner_decision(request, "voice/speech")
    voice, text = payload.voice, payload.text.strip()
    if not text or voice not in (*speech_output.LOCAL_MODELS, *speech_output.EDGE):
        raise HTTPException(422, "Проверьте текст и выбранный голос")
    try:
        audio = speech_output.synthesize(text, voice)
    except speech_output.SynthesisError as exc:
        raise HTTPException(503, str(exc)) from exc
    return Response(audio, media_type="audio/wav" if voice in speech_output.LOCAL_MODELS else "audio/mpeg",
                    headers={"Cache-Control": "private, no-store", "X-Speech-Voice": voice})


@router.post("/transcribe")
async def api_transcribe(
    file: UploadFile = File(...),
    actor: str = Form("owner"),
    source: str = Form("api"),
    chat: str = Form(""),
    lang: str = Form("ru"),
    idempotency_key: str = Form(""),
    duration: float | None = Form(None),
    wait: bool = Form(False),
) -> dict:
    """Голосовой файл -> запрос VoiceRequest с транскриптом.

    duration — длительность записи в секундах (клиент знает её из
    метаданных файла); проверяется тот же лимит 300 с, что и в
    Telegram-ветке (ревью T1512, находка 3).
    wait=false (по умолчанию): 202 + request_id, статус — через
    GET /api/voice/requests/{id} (транскрипция не держит HTTP-запрос).
    """
    try:
        data = await file.read()
        if len(data) > MAX_UPLOAD_BYTES:
            raise VoiceError(413, f"файл {len(data)} байт > {MAX_UPLOAD_BYTES}")
        media = validate_media(
            len(data),
            duration=duration,
            mime=file.content_type or "",
            suffix=("." + file.filename.rsplit(".", 1)[-1])
            if "." in str(file.filename or "") else "")
        req = create_request(source=source, actor=actor, media=media,
                             chat=chat, lang=lang,
                             idempotency_key=idempotency_key)
    except VoiceError as e:
        raise _http(e)
    if (req.get("status") or "") != "received":
        # повтор по idempotency_key — существующий запрос, не новая работа
        return {"request": req}
    if wait:
        req = await transcribe_request(req, data)
        return req
    spawn_bg(transcribe_request(req, data))
    from fastapi.responses import JSONResponse
    return JSONResponse(status_code=202, content=req)


@router.get("/requests/{request_id}")
def api_request(request_id: str) -> dict:
    try:
        req = _read(request_id)
    except VoiceError as e:
        # некорректный id — 400, а не 500 (интеграционный аудит T2212)
        raise _http(e)
    if not req:
        raise HTTPException(404, "запрос не найден")
    return req


@router.post("/interpret")
def api_interpret(payload: dict) -> dict:
    """Интент по тексту (или доинтерпретация существующего запроса)."""
    if not voice_settings()["enabled"]:
        raise HTTPException(503, "голосовой ввод отключён")
    text = str(payload.get("text") or "")
    if payload.get("request_id"):
        req = _read(str(payload["request_id"]))
        if not req:
            raise HTTPException(404, "запрос не найден")
        text = text or str(req.get("transcript") or "")
        return {"request_id": req["request_id"],
                "intent": classify_intent(text,
                                          str(payload.get("task_id") or ""))}
    if not text:
        raise HTTPException(400, "нужен text или request_id")
    return {"intent": classify_intent(text, str(payload.get("task_id") or ""))}


@router.post("/confirm")
def api_confirm(request: Request, payload: dict) -> dict:
    """Исполнение подтверждённого интента (идемпотентно).

    Подтверждение — решение владельца (S5, аудит T2212): полномочия
    проверяются серверно (require_owner_decision: агенту с заголовком
    X-Assistant-Agent запрещено, не-loopback — только с owner-токеном);
    actor из payload не доверяется — после проверки используется
    серверно выведенный владелец (ADR-0002)."""
    security.require_owner_decision(request, "voice.confirm")
    request_id = str(payload.get("request_id") or "")
    action = str(payload.get("action") or "confirm")
    try:
        req = confirm(request_id, "owner", action)
    except VoiceError as e:
        raise _http(e)
    return {"request": req}
