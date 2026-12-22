"""Validate a real native fixture's detached pending packet, never submit a decision."""
import json
from pathlib import Path
import subprocess
import sys

MODE = "synthetic_pending_demo"
EXPECT = {
    "mode": MODE, "status": "action_required", "run_id": "pending-fixture",
    "revision": 3, "step": "mark", "action": "fixture.mark_fixture@1.0.0",
    "request_id": "c9d8f09d78bac5ab6b2138ba30a9b8909d296490c9d5172671084f1441bf0bcc",
    "plan_sha256": "34b1542fdec5335b3afc5e7d2516e08bd44149f79deb9b0d81e0ea6bb32e4ecb",
}


def unique(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate response field")
        result[key] = value
    return result


def reject_number(_):
    raise ValueError("unexpected number")


def decode(raw):
    if not 0 < len(raw) <= 1024:
        raise ValueError("response size")
    return json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                      parse_float=reject_number, parse_constant=reject_number)


def pending(raw):
    packet = decode(raw)
    if type(packet) is not dict or packet != EXPECT or type(packet["revision"]) is not int:
        raise ValueError("unexpected fixture metadata")


def verify(binary):
    def call(*args, supplied=None):
        opts = {"stdin": subprocess.DEVNULL} if supplied is None else {"input": supplied}
        return subprocess.run([binary, *args], capture_output=True, timeout=5, check=False, **opts)

    denied = call()
    assert denied.returncode == 0 and denied.stderr == b"" and decode(denied.stdout) == {
        "mode": MODE, "status": "denied", "code": "policy_denied",
    }
    visible = call("show-pending")
    assert visible.returncode == 0 and visible.stderr == b""
    pending(visible.stdout)
    # Neither a claimed identity nor a grant can change the fixed request.
    for override in (b'{"status":"approved","owner":"not-authority"}', b"garbage"):
        reused = call("show-pending", supplied=override)
        assert (reused.returncode, reused.stdout, reused.stderr) == (0, visible.stdout, b"")
    for args in (("approve",), ("resume",), ("show-pending", "--request-id", EXPECT["request_id"])):
        invalid = call(*args)
        assert invalid.returncode == 1 and invalid.stdout == b"" and decode(invalid.stderr) == {
            "code": "invalid_input",
        }
    for invalid_packet in (dict(EXPECT, revision=3.0), dict(EXPECT, revision=4),
                           dict(EXPECT, arguments={"label": "not detached"}), dict(EXPECT, request_id="unknown")):
        try:
            pending(json.dumps(invalid_packet).encode())
        except ValueError:
            continue
        raise AssertionError("closed Python decoder accepted an invalid packet")


if __name__ == "__main__":
    verify(Path(sys.argv[1]).resolve(strict=True))
    print("Synthetic decision preview: default deny and exact native action_required packet; no submission or effect.")
