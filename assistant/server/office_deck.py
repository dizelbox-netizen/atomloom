"""Универсальный просмотр офисных файлов в чате задачи (уточнение
владельца 22.12 21:31: «генерация и просмотр файлов windows документов
(doc и другие) и таблиц (xls, csv и другие)»).

Таблицы (.xls/.xlsx/.ods/.csv/.tsv) рендерятся LibreOffice → PDF → PNG —
вид с реальным оформлением (Calc в этой установке работает). Документы
(.doc/.docx/.rtf/.odt) сначала тоже пробуют рендер картинками; если
LibreOffice Writer недоступен (в текущей установке повреждён — Writer
падает «Unspecified Application Error», задача T4441 от 22.12), файл
конвертируется встроенным macOS textutil в .docx и разбирается
python-docx в текстовый deck (заголовки, абзацы, таблицы) — фолбэк того
же формата, что текстовый разбор презентаций. После починки LibreOffice
просмотр документов автоматически станет картинками.

Пайплайн тот же, что у презентаций: LibreOffice headless конвертирует
документ/таблицу в PDF, страницы PDF рендерятся в PNG через pymupdf
(server/pptx_render.py, кэш по sha256). Формат deck-JSON с картинками
переиспользует фронтовый вьюер слайдов без изменений — просмотр с
реальным оформлением файла, без сторонних программ у владельца.

Документы Word (.doc/.docx/.rtf/.odt) дают по странице на лист PDF;
таблицы (.xls/.xlsx/.ods) и CSV — страницы с распечаткой листов
(LibreOffice печатает таблицы по ширине/высоте листа).
"""
from pathlib import Path
import re

from server.pptx_render import deck_with_images, render_pptx
from server.result_blocks import MAX_DECK_BULLETS, MAX_DECK_SLIDES

# Поддерживаемые форматы: документы, таблицы и текстовые таблицы.
OFFICE_EXTS = (
    ".doc", ".docx", ".rtf", ".odt",
    ".xls", ".xlsx", ".ods",
    ".csv", ".tsv",
)

# Документы Writer (текстовые) — фолбэк через textutil + python-docx.
WRITER_EXTS = (".doc", ".docx", ".rtf", ".odt")

# Буллетов на текстовый слайд документа (лимит валидации — 20).
_BULLETS_PER_SLIDE = 14

# Лимиты «живого» разбора документа (уточнение владельца 23.12 09:42:
# «документы word exel не картинками, а как живой документ, как текстовые
# сейчас»): вьюер документа читает текст и таблицы файла, а не PNG страниц.
MAX_DOC_BLOCKS = 4000
MAX_DOC_TABLE_ROWS = 2000
MAX_DOC_SHEETS = 30
_MAX_CELL = 200


def is_office_file(name: str) -> bool:
    """Имя файла — поддерживаемый офисный документ/таблица?"""
    return name.lower().endswith(OFFICE_EXTS)


def office_document(path: Path) -> dict | None:
    """Файл документа/таблицы -> «живой» документ: блоки текста и таблиц
    (уточнение владельца 23.12 09:42 — просмотр как живой документ, а не
    картинками). Блоки: {"t":"h","level":N,"text"}, {"t":"p","text"},
    {"t":"table","rows":[[ячейка,…],…]}. None — разбор недоступен,
    вызывающий код падает обратно на PNG-рендер (office_to_deck)."""
    p = Path(path)
    if not p.is_file():
        raise ValueError("файл не найден: %s" % p)
    ext = p.suffix.lower()
    if ext == ".docx":
        blocks = _docx_blocks(p)
    elif ext in WRITER_EXTS:
        blocks = _writer_blocks(p)
    elif ext in (".xlsx", ".ods"):
        blocks = _spreadsheet_blocks(p)
    elif ext == ".xls":
        blocks = _xls_blocks(p)
    elif ext in (".csv", ".tsv"):
        blocks = _csv_blocks(p, "\t" if ext == ".tsv" else ",")
    else:
        return None
    if not blocks:
        return None
    return dict(title=p.name, kind="document", blocks=blocks[:MAX_DOC_BLOCKS])


