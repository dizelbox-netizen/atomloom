"""Границы служебных разделов в Markdown-файле задачи."""
import re
from typing import NamedTuple


class Section(NamedTuple):
    heading: str
    start: int
    content: int
    end: int


# Полные заголовки и ограждения кода. Смещения относятся к исходному тексту:
# удаление/вставка заметок не переформатирует пример кода или описание.
_MARKERS = re.compile(
    r"^(?:(?P<heading>#{1,2}[ \t]+[^\n]*)|"
    r"(?P<indent> {0,3})(?P<fence>`{3,}|~{3,})(?P<info>[^\n]*))(?:\n|$)", re.M,
)
TRACE_PREFIXES = ("🔧", "💭", "📚", "✔ ", "▶ ", "⏱ ", "✖ ")


def _note_section(text: str, section: Section) -> Section:
    """Хвост лога после заметок не входит в заменяемые данные переписки."""
    offset = section.content
    fence = ""
    for line in text[section.content:section.end].splitlines(keepends=True):
        marker = re.match(r"^(`{3,}|~{3,})([^\r\n]*)", line)
        if marker:
            if not fence:
                fence = marker[1]
            elif marker[1].startswith(fence) and not marker[2].strip():
                fence = ""
        elif not fence and line.startswith(TRACE_PREFIXES):
            return section._replace(end=offset)
        offset += len(line)
    return section


def _embedded_id(prefix: str) -> str | None:
    headers = list(re.finditer(r"(?:^|\n)---\r?\n(.*?)\n---[ \t]*(?:\r?\n|$)", prefix, re.S))
    if not headers or prefix[headers[-1].end():].strip():
        return None
    match = re.search(r"(?m)^id:[ \t]*([^\r\n]+)", headers[-1][1])
    return match[1].strip().strip('"') if match else None


def _notes_blocks(text: str, task_id: str, canonical: bool):
    blocks = list(sections(text))
    journal = False
    source = False
    source_id = None
    previous = None
    for index, section in enumerate(blocks):
        if section.heading == "## Журнал":
            journal = True
        elif journal and section.heading == "## Что нужно сделать":
            prefix = text[previous.content:section.start] if previous else ""
            embedded = _embedded_id(prefix)
            if embedded is not None or not previous or previous.heading != "## Что нужно сделать":
                source_id = embedded
            source = True
        if section.heading == "## Уточнения":
            accepted = not journal
            if journal and not canonical:
                if not source:
                    accepted = True
                elif source_id:
                    accepted = bool(task_id and source_id == task_id)
                elif index == len(blocks) - 1:
                    # T583: после вывода исходника сервер дописал отдельную
                    # последнюю секцию с датированными сообщениями.
                    content = text[section.content:section.end]
                    accepted = not content.strip() or bool(re.match(
                        r"\s*- \d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}:", content))
            if accepted:
                yield _note_section(text, section)
        previous = section


def sections(text: str):
    previous = None
    fence = ""
    for match in _MARKERS.finditer(text):
        marker = match["fence"]
        if marker:
            # В сохранённой заметке отступ означает продолжение сообщения.
            if previous and previous[0] == "## Уточнения" and match["indent"]:
                continue
            if not fence:
                fence = marker
            elif marker.startswith(fence) and not match["info"].strip():
                fence = ""
        elif not fence:
            if previous:
                yield Section(*previous, match.start())
            heading = match["heading"].rstrip()
            # В старых карточках первая строка лога склеена с заголовком.
            journal = re.match(r"^## Журнал(?=---|- )", heading)
            if journal:
                previous = ("## Журнал", match.start(), match.start() + journal.end())
            else:
                previous = (heading, match.start(), match.end())
    if previous:
        yield Section(*previous, len(text))


def task_blocks(text: str, heading: str, *, task_id: str = "", canonical: bool = False):
    """Старый формат допускал заметки после журнала. Внутри журнала
    встречаются и целые копии других карточек в выводе инструментов."""
    if heading == "## Уточнения":
        yield from _notes_blocks(text, task_id, canonical)
        return
    found = False
    journal = False
    for section in sections(text):
        if section.heading == "## Журнал":
            if found:
                return
            journal = True
        if journal and section.heading == "## Что нужно сделать":
            return
        if section.heading == heading:
            yield section
            found = True
            if journal:
                return


def excluding(text: str, heading: str, *, trim: bool = True) -> str:
    if heading not in text:
        return text
    pieces = []
    after = 0
    for section in task_blocks(text, heading):
        pieces.append(text[after:section.start])
        after = section.end
    if not pieces:
        return text
    pieces.append(text[after:])
    result = "".join(pieces)
    return result.rstrip("\r\n") if trim else result


def insert_before(text: str, block: str, headings: set[str]) -> str:
    position = next((s.start for s in sections(text) if s.heading in headings), len(text))
    return text[:position].rstrip("\r\n") + "\n" + block + "\n" + text[position:]
