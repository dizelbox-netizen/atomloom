"""A two-meaning controlled-language profile, not a general model."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent


def call(*args, body=None, reject=None):
    p = subprocess.run([cli, *args], input=body, capture_output=True, timeout=16)
    if reject is not None:
        assert p.returncode == 1 and not p.stdout, p
        assert json.loads(p.stderr)["code"] == reject, p.stderr
        return None
    assert p.returncode == 0 and not p.stderr, p.stderr
    return json.loads(p.stdout)


verb = "review-availability-intent"
source = fixture / "input.json"
profiles = (
    ("Show usable windows and count them.", "Покажи доступные интервалы и посчитай их.",
     "usable", "available_minus_blocked", "20b8132d7c1e032b4be7aa927a9f16f466875956e4e13f5c1e421098433abcc2"),
    ("Show conflicting windows and count them.", "Покажи конфликтующие интервалы и посчитай их.",
     "conflicting", "overlap", "5a72317b6c94c8e5db5c5c8c62c51d9dab4a1cfdda4443461995739b05296d4d"),
)

with tempfile.TemporaryDirectory(prefix="atomloom-intent-") as tmp:
    root = Path(tmp)
    for en, ru, label, relation, pin in profiles:
        review = call(verb, body=en.encode())
        assert review == call(verb, body=(ru + "\r\n").encode())
        assert set(review) == {"status", "intent", "semantics", "plan_sha256", "canonical"}
        assert review["status"] == "review_candidate"
        assert review["intent"] == {"schema": 1, "relation": relation, "count": True}
        assert review["plan_sha256"] == pin and label not in [p.name for p in root.iterdir()]
        formula = root / label
        formula.write_text(review["canonical"], encoding="utf-8")
        assert call("validate", formula)["hash"] == pin
        # Explicit, separate execution only after checking the expected plan.
        actual = call("run", formula, "--input", source)
        expected = json.loads((fixture / f"{label}-expected.json").read_bytes())
        assert actual == expected

    brief = call(verb, body=b"Show usable windows.\n")
    assert brief["intent"] == {"schema": 1, "relation": "available_minus_blocked", "count": False}
    formula = json.loads(brief["canonical"])
    assert set(formula["outputs"]) == {"windows"} and len(formula["steps"]) == 1

    for sentence in (b"show the windows", b"Show usable windows and count them and book them.",
                     b"Show usable windows.\nShow conflicting windows.\n", b"Show usable windows.\n\n"):
        assert call(verb, body=sentence) == {"status": "needs_clarification"}
    call(verb, body=b"x" * 257, reject="limit")
    call(verb, body=b"\xff", reject="invalid_input")

print("Controlled availability: RU/EN same plans, two distinct meanings and optional count, exact manual replay; unknown or extra action abstained.")
