# -*- coding: utf-8 -*-
"""sg — ядро screenagent: захват экрана, ввод, диффы. macOS, pyobjc.

Всё, что должно работать быстро (десятки мс), живёт здесь и НЕ зовёт LLM.
Координаты: логические точки экрана (не retina-пиксели).
"""
from __future__ import annotations

import io
import math
import subprocess
import time

import numpy as np
import Quartz
from PIL import Image

MAIN = Quartz.CGMainDisplayID()


# ---------- захват ----------

def shot(region: tuple[int, int, int, int] | None = None) -> Image.Image:
    """Скриншот экрана (или региона x,y,w,h) как PIL Image. ~30–80 мс."""
    if region:
        x, y, w, h = region
        cg = Quartz.CGDisplayCreateImageForRect(
            MAIN, Quartz.CGRectMake(x, y, w, h))
    else:
        cg = Quartz.CGDisplayCreateImage(MAIN)
    if cg is None:
        raise RuntimeError("CGDisplayCreateImage вернул None — нет разрешения на запись экрана")
    w_px, h_px = Quartz.CGImageGetWidth(cg), Quartz.CGImageGetHeight(cg)
    bpr = Quartz.CGImageGetBytesPerRow(cg)
    buf = Quartz.CGDataProviderCopyData(Quartz.CGImageGetDataProvider(cg))
    arr = np.frombuffer(buf, dtype=np.uint8, count=bpr * h_px)
    arr = arr.reshape(h_px, bpr)[:, : w_px * 4].reshape(h_px, w_px, 4)
    return Image.fromarray(arr[:, :, :3], "RGB")


def shot_bytes(region=None, scale: float = 0.5, fmt="JPEG") -> bytes:
    """Скриншот, уменьшенный и упакованный — для отправки в VLM."""
    im = shot(region)
    if scale != 1.0:
        im = im.resize((max(1, int(im.width * scale)), max(1, int(im.height * scale))))
    bio = io.BytesIO()
    im.save(bio, fmt, quality=70)
    return bio.getvalue()


# ---------- диффы (реакция на изменение без LLM) ----------

def gray_small(im: Image.Image, w: int = 96) -> np.ndarray:
    h = max(1, round(im.height * w / im.width))
    a = np.asarray(im.resize((w, h)).convert("L"), dtype=np.float32)
    return a


def diff_region(baseline: np.ndarray, region) -> float:
    """Средний |Δ| яркости региона против базового кадра, 0..255."""
    cur = gray_small(shot(region))
    h = min(cur.shape[0], baseline.shape[0])
    w = min(cur.shape[1], baseline.shape[1])
    return float(np.abs(cur[:h, :w] - baseline[:h, :w]).mean())


# ---------- ввод ----------

def _post(ev: Quartz.CGEventRef) -> None:
    Quartz.CGEventPost(Quartz.kCGHIDEventTap, ev)


def move(x: int, y: int) -> None:
    ev = Quartz.CGEventCreateMouseEvent(None, Quartz.kCGEventMouseMoved, (x, y), 0)
    _post(ev)


def click(x: int, y: int, button: str = "left", clicks: int = 1) -> None:
    """Клик мышью: button = left|right|middle, clicks = 2 для dblclick."""
    b = {"left": 0, "right": 1, "middle": 2}[button]
    down = {0: Quartz.kCGEventLeftMouseDown,
            1: Quartz.kCGEventRightMouseDown,
            2: Quartz.kCGEventOtherMouseDown}[b]
    up = {0: Quartz.kCGEventLeftMouseUp,
          1: Quartz.kCGEventRightMouseUp,
          2: Quartz.kCGEventOtherMouseUp}[b]
    drag = {0: Quartz.kCGEventLeftMouseDragged,
            1: Quartz.kCGEventRightMouseDragged,
            2: Quartz.kCGEventOtherMouseDragged}[b]
    move(x, y)
    for _ in range(clicks):
        _post(Quartz.CGEventCreateMouseEvent(None, down, (x, y), b))
        _post(Quartz.CGEventCreateMouseEvent(None, up, (x, y), b))
        if clicks > 1:
            _post(Quartz.CGEventCreateMouseEvent(None, drag, (x, y), b))


def drag(x1: int, y1: int, x2: int, y2: int, steps: int = 12) -> None:
    move(x1, y1)
    Quartz.CGEventPost(Quartz.kCGHIDEventTap, Quartz.CGEventCreateMouseEvent(
        None, Quartz.kCGEventLeftMouseDown, (x1, y1), 0))
    for i in range(1, steps + 1):
        t = i / steps
        # плавное ускорение (ease) — выглядит по-человечески и безопасно для UI
        e = t * t * (3 - 2 * t)
        qx, qy = x1 + (x2 - x1) * e, y1 + (y2 - y1) * e
        Quartz.CGEventPost(Quartz.kCGHIDEventTap, Quartz.CGEventCreateMouseEvent(
            None, Quartz.kCGEventLeftMouseDragged, (qx, qy), 0))
        time.sleep(0.008)
    Quartz.CGEventPost(Quartz.kCGHIDEventTap, Quartz.CGEventCreateMouseEvent(
        None, Quartz.kCGEventLeftMouseUp, (x2, y2), 0))


