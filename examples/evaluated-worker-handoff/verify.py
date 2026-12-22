"""Synthetic local acceptance proof, not a policy gate on the Worker queue."""

from hashlib import sha256
import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
APPROVED_JOB = "approved-b"
REJECTED_JOB = "rejected-a"
NATIVE_REVIEW_PIN = "5969bb8c93ba3779e111c41fda46cb5513fa57b5523d236755c77dfd716c5639"


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def main():
    require(len(sys.argv) == 2, "Usage: python3 verify.py /path/to/local/atomloom")
    cli = Path(sys.argv[1]).resolve(strict=True)

    def request(*args, error=None):
        cmd = subprocess.run([cli, *args], capture_output=True, timeout=20)
        if error is not None:
            require(
                cmd.returncode == 1 and not cmd.stdout and json.loads(cmd.stderr)["code"] == error,
                f"{args[0]} did not report the expected {error} rejection",
            )
            return None
        require(cmd.returncode == 0 and not cmd.stderr, f"{args[0]} failed")
        return json.loads(cmd.stdout)

    with tempfile.TemporaryDirectory(prefix="atomloom-handoff-") as tmp:
        scratch = Path(tmp)
        store = scratch / "queue"

        def snapshot(name, source):
            path = scratch / name
            path.write_bytes(source.read_bytes())
            return path

        goal = snapshot("goal.json", ROOT / "goal.json")
        oracle = snapshot("oracle.json", ROOT / "oracle.json")
        a = snapshot("a.json", ROOT / "candidate-a.json")
        b = snapshot("b.json", ROOT.parent / "new-open-items" / "flow.loom.json")
        job = snapshot("job.json", ROOT / "job.json")
        reviewed = json.loads((ROOT / "synthetic-approval.json").read_bytes())
        native_review = snapshot("native-review.json", ROOT / "native-review.json")
        run_fixture = json.loads(job.read_bytes())
        inputs = scratch / "input.json"
        inputs.write_text(json.dumps(run_fixture["input"]), encoding="utf-8")

        def consider(candidate, independent_cases, signoff):
            # Deliberately separate two roles. The evaluator gets draft + oracle,
            # not authority; the synthetic operator approves exact local bytes.
            if signoff is None:
                return "approval-required"
            expected_signoff = {
                "schema": 1, "kind": "synthetic-fixture-approval", "job": APPROVED_JOB,
                "goal_sha256": sha256(goal.read_bytes()).hexdigest(),
                "oracle_sha256": sha256(independent_cases.read_bytes()).hexdigest(),
                "candidate_sha256": sha256(candidate.read_bytes()).hexdigest(),
                "job_fixture_sha256": sha256(job.read_bytes()).hexdigest(),
            }
            if signoff != expected_signoff:
                return "approval-mismatch"
            checked = request("check-draft", goal, candidate, independent_cases)
            validate = request("validate", candidate, "--input", inputs)
            plan = checked.get("plan_hash", "")
            require(
                checked == {"status": "draft", "plan_hash": plan, "cases": 3}
                and re.fullmatch(r"[0-9a-f]{64}", plan)
                and validate == {"valid": True, "inputs_checked": True, "hash": plan},
                "evaluation and exact runtime plan did not agree",
            )
            payload = scratch / "approved-job.json"
            payload.write_text(json.dumps({
                "schema": 1, "id": APPROVED_JOB, "max_attempts": 2,
                "formula": json.loads(candidate.read_bytes()), "inputs": run_fixture["input"],
            }, sort_keys=True, separators=(",", ":")) + "\n", encoding="utf-8")
            argv = ("verify-local-handoff", goal, candidate, independent_cases, payload,
                    "--review", native_review, "--sha256")
            request(*argv, "0" * 64, error="conflict")
            unreviewed = scratch / "different-job.json"
            unreviewed.write_bytes(payload.read_bytes() + b"\n")
            request(*argv[:4], unreviewed, *argv[5:], NATIVE_REVIEW_PIN, error="conflict")
            report = request(*argv, NATIVE_REVIEW_PIN)
            require(report == {"status": "review_checked", "plan_sha256": plan,
                               "review_sha256": NATIVE_REVIEW_PIN, "case_count": 3},
                    "native verifier did not confirm the same exact job and review")
            require(not store.exists(), "native verification opened or created a Worker queue")
            # The fixture is the explicit operator. Verification did not submit anything.
            receipt = request("queue-submit", "--dir", store, "--job", payload)
            require(receipt == {"job": APPROVED_JOB, "attempt": 0, "status": "queued"},
                    "the approved plan did not create exactly one queued job")
            return "queued"

        require(request("validate", a, "--input", inputs)["valid"], "candidate A was not compile-valid")
        request("check-draft", goal, a, oracle, error="invalid_input")
        # Keep a separate aggregate reason for A: the known-good formula
        # succeeds on a case where A is semantically wrong.
        rejection = scratch / "rejection.json"
        request("record-regression", goal, b, a, oracle, "--out", rejection)
        report = json.loads(rejection.read_bytes())
        require(report["disposition"] == "regression_observed"
                and report["comparison"]["regressions"] == 1
                and report["comparison"]["candidate"]["failed"] == 0,
                "A did not produce the expected semantic regression")

        require(consider(a, oracle, reviewed) == "approval-mismatch", "A inherited approval for B")
        require(consider(b, oracle, None) == "approval-required", "evaluation bypassed sign-off")
        changed_oracle = scratch / "changed-oracle.json"
        changed_oracle.write_bytes(oracle.read_bytes() + b"\n")
        require(consider(b, changed_oracle, reviewed) == "approval-mismatch",
                "a different oracle inherited approval")
        changed_candidate = scratch / "changed-candidate.json"
        changed_candidate.write_bytes(b.read_bytes() + b"\n")
        require(consider(changed_candidate, oracle, reviewed) == "approval-mismatch",
                "different candidate bytes inherited approval")
        require(not store.exists(), "a rejected or unsigned handoff created a queue")
        request("queue-result", "--dir", store, "--job", REJECTED_JOB, error="source_unavailable")
        require(not store.exists(), "a failed result read created a queue")

        require(consider(b, oracle, reviewed) == "queued", "B was not handed off")
        request("queue-result", "--dir", store, "--job", APPROVED_JOB, error="temporary")
        request("queue-result", "--dir", store, "--job", REJECTED_JOB, error="source_unavailable")
        execution = request("queue-run", "--dir", store, "--node", "local-a", "--limit", "1")
        require(execution == {
            "processed": 1,
            "receipts": [{"job": APPROVED_JOB, "attempt": 1, "status": "succeeded"}],
        }, "Worker did not commit exactly B on the first attempt")
        result = request("queue-result", "--dir", store, "--job", APPROVED_JOB)
        require(result == {"job": APPROVED_JOB, "status": "succeeded", "result": run_fixture["expected"]},
                "Worker returned a different result")
        revisions = [row["source_revision"] for row in result["result"]["items"]]
        require(all(type(rev) is int for rev in revisions)
                and revisions == [9223372036854775807, 9007199254740993], "exact revisions were lost")
        state = (store / "state.json").read_bytes()
        require(request("queue-run", "--dir", store, "--node", "local-b", "--limit", "1")
                == {"processed": 0, "receipts": []}, "empty restart executed work again")
        require(request("queue-result", "--dir", store, "--job", APPROVED_JOB) == result,
                "reopened result was not stable")
        status = request("queue-status", "--dir", store)
        require(status["retained"] == 1 and status["counts"]["succeeded"] == 1,
                "queue retained anything besides B's committed result")
        request("queue-result", "--dir", store, "--job", REJECTED_JOB, error="source_unavailable")
        require((store / "state.json").read_bytes() == state, "reopen/result reads changed queue state")

    print("Lab → Worker: A rejected, native review verified exact B and denied drift; B committed once.")


if __name__ == "__main__":
    main()
