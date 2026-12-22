"""Check only passive synthetic log counts with a Python UTC oracle."""
from collections import Counter
from datetime import datetime, timezone
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"

headers = [
    (134, "2028-02-29T23:58:59Z", "setup", "skipped-time-marker"),
    (134, "2028-02-29T23:59:00Z", "bench", "first-synthetic-marker"),
    (132, "2028-03-01T00:00:00Z", "bench", "benchmark warm-up complete"),
    (134, "2028-03-01T00:00:01Z", "bench", None),
    (134, "2028-03-01T00:00:01Z", "-", ""),
    (132, "2028-03-01T00:00:02Z", "setup", "skipped-later-marker"),
]
synthetic_host = "node.fixture.invalid"
text = "\r\n".join(f"<{pri}>1 {stamp} {synthetic_host} {app} - READY -" +
                   ("" if msg is None else " " + msg)
                   for pri, stamp, app, msg in headers) + "\r\n"


def unix(s):
    return int(datetime.strptime(s, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=timezone.utc).timestamp())


first, last = unix(headers[1][1]), unix(headers[3][1])
counts = Counter((None if app == "-" else app, pri // 8, pri % 8)
                 for pri, time, app, _ in headers if first <= unix(time) <= last)
assert counts == {("bench", 16, 6): 2, ("bench", 16, 4): 1, (None, 16, 6): 1}
proof = {"groups": [{"key": {"app": app, "facility": fac, "severity": sev}, "count": n}
                    for (app, fac, sev), n in counts.items()],
         "parsed": len(headers), "counted": sum(counts.values())}
data = {"text": text, "first_unix_second": first, "last_unix_second": last}

with TemporaryDirectory(prefix="atomloom-syslog-summary-") as work:
    w = Path(work)
    inputs, portable = w / "inputs.json", w / "flow.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
    cmds = ([binary, "run-text", source, "--input", inputs], [binary, "run", portable, "--input", inputs])

    def verify(row, wanted=None):
        inputs.write_text(json.dumps(row), encoding="utf-8")
        got = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in cmds]
        for result in got:
            raw = (result.stdout + result.stderr).decode()
            assert synthetic_host not in raw and all(msg not in raw for _, _, _, msg in headers if msg), raw
            if wanted is None:
                assert result.returncode == 1 and not result.stdout, result
            else:
                assert result.returncode == 0 and not result.stderr, result
                assert json.loads(result.stdout) == wanted, result
        if wanted is not None:
            assert got[0].stdout == got[1].stdout

    verify(data, proof)
    verify(dict(data, text=text.replace("<134>1", "<999>1", 1)))
    verify(dict(data, text=text.replace("READY - ", 'READY [meta k="v"] ', 1)))
    verify(dict(data, text=text.replace("T23:58:59Z", "T23:58:59+00:00", 1)))

print("Passive local log summary: exact inclusive UTC window, facility/severity counts and no host/message disclosure.")
