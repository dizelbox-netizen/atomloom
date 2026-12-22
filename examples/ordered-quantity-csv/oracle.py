"""Independent Python CSV (strict) and scan oracle for the two saved files."""
import csv
import io
import json
import re
from pathlib import Path
import sys


def decode(text):
    reader = csv.reader(io.StringIO(text, newline=""), strict=True)
    assert next(reader, None) == ["id", "key", "quantity"]
    rows, ids = [], set()
    for r in reader:
        assert len(r) == 3 and len(rows) < 128
        id, key, n = r
        assert all(0 < len(s.encode("utf-8")) <= 128 for s in (id, key)) and id not in ids
        assert re.fullmatch(r"[1-9][0-9]*", n) and int(n) <= 9223372036854775807
        ids.add(id)
        rows.append(dict(id=id, key=key, quantity=int(n)))
    return rows


def oracle(value):
    assert set(value) == {"supply_csv", "requests_csv"}
    supply, requests = (decode(value[x]) for x in ("supply_csv", "requests_csv"))
    result = []
    for d in requests:
        for s in supply:
            if s["key"] != d["key"] or s["quantity"] == 0 or d["quantity"] == 0:
                continue
            n = min(s["quantity"], d["quantity"])
            result.append(dict(key=d["key"], demand_id=d["id"], supply_id=s["id"], quantity=n))
            s["quantity"] -= n
            d["quantity"] -= n
    return dict(matches=result, supply_remaining=[s for s in supply if s["quantity"]],
                requests_remaining=[d for d in requests if d["quantity"]])


if __name__ == "__main__":
    result = oracle(json.loads(Path(sys.argv[1]).read_bytes()))
    if len(sys.argv) == 3:
        assert result == json.loads(Path(sys.argv[2]).read_bytes())
    else:
        print(json.dumps(result, ensure_ascii=False, indent=2))
