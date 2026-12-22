"""Stage the account reconciliation UI on top of the verified r805 readiness build."""
from pathlib import Path
import argparse
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_readiness import ROOT, digest, identity, stage as readiness, verify

# Verify the original assets and require the new stylesheet to be absent.
BASE = {
    "webui/assets/performance_pairs.css": None,
    "webui/analytics.html": "6dc488f6ce59f0c6fd51540df41c802d28a760834f8a58124000c24447cb2568",
    "webui/assets/performance.js": "9a029a7b1025a3f521c5d4d144795643c6bcdfb58e9a434b21751c3dbde2a0a1",
}


def stage(work):
    source = readiness(work)
    for name, expected in BASE.items():
        target, current = source / name, ROOT / name
        verify(not target.exists() if expected is None else digest(target.read_bytes()) == expected,
               "Изменилась базовая версия аналитики")
        verify(not current.is_symlink() and current.resolve() == current, "Проверьте путь к файлу аналитики")
        target.write_bytes(current.read_bytes())
    subprocess.run(["node", "--check", "webui/assets/performance.js"], cwd=source, check=True)
    return identity(source)


if __name__ == "__main__":
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("work", type=Path)
    print(stage(cli.parse_args().work))
