"""Тесты разбора .pptx в deck-JSON для кнопки «Просмотр»
(уточнение владельца 22.12: ссылки на файлы презентаций открываются
полноэкранным вьюером с листанием)."""
from pathlib import Path

import pytest

from server.pptx_deck import pptx_to_deck

pptx = pytest.importorskip("pptx")
from pptx import Presentation  # noqa: E402
from pptx.util import Pt  # noqa: E402


def _add_textbox(slide, text, left, top):
    box = slide.shapes.add_textbox(left, top, Pt(300), Pt(100))
    frame = box.text_frame
    for i, line in enumerate(text.split("\n")):
        para = frame.paragraphs[0] if i == 0 else frame.add_paragraph()
        para.text = line
    return box


def _make_pptx_with_placeholders(path: Path):
    prs = Presentation()
    layout = prs.slide_layouts[1]  # «Title and Content»
    slide = prs.slides.add_slide(layout)
    slide.shapes.title.text = "Титул слайда"
    body = slide.placeholders[1]
    tf = body.text_frame
    tf.text = "первый пункт"
    p2 = tf.add_paragraph()
    p2.text = "второй пункт"
    slide.notes_slide.notes_text_frame.text = "заметка докладчика"
    prs.save(str(path))


def _make_pptx_with_textboxes(path: Path):
    """Файл в духе make_pptx.py: заголовок текстбоксом, счётчик страниц,
    маркеры «•» в тексте буллетов."""
    prs = Presentation()
    slide = prs.slides.add_slide(prs.slide_layouts[6])  # blank
    _add_textbox(slide, "Заголовок из текстбокса", Pt(10), Pt(10))
    _add_textbox(slide, "•  пункт один\n•  пункт два", Pt(10), Pt(60))
    _add_textbox(slide, "1 / 3", Pt(10), Pt(200))
    prs.save(str(path))


def test_placeholders_title_bullets_notes(tmp_path):
    f = tmp_path / "ph.pptx"
    _make_pptx_with_placeholders(f)
    deck = pptx_to_deck(f)
    assert deck["title"] == "Титул слайда"
    assert len(deck["slides"]) == 1
    s = deck["slides"][0]
    assert s["title"] == "Титул слайда"
    assert s["bullets"] == ["первый пункт", "второй пункт"]
    assert s["notes"] == "заметка докладчика"


def test_textboxes_title_first_text_counters_dropped(tmp_path):
    f = tmp_path / "tb.pptx"
    _make_pptx_with_textboxes(f)
    deck = pptx_to_deck(f)
    assert deck["title"] == "Заголовок из текстбокса"
    s = deck["slides"][0]
    assert s["title"] == "Заголовок из текстбокса"
    # маркер «•» отрезан, счётчик страниц «1 / 3» отброшен
    assert s["bullets"] == ["пункт один", "пункт два"]


def test_deck_title_falls_back_to_filename(tmp_path):
    f = tmp_path / "без-заголовков.pptx"
    prs = Presentation()
    prs.slides.add_slide(prs.slide_layouts[6])
    prs.save(str(f))
    deck = pptx_to_deck(f)
    assert deck["title"] == "без-заголовков"
    assert len(deck["slides"]) == 1


def test_unreadable_file_raises_valueerror(tmp_path):
    f = tmp_path / "broken.pptx"
    f.write_bytes(b"not a zip archive at all")
    with pytest.raises(ValueError):
        pptx_to_deck(f)


def test_40_slides_cap(tmp_path):
    f = tmp_path / "many.pptx"
    prs = Presentation()
    for _ in range(45):
        prs.slides.add_slide(prs.slide_layouts[6])
    prs.save(str(f))
    deck = pptx_to_deck(f)
    assert len(deck["slides"]) == 40
