"""Resolve a lost loop claim response without another write or an HTTP round trip."""
from datetime import datetime, timezone
import json
from pathlib import Path
import re
import sys
import time


def recover(path, agent, pid, started):
    try:
        owner = json.loads(path.read_text())
        if (not isinstance(owner, dict) or owner.get("agent") != agent
                or owner.get("loop_pid") != pid or owner.get("worker_pid")
                or not re.fullmatch(r"[a-f0-9]{12}", str(owner.get("run_id", "")))):
            return None
        start = datetime.fromisoformat(owner["started"]).replace(tzinfo=timezone.utc).timestamp()
        until = datetime.fromisoformat(owner["lease_until"]).replace(tzinfo=timezone.utc).timestamp()
        if started <= start <= started + 10 and until > time.time():
            return owner["run_id"]
    except (OSError, ValueError, KeyError, TypeError, OverflowError):
        pass
    return None


if __name__ == "__main__":
    task_id, slot, loop_pid, sent = sys.argv[1:]
    if not re.fullmatch(r"[a-zA-Z0-9_-]+", task_id):
        sys.exit(1)
    path = Path("state/leases") / task_id / "owner.json"
    for attempt in range(11):
        run_id = recover(path, slot, int(loop_pid), int(sent))
        if run_id:
            print(run_id)
            break
        if attempt < 10:
            time.sleep(0.2)
