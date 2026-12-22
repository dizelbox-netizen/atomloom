"""Разбор файла презентации (.pptx) в deck-JSON для кнопки «Просмотр»
(уточнение владельца 22.12: ссылки на файлы презентаций открываются
полноэкранным вьюером с листанием слайдов).

Читает тексты слайдов через python-pptx (установлен в .venv сервера) и
возвращает структуру того же формата, что блок deck в result-blocks, —
фронтовый normalizeDeck/DeckFullscreen переиспользуются без изменений.
Лимиты — те же, что у серверной валидации deck.

Заголовок берётся из title-плейсхолдера, а если файл собран текстбоксами
(наш make_pptx.py, многие экспорты) — из первого текста слайда; строки
счётчика страниц («1 / 5») отбрасываются.
"""
import re
from pathlib import Path

from server.result_blocks import (MAX_DECK_BULLETS, MAX_DECK_NOTE,
                                  MAX_DECK_SLIDES, MAX_DECK_TITLE)

# «1 / 5», «12/40» — номера страниц от генераторов презентаций
_PAGE_COUNTER_RE = re.compile(r"^\d+\s*/\s*\d+$")


def _clean(text: object) -> str:
    """Однострочный текст без переводов строк и лишних пробелов."""
    return " ".join(str(text or "").split())


def _clip(text: str, limit: int) -> str:
    return text[:limit] if len(text) > limit else text


def _is_page_counter(text: str) -> bool:
    return bool(_PAGE_COUNTER_RE.match(text))


# текстовые маркеры буллетов от генераторов («•  пункт» -> «пункт»)
_BULLET_MARK_RE = re.compile(r"^[•·▪‣*-]\s+")


def _strip_bullet_mark(text: str) -> str:
    return _BULLET_MARK_RE.sub("", text)


def pptx_to_deck(path: Path) -> dict:
    """Файл .pptx -> dict(title, slides) того же формата, что блок deck.

    Бросает ImportError, если python-pptx недоступен, и ValueError при
    нечитаемом файле."""
    try:
        from pptx import Presentation
    except ImportError as e:  # узнаваемо для роута (501 вместо 400)
        raise ImportError("python-pptx недоступен: %s" % e) from e

    try:
        prs = Presentation(str(path))
    except Exception as e:
        raise ValueError("файл не читается как .pptx: %s" % e) from e

    slides = []
    deck_title = ""
    for slide in prs.slides:
        if len(slides) >= MAX_DECK_SLIDES:
            break

        title = ""
        title_id = None
        try:
            title_shape = slide.shapes.title
        except Exception:
            title_shape = None
        if title_shape is not None:
            title = _clip(_clean(title_shape.text), MAX_DECK_TITLE)
            title_id = title_shape.shape_id

        # (индекс шейпа, индекс параграфа) занятого под заголовок
        title_at = None
        paragraphs = []  # (shape_idx, текст) — параграфы по шейпам
        for si, shape in enumerate(slide.shapes):
            if title_id is not None and shape.shape_id == title_id:
                continue
            if not getattr(shape, "has_text_frame", False):
                continue
            texts = []
            for para in shape.text_frame.paragraphs:
                t = _clip(_clean(para.text), MAX_DECK_TITLE)
                if not t or _is_page_counter(t):
                    continue
                texts.append(_strip_bullet_mark(t))
            if not texts:
                continue
            if not title and not title_at and title_id is None:
                title = texts[0]
                title_at = (si, 0)
                texts = texts[1:]
            paragraphs.append((si, texts))

        if not deck_title and title:
            deck_title = title

        bullets = []
        for _, texts in paragraphs:
            for t in texts:
                bullets.append(t)
                if len(bullets) >= MAX_DECK_BULLETS:
                    break
            if len(bullets) >= MAX_DECK_BULLETS:
                break

        notes = ""
        try:
            if slide.has_notes_slide:
                notes = _clip(_clean(slide.notes_slide.notes_text_frame.text),
                              MAX_DECK_NOTE)
        except Exception:
            notes = ""

        slides.append(dict(
            title=_clip(title, MAX_DECK_TITLE) or None,
            subtitle=None,
            bullets=bullets,
            body=None,
            notes=notes or None,
        ))

    if not deck_title:
        deck_title = _clip(Path(path).stem, MAX_DECK_TITLE)
    return dict(title=deck_title, slides=slides)
