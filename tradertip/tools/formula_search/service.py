"""Manage only the network-isolated formula search, independently of the trading process."""
import argparse
import json
import re
import os
from pathlib import Path
import plistlib
import subprocess

from search import ROOT, STATE, pack, sha
from engine_order import summary as order_summary
from concentration import summary as concentration_summary
from equal_purchases import portfolio_returns


LABEL = "org.tradertip.formula-search"
DOMAIN = f"gui/{os.getuid()}"
FILE = Path.home() / "Library/LaunchAgents" / (LABEL + ".plist")


def config():
    return dict(Label=LABEL, WorkingDirectory=str(ROOT),
                ProgramArguments=["/usr/bin/python3", "-B", str(Path(__file__).with_name("worker.py").resolve()),
                                  "--workers", "2", "--batch", "96"],
                StartInterval=180, RunAtLoad=True, Nice=10,
                StandardOutPath=str(STATE / "service.log"), StandardErrorPath=str(STATE / "service-errors.log"))


def review_status(home):
    path = home/"latest.json"
    latest = json.loads(path.read_bytes()) if path.is_file() else None
    pointer = home/"review-status.json"
    active = json.loads(pointer.read_bytes()) if pointer.is_file() else None
    reply = dict(progress=active, executionAuthorized=False, validatedOOS=False,
                 comparisonBasis="storedSnapshot", liveDashboardChecked=False)
    if latest is None:
        return reply
    scope = latest["scope"]
    if not re.fullmatch("[0-9a-f]{64}", scope):
        raise ValueError("invalid comparison scope")
    raw = (home/scope/"comparison.json").read_bytes()
    if sha(raw) != latest["sha256"]:
        raise ValueError("comparison changed, retry")
    result = json.loads(raw)
    snap = json.loads((home/"roster.json").read_bytes())
    reply.update(captured=latest["captured"], published=latest["updated"],
                 currentSnapshotMatches=(result["scope"]["roster"] == snap["sha256"] == sha(pack(snap["selection"]))
                                         and result["scope"]["release"] == snap["release"]),
                 lastPublished=result.get("review"))
    reply["concentration"] = concentration_summary(result, scope, reply["currentSnapshotMatches"])
    reply["engineOrder"]=order_summary(home,latest["sha256"],reply["currentSnapshotMatches"])
    reply["closedReturns"] = portfolio_returns(home, result, reply["engineOrder"])
    if active is None:
        reply["progress"] = reply["lastPublished"]
    return reply


def manage(action):
    os.umask(0o077)
    if action=="review-status":
        from expanded_service import summary
        print(json.dumps(dict(review_status(STATE/"comparison"), expanded=summary()), ensure_ascii=False))
        return
    name = DOMAIN + "/" + LABEL
    loaded = subprocess.run(["launchctl", "print", name], capture_output=True).returncode == 0
    if action == "status":
        print("loaded" if loaded else "unloaded")
        if (STATE / "background.json").is_file():
            print((STATE / "background.json").read_text())
        return
    if FILE.is_symlink() or (FILE.exists() and plistlib.loads(FILE.read_bytes()) != config()):
        raise ValueError("unrecognized LaunchAgent, refusing to overwrite")
    if action == "uninstall":
        if not FILE.exists():
            return
        if loaded:
            subprocess.run(["launchctl", "bootout", name], check=True)
        FILE.unlink()
        return
    for program in ("formula", "replay", "requirements", "replay-long"):
        if not os.access(STATE / "bin" / program, os.X_OK):
            raise ValueError("build the research binaries first")
    if not FILE.exists():
        if loaded:
            raise ValueError("another service holds the same name")
        with FILE.open("xb") as stream:
            plistlib.dump(config(), stream)
    if not loaded:
        subprocess.run(["launchctl", "bootstrap", DOMAIN, str(FILE)], check=True)


if __name__ == "__main__":
    cli = argparse.ArgumentParser()
    cli.add_argument("action", choices=["install", "uninstall", "status", "review-status"])
    manage(cli.parse_args().action)
