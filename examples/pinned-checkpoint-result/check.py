#!/usr/bin/env python3
"""Exercise exact checkpoint reads using only synthetic, disposable state."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

CLI = Path(sys.argv[1]).resolve(strict=True)


def run(*args, failure=None):
    p = subprocess.run([CLI, *args], capture_output=True, timeout=5)
    if failure:
        assert p.returncode != 0 and not p.stdout and json.loads(p.stderr)["code"] == failure
        return None
    assert p.returncode == 0 and not p.stderr, p.stderr
    return json.loads(p.stdout)


with tempfile.TemporaryDirectory(prefix="pinned-checkpoint-result-") as work:
    root = Path(work)
    src, inp = root/"flow.loom", root/"inputs.json"
    src.write_text("loom 1; formula exact; input n:int64; let value=integer.add@1.0.0(left=$inputs.n,right=0);"
                   " output value=$steps.value;")
    pin = run("contract-text", src)["plan_hash"]
    missing = root/"never-create"
    base = ["--id", "proof"]

    def pinned(store, revision, expected=pin, failure=None):
        return run("checkpoint-result-pinned", "--store", store, *base, "--expect-plan",
                   expected, "--expect-revision", str(revision), failure=failure)

    pinned(missing, 1, failure="source_unavailable")
    assert not missing.exists()
    corrupt=root/"corrupt"
    corrupt.mkdir(mode=0o700)
    broken=corrupt/"state.json"
    broken.write_bytes(b'{"synthetic_malformed":')
    broken.chmod(0o600)
    stamp=broken.stat().st_mtime_ns
    pinned(corrupt,1,failure="conflict")
    assert broken.stat().st_mtime_ns==stamp and broken.read_bytes()==b'{"synthetic_malformed":'

    for i, n in enumerate((-9223372036854775808, 9223372036854775807)):
        store=root/f"store-{i}"
        current=["--store",store,*base]
        configured=[*current,"--expect-plan",pin]
        inp.write_text(json.dumps({"n":n}))
        r=run("checkpoint-start",src,*configured,"--input",inp,"--steps","4","--bytes","1024",
              "--retries","1","--timeout-ms","1000")
        assert r["revision"] == 1 and r["done"] is False
        state=store/"state.json"
        names=lambda:sorted(p.name for p in store.iterdir())
        before=(state.read_bytes(),state.stat().st_mtime_ns,names())
        pinned(store,1,failure="source_unavailable")
        pinned(store,2,failure="conflict")
        assert before==(state.read_bytes(),state.stat().st_mtime_ns,names())
        step=run("checkpoint-advance",src,*configured,"--revision","1")
        assert step["revision"] == 2
        expected={"id":"proof","plan_sha256":pin,"revision":2,"completed":1,"total":1,"done":True}
        assert run("checkpoint-status",*current)==expected
        before=(state.read_bytes(),state.stat().st_mtime_ns,names())
        assert pinned(store,2)==dict(expected,result={"value":n})
        assert run("checkpoint-result",*current)=={"value":n}
        pinned(store,1,failure="conflict")
        pinned(store,2,expected="0"*64,failure="conflict")
        assert before==(state.read_bytes(),state.stat().st_mtime_ns,names())
    # This synthetic demonstration deliberately has two different outputs
    # under the same ID, exact plan, and final revision in different stores.
    assert pinned(root/"store-0",2)["result"] != pinned(root/"store-1",2)["result"]
print("Pinned checkpoint result: exact signed boundaries; same ID/plan/revision does not distinguish stores; no read-side writes.")
