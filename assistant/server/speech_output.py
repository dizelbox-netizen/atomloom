"""Озвучивание одного фрагмента. Никаких подмен голоса и файлов во входящих."""
from __future__ import annotations

import hashlib
import subprocess
import tempfile
import threading
import time
from collections import OrderedDict
from pathlib import Path

from server import config

LOCAL = "piper-dmitri"
LOCAL_MODELS = {
    LOCAL: "ru_RU-dmitri-medium.onnx",
    "piper-denis": "ru_RU-denis-medium.onnx",
    "piper-irina": "ru_RU-irina-medium.onnx",
}
EDGE = {"ru-RU-DmitryNeural", "ru-RU-SvetlanaNeural"}
_MAX_BYTES = 24 * 1024 * 1024
_recent: OrderedDict[tuple, tuple[float, bytes]] = OrderedDict()
_lock = threading.Lock()
# Зависший сетевой синтез не должен мешать чтению на компьютере.
_local_slots = threading.BoundedSemaphore(2)
_edge_slots = threading.BoundedSemaphore(2)
_EDGE_ATTEMPT_S = 8


class SynthesisError(Exception):
    pass


def installed_voices() -> list[str]:
    if not (config.RUNTIME / "tts-venv" / "bin" / "python").is_file():
        return []
    root = config.MODELS / "speech"
    return [voice for voice, name in LOCAL_MODELS.items()
            if (root / name).is_file() and (root / (name + ".json")).is_file()]


def _synthesize(text: str, voice: str) -> bytes:
    bin_dir = config.RUNTIME / "tts-venv" / "bin"
    if voice in LOCAL_MODELS:
        # Piper читает stdin. Готовый WAV существует только до возврата байтов.
        model = config.MODELS / "speech" / LOCAL_MODELS[voice]
        if not model.is_file() or not Path(f"{model}.json").is_file():
            raise SynthesisError("Локальный голос не установлен")
        with tempfile.TemporaryDirectory(dir=config.RUNTIME, prefix="speech-") as tmp:
            path = Path(tmp) / "audio.wav"
            proc = subprocess.run(
                [str(bin_dir / "python"), str(config.ROOT / "scripts" / "local-speech.py"),
                 str(model), str(path)], input=text.encode(), capture_output=True, timeout=60)
            if proc.returncode == 0 and path.is_file():
                audio = path.read_bytes()
                if len(audio) > 44 and audio.startswith(b"RIFF") and audio[8:12] == b"WAVE":
                    return audio
        raise SynthesisError("Не удалось создать запись локальным голосом")
    if voice not in EDGE:
        raise SynthesisError("Неизвестный голос")
    # Не передаём текст через аргументы процесса. Повторяем только тем же голосом.
    for attempt in range(2):
        if attempt:
            time.sleep(0.4)
        try:
            proc = subprocess.run(
                [str(bin_dir / "edge-tts"), "--voice", voice, "--file", "-", "--no-progress"],
                input=text.encode(), capture_output=True, timeout=_EDGE_ATTEMPT_S)
        except subprocess.TimeoutExpired:
            # Повторяем с новым соединением. Не проигрываем обрывок stdout.
            if not attempt:
                continue
            raise SynthesisError("Сервис Microsoft не ответил за две попытки") from None
        if proc.returncode == 0 and len(proc.stdout) > 512 and (
                proc.stdout.startswith(b"ID3") or proc.stdout[0] == 255 and proc.stdout[1] & 224 == 224):
            return proc.stdout
    raise SynthesisError("Сервис Microsoft не вернул аудио выбранным голосом")


def synthesize(text: str, voice: str) -> bytes:
    key = (config.RUNTIME, voice, hashlib.sha256(text.encode()).digest())
    with _lock:
        row = _recent.get(key)
        if row and time.monotonic() - row[0] < 900:
            _recent.move_to_end(key)
            return row[1]
    slots = _local_slots if voice in LOCAL_MODELS else _edge_slots
    if not slots.acquire(timeout=1):
        raise SynthesisError("Синтезатор занят. Повторите через несколько секунд")
    try:
        audio = _synthesize(text, voice)
    except subprocess.TimeoutExpired as exc:
        raise SynthesisError("Локальный голос не успел подготовить фрагмент за минуту") from exc
    except FileNotFoundError as exc:
        raise SynthesisError("Не установлен синтезатор для выбранного голоса") from exc
    except OSError as exc:
        raise SynthesisError("Не удалось запустить синтез речи на компьютере") from exc
    finally:
        slots.release()
    with _lock:
        _recent[key] = (time.monotonic(), audio)
        _recent.move_to_end(key)
        while len(_recent) > 48 or sum(len(item[1]) for item in _recent.values()) > _MAX_BYTES:
            _recent.popitem(last=False)
    return audio
