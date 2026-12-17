"""Resumable, offline development search. Never imports or enables broker strategies."""
import argparse
import concurrent.futures
import fcntl
import hashlib
from functools import lru_cache
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time

from session import command, SAFE_ENV, simulate

ROOT = Path(__file__).resolve().parents[2]
STATE = ROOT / "research/lab-work/formula-search"
SEED = ROOT / "research/2026-12-15-long-stock-over-8/shared-account-5pct/selection.json"
CAL = ROOT / "research/2026-12-12-breakout-two-periods"
DIVIDENDS = "335a05bfbfdd33b5c598a7f83042029e818504d3115e8d0daacc55efb3171da1"
PERIODS = ("early", "late")


def pack(x):
    return json.dumps(x, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode()


def sha(data):
    return hashlib.sha256(data).hexdigest()


def save(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=path.parent, delete=False) as stream:
        stream.write(pack(value))
        stream.flush()
        os.fsync(stream.fileno())
    os.replace(stream.name, path)


@lru_cache(maxsize=32)
def _file_digest(path, identity):
    digest = sha(path.read_bytes())
    if _identity(path) != identity:
        raise ValueError("simulator changed during hashing")
    return digest


def _identity(path):
    st = path.stat()
    return (st.st_dev, st.st_ino, st.st_size, st.st_mtime_ns, st.st_ctime_ns)


def file_digest(path):
    return _file_digest(path, _identity(path))


def offline(program, *args, stdin=None):
    proc = subprocess.run(command(program, *args), cwd=ROOT, input=stdin, capture_output=True, timeout=240, env=SAFE_ENV)
    if proc.returncode:
        raise RuntimeError(proc.stderr.decode(errors="replace")[-800:])
    return proc.stdout


def variants(parents, symbols):
    """Small, predeclared neighbourhoods. No access to replay outcomes."""
    next_number = 900000000
    for n, original, choices in [(121, 12, (9, 15)), (103, 24, (18, 30)), (85, 25, (20, 30)),
                                 (135, 24, (18, 30)), (68, 34, (21, 42))]:
        src = parents[n]
        for amount in choices:
            rules = src["rules"].copy()
            for key in ("entryFormula", "exitFormula"):
                before = " < 25" if n == 85 else f", {original})"
                after = f" < {amount}" if n == 85 else f", {amount})"
                rules[key] = rules[key].replace(before, after)
            if rules == src["rules"]:
                raise ValueError(f"unchanged variation of {n}")
            next_number += 1
            yield dict(number=next_number, rules=rules, modes=src["modes"], parent=n,
                       parentVersion=src["version"], title=f"Вариант №{n} · {original} → {amount}")
    for window in (12, 24):
        next_number += 1
        rules = dict(parents[103]["rules"], universeFormula="bars(30, " + ", ".join(map(json.dumps, symbols)) + ")",
                     entryFormula=(f"bars.close > lag(high(bars.high, {window}), 1) and "
                                   "bars.volume > lag(sma(bars.volume, 20), 1) * 1.5 and "
                                   "lag(std(bars.close, 8), 1) < lag(std(bars.close, 32), 1) * 0.6"),
                     exitFormula=("bars.close < lag(low(bars.low, 6), 1) or position.age_seconds >= 28800 "
                                  "or position.net_return < -0.015"))
        yield dict(number=next_number, rules=rules, modes=dict.fromkeys(symbols, "long"),
                   title=f"Пробой после сжатия на повышенном объёме M30 · {window}")


def plan(seed):
    if seed["environment"] != "SANDBOX" or seed["maxOrderShare"] != .05 or seed["trading"]["short"]:
        raise ValueError("unexpected study settings")
    parents = {s["number"]: s for s in seed["strategies"]}
    symbols = sorted({t for row in parents.values() for t in row["modes"]})
    rows = list(parents.values()) + list(variants(parents, symbols))
    requests = b"".join(pack(dict(op="compile", rules=row["rules"])) + b"\n" for row in rows)
    compiled = offline("formula", stdin=requests).splitlines()
    if len(rows) != len(compiled):
        raise ValueError("incomplete compilation")
    cases = {}
    for row, output in zip(rows, compiled):
        result = json.loads(output)
        if "result" not in result:
            raise ValueError((row["number"], result))
        version = result["result"]["strategyVersionSHA256"]
        if row.get("version", version) != version:
            raise ValueError(f"unexpected formula revision {row['number']}")
        for symbol, mode in sorted(row["modes"].items()):
            if mode != "long" or symbol not in result["result"]["symbols"]:
                raise ValueError(f"unexpected routing for {symbol}")
            key = f"{version}-{symbol}"
            case = cases.setdefault(key, {"rule": dict(row, version=version, modes={symbol: mode}), "ids": []})
            case["ids"].append(row["number"])
    return dict(seed, tickers=symbols, strategies=[]), cases


def pins():
    files = [STATE / "bin/replay", STATE / "bin/formula", ROOT / "research/2026-12-14-intraday-shared-account/structure-coverage.json",
             ROOT / "research/2026-12-13-extended-window-daily/results-with-moex.jsonl"]
    for period in PERIODS:
        files.extend([CAL / f"{period}-130.json", CAL / f"inputs-{period}.json"])
    return {str(path.relative_to(ROOT)): sha(path.read_bytes()) for path in files}


def replay_budget(selection):
    settings = selection["trading"]
    loss, seconds = settings["maxDailyLoss"], settings["minEntryIntervalSeconds"]
    if (type(loss) not in (float, int) or not 0 < loss < 1 or
            type(seconds) is not int or not 0 <= seconds <= 3600):
        raise ValueError("invalid frozen risk budget")
    return {"DailyLossFraction": loss, "AttemptSeconds": seconds}


def validate(data, selection, period, *, short_session=False, calendar=None):
    if (data["ExecutionAuthorized"] is not False or data["ValidatedOOS"] is not False or data["Excluded"]
            or data["SelectionSHA256"] != sha(pack(selection)) or data["Tickers"] != selection["tickers"]
            or data["Pairs"] != sum(len(s["modes"]) for s in selection["strategies"])
            or data["Strategies"] != len(selection["strategies"]) or [r["Delay"] for r in data["Runs"]] != [2, 5]):
        raise ValueError("mismatched development receipt")
    policy = data["Policy"]
    expected = dict(CapitalRub=1000000, CommissionBP=5, HalfSpreadBP=4, SlipBP=3, MaxEntries=0,
                    SessionFrom=600, EntryFrom=605, EntryUntil=1112, SessionUntil=1120, VolumeShare=.05,
                    dividendArchiveSHA256=DIVIDENDS, carryPositions=True, markResidual=True,
                    rankEntries=True, uncappedEntries=True, entryLimits=dict(capitalShare=.05, minimumRub=1000))
    if short_session:
        if selection.get("studyShortSession") is not True:
            raise ValueError("missing explicit session binding")
        expected.update(EntryUntil=860, SessionUntil=868)
    if any(policy.get(k) != v for k, v in expected.items()) or policy.get("allowShort"):
        raise ValueError("wrong capital or archive")
    if calendar is None:
        calendar = json.loads((CAL / f"{period}-130.json").read_bytes())
    warmup = selection.get("extendedWarmup", len(calendar["warmupDays"]))
    extra = warmup - len(calendar["warmupDays"])
    if extra < 0 or extra >= len(calendar["days"]) or policy["historySessions"] != warmup:
        raise ValueError("invalid warmup")
    days = calendar["days"][extra:]
    for run in data["Runs"]:
        if (run["Period"], run["From"], run["Through"], run["Sessions"], run["Warmup"]) != (period, days[0], days[-1], len(days), warmup):
            raise ValueError("incomplete calendar")
        if run["ReplayBudget"] != replay_budget(selection):
            raise ValueError("different risk budget")


def replay_engine(selection, engines):
    binaries = engines if engines is not None else STATE / "bin"
    program = "replay-extra" if "extraCoverage" in selection else (
        "replay-long" if "extendedWarmup" in selection else "replay")
    engine = file_digest(binaries/program) if engines is not None or program != "replay" else None
    if program == "replay-extra" and (selection["extraEngine"] != engine or
            selection["extraCoverage"] != file_digest(STATE/"extra.json")):
        raise ValueError("supplementary replay has changed")
    if program == "replay-long" and selection["warmupEngine"] != engine:
        raise ValueError("extended replay has changed")
    return binaries / program, engine


def checked_receipt(path, selection, period, engine):
    if not path.is_file() or path.is_symlink():
        return None
    try:
        record = json.loads(path.read_bytes())
        data = record["data"]
        if record["sha256"] != sha(pack(data)) or record.get("engineSHA256") != engine:
            return None
        validate(data, selection, period)
        return record
    except (ValueError, TypeError, KeyError, AttributeError, IndexError):
        return None


def replay(directory, selection, period, engines=None):
    program, engine = replay_engine(selection, engines)
    key = sha(pack(selection))
    path = directory / f"{key}.{period}.json"
    receipt = checked_receipt(path, selection, period, engine if engines is not None else None)
    if receipt is not None:
        return receipt["data"]
    src = directory / f"{key}.selection.json"
    save(src, selection)
    data = simulate(src, period, DIVIDENDS, str(program.resolve()))
    validate(data, selection, period)
    record = dict(sha256=sha(pack(data)), data=data)
    if engines is not None:
        record["engineSHA256"] = engine
    save(path, record)
    return data


def run_case(folder, account, row):
    selection = dict(account, strategies=[row["rule"]], **row.get("warmup", {}))
    return [replay(folder, selection, period) for period in PERIODS]


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--workers", type=int, choices=(1, 2, 3, 4), default=2)
    args = parser.parse_args()
    os.nice(10)
    lock = (STATE / "worker.lock").open("a")
    try:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except BlockingIOError:
        return
    account, cases = plan(json.loads(SEED.read_bytes()))
    scope = dict(schema=1, inputs=pins(), dividends=DIVIDENDS, periods=PERIODS, account=account,
                 delays=[2, 5], dailyLoss=.001, attemptSeconds=120, validatedOOS=False, executionAuthorized=False)
    folder = STATE / sha(pack(scope))
    manifest = dict(scope=scope, cases=cases)
    key = sha(pack(manifest))
    save(folder / f"{key}.plan.json", manifest)
    status = dict(plan=key, scope=folder.name, started=time.time(), total=len(cases), done=0, errors={}, state="running")
    save(STATE / "progress.json", status)
    print(json.dumps(status), flush=True)
    with concurrent.futures.ThreadPoolExecutor(max_workers=args.workers) as pool:
        tasks = {pool.submit(run_case, folder, account, row): k for k, row in cases.items()}
        for task in concurrent.futures.as_completed(tasks):
            try:
                task.result()
                status["done"] += 1
            except Exception as exc:
                status["errors"][tasks[task]] = str(exc)
                print(str(exc), file=sys.stderr, flush=True)
            status["updated"] = time.time()
            save(STATE / "progress.json", status)
    status["state"] = "incomplete" if status["errors"] else "complete"
    save(STATE / "progress.json", status)
    print(json.dumps(status), flush=True)
    return bool(status["errors"])


if __name__ == "__main__":
    sys.exit(main())
