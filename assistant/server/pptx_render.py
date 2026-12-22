"""Полноценный рендер файла презентации (.pptx) в картинки слайдов
(уточнение владельца 22.12: текстовый разбор «очень упрощённый», нужен
просмотр с реальными стилями и фоном).

Пайплайн: LibreOffice headless (soffice) конвертирует .pptx в PDF —
так сохраняются тема, фоны и расположение объектов; страницы PDF
рендерятся в PNG через pymupdf (установлен в .venv сервера). Результат
кэшируется в state/runtime/pptx-cache/<sha256-16>/slide-N.png по хэшу
содержимого файла — повторный просмотр отдаётся из кэша без конвертации.

Любая ошибка (soffice не найден, конвертация не удалась, pymupdf нет)
даёт None — роуты в этом случае отдают текстовый разбор pptx_to_deck.
"""
import json
import re
import shutil
import subprocess
import threading
from pathlib import Path

from server import config

# Возможные пути soffice: приложение macOS, затем PATH (Linux).
_SOFFICE_CANDIDATES = (
    "/Applications/LibreOffice.app/Contents/MacOS/soffice",
    "soffice",
    "libreoffice",
)

# Конвертация большого файла может занять минуту-другую на первом прогоне.
PDF_TIMEOUT_S = 180

# Разрешение PNG: 120 dpi даёт ~1600×900 на слайде 16:9 — стили и мелкий
# текст читаемы, размер файла умеренный.
RENDER_DPI = 120

# Верхняя граница слайдов в кэше (лимит текстового deck ниже — 40).
MAX_SLIDES = 60

_KEY_RE = re.compile(r"^[0-9a-f]{16}$")
_SLIDE_NAME_RE = re.compile(r"^slide-(\d+)\.png$")

# Одновременные вызовы soffice с общим профилем падают — сериализуем.
_CONVERT_LOCK = threading.Lock()


def _find_soffice() -> str | None:
    for cand in _SOFFICE_CANDIDATES:
        if "/" in cand:
            if Path(cand).is_file():
                return cand
        elif shutil.which(cand):
            return cand
    return None


def _content_key(path: Path) -> str | None:
    try:
        import hashlib
        h = hashlib.sha256()
        with open(path, "rb") as f:
            for chunk in iter(lambda: f.read(1 << 20), b""):
                h.update(chunk)
        return h.hexdigest()[:16]
    except OSError:
        return None


def cache_dir(path: Path) -> tuple[str, Path] | None:
    """Ключ кэша и каталог для файла (по содержимому); None — файл не читается."""
    key = _content_key(path)
    if not key:
        return None
    return key, config.RUNTIME / "pptx-cache" / key


def _cached_pngs(d: Path) -> list[Path] | None:
    """Готовый кэш? — список PNG в порядке слайдов, иначе None."""
    meta = d / "meta.json"
    if not meta.is_file():
        return None
    try:
        n = int(json.loads(meta.read_text(encoding="utf-8"))["slides"])
    except Exception:
        return None
    if n <= 0:
        return None
    pngs = [d / ("slide-%d.png" % i) for i in range(n)]
    if all(p.is_file() for p in pngs):
        return pngs
    return None


def _convert_to_pdf(soffice: str, src: Path, outdir: Path) -> Path | None:
    """soffice: .pptx -> PDF; возвращает путь к PDF или None."""
    profile = outdir / "lo-profile"
    cmd = [
        soffice,
        "-env:UserInstallation=file://%s" % profile,
        "--headless",
        "--convert-to", "pdf",
        "--outdir", str(outdir),
        str(src),
    ]
    try:
        proc = subprocess.run(
            cmd, capture_output=True, timeout=PDF_TIMEOUT_S, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return None
    pdf = outdir / (src.stem + ".pdf")
    if proc.returncode != 0 or not pdf.is_file():
        return None
    return pdf


def _pdf_to_pngs(pdf: Path, d: Path) -> list[Path] | None:
    """Страницы PDF -> PNG (pymupdf); возвращает список файлов или None."""
    try:
        import pymupdf
    except ImportError:
        try:
            import fitz as pymupdf  # старое имя пакета
        except ImportError:
            return None
    try:
        doc = pymupdf.open(str(pdf))
    except Exception:
        return None
    pngs = []
    try:
        for i, page in enumerate(doc):
            if i >= MAX_SLIDES:
                break
            pix = page.get_pixmap(dpi=RENDER_DPI)
            out = d / ("slide-%d.png" % i)
            pix.save(str(out))
            pngs.append(out)
    except Exception:
        return None
    finally:
        try:
            doc.close()
        except Exception:
            pass
    return pngs or None


def render_pptx(path: Path) -> list[Path] | None:
    """Файл .pptx -> список PNG-слайдов (кэш в state/runtime/pptx-cache).

    Возвращает None, если рендер недоступен (нет soffice/pymupdf, файл не
    читается, конвертация не удалась) — вызывающий роут отдаёт текстовый
    разбор как фолбэк."""
    src = Path(path)
    if not src.is_file():
        return None
    cached = cache_dir(src)
    if not cached:
        return None
    key, d = cached
    hit = _cached_pngs(d)
    if hit:
        return hit

    soffice = _find_soffice()
    if not soffice:
        return None

    d.mkdir(parents=True, exist_ok=True)
    with _CONVERT_LOCK:
        hit = _cached_pngs(d)
        if hit:
            return hit
        pdf = _convert_to_pdf(soffice, src, d)
        if not pdf:
            return None
        pngs = _pdf_to_pngs(pdf, d)
        # PDF в кэше не нужен — только PNG-слайды.
        try:
            pdf.unlink()
        except OSError:
            pass
        if not pngs:
            return None
        (d / "meta.json").write_text(
            json.dumps(dict(slides=len(pngs), key=key)),
            encoding="utf-8")
        return pngs


def deck_with_images(deck: dict, path: Path) -> dict:
    """Дополняет deck-JSON (от pptx_to_deck) картинками слайдов из рендера.

    Картинки — полноценный вид слайда (стили и фон из файла); текстовый
    разбор остаётся в полях слайда как фолбэк на случай недогрузки
    картинки во фронтенде. Если картинок больше, чем текстовых слайдов
    (например, текст не распарсился), слайды дополняются до числа картинок.
    Рендер не удался — deck возвращается без изменений."""
    pngs = render_pptx(path)
    if not pngs:
        return deck
    key = cache_dir(path)[0]
    slides = list(deck.get("slides") or [])
    while len(slides) < len(pngs):
        slides.append({})
    for i in range(len(pngs)):
        slides[i] = dict(slides[i])
        slides[i]["image"] = "/api/deck-render/%s/slide-%d.png" % (key, i)
    return dict(deck, slides=slides)


def cache_png_path(key: str, name: str) -> Path | None:
    """Путь к PNG кэша по ключу и имени (slide-N.png); None — недопустимо."""
    if not _KEY_RE.match(key or ""):
        return None
    m = _SLIDE_NAME_RE.match(name or "")
    if not m:
        return None
    n = int(m.group(1))
    if n >= MAX_SLIDES:
        return None
    p = config.RUNTIME / "pptx-cache" / key / ("slide-%d.png" % n)
    return p if p.is_file() else None
