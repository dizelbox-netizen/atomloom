"""Select public pure signatures for a single, bounded formula proposal."""
from __future__ import annotations

import json
import re
from collections import defaultdict

from server import policy
from server.loom_client import LoomError


PROPOSAL_SYSTEM = (
    "Верни только JSON с document версии 1, вымышленными входами sample и результатом expected. "
    "Используй только перечисленные атомы и операторы. В control.op укажи оператор, "
    "в control.cases — имена атомов с версией. Не выполняй действий."
)
_LIMIT = 8192
_ID = re.compile(r"[A-Za-z][A-Za-z0-9_-]{0,63}")
_VERSION = re.compile(r"(?:0|[1-9][0-9]{0,8})(?:\.(?:0|[1-9][0-9]{0,8})){2}")
_KINDS = {"string", "int64", "bool", "array", "object", "records", "money", "null"}
_OPS = {"call", "if", "switch", "assert"}

# Hints expand vocabulary, never authorize an operation or pin a version.
_HINTS = {
    "сравн снимк compare snapshot": "difference diff equal count",
    "числ целы number": "integer int64", "слож прибав": "add",
    "умнож произведен": "multiply", "вычти вычит": "subtract",
    "сумм": "sum", "итог total": "sum totals", "валют денеж цен стоим рубл": "money currency",
    "изображ картин": "image", "обре кадрир": "crop", "размер": "resize dimensions",
    "архив": "archive", "список перечисл": "list", "таблиц": "table records",
    "разбер распарс прочит декодир parse": "parse decode", "извле": "extract select",
    "элемент": "elements", "ссыл": "url", "запис": "records", "текст строк": "text string",
    "массив": "array", "объект": "object", "групп": "group", "количе посчита": "count",
    "фильтр отфильтр": "where filter", "сортир отсортир": "sort order",
    "дат календар": "civil date", "дней день дня": "days", "врем": "time",
    "гистограмм": "histogram", "метрик статист": "metrics", "процентил": "percentile",
    "средн": "mean", "почт письм": "mail", "граф": "graph", "заголов": "header",
}


def _encode(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def _signature(spec):
    # Mirror the Go registry's signature constraints. Never copy examples,
    # descriptions, source metadata or any other free-form catalog fields.
    if not isinstance(spec, dict) or spec.get("effect") != "pure" or spec.get("capabilities", []) != []:
        return None
    name, version = spec.get("name"), spec.get("version")
    inputs, output = spec.get("inputs"), spec.get("output")
    if (not isinstance(name, str) or len(name) > 128 or name.lower().startswith("assistant.")
            or not all(_ID.fullmatch(part) for part in name.split("."))
            or not isinstance(version, str) or not _VERSION.fullmatch(version)
            or not isinstance(output, str) or output not in _KINDS
            or not isinstance(inputs, dict) or len(inputs) > 128
            or any(not isinstance(k, str) or not _ID.fullmatch(k) or not isinstance(v, str) or v not in _KINDS
                   for k, v in inputs.items())):
        return None
    return dict(name=name, version=version, inputs=dict(sorted(inputs.items())), output=output, effect="pure")


def _ranked(description, atoms):
    query = description.lower()
    names = set(re.findall(r"[a-z][a-z0-9_-]*(?:\.[a-z][a-z0-9_-]*)*(?:@\d+\.\d+\.\d+)?", query))
    pinned = {token.split("@")[0] for token in names if "@" in token}
    words = set(re.findall(r"[a-zа-яё0-9]+", query))
    terms = set(words)
    for stems, hints in _HINTS.items():
        prefixes = tuple(stems.split())
        if any(word.startswith(prefixes) for word in words):
            terms.update(hints.split())

    groups = defaultdict(list)
    for raw in atoms:
        spec = _signature(raw)
        if spec is None:
            continue
        name, version = spec["name"].lower(), spec["version"]
        if name in pinned and name + "@" + version not in names:
            continue
        domain, _, operation = name.partition(".")
        operation_words = set(re.findall(r"[a-z0-9]+", operation))
        ports = set(spec["inputs"]) | set(spec["inputs"].values()) | {spec["output"]}
        hits = len(operation_words & terms) + (domain in terms)
        rank = (-(name in pinned), -(name in names),
                -hits, -(domain in terms), -len(ports & terms), len(operation_words) if hits else 0)
        groups[rank, domain].append(spec)

    # On equal scores, take one signature per namespace before taking a second.
    # A large unrelated domain cannot monopolize an underspecified request.
    def by_name_and_version(spec):
        return spec["name"], tuple(-int(n) for n in spec["version"].split("."))

    ranked = [(rank, index, domain, spec) for (rank, domain), group in groups.items()
              for index, spec in enumerate(sorted(group, key=by_name_and_version))]
    return (row[-1] for row in sorted(ranked))


def proposal_context(description: str, capabilities: dict) -> tuple[str, set[str], set[str]]:
    """Budget the serialized UTF-8 data and system text, including JSON escaping."""
    if policy.secret_findings(description):
        raise LoomError("policy_denied")
    # Only known control fields are part of the model's contract. Ignore
    # summaries and other free text even on a recognized operator.
    operators = {}
    for raw in capabilities["operators"]:
        if not isinstance(raw, dict) or not isinstance(raw.get("name"), str) or raw["name"] not in _OPS:
            continue
        name = raw["name"]
        op = {"name": name}
        if raw.get("required") == ["cases"]:
            op["required"] = ["cases"]
        if raw.get("with") in ({"when": "string"}, {"when": "bool"}):
            op["with"] = raw["with"]
        operators[name] = op
    atoms = []
    payload = dict(description=description, atoms=atoms, operators=[operators[k] for k in sorted(operators)])
    limit = _LIMIT - len(PROPOSAL_SYSTEM.encode("utf-8"))
    try:
        remaining = limit - len(_encode(payload))
    except UnicodeEncodeError as exc:
        raise LoomError("invalid_input") from exc
    allowed = set()
    for spec in _ranked(description, capabilities["atoms"]):
        if remaining < 64:  # Even a zero-input signature needs more space.
            break
        key = spec["name"] + "@" + spec["version"]
        encoded = _encode(spec)
        cost = len(encoded) + bool(atoms)
        if cost > remaining or key in allowed or policy.secret_findings(encoded.decode()):
            continue
        atoms.append(spec)
        allowed.add(key)
        remaining -= cost
        if len(atoms) == 1:
            # Demonstrate the actual selected contract using references only.
            ports = spec["inputs"]
            example = {"schema": 1, "name": "example", "inputs": ports, "steps": [
                {"id": "first", "use": key, "with": {k: {"ref": "inputs." + k} for k in ports}}],
                "outputs": {"result": {"ref": "steps.first"}}}
            cost = len(_encode({"example": example})) - 1
            if cost <= min(1024, remaining):
                payload["example"] = example
                remaining -= cost
    if not atoms:
        raise LoomError("invalid_proposal")
    body = _encode(payload)
    if len(body) > limit:
        raise LoomError("limit")
    return body.decode(), allowed, set(operators)
