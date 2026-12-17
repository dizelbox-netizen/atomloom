"""Compile offline entry variants. No changes to the Laboratory catalog or trade settings."""
import json
import re

from search import offline, pack

SMA_STATE = re.compile(r"sma\(bars\.close,\s*([1-9]\d*)\)\s*>\s*sma\(bars\.close,\s*([1-9]\d*)\)")
SIGNED = re.compile(r"signal\((.+)\)", re.S)
# This exact exit uses only the sign, so the negative branch must survive
# outside the entry window, including on a held, long position.
SIGN_EXIT = re.compile(r"position\.side\*signal\.score < 0\.0 or position\.age_seconds >= [1-9]\d*")

SMA_TRIALS = (
    (2, True, False, "часы из протокола"),
    (3, False, True, "пересечение SMA"),
    (4, True, True, "пересечение SMA в часы из протокола"),
)


def sma_proposals(catalog, rejected=None):
    """Only current long-only catalog pairs with a single, unambiguous entry clock."""
    families = {}
    for row in catalog["rows"]:
        if not row.get("covered") or row.get("archived"):
            continue
        rules = row["rules"]
        match = SMA_STATE.fullmatch(rules["entryFormula"].strip())
        if not match or int(match[1]) >= int(match[2]) or "signal." in rules["exitFormula"]:
            continue
        families.setdefault(row["number"], []).append(row)
    for n, rows in families.items():
        base = rows[0]
        try:
            if type(n) is not int or not 1 <= n < 100000:
                raise ValueError("unsupported parent number")
            modes = {}
            for row in rows:
                if (row["version"] != base["version"] or row["rules"] != base["rules"]
                        or row.get("idea") != base.get("idea")):
                    raise ValueError("different parent revisions")
                if len(row["modes"]) != 1 or list(row["modes"].values()) != ["long"] or modes.keys() & row["modes"].keys():
                    raise ValueError("ambiguous assignment")
                modes.update(row["modes"])
                src = row.get("source", {})
                start, end = src.get("entryFrom"), src.get("entryUntil")
                entry_clock(start, end)
                if (start, end) != (base["source"]["entryFrom"], base["source"]["entryUntil"]):
                    raise ValueError("inconsistent protocol clocks")
            # Build all three before emitting any. Daily formulas cannot use this clock.
            group = [dict(number=960000000 + i*100000 + n, parent=n, parentVersion=base["version"],
                          modes=dict(modes), title=f"№{n} · {name}",
                          rules=variant(base, start, end, timed=timed, cross=cross))
                     for i, timed, cross, name in SMA_TRIALS]
        except ValueError as error:
            if rejected is not None:
                rejected.append(dict(number=n, tickers=sorted({t for r in rows for t in r["modes"]}),
                                     reason="sma: " + str(error)))
            continue
        yield from group


def entry_clock(start, end):
    if not all(type(v) is int for v in (start,end)) or not 0 <= start <= end < 1440:
        raise ValueError("invalid Moscow entry window")
    h1,m1 = divmod(start,60)
    h2,m2 = divmod(end,60)
    if start == end:
        return f"(clock.hour_msk == {h1} and clock.minute_msk == {m1})"
    return (f"((clock.hour_msk > {h1} or (clock.hour_msk == {h1} and clock.minute_msk >= {m1})) and "
            f"(clock.hour_msk < {h2} or (clock.hour_msk == {h2} and clock.minute_msk <= {m2})))")


def variant(base, start, end, *, timed, cross):
    rule = base["rules"]
    entry = rule["entryFormula"].strip()
    leave = rule["exitFormula"]
    if not base["modes"] or any(v != "long" for v in base["modes"].values()):
        raise ValueError("only long assignments are supported")
    if re.match(r"^bars\(\s*1440\s*,",rule["universeFormula"]):
        # The D1 clock is supplied by the publication calendar at exactly
        # 10:05 Moscow time. D1 expressions have no intraday clock source.
        if not timed or cross or (start,end)!=(605,605):
            raise ValueError("unsupported daily publication time")
        return dict(rule)
    if cross:
        terms = SMA_STATE.fullmatch(entry)
        if not terms or int(terms[1]) >= int(terms[2]) or "signal." in leave:
            raise ValueError("expected a standalone fast-over-slow SMA condition")
        entry = f"cross_up(sma(bars.close, {terms[1]}), sma(bars.close, {terms[2]}))"
    if timed:
        clock = entry_clock(start,end)
        signed = SIGNED.fullmatch(entry)
        if "signal." in leave and (not signed or not SIGN_EXIT.fullmatch(leave.strip())):
            raise ValueError("exit uses an unsupported entry score")
        if signed:
            score = signed[1]
            outside = f"min(({score}), 0)" if "signal." in leave else "0"
            entry = f"signal(when({clock}, {score}, {outside}))"
        else:
            # The evaluator eagerly evaluates both operands of "and". Only
            # "when" can avoid evaluating historical windows before admission.
            entry = f"when({clock}, when(({entry}), 1, 0), 0) > 0"
    if not cross and not timed:
        raise ValueError("unchanged proposal")
    return dict(rule, entryFormula=entry)


def build_variants(selection, protocols, *, timed, cross, offset):
    if type(offset) is not int or not 0 < offset < 1_000_000_000:
        raise ValueError("missing experiment namespace")
    keys = [(s["number"],t) for s in selection["strategies"] for t in s["modes"]]
    if not keys or len(set(keys)) != len(keys) or set(keys) - set(protocols):
        raise ValueError("missing or duplicate protocol binding")
    proposals = []
    for src in selection["strategies"]:
        bounds = set()
        for t in src["modes"]:
            ref = protocols[src["number"],t]
            if (ref["version"],ref["ticker"],ref["number"]) != (src["version"],t,src["number"]):
                raise ValueError("trial version mismatch")
            bounds.add((ref["entryFrom"],ref["entryUntil"]))
        if len(bounds) != 1:
            raise ValueError("different entry hours require separate formulas")
        start,end = bounds.pop()
        rules = variant(src,start,end,timed=timed,cross=cross)
        proposals.append(dict(parent=src["number"],parentVersion=src["version"],number=offset+src["number"],
                              modes=dict(src["modes"]),rules=rules))
    if len({p["number"] for p in proposals}) != len(proposals) or set(p["number"] for p in proposals) & {k[0] for k in keys}:
        raise ValueError("duplicate experimental strategy number")
    # Verify each original with the same compiler as its proposal.
    batch = selection["strategies"] + proposals
    messages = b"".join(pack(dict(op="compile",rules=r["rules"]))+b"\n" for r in batch)
    replies = offline("formula",stdin=messages).splitlines()
    if len(replies) != len(batch):
        raise ValueError("partial compilation")
    for i,(r,line) in enumerate(zip(batch,replies)):
        decoded=json.loads(line)
        if "result" not in decoded:
            raise ValueError((r["number"],decoded.get("error","compilation failed")))
        compiled=decoded["result"]
        if not set(r["modes"]).issubset(compiled["symbols"]):
            raise ValueError("assignment outside compiled universe")
        version=compiled["strategyVersionSHA256"]
        if i<len(proposals):
            if version!=r["version"]:
                raise ValueError("parent revision changed")
        else:
            if version==r["parentVersion"]:
                if compiled["minutes"]!=1440 or r["rules"]!=batch[i-len(proposals)]["rules"]:
                    raise ValueError("identical version after editing entry")
                r["unchangedDaily"]=True
            r["version"]=version
    return dict(selection,strategies=proposals)
