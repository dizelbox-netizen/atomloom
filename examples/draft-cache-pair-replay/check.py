"""Opt-in comparison of one freshly generated pinned cache draft."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
SOURCE_SHA = "167c9d48845addafc595068ba32d946a2dc69f3c6a8578c22cec13f2ac327c4c"
SOURCE_PLAN = "ef19a5d2a1455a5bbe10d240803b3a073af5c151c5817da496c5ba02966e6d87"
DRAFT_SHA = "a2c72903a8c2c1f90f3ebc3e416297a9b8bdcea734793b472a855c4b0dfffd6f"
DRAFT_PLAN = "786308b562a31a686043fefc16988418743428b737d9177bc119d36f71a72140"


def sha(data):
    return hashlib.sha256(data).hexdigest()


def call(cli, *args):
    result = subprocess.run([cli, *args], check=True, capture_output=True, timeout=20)
    assert not result.stderr
    return json.loads(result.stdout)


def verify(cli, examples):
    source = examples/"draft-cache-pair/flow.loom.json"
    baseline = source.read_bytes()
    assert sha(baseline) == SOURCE_SHA
    receipt = call(cli, "draft-cache-pair", "--profile", "v1", "--source", source, SOURCE_SHA,
                   "--plan", SOURCE_PLAN, "--first", "accepted", "--second", "audit")
    draft = receipt["formula"].encode("utf-8")
    assert receipt["source_sha256"] == SOURCE_SHA and receipt["source_plan_sha256"] == SOURCE_PLAN
    assert receipt["status"] == "review_only" and receipt["draft_plan_sha256"] == DRAFT_PLAN
    assert receipt["draft_sha256"] == sha(draft) == DRAFT_SHA

    def side(plan):
        return {"status": "draft", "plan_hash": plan, "static_steps": 4, "correct": 3, "wrong": 0, "failed": 2}

    comparison = {"status": "draft_comparison", "cases": 5, "incumbent": side(SOURCE_PLAN),
                  "candidate": side(DRAFT_PLAN), "output_disagreements": 0, "execution_disagreements": 0,
                  "regressions": 0, "improvements": 0}

    with TemporaryDirectory(prefix="atomloom-generated-cache-replay-") as temp:
        candidate = Path(temp)/"draft.json"
        candidate.write_bytes(draft)
        files = (HERE/"contract.json", source, candidate, HERE/"cases.json")
        measured = call(cli, "compare-drafts", "--measure", *files)
        detailed = call(cli, "compare-drafts", "--details", *files)
        assert candidate.read_bytes() == draft

    def counters(calls, hits):
        return {"step_budget_used": 12, "native_calls": calls, "cache_hits": hits, "output_byte_budget_used": 1002}

    assert measured == {"comparison": comparison, "paired_successes": 3,
                        "incumbent_counters": counters(12, 0), "candidate_counters": counters(9, 3)}
    assert detailed == {"comparison": comparison, "differences": [
        {"case_index": i, "incumbent": "failed", "candidate": "failed", "incumbent_code": "invalid_input",
         "candidate_code": "invalid_input"} for i in (3, 4)
    ]}
    assert source.read_bytes() == baseline
    print("Generated cache replay: 3 exact paired results, 2 matching refusals; on successful pairs 12→9 native calls and 0→3 hits.")


if __name__ == "__main__":
    binary = Path(sys.argv[1]).resolve(strict=True)
    source_examples = Path(sys.argv[2]).resolve(strict=True) if len(sys.argv) == 3 else HERE.parent
    verify(binary, source_examples)