def office_to_deck(path: Path) -> dict:
    """Файл документа/таблицы -> deck-JSON с PNG-слайдами страниц.

    Бросает ValueError, если рендер недоступен (нет soffice/pymupdf,
    конвертация не удалась) — роут отдаст 501 с понятной причиной."""
    p = Path(path)
    if not p.is_file():
        raise ValueError("файл не найден: %s" % p)
    pngs = render_pptx(p)
    if pngs:
        # deck с пустыми слайдами: deck_with_images дополнит их до числа
        # страниц и проставит ссылки на PNG-слайды.
        return deck_with_images(dict(title=p.name, slides=[]), p)
    if p.name.lower().endswith(WRITER_EXTS):
        deck = _writer_text_deck(p)
        if deck:
            return deck
    raise ValueError(
        "рендер документа недоступен (LibreOffice/pymupdf, %s)" % p.name)


def _clean(text: object) -> str:
    return " ".join(str(text or "").split())


def _textutil_to_docx(src: Path, out_dir: Path) -> Path | None:
    """Конвертация .doc/.rtf/.odt в .docx встроенным macOS textutil."""
    import subprocess
    out = out_dir / "converted.docx"
    try:
        proc = subprocess.run(
            ["textutil", "-convert", "docx", "-output", str(out), str(src)],
            capture_output=True, timeout=120, check=False)
    except (OSError, subprocess.TimeoutExpired):
        return None
    if proc.returncode != 0 or not out.is_file():
        return None
    return out


def _docx_blocks(path: Path) -> list | None:
    """Разбор .docx в блоки «живого» документа: заголовки, абзацы, таблицы."""
    try:
        from docx import Document
        from docx.oxml.ns import qn
        from docx.table import Table
        from docx.text.paragraph import Paragraph
    except ImportError:
        return None
    try:
        doc = Document(str(path))
    except Exception:
        return None
    blocks: list = []
    for child in doc.element.body.iterchildren():
        if child.tag == qn("w:p"):
            para = Paragraph(child, doc)
            text = _clean(para.text)
            if not text:
                continue
            style = (para.style.name or "") if para.style is not None else ""
            m = re.match(r"[Hh]eading (\d)", style)
            if m:
                blocks.append(dict(t="h", level=int(m.group(1)), text=text[:300]))
            else:
                blocks.append(dict(t="p", text=text[:2000]))
        elif child.tag == qn("w:tbl"):
            rows = []
            for row in Table(child, doc).rows:
                rows.append([_clean(c.text)[:_MAX_CELL] for c in row.cells])
                if len(rows) >= MAX_DOC_TABLE_ROWS:
                    break
            if rows:
                blocks.append(dict(t="table", rows=rows))
        if len(blocks) >= MAX_DOC_BLOCKS:
            break
    return blocks or None


def _writer_blocks(path: Path) -> list | None:
    """Документ Writer -> блоки: .doc/.rtf/.odt сначала конвертируются
    в .docx (textutil), затем общий разбор python-docx."""
    import tempfile
    try:
        with tempfile.TemporaryDirectory() as td:
            work = path
            if path.suffix.lower() != ".docx":
                work = _textutil_to_docx(path, Path(td))
            if work is None:
                return None
            return _docx_blocks(work)
    except OSError:
        return None


def _spreadsheet_blocks(path: Path) -> list | None:
    """Книга (xlsx/ods) -> блоки: заголовок листа + таблица строк."""
    try:
        import openpyxl
    except ImportError:
        return None
    try:
        wb = openpyxl.load_workbook(str(path), read_only=True, data_only=True)
    except Exception:
        return None
    blocks: list = []
    try:
        for ws in wb.worksheets[:MAX_DOC_SHEETS]:
            rows = []
            for row in ws.iter_rows(values_only=True):
                cells = [_clean(v)[:_MAX_CELL] for v in row]
                if any(cells):
                    rows.append(cells)
                if len(rows) >= MAX_DOC_TABLE_ROWS:
                    break
            blocks.append(dict(t="h", level=2, text=ws.title[:300]))
            if rows:
                blocks.append(dict(t="table", rows=rows))
            if len(blocks) >= MAX_DOC_BLOCKS:
                break
    finally:
        wb.close()
    # Единственный пустой лист — смотреть нечего, фолбэк на PNG-рендер.
    if len(blocks) == 1 and blocks[0].get("t") == "h":
        return None
    return blocks or None


