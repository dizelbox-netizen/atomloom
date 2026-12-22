"""Install the built-in skill, verified formula and a paused rule in one local profile."""
import argparse
import os
from pathlib import Path
import sys


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manage-host", action="store_true",
                        help="Start a private Go host on subsequent assistant starts")
    args = parser.parse_args()
    os.environ["ASSISTANT_NO_DOTENV"] = "1"
    os.umask(0o077)
    sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
    from server import config, inbox_automation, loom_runtime
    if not config.STATE.is_dir() or config.STATE.is_symlink():
        raise SystemExit("Expected an existing local profile")
    with loom_runtime.local_host():
        result = inbox_automation.install()
        rules = [r for r in result["rules"] if r["skill"] == inbox_automation.SKILL]
        if args.manage_host:
            loom_runtime.opt_in()
        for rule in rules:
            print(f'{rule["skill"]} · rule {rule["rev"]} · enabled={rule["enabled"]}')


if __name__ == "__main__":
    main()
