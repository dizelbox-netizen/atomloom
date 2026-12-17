"""Small local supervised models. Train on reviewed observations, never on plans."""
from __future__ import annotations

import hashlib
import json
import math
import statistics
from datetime import datetime, timezone
from urllib.parse import urlsplit

from server import config, goal_search, opportunity_finder, store

VERSION = 1
MIN_ROWS = 100
TARGETS = {
    "opportunity": "Переход к следующей проверке",
    "hypothesis": "Подтверждение гипотезы",
    "profit": "Чистая прибыль за месяц, ₽",
    "loss": "Вероятность убытка за месяц",
    "agent": "Приёмка работы с первого ревью",
    "duration": "Время работы исполнителя, мин",
    "sequence": "Результативность следующего метода",
    "stall": "Риск шага без новых сведений",
    "source": "Достоверность источника при сверке",
    "stress": "TraderTip · плюс при удвоенных издержках и задержке",
}
METHODS = ("discovery", *opportunity_finder.KINDS)
AGENTS = ("codex", "claude", "opencode")


def _sigmoid(value):
    return 1 / (1 + math.exp(-max(-30., min(value, 30.))))


def _dot(weights, x):
    return sum(a * b for a, b in zip(weights, x, strict=True))


def fit(name, observations):
    """Each observation is (known_at, features available before decision, outcome)."""
    numeric = name in ("profit", "duration")
    rows = sorted(observations, key=lambda r: r[0])[-5000:]
    n = len(rows)
    meta = dict(name=TARGETS[name], samples=n, minimum=MIN_ROWS, state="waiting",
                metric="MAE" if numeric else "Brier", schema=VERSION)
    if n < MIN_ROWS:
        return meta
    split = n * 4 // 5
    while split and rows[split-1][0] == rows[split][0]:
        split -= 1
    train, control = rows[:split], rows[split:]
    meta.update(validation=len(control), train=split, cutoff=control[0][0])
    if split < MIN_ROWS // 2 or len({row[2] for row in train}) < 2 or (
            not numeric and len({row[2] for row in control}) < 2):
        return dict(meta, state="diversity")
    targets = [y for _, _, y in train]
    base = statistics.median(targets) if numeric else statistics.mean(targets)
    scale = max(1., statistics.median(abs(y - base) for y in targets)) if numeric else 1.
    weights = [0.] * len(train[0][1])
    if not numeric:
        weights[0] = math.log(base / (1 - base))
    # Full-batch updates make training reproducible and independent of row order.
    for epoch in range(65):
        grad = [0.] * len(weights)
        for _, x, y in train:
            value = _dot(weights, x)
            error = (max(-1., min(1., (y - base) / scale - value)) if numeric
                     else y - _sigmoid(value))
            for i, v in enumerate(x):
                grad[i] += v * error
        rate = .25 / (1 + epoch / 35)
        weights = [w + rate * (g / split - .002 * w) for w, g in zip(weights, grad)]
    model = dict(meta, state="active", weights=weights, offset=base if numeric else 0.,
                 scale=scale, numeric=numeric)

    def loss(f):
        return statistics.mean(abs(y - f(x)) ** (1 if numeric else 2) for _, x, y in control)
    model.update(baseline=loss(lambda x: base), loss=loss(lambda x: predict(model, x)))
    if model["loss"] >= .98 * model["baseline"]:
        model["state"] = "quarantined"
    return model


def predict(model, features):
    if not model or model.get("state") != "active" or model.get("schema") != VERSION:
        return None
    try:
        value = _dot(model["weights"], features)
        value = model["offset"] + model["scale"] * value if model["numeric"] else _sigmoid(value)
        return value if math.isfinite(value) else None
    except (KeyError, TypeError, ValueError, OverflowError):
        return None


def source_features(ref):
    kind, _, location = ref.partition(":")
    if kind in ("http", "https"):
        try:
            location = urlsplit(ref).hostname or ""
        except ValueError:
            location = ""
    else:
        location = location.split("/", 1)[0].split(":", 1)[0]
    # Only a bucket goes into the feature vector. Never persist links or text in weights.
    bucket = hashlib.sha256(location.casefold().encode()).digest()[0] % 16
    return [1., float(kind in ("http", "https")), float(kind == "metrics"),
            float(kind == "file"), *(float(i == bucket) for i in range(16))]


def _sequence(previous, method):
    return [1., *(float(previous == m) for m in METHODS), *(float(method == m) for m in METHODS),
            float(previous == method)]


def _stall(previous, method, empty):
    return [*_sequence(previous, method), min(empty, 3) / 3]


