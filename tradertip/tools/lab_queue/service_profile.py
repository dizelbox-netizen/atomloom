"""Prepare and check a macOS dashboard profile in memory. No launch or account access."""
from copy import deepcopy
from pathlib import Path
import plistlib


def dashboard_profile(raw, cpu_count, release):
    config = plistlib.loads(raw)
    if config.get("Label") != "org.tradertip.watchlist-sandbox":
        raise ValueError("unexpected service")
    args = config.get("ProgramArguments", [])
    if (not args or Path(args[0]).name != "sandboxguard-r1" or args.count("--release") != 1
            or args[args.index("--release")+1:args.index("--release")+2] != [release]
            or sum(Path(s).name == "launcher-" + release + ".py" for s in args) != 1):
        raise ValueError("unexpected launcher or release")
    if config.get("ProcessType") != "Standard" or cpu_count != 12:
        raise ValueError("untested starting profile")
    env = config.get("EnvironmentVariables")
    if not isinstance(env, dict) or "GOMAXPROCS" in env:
        raise ValueError("unexpected concurrency override")
    new = deepcopy(config)
    # The dashboard serves interactive requests and calculates the trials
    # in the same process. Leave half the logical processors for other work.
    new["ProcessType"] = "Interactive"
    new["EnvironmentVariables"]["GOMAXPROCS"] = "6"
    return plistlib.dumps(new)


def verify_profile(prior, candidate):
    original, current = map(plistlib.loads, (prior, candidate))
    if original.get("ProcessType") != "Standard" or current.get("ProcessType") != "Interactive":
        raise ValueError("unexpected service type")
    if current["EnvironmentVariables"].pop("GOMAXPROCS", None) != "6":
        raise ValueError("missing CPU budget")
    current["ProcessType"] = "Standard"
    if current != original:
        raise ValueError("unexpected change outside CPU scheduling")
    return {"processTypeBefore": "Standard", "processTypeAfter": "Interactive",
            "goMaxProcs": 6, "unchangedArguments": True, "otherSettingsUnchanged": True}
