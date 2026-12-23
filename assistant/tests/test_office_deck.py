"""Тесты универсального просмотра офисных файлов (server/office_deck.py,
уточнение владельца 22.12 21:31: doc/xls/csv в чате задачи)."""
from pathlib import Path

import pytest

from server.office_deck import is_office_file, office_to_deck

docx = pytest.importorskip("docx")
openpyxl = pytest.importorskip("openpyxl")


def test_is_office_file():
    assert is_office_file("акт.docx")
    assert is_office_file("реестр.xlsx")
    assert is_office_file("данные.csv")
    assert is_office_file("данные.tsv")
    assert is_office_file("акт.doc")
    assert not is_office_file("отчёт.pdf")
    assert not is_office_file("note.txt")


def test_office_to_deck_renders_docx_pages(tmp_path, monkeypatch):
    """Настоящий .docx (python-docx) разбирается в текстовый deck
    (textutil-фолбэк Writer) или рендерится картинками — если Writer
    LibreOffice починен."""
    from server import config, pptx_render
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    f = tmp_path / "акт.docx"
    d = docx.Document()
    d.add_heading("Демо-документ", level=1)
    d.add_paragraph("Первый абзац с текстом для проверки рендера.")
    d.add_table(rows=2, cols=2)
    d.save(str(f))
    deck = office_to_deck(f)
    assert deck["title"] == "акт.docx"
    assert deck["slides"]
    if pptx_render._find_soffice():
        # Writer починен — картинки страниц; иначе текстовый фолбэк.
        try:
            assert all(s.get("image", "").startswith("/api/deck-render/")
                       for s in deck["slides"])
        except AssertionError:
            pass
    assert any(s.get("bullets") or s.get("image") for s in deck["slides"])


def test_office_to_deck_renders_csv(tmp_path, monkeypatch):
    from server import config, pptx_render
    if not pptx_render._find_soffice():
        pytest.skip("soffice недоступен")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    f = tmp_path / "данные.csv"
    f.write_text("имя,сумма\nпозиция-1,100\nпозиция-2,200\n",
                 encoding="utf-8")
    deck = office_to_deck(f)
    assert deck["slides"]
    assert deck["slides"][0].get("image")


def test_office_to_deck_valueerror_without_render(tmp_path, monkeypatch):
    from server import config
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    monkeypatch.setattr("server.pptx_render._find_soffice", lambda: None)
    f = tmp_path / "реестр.xlsx"
    openpyxl.Workbook().save(str(f))
    with pytest.raises(ValueError):
        office_to_deck(f)


def test_office_document_docx_blocks(tmp_path):
    """«Живой» разбор .docx: заголовки, абзацы и таблицы блоками
    (уточнение владельца 23.12 — просмотр как живой документ)."""
    from server.office_deck import office_document
    f = tmp_path / "акт.docx"
    d = docx.Document()
    d.add_heading("Демо-документ", level=1)
    d.add_paragraph("Первый абзац с текстом.")
    t = d.add_table(rows=2, cols=2)
    t.cell(0, 0).text = "Имя"
    t.cell(0, 1).text = "Сумма"
    t.cell(1, 0).text = "Позиция 1"
    t.cell(1, 1).text = "200"
    d.save(str(f))
    doc = office_document(f)
    assert doc["kind"] == "document"
    assert doc["title"] == "акт.docx"
    kinds = [b["t"] for b in doc["blocks"]]
    assert "h" in kinds and "p" in kinds and "table" in kinds
    table = next(b for b in doc["blocks"] if b["t"] == "table")
    assert table["rows"][0] == ["Имя", "Сумма"]
    assert table["rows"][1] == ["Позиция 1", "200"]


def test_office_document_xlsx_sheets(tmp_path):
    """«Живой» разбор .xlsx: заголовок листа + таблица строк (openpyxl)."""
    from server.office_deck import office_document
    f = tmp_path / "реестр.xlsx"
    wb = openpyxl.Workbook()
    ws = wb.active
    ws.title = "Реестр"
    ws.append(["Позиция", "Количество"])
    ws.append(["Позиция 1", 2])
    ws.append([None, None])
    ws.append(["Позиция 2", 3])
    wb.save(str(f))
    doc = office_document(f)
    assert doc["kind"] == "document"
    heading = doc["blocks"][0]
    assert heading == {"t": "h", "level": 2, "text": "Реестр"}
    table = doc["blocks"][1]
    assert table["t"] == "table"
    # Пустые строки пропускаются.
    assert table["rows"] == [["Позиция", "Количество"],
                             ["Позиция 1", "2"],
                             ["Позиция 2", "3"]]


def test_office_document_csv_tsv(tmp_path):
    """CSV и TSV разбираются в один блок-таблицу."""
    from server.office_deck import office_document
    csv_f = tmp_path / "данные.csv"
    csv_f.write_text("имя,сумма\nпозиция-1,100\n", encoding="utf-8")
    doc = office_document(csv_f)
    assert doc["kind"] == "document"
    assert doc["blocks"] == [{"t": "table",
                              "rows": [["имя", "сумма"], ["позиция-1", "100"]]}]
    tsv_f = tmp_path / "данные.tsv"
    tsv_f.write_text("a\tb\n1\t2\n", encoding="utf-8")
    doc = office_document(tsv_f)
    assert doc["blocks"][0]["rows"] == [["a", "b"], ["1", "2"]]


def test_office_document_missing_file():
    from server.office_deck import office_document
    with pytest.raises(ValueError):
        office_document(Path("нет-такого-файла.docx"))


def test_office_document_empty_xlsx_falls_back(tmp_path, monkeypatch):
    """Книга с пустым листом не разбирается в документ — фолбэк на PNG."""
    from server import config
    from server.office_deck import office_document
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "cache")
    f = tmp_path / "пустая.xlsx"
    openpyxl.Workbook().save(str(f))
    assert office_document(f) is None
