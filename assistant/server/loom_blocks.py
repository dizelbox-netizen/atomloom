"""Versioned, reusable AtomLoom documents with no host bindings or run data."""
from __future__ import annotations

import json
import re
import unicodedata

from server import loom_repo as repo
from server.loom_client import LocalEngine, LoomError

DOCUMENT_BYTES = 1 << 20  # Same bound as the schema 1 parser.
HISTORY_BYTES = 16 << 20
DEFAULT_CONNECTOR = "Мои формулы"
_FIELDS = ("title", "document", "presentation")


def _size(value, field):
    try:
        return len(json.dumps(value, ensure_ascii=False, separators=(",", ":"), allow_nan=False).encode())
    except (ValueError, TypeError, RecursionError, OverflowError) as exc:
        raise LoomError("invalid_input", field) from exc


def _public_atom(spec, expected, field, origins):
    if (not isinstance(spec, dict) or spec.get("effect") != "pure" or spec.get("capabilities")
            or not isinstance(expected, str) or origins.get(expected) != "library"
            or expected != f"{spec.get('name')}@{spec.get('version')}"):
        raise LoomError("policy_denied", field)


def _compile(document, presentation):
    preview = LocalEngine().validate(document)
    plan = preview.get("plan")
    if (preview.get("name") != document["name"] or preview.get("inputs") != document["inputs"]
            or not isinstance(plan, dict) or not isinstance(plan.get("nodes"), list)
            or not isinstance(plan.get("hash"), str) or not re.fullmatch("[0-9a-f]{64}", plan["hash"])
            or preview.get("hash", plan["hash"]) != plan["hash"]
            or not isinstance(plan.get("outputs"), dict) or plan["outputs"].keys() != document["outputs"].keys()
            or not all(isinstance(kind, str) for kind in plan["outputs"].values())):
        raise LoomError("incompatible")
    # The host resolves the entire document against its current registry.
    # Require the exact public atoms, including unselected cases. A nested
    # plan hash alone cannot prove the purity of its implementation.
    origins = preview.get("origins")
    if not isinstance(origins, dict):
        raise LoomError("host_upgrade_required")
    steps = {s["id"]: s for s in document["steps"]}
    for node in plan["nodes"]:
        if not isinstance(node, dict) or not isinstance(node.get("id"), str):
            raise LoomError("incompatible")
        step = steps.pop(node.get("id"), None)
        if not step:
            raise LoomError("incompatible")
        path = step["id"]
        _public_atom(node.get("atom"), step["use"], path + ".use", origins)
        cases = step.get("control", {}).get("cases", {})
        targets = node.get("targets")
        if node.get("plans") or not isinstance(targets, dict) or targets.keys() != {"main", *cases}:
            raise LoomError("policy_denied", path + ".control")
        _public_atom(targets["main"], step["use"], path + ".use", origins)
        for key, target in cases.items():
            _public_atom(targets[key], target, path + ".control.cases." + key, origins)
    if steps:
        raise LoomError("incompatible")
    if preview.get("capabilities"):
        raise LoomError("policy_denied", "document")
    repo._check_presentation(presentation, preview)
    return plan


def _content(version):
    content = dict(connector=version.get("connector", DEFAULT_CONNECTOR), **{k: version[k] for k in _FIELDS})
    if "connection_kind" in version:
        content["connection_kind"] = version["connection_kind"]
    return content


def _view(record, version):
    return dict(_content(version), name=record["id"], rev=record["rev"],
                version=version["version"], hash=version["hash"], outputs=version["outputs"])


def inventory() -> list[dict]:
    """Expose every pinned document with the revision needed for the next edit."""
    return [_view(record, version) for record in repo.items("blocks")
            for version in reversed(record["versions"])]


def save(body) -> dict:
    if not isinstance(body, dict) or set(body) - {"connector", "connection_kind"} != {*_FIELDS, "rev"}:
        raise LoomError("invalid_input")
    if "connection_kind" in body and body["connection_kind"] != "smtp":
        raise LoomError("invalid_input", "connection_kind")
    title, document, presentation, rev = body["title"], body["document"], body["presentation"], body["rev"]
    connector = body.get("connector", DEFAULT_CONNECTOR)
    if (not isinstance(connector, str) or not connector.strip() or len(connector) > 80
            or any(unicodedata.category(c) in {"Cc", "Cf", "Cs", "Zl", "Zp"} for c in connector)):
        raise LoomError("invalid_input", "connector")
    if not isinstance(title, str) or not title.strip() or len(title) > repo.PRESENTATION_LABEL_LIMIT:
        raise LoomError("invalid_input", "title")
    if type(rev) is not int or rev < 0:
        raise LoomError("invalid_input", "rev")
    if (not isinstance(document, dict) or set(document) != {"schema", "name", "inputs", "steps", "outputs"}
            or type(document["schema"]) is not int or document["schema"] != 1
            or not isinstance(document["name"], str) or not repo.IDENTIFIER.fullmatch(document["name"])
            or not isinstance(document["inputs"], dict) or not isinstance(document["steps"], list)
            or not isinstance(document["outputs"], dict)):
        raise LoomError("invalid_input", "document")
    if _size(document, "document") > DOCUMENT_BYTES:
        raise LoomError("limit", "document")
    if not isinstance(presentation, dict) or _size(presentation, "presentation") > repo.PRESENTATION_BYTE_LIMIT:
        raise LoomError("invalid_presentation", "presentation")
    _size(title, "title")
    name = document["name"]
    from server.loom_connector_examples import builtin
    if builtin(name):
        raise LoomError("conflict", "document.name")
    content = dict(_content(body), connector=connector.strip())
    fingerprint = repo.key(content)

    def read():
        record = repo.get("blocks", name, optional=True) or {"id": name, "rev": 0, "versions": []}
        if record["versions"] and rev in (record["rev"], record["rev"] - 1):
            last = record["versions"][-1]
            # JSON distinguishes true from 1, unlike Python dictionary equality.
            if repo.key(_content(last)) == fingerprint:
                return record, _view(record, last)
        repo.check_rev(record, rev)
        return record, None

    # A lost response can be recovered without recompiling a saved version.
    with repo.LOCK:
        _, replay = read()
        if replay:
            return replay
    plan = _compile(document, presentation)
    with repo.LOCK:
        record, replay = read()
        if replay:
            return replay
        versions = record["versions"]
        version = dict(content, version=len(versions) + 1, hash=plan["hash"], outputs=plan["outputs"])
        versions.append(version)
        if _size(versions, "versions") > HISTORY_BYTES:
            raise LoomError("limit", "versions")
        return _view(repo.save("blocks", record), version)
