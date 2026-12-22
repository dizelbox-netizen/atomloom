"""Strict local integer tuning CLI boundary, shared by sync and async SDK."""
from hashlib import sha256

from . import EngineError, _SHA256, _decode_strict_json, _local_path


def _pin(x):
    return isinstance(x, str) and bool(_SHA256.fullmatch(x))


def _shape(x, keys):
    return isinstance(x, dict) and x.keys() == keys


def _count(x, low, high):
    return type(x) is int and low <= x <= high


def tuning_args(request, incumbent, file_pin, plan_pin):
    if not _pin(file_pin) or not _pin(plan_pin):
        raise EngineError("invalid_input")
    return ["tune-int-literal", _local_path(request), _local_path(incumbent),
            "--expect-file", file_pin, "--expect-incumbent", plan_pin, "--receipt"]


def verify_tuning_args(receipt, incumbent, candidate, regression, fresh, receipt_pin):
    if not _pin(receipt_pin):
        raise EngineError("invalid_input")
    return ["verify-int-literal-tuning", *map(_local_path, (receipt, incumbent, candidate, regression, fresh)),
            "--expect-receipt", receipt_pin]


def tuning_report(reply, file_pin, plan_pin):
    bad = EngineError("invalid_engine_response")
    if not isinstance(reply, dict) or not isinstance(reply.get("report"), dict):
        raise bad
    report = reply["report"]
    status = report.get("status")
    if status not in ("review_only", "ambiguous", "no_improvement"):
        raise bad
    selected = status == "review_only"
    keys = {"status", "incumbent_plan", "location", "cases", "trial_count", "trials"}
    envelope = {"report"}
    if selected:
        keys.add("selected")
        envelope.update(("candidate", "receipt", "receipt_sha256"))
    if not _shape(reply, envelope) or not _shape(report, keys) or report["incumbent_plan"] != plan_pin:
        raise bad
    loc, cases, count, trials = (report[k] for k in ("location", "cases", "trial_count", "trials"))
    if (not _shape(loc, {"step", "port"})
            or any(not isinstance(v, str) or not 1 <= len(v) <= 128 for v in loc.values())
            or not _count(cases, 1, 64) or not _count(count, 1, 16)
            or not isinstance(trials, list) or len(trials) != count):
        raise bad
    fields = {"correct", "failed", "regressions", "improvements"}
    for trial in trials:
        if (not _shape(trial, fields | {"value", "plan_hash"})
                or not _count(trial["value"], -(1 << 63), (1 << 63) - 1) or not _pin(trial["plan_hash"])
                or any(not _count(trial[k], 0, cases) for k in fields)
                or trial["correct"] + trial["failed"] > cases
                or trial["improvements"] > trial["correct"] or trial["regressions"] > cases - trial["correct"]):
            raise bad
    values = [t["value"] for t in trials]
    if values != sorted(set(values)):
        raise bad
    eligible = [t for t in trials if t["failed"] == t["regressions"] == 0 and t["improvements"] > 0]
    best = max((t["correct"] for t in eligible), default=-1)
    winners = [t for t in eligible if t["correct"] == best]
    if status != ("review_only" if len(winners) == 1 else "ambiguous" if winners else "no_improvement"):
        raise bad
    if not selected:
        return {"report": report}
    chosen = report["selected"]
    if not _shape(chosen, fields | {"value", "plan_hash"}) or not all(
        type(chosen[k]) is type(winners[0][k]) and chosen[k] == winners[0][k] for k in chosen
    ):
        raise bad
    if not _pin(reply["receipt_sha256"]) or any(not isinstance(reply[k], str) for k in ("candidate", "receipt")):
        raise bad
    try:
        candidate, receipt = (reply[k].encode("utf-8") for k in ("candidate", "receipt"))
        if not 0 < len(candidate) <= 256 << 10 or not 0 < len(receipt) <= 64 << 10:
            raise ValueError
        candidate_doc, receipt_doc = (_decode_strict_json(x) for x in (candidate, receipt))
    except (ValueError, UnicodeError, RecursionError):
        raise bad from None
    receipt_keys = {"schema", "type", "contract", "location", "value", "incumbent_sha256",
                    "incumbent_plan", "candidate_sha256", "candidate_plan", "calibration_inputs"}
    if (not isinstance(candidate_doc, dict) or not _count(candidate_doc.get("schema"), 1, 1)
            or not _shape(receipt_doc, receipt_keys) or not _count(receipt_doc["schema"], 1, 1)
            or receipt_doc["type"] != "int_literal_tuning" or receipt_doc["location"] != loc
            or not _count(receipt_doc["value"], -(1 << 63), (1 << 63) - 1)
            or receipt_doc["value"] != chosen["value"] or receipt_doc["incumbent_sha256"] != file_pin
            or receipt_doc["incumbent_plan"] != plan_pin or receipt_doc["candidate_plan"] != chosen["plan_hash"]
            or receipt_doc["candidate_sha256"] != sha256(candidate).hexdigest()
            or reply["receipt_sha256"] != sha256(receipt).hexdigest()):
        raise bad
    exclusions = receipt_doc["calibration_inputs"]
    contract = receipt_doc["contract"]
    if (not isinstance(exclusions, list) or len(exclusions) != cases or not all(map(_pin, exclusions))
            or exclusions != sorted(set(exclusions))
            or not _shape(contract, {"description", "inputs", "outputs", "allow"})
            or contract["description"] != "literal tuning"
            or not isinstance(contract["inputs"], dict) or not isinstance(contract["outputs"], dict)
            or not isinstance(contract["allow"], list)):
        raise bad
    return {"report": report, "candidate": candidate, "receipt": receipt, "receipt_sha256": reply["receipt_sha256"]}


def verified_tuning_report(reply):
    bad = EngineError("invalid_engine_response")
    if not _shape(reply, {"status", "regression", "fresh"}) or reply["status"] != "draft_split_comparison":
        raise bad
    counters = {"output_disagreements", "execution_disagreements", "regressions", "improvements"}
    for suite in (reply["regression"], reply["fresh"]):
        if (not _shape(suite, counters | {"status", "cases", "incumbent", "candidate"})
                or suite["status"] != "draft_comparison" or not _count(suite["cases"], 1, 64)):
            raise bad
        n = suite["cases"]
        if any(not _count(suite[k], 0, n) for k in counters):
            raise bad
        for side in (suite["incumbent"], suite["candidate"]):
            counts = {"correct", "wrong", "failed"}
            if (not _shape(side, counts | {"status", "plan_hash", "static_steps"})
                    or side["status"] != "draft" or not _pin(side["plan_hash"])
                    or not _count(side["static_steps"], 0, 256)
                    or any(not _count(side[k], 0, n) for k in counts)
                    or sum(side[k] for k in counts) != n):
                raise bad
    known, fresh = reply["regression"], reply["fresh"]
    if known["cases"] + fresh["cases"] > 64 or any(
        known[side]["plan_hash"] != fresh[side]["plan_hash"] for side in ("incumbent", "candidate")
    ):
        raise bad
    return reply