def research_data(records):
    data = {k: [] for k in TARGETS if k not in ("agent", "duration", "stress")}
    statements, checks = {}, {}
    previous, empty = "", 0
    for row in records:
        if not row.get("review_task_id") or not row.get("verified_by"):
            continue
        at, method = row["at"], row["method"]
        item = row.get("candidate")
        if item:
            x = opportunity_finder._features(item)
            if row["verdict"] in ("supported", "rejected"):
                data["hypothesis"].append((at, x, int(row["verdict"] == "supported")))
            if type(row.get("advance")) is bool:
                data["opportunity"].append((at, x, int(row["advance"])))
            m = row.get("candidate_economics")
            if m and m["basis"] == "actual":
                key = (goal_search._key(item["title"]), m["month"])
                statements[key] = (at, x, m["net"])
        for check in row.get("source_checks", []):
            checks[check["source"], check["ref"]] = (
                at, source_features(check["source"]), int(check["confirmed"]))
        progress = row.get("progress_kind")
        if progress:
            flat = progress == "flat"
            if previous:
                data["sequence"].append((at, _sequence(previous, method), int(not flat)))
            data["stall"].append((at, _stall(previous, method, empty), int(flat)))
            empty = empty + 1 if flat else 0
        previous = method
    data["source"] = list(checks.values())
    data["profit"] = list(statements.values())
    data["loss"] = [(at, x, int(net < 0)) for at, x, net in statements.values()]
    return data


def task_features(task, agent):
    tags = task.get("tags") or []
    return [1., min(2., math.log1p(len(task.get("text") or "")) / 8),
            float(bool(task.get("skill"))), float("research" in tags),
            float("code" in tags), float(task.get("source") == "goal"),
            *(float(agent == a) for a in AGENTS)]


def task_data():
    from server import cost, results, review
    tasks = {t["id"]: t for t in store.list_tasks(queue_order=False)}
    data = {"agent": [], "duration": []}
    now = datetime.now(timezone.utc)
    for tid, t in tasks.items():
        if (t.get("status") != "done" or t.get("review_of")
                or "chief-area:personal" in (t.get("tags") or [])):
            continue
        phases, attempts = cost.time_breakdown(t.get("history"), t.get("created"), "done", now)
        authors = {review._agent_base(a["agent"]) for a in attempts}
        if len(authors) != 1 or not authors.issubset(AGENTS) or phases["work_s"] <= 0:
            continue
        agent = authors.pop()
        at = attempts[-1]["end"]
        x = task_features(t, agent)
        # An abandoned lease or an open interval is not a measurement of work.
        history = t.get("history") or []
        if (len(attempts) == 1 and isinstance(history, list) and history
                and any(isinstance(h, dict) and h.get("to") in ("done", "review", "beta")
                        and cost._parse_dt(h.get("at")) == cost._parse_dt(at) for h in history)):
            data["duration"].append((at, x, phases["work_s"] / 60))
        count = t.get("auto_review_count")
        if type(count) is not int or count < 1:
            continue
        full = results.read_result_full(tid) or {}
        meta = full.get("meta") or {}
        rt = tasks.get(meta.get("review_task_id"))
        reviewer = review._agent_base(meta.get("verified_by"))
        if (not reviewer or reviewer == agent or review._agent_base(meta.get("saved_by")) != agent
                or not rt or rt.get("status") != "done" or rt.get("review_of") != tid
                or not review._review_matches(rt, full) or meta.get("evidence_problems")
                or not meta.get("version") or meta.get("reviewed_version") != meta["version"]
                or not meta.get("attempt_id") or meta.get("reviewed_attempt_id") != meta["attempt_id"]
                or (full.get("result") or {}).get("outcome") != "verified"):
            continue
        data["agent"].append((meta.get("verified_at") or at, x, int(count == 1)))
    return data


def directory():
    return config.STATE / "models" / "research"


def load(key):
    try:
        doc = json.loads((directory() / (key + ".json")).read_text(encoding="utf-8"))
        if doc.get("schema") == VERSION and isinstance(doc["models"], dict):
            return doc
    except (KeyError, AttributeError, OSError, ValueError, TypeError):
        pass
    return {}


def publish(key, models, **extra):
    doc = dict(schema=VERSION, at=datetime.now(timezone.utc).isoformat(), models=models, **extra)
    doc["revision"] = hashlib.sha256(json.dumps(models, sort_keys=True).encode()).hexdigest()[:16]
    store.atomic_write_text(directory() / (key + ".json"),
                            json.dumps(doc, ensure_ascii=False, allow_nan=False))


def task_bonus(task, agent):
    if ("goal-program" not in (task.get("tags") or []) or task.get("review_of")
            or task.get("runner") in AGENTS):
        return 0.
    models = load("routing").get("models", {})
    x = task_features(task, agent)
    success = predict(models.get("agent"), x)
    minutes = predict(models.get("duration"), x)
    return ((success - .5) * .2 if success is not None else 0.) + (
        .05 / (1 + max(0., minutes) / 30) if minutes is not None else 0.)


def adjustments(models, item, previous, empty):
    """Limit the influence of a prediction. Approval, budgets and evidence stay independent."""
    x = opportunity_finder._features(item)
    values = {}
    for target, features in (
        ("opportunity", x), ("hypothesis", x), ("profit", x), ("loss", x),
        ("sequence", _sequence(previous, item["kind"])),
        ("stall", _stall(previous, item["kind"], empty)),
        ("source", source_features(item["ref"])),
    ):
        v = predict(models.get(target), features)
        if v is not None:
            values[target] = round(v, 4)
    influence = 0.
    for key, value in values.items():
        if key == "profit":
            influence += .1 * math.tanh(value / max(item.get("gain", 0), 1))
        else:
            influence += (.5 - value if key in ("loss", "stall") else value - .5) * .15
    return max(.7, min(1.3, 1 + influence)), values
