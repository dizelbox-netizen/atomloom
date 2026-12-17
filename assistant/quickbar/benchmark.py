"""Re-run the timing checks with local, synthetic Russian commands."""
import json
import wave
from pathlib import Path
import subprocess
import tempfile
import urllib.request

ROOT = Path(__file__).resolve().parent.parent
BIN = ROOT / "state/runtime/AssistantBar.app/Contents/MacOS/AssistantBar"
# Rows correspond to the twelve expected intents in Verify.swift.
GROUPS = [
    ("normal", 16000, "anull", [
        "Открой входящие", "Сколько новых писем", "Покажи текущие задачи",
        "Открой поиск", "Открой результаты", "Покажи дежурство",
        "Открой диагностику", "Покажи агентов", "Найди срок отгрузки",
        "Покажи состояние очереди", "Сколько задач в работе", "Открой главную",
    ]),
    ("fast", 48000, "atempo=1.08,volume=-5dB", [
        "Покажи входящие", "Есть ли новые письма", "Что в работе",
        "Покажи поиск", "Покажи последние результаты", "Открой дежурство",
        "Покажи диагностику", "Открой агентов", "Поищи срок отгрузки",
        "Открой очередь", "Покажи задачи в работе", "Покажи главную страницу",
    ]),
    ("alternate", 48000, "atempo=1.03,volume=-3dB", [
        "Покажи мне входящие", "Сколько у меня новых писем", "Покажи задачи",
        "Открыть поиск", "Покажи результаты работы", "Открыть дежурство",
        "Открыть диагностику", "Покажи мне агентов", "Найти срок отгрузки",
        "Покажи очередь", "Покажи активные задачи", "Открой главную страницу",
    ]),
]


def multichannel_inbox(folder, target):
    """Model a 48 kHz MacBook array with speech on each channel in turn."""
    import numpy as np

    rng = np.random.default_rng(20261215)
    for source in sorted(folder.glob("00-*.wav")):
        with wave.open(str(source), "rb") as clip:
            rate = clip.getframerate()
            pcm = np.frombuffer(clip.readframes(clip.getnframes()), dtype=np.int16) / 32768
        for channel in range(3):
            for db, noise in [(0, 0), (-15, .0003), (-28, .00015), (-36, .00003)]:
                start = round(rate * 1.4)
                tracks = rng.normal(0, noise, (start + len(pcm), 3))
                tracks[start:, channel] += pcm * 10 ** (db / 20)
                name = f"{source.stem}-{channel}-{db}.wav"
                with wave.open(str(target / name), "wb") as out:
                    out.setnchannels(3)
                    out.setsampwidth(2)
                    out.setframerate(rate)
                    out.writeframes((np.clip(tracks, -1, 1) * 32767).astype("<i2").tobytes())


def verify(name, rate, effect, phrases):
    print(name, flush=True)
    with tempfile.TemporaryDirectory(prefix="assistant-bar-") as tmp:
        for i, phrase in enumerate(phrases):
            for voice in ("denis", "irina", "dmitri"):
                req = urllib.request.Request(
                    "http://127.0.0.1:8700/api/voice/speech",
                    data=json.dumps({"text": phrase + ".", "voice": "piper-" + voice}).encode(),
                    headers={"Content-Type": "application/json"},
                )
                with urllib.request.urlopen(req, timeout=30) as response:
                    wav = response.read()
                subprocess.run(
                    ["ffmpeg", "-nostdin", "-loglevel", "error", "-i", "pipe:0",
                     "-ar", str(rate), "-ac", "1", "-c:a", "pcm_s16le", "-af", effect,
                     str(Path(tmp) / f"{i:02}-{voice}.wav")],
                    input=wav, check=True,
                )
        ok = subprocess.run([BIN, "--verify", tmp], timeout=120).returncode == 0
        if name == "fast":
            inbox = Path(tmp) / "inbox"
            inbox.mkdir()
            multichannel_inbox(Path(tmp), inbox)
            print("inbox, three microphone channels", flush=True)
            result = subprocess.run([BIN, "--verify", inbox], timeout=120)
            ok = ok and result.returncode == 0
        return ok


if __name__ == "__main__":
    passed = [verify(*group) for group in GROUPS]
    raise SystemExit(0 if all(passed) else 1)