def _xls_blocks(path: Path) -> list | None:
    """Старый .xls: LibreOffice (Calc работает) конвертирует в .xlsx,
    дальше общий разбор openpyxl."""
    import subprocess
    import tempfile
    from server.pptx_render import _find_soffice
    soffice = _find_soffice()
    if not soffice:
        return None
    try:
        with tempfile.TemporaryDirectory() as td:
            subprocess.run(
                [soffice, "--headless", "--convert-to", "xlsx",
                 "--outdir", td, str(path)],
                capture_output=True, timeout=120, check=False)
            out = Path(td) / (path.stem + ".xlsx")
            if not out.is_file():
                return None
            return _spreadsheet_blocks(out)
    except (OSError, subprocess.TimeoutExpired):
        return None


def _csv_blocks(path: Path, delimiter: str) -> list | None:
    """Текстовая таблица (csv/tsv) -> один блок-таблица."""
    import csv
    rows = []
    for encoding in ("utf-8-sig", "cp1251"):
        try:
            with open(path, encoding=encoding, newline="") as fh:
                rows = [
                    [_clean(c)[:_MAX_CELL] for c in row]
                    for row in csv.reader(fh, delimiter=delimiter)
                ]
            break
        except (OSError, UnicodeDecodeError):
            continue
    rows = [r for r in rows if any(r)][:MAX_DOC_TABLE_ROWS]
    if not rows:
        return None
    return [dict(t="table", rows=rows)]


def _writer_text_deck(path: Path) -> dict | None:
    """Документ -> текстовый deck через textutil (macOS) и python-docx.

    .doc/.rtf/.odt сначала конвертируются в .docx; .docx читается как есть.
    Заголовок начинает новый слайд, абзацы — буллеты, таблицы — строки
    «ячейка | ячейка». None — textutil/python-docx недоступны."""
    try:
        import tempfile
        with tempfile.TemporaryDirectory() as td:
            src = Path(path)
            work = src
            if src.suffix.lower() != ".docx":
                work = _textutil_to_docx(src, Path(td))
            if work is None:
                return None
            return _docx_text_deck(work, Path(path).name)
    except OSError:
        return None


def _docx_text_deck(path: Path, title: str) -> dict | None:
    """Разбор .docx в deck: заголовки и абзацы по порядку, таблицы строками."""
    try:
        from docx import Document
        from docx.oxml.ns import qn
        from docx.table import Table
        from docx.text.paragraph import Paragraph
    except ImportError:
        return None
    try:
        doc = Document(str(path))
    except Exception:
        return None
    slides = []
    cur_title, cur_bullets = "", []

    def flush():
        nonlocal cur_title, cur_bullets
        if cur_bullets:
            slides.append(dict(title=cur_title or None,
                               bullets=cur_bullets[:MAX_DECK_BULLETS]))
            cur_title, cur_bullets = "", []

    for child in doc.element.body.iterchildren():
        if child.tag == qn("w:p"):
            para = Paragraph(child, doc)
            text = _clean(para.text)
            if not text:
                continue
            style = (para.style.name or "") if para.style is not None else ""
            is_heading = style.lower().startswith("heading")
            if is_heading or len(cur_bullets) >= _BULLETS_PER_SLIDE:
                flush()
            if is_heading:
                cur_title = text[:120]
            else:
                cur_bullets.append(text[:200])
        elif child.tag == qn("w:tbl"):
            rows = Table(child, doc)
            for row in rows.rows:
                cells = [_clean(c.text) for c in row.cells]
                if any(cells):
                    if len(cur_bullets) >= _BULLETS_PER_SLIDE:
                        flush()
                    cur_bullets.append(" | ".join(cells)[:200])
        if len(slides) >= MAX_DECK_SLIDES:
            break
    flush()
    if not slides:
        return None
    # Титульный слайд не задаёт заголовок документа, если первый слайд —
    # обычный текст: заголовок deck = имя файла.
    return dict(title=title, slides=slides[:MAX_DECK_SLIDES])
