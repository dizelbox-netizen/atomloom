"""Freeze only sandbox strategy assignments and sizing for an offline comparison."""
import argparse
import json
import re
from datetime import datetime, timezone
from pathlib import Path
from urllib.request import build_opener, HTTPRedirectHandler, ProxyHandler

from catalog import CARDS, ID, current_cards
from search import offline, pack, save, sha


class LocalOnly(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise ValueError("refusing redirected dashboard read")


def read(path):
    client = build_opener(ProxyHandler({}), LocalOnly())
    with client.open("http://127.0.0.1:18080/api/" + path, timeout=45) as response:
        return json.load(response)


def policy(settings):
    if (settings["formulaTiming"] is not True or settings["manual"] is not False
            or settings["proactive"] is not True):
        raise ValueError("expected automatic Laboratory execution")
    return account_limits(settings)


def account_limits(settings):
    t = settings["trading"]
    if (settings["environment"] != "SANDBOX" or settings["uncappedEntries"] is not True or t["short"] is not False
            or any(type(t[k]) is not int for k in ("maxLongPositions", "maxEntriesDay", "maxEntryAttemptsDay",
                                                   "minEntryIntervalSeconds"))
            or t["maxLongPositions"] != 1 or t["maxEntriesDay"] != 0 or t["maxEntryAttemptsDay"] != 0
            or t["maxPosShare"] != .05 or t["maxOrderShare"] != .05 or t["minPositionRub"] != 1000
            or t["minEntryIntervalSeconds"] != 120 or not 0 < t["maxDailyLoss"] < 1):
        raise ValueError("unsupported sandbox risk settings, no approximation allowed")
    wanted = ("maxLongPositions", "maxDailyLoss", "maxEntriesDay", "maxEntryAttemptsDay", "maxPosShare",
              "maxOrderShare", "minEntryIntervalSeconds", "minPositionRub", "short", "perTradeRisk")
    return dict(environment="SANDBOX", uncappedEntries=True, maxOrderShare=t["maxOrderShare"],
                trading={k: t[k] for k in wanted}, longCapacity=dict(limit=1))


def assignments(response):
    if response.get("canExecute") is not True or not response["strategies"]:
        raise ValueError("no executable Laboratory roster")
    seen = set()
    result = []
    for item in response["strategies"]:
        n, idea, version = item["strategyID"], item["idea"], item["version"]
        modes = item["modes"]
        if (item["enabled"] is not True or item["canExecute"] is not True or not ID.fullmatch(idea)
                or not re.fullmatch("[0-9a-f]{64}", version) or type(n) is not int or n <= 0 or n in seen or not modes
                or any(not re.fullmatch("[A-Z0-9]{1,16}", s) or mode not in ("long", "long_short")
                       for s, mode in modes.items())):
            raise ValueError("incomplete or ambiguous live roster")
        seen.add(n)
        result.append(dict(number=n, idea=idea, version=version, modes=modes))
    return sorted(result, key=lambda row: row["number"])


def release_hash():
    release = read("execution/status")
    if (release.get("environment") != "SANDBOX" or release["readOnly"] is not True
            or not re.fullmatch("[a-f0-9]{64}", release["sourceSHA256"])):
        raise ValueError("unverified dashboard release")
    return release["sourceSHA256"]


def capture(out):
    account = policy(read("settings"))
    release = release_hash()
    selected = assignments(read("research/strategy-ideas?action=enabled"))
    current = current_cards()
    rules = []
    for row in selected:
        idea = row["idea"]
        raw = (CARDS / (idea + ".json")).read_bytes()
        card = json.loads(raw)
        if current.get(idea, (None,))[0] != row["number"] or card["id"] != idea:
            raise ValueError("strategy removed or superseded")
        keys = ("entryFormula", "exitFormula", "universeFormula", "atomRegistrySHA256", "formulaSources")
        rules.append(dict(row, cardSHA256=sha(raw), rules={k: card[k] for k in keys if k in card}))
    compiled = offline("formula", stdin=b"".join(pack(dict(op="compile", rules=r["rules"]))+b"\n" for r in rules))
    outputs = compiled.splitlines()
    if len(outputs) != len(rules):
        raise ValueError("incomplete roster compilation")
    for r, raw in zip(rules, outputs):
        result = json.loads(raw)["result"]
        if r["version"] != result["strategyVersionSHA256"] or not set(r["modes"]) <= set(result["symbols"]):
            raise ValueError("roster version or symbols differ")
    if (policy(read("settings")) != account or assignments(read("research/strategy-ideas?action=enabled")) != selected
            or release_hash() != release):
        raise ValueError("roster, policy or build changed during capture")
    selection = dict(account, strategies=rules, tickers=sorted({s for row in selected for s in row["modes"]}))
    save(out, dict(asOf=datetime.now(timezone.utc).isoformat(), release=release, selection=selection,
                   sha256=sha(pack(selection)), executionAuthorized=False, validatedOOS=False))
    print(len(rules), len(selection["tickers"]), sum(len(r["modes"]) for r in rules), account["trading"]["maxDailyLoss"])


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("out", type=Path)
    capture(parser.parse_args().out)
