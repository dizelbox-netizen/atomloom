"""Read-only alerts for queue plans audited against actual minute history."""
from collections import Counter, defaultdict
import csv
from hashlib import sha256
from pathlib import Path
import re
import sqlite3
from contextlib import closing


def read_assessment(filename):
    """An ordinal can be reused. A label and a run number cannot establish identity."""
    result = {}
    with Path(filename).open(encoding="utf-8", newline="") as source:
        for row in csv.DictReader(source):
            ordinal = int(row["ordinal"])
            pin = row["planSHA256"]
            if ordinal in result or ordinal < 0 or not re.fullmatch(r"RV5-[0-9]{3}", row["job"]):
                raise ValueError("Проверьте номера и названия заданий в сводке")
            if pin and not re.fullmatch("[a-f0-9]{64}", pin):
                raise ValueError("Некорректная контрольная сумма плана")
            stock = book = 0
            if pin:
                stock, book = int(row["oldStockLast"]), int(row["oldBookBlocked"])
                if not (0 <= stock <= 15 * 328 and 0 <= book <= 328):
                    raise ValueError("Число пропусков за пределами периода проверки")
            result[ordinal] = (row["job"], pin, bool(stock or book))
    if not result:
        raise ValueError("Сводка проверки истории пуста")
    return result


def assess_current(db_path, filename, batch):
    """Match only unchanged, bound attempts. Never infer a result for an unstarted plan."""
    known = read_assessment(filename)
    db_path = Path(db_path).resolve()
    folder = db_path.parent / "backtest-protocols/queue"
    counts, risk, ids = Counter(), Counter(), defaultdict(list)
    with closing(sqlite3.connect(db_path.as_uri() + "?mode=ro", uri=True, timeout=8)) as db:
        db.execute("BEGIN")
        rows = db.execute("""
            SELECT i.ordinal,i.title,i.state,i.idea,a.id
            FROM item i LEFT JOIN recheck_attempt a USING(batch_id,idea)
            WHERE i.batch_id=? AND i.title LIKE 'RV5-%' ORDER BY i.ordinal
        """, (batch,))
        for ordinal, title, state, idea, attempt in rows:
            record = known.get(ordinal)
            if not record or title.split(".")[0] != record[0]:
                counts["notAssessed"] += 1
                continue
            if not record[1]:
                counts["noPlanAtAssessment"] += 1
                continue
            if not attempt or not attempt.startswith("refresh:"):
                counts["unverified"] += 1
                continue
            key = sha256("\0".join((batch, idea, attempt)).encode()).hexdigest()
            plan = folder / (key + ".json")
            try:
                matches = (not plan.is_symlink() and plan.is_file() and
                           sha256(plan.read_bytes()).hexdigest() == record[1])
            except OSError:
                matches = False
            if not matches:
                counts["unverified"] += 1
                continue
            counts["matched"] += 1
            if record[2] and state in ("running", "queued", "partial"):
                risk[state] += 1
                ids[state].append(ordinal)
    return dict(scope="RV5", counts=dict(counts), possibleWarmupGaps=dict(risk),
                ordinals=dict(ids), activeWarning=bool(risk["running"] or risk["queued"]))
