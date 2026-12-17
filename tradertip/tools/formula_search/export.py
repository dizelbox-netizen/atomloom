"""Local Russian CSV of all historical candidates, including missing comparisons."""
import csv
import io
import json
from decimal import Decimal

from search import STATE


def export_catalog(catalog):
    def clock(minute):
        return "%02d:%02d" % divmod(minute, 60) if minute is not None else ""

    out = io.StringIO()
    writer = csv.writer(out, delimiter=";")
    writer.writerow(["№", "Версия", "Стратегия", "Акция", "С", "По", "Закрыто", "Капитал, ₽",
                     "Чистый итог при двойных расходах, ₽", "Доходность за период, %", "Сравнение периодов",
                     "Хеш формулы", "Хеш квитанции", "С оценкой остатка", "Лимит заявки теста, ₽",
                     "Начало входов МСК", "Конец входов МСК", "Входов за сессию в тесте"])
    for row in catalog["rows"]:
        source = row["source"]
        title = row["title"].replace("\r", " ").replace("\n", " ")
        if title.lstrip().startswith(("=", "+", "-", "@")):
            title = "'" + title
        writer.writerow([row["number"], row["revision"], title, next(iter(row["modes"])),
                         source["start"], source["end"], source["closed"], source["capitalRub"],
                         source["netRub"].replace(".", ","), f'{Decimal(source["pct"]):.6f}'.replace(".", ","),
                         "Есть закреплённые данные" if row["covered"] else "Нет полной описи для обоих периодов",
                         row["version"], source["sha256"],
                         ("Да" if source["marked"] else "Нет") if "marked" in source else "",
                         source.get("orderRub"), clock(source.get("entryFrom")), clock(source.get("entryUntil")),
                         source.get("maxEntries")])
    return out.getvalue()


def publish_csv(path, body):
    tmp = path.with_suffix(".csv.tmp")
    tmp.write_text(body, encoding="utf-8-sig")
    tmp.replace(path)


if __name__ == "__main__":
    publish_csv(STATE / "catalog.csv", export_catalog(json.loads((STATE / "catalog.json").read_bytes())))
