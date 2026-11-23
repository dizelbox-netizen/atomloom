"""Распознавание голосовых сообщений (T953, п.19 ТЗ).

STT на машине владельца по умолчанию НЕТ (нет ключей провайдеров и локального
whisper — проверено 14.11), поэтому модуль честно сообщает о недоступности и
не притворяется работающим. Механизм подключается настройкой
notify.telegram.stt_command — shell-команда с плейсхолдером {in} (путь к
wav 16 кГц моно), распознанный текст читается из stdout. Примеры:
  /opt/homebrew/bin/whisper-cli -m ~/.whisper/ggml-base.bin -nt -f {in}
  whisper --model base --output_format txt --output_dir {dir} {in}
Внешние процессы выполняются с таймаутом; сбои не роняют poll-цикл.
"""
from __future__ import annotations

import asyncio
import logging
import os
import re
import shutil
import tempfile

from server import settings as settings_mod

log = logging.getLogger("telegram")

FFMPEG_TIMEOUT_S = 60
STT_TIMEOUT_S = 180
_TAG_RE = re.compile(r"^[^\w\[\(]+|[^\w\)\]]+$")


def stt_command() -> str:
    """Настроенная команда STT (пусто — распознавание недоступно)."""
    try:
        data = settings_mod.read_settings()
    except Exception:
        return ""
    return str(((data.get("notify") or {}).get("telegram") or {})
               .get("stt_command") or "").strip()


async def _ffmpeg_to_wav(src: str, dst_dir: str) -> str | None:
    """ogg/opus -> wav 16 кГц моно (требование whisper-инструментов)."""
    dst = os.path.join(dst_dir, "stt-in.wav")
    proc = await asyncio.create_subprocess_exec(
        "ffmpeg", "-y", "-loglevel", "error", "-i", src,
        "-ar", "16000", "-ac", "1", dst,
        stdout=asyncio.subprocess.DEVNULL,
        stderr=asyncio.subprocess.PIPE)
    try:
        _, err = await asyncio.wait_for(proc.communicate(), FFMPEG_TIMEOUT_S)
    except asyncio.TimeoutError:
        proc.kill()
        return None
    if proc.returncode != 0:
        log.warning("telegram stt: ffmpeg: %s", (err or b"")[:200])
        return None
    return dst if os.path.exists(dst) else None


async def transcribe(data: bytes, suffix: str = ".ogg") -> str | None:
    """Байты голосового файла -> текст. None — если STT не настроен,
    файл не распознан или конвертация не удалась."""
    cmd_tpl = stt_command()
    if not cmd_tpl:
        return None
    tmpdir = tempfile.mkdtemp(prefix="tg-stt-")
    try:
        src = os.path.join(tmpdir, "voice" + (suffix or ".ogg"))
        with open(src, "wb") as f:
            f.write(data)
        wav = await _ffmpeg_to_wav(src, tmpdir)
        if not wav:
            return None
        cmd = cmd_tpl.replace("{in}", wav).replace("{dir}", tmpdir)
        proc = await asyncio.create_subprocess_shell(
            cmd, stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE, cwd=tmpdir)
        try:
            out, err = await asyncio.wait_for(proc.communicate(),
                                              STT_TIMEOUT_S)
        except asyncio.TimeoutError:
            proc.kill()
            log.warning("telegram stt: таймаут %s с", STT_TIMEOUT_S)
            return None
        text = (out or b"").decode("utf-8", "replace").strip()
        if proc.returncode != 0:
            log.warning("telegram stt: код %s: %s",
                        proc.returncode, (err or b"").decode("utf-8", "replace")[:160])
            return None
        return _clean(text)
    except Exception as e:
        log.warning("telegram stt: %s: %s", type(e).__name__, str(e)[:160])
        return None
    finally:
        shutil.rmtree(tmpdir, ignore_errors=True)


def _clean(text: str) -> str:
    """Убрать служебный шум whisper-вывода и нормализовать пробелы."""
    lines = [l.strip() for l in text.splitlines()]
    keep = [l for l in lines if l and not l.startswith(("[", "("))]
    return " ".join(keep).strip()