def scroll(x: int, y: int, lines: int) -> None:
    move(x, y)
    ev = Quartz.CGEventCreateScrollWheelEvent(None, Quartz.kCGScrollEventUnitLine, 1, lines)
    _post(ev)


KEYMAP = {
    "cmd": Quartz.kCGEventFlagMaskCommand,
    "ctrl": Quartz.kCGEventFlagMaskControl,
    "alt": Quartz.kCGEventFlagMaskAlternate,
    "opt": Quartz.kCGEventFlagMaskAlternate,
    "shift": Quartz.kCGEventFlagMaskShift,
    "fn": Quartz.kCGEventFlagMaskSecondaryFn,
}
SPECIAL = {
    "return": 36, "enter": 36, "tab": 48, "esc": 53, "space": 49,
    "delete": 51, "backspace": 51, "forwarddelete": 117,
    "up": 126, "down": 125, "left": 123, "right": 124,
    "home": 115, "end": 119, "pageup": 116, "pagedown": 121,
    "f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
    "f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
}


def key(combo: str) -> None:
    """'cmd+s', 'ctrl+shift+esc', 'return', 'a' ..."""
    parts = [p.strip().lower() for p in combo.split("+")]
    flags = 0
    for p in parts[:-1]:
        flags |= KEYMAP.get(p, 0)
    name = parts[-1]
    if name in SPECIAL:
        code = SPECIAL[name]
        evd = Quartz.CGEventCreateKeyboardEvent(None, code, True)
        Quartz.CGEventSetFlags(evd, flags)
        _post(evd)
        evu = Quartz.CGEventCreateKeyboardEvent(None, code, False)
        Quartz.CGEventSetFlags(evu, flags)
        _post(evu)
    else:
        ch = name[0] if name else " "
        for press in (True, False):
            ev = Quartz.CGEventCreateKeyboardEvent(None, 0, press)
            Quartz.CGEventKeyboardSetUnicodeString(ev, len(ch), ch)
            Quartz.CGEventSetFlags(ev, flags)
            _post(ev)


def type_text(text: str, cps: int = 0) -> None:
    """Набор текста юникод-событиями (раскладка не важна)."""
    for ch in text:
        evd = Quartz.CGEventCreateKeyboardEvent(None, 0, True)
        Quartz.CGEventKeyboardSetUnicodeString(evd, len(ch), ch)
        _post(evd)
        evu = Quartz.CGEventCreateKeyboardEvent(None, 0, False)
        Quartz.CGEventKeyboardSetUnicodeString(evu, len(ch), ch)
        _post(evu)
        if cps:
            time.sleep(1.0 / cps)


# ---------- окно и курсор ----------

def mouse_pos() -> tuple[int, int]:
    p = Quartz.CGEventGetLocation(Quartz.CGEventCreate(None))
    return int(p.x), int(p.y)


def front_app() -> tuple[str, int, int, int, int]:
    """(имя, pid, x, y, w, h) самого переднего окна frontmost-приложения."""
    out = subprocess.run(
        ["osascript", "-e",
         'tell application "System Events" to get {name, unix id} of '
         '(first process whose frontmost is true)'],
        capture_output=True, text=True, timeout=5)
    name, pid = [s.strip() for s in out.stdout.split(",", 1)]
    info = Quartz.CGWindowListCopyWindowInfo(
        Quartz.kCGWindowListOptionOnScreenOnly | Quartz.kCGWindowListExcludeDesktopElements,
        Quartz.kCGNullWindowID)
    for w in info:
        if w.get("kCGWindowOwnerPID") == int(pid) and w.get("kCGWindowLayer") == 0:
            b = w.get("kCGWindowBounds")
            return name, int(pid), int(b["X"]), int(b["Y"]), int(b["Width"]), int(b["Height"])
    return name, int(pid), 0, 0, 0, 0


# ---------- шаблоны (иконка/кнопка -> координата), без LLM ----------

def find_template(hay: Image.Image, needle: Image.Image, thresh: float = 0.82) -> tuple[int, int] | None:
    """Нормированная кросс-корреляция по numpy. Возвращает центр совпадения (в координатах hay) или None."""
    A = np.asarray(hay.convert("L"), dtype=np.float32)
    T = np.asarray(needle.convert("L"), dtype=np.float32)
    th, tw = T.shape
    if th >= A.shape[0] or tw >= A.shape[1]:
        return None
    Tm = T - T.mean()
    tnorm = math.sqrt((Tm ** 2).sum()) or 1.0
    best, best_xy = -1.0, None
    for dy in range(0, A.shape[0] - th + 1, 2):
        for dx in range(0, A.shape[1] - tw + 1, 2):
            win = A[dy:dy + th, dx:dx + tw]
            wm = win - win.mean()
            denom = math.sqrt((wm ** 2).sum())
            if denom == 0:
                continue
            score = float((wm * Tm).sum() / (denom * tnorm))
            if score > best:
                best, best_xy = score, (dx + tw // 2, dy + th // 2)
    return best_xy if best >= thresh else None
