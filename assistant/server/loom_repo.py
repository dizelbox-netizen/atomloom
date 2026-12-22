"""Private formula versions and run checkpoints in the assistant's canonical state tree."""
from __future__ import annotations

import hashlib
import json
import re
import threading
from pathlib import Path

from server import config, store
from server.loom_client import LoomError, LocalEngine

LOCK = threading.RLock()
IDENTIFIER = re.compile(r"[a-zA-Z][a-zA-Z0-9_-]{0,63}")
KINDS = {"definitions", "runs", "skills", "callbacks", "inbox_rules", "incoming", "processed", "effects", "blocks"}
_UNSET = object()
PRESENTATION_LABEL_LIMIT = 160
PRESENTATION_DESCRIPTION_LIMIT = 1200
PRESENTATION_BYTE_LIMIT = 64 << 10


def key(*parts) -> str:
    data = json.dumps(parts, sort_keys=True, separators=(",", ":"), allow_nan=False)
    return "r" + hashlib.sha256(data.encode()).hexdigest()[:40]


def path(kind: str, ident: str) -> Path:
    if kind not in KINDS or not isinstance(ident, str) or not IDENTIFIER.fullmatch(ident):
        raise LoomError("invalid_id")
    root = config.STATE / "atomloom"
    dest = root / kind / f"{ident}.json"
    if root.is_symlink() or dest.parent.is_symlink() or dest.is_symlink():
        raise LoomError("unsafe_path")
    return dest


def get(kind: str, ident: str, *, optional=False, include_detached=False) -> dict | None:
    file = path(kind, ident)
    return _read(kind, ident, file, optional, include_detached)


def snapshot_current(kind: str, item: dict) -> bool:
    """Compare the provided contents with a freshly validated repository revision."""
    checksum = item.get("checksum")
    return (checksum == get(kind, item["id"])["checksum"]
            and checksum == key({k: v for k, v in item.items() if k != "checksum"}))


def _read(kind, ident, file, optional, include_detached):
    try:
        item = json.loads(file.read_bytes())
        if item["id"] != ident or item["format"] != 1 or item.get("checksum") != key(
                {k: v for k, v in item.items() if k != "checksum"}):
            raise LoomError("corrupt_state")
        if kind == "skills" and item.get("detached") and not include_detached:
            if optional:
                return None
            raise LoomError("not_found")
        return item
    except FileNotFoundError:
        if optional:
            return None
        raise LoomError("not_found") from None
    except (OSError, ValueError, TypeError, KeyError) as exc:
        raise LoomError("corrupt_state") from exc


def _next(kind, item):
    current = get(kind, item["id"], optional=True, include_detached=True)
    if item.get("rev", 0) != (current or {}).get("rev", 0):
        raise LoomError("stale")
    updated = dict(item, format=1, rev=item.get("rev", 0) + 1, updated=store.now_iso())
    updated.pop("checksum", None)
    updated["checksum"] = key(updated)
    return updated


def save(kind: str, item: dict) -> dict:
    with LOCK:
        updated = _next(kind, item)
        dest = path(kind, item["id"])
        dest.parent.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
        dest.parent.mkdir(mode=0o700, exist_ok=True)
        store.atomic_write_text(dest, json.dumps(updated, ensure_ascii=False, allow_nan=False))
        # A failed write must leave the caller at the last durable revision.
        item.update(updated)
        return item


def prepared_path(ident):
    dest = path("runs", ident).with_suffix(".ready")
    if dest.is_symlink():
        raise LoomError("unsafe_path")
    return dest


def prepare_completion(run):
    """Durable but invisible to run readers until the task commits the same digest."""
    with LOCK:
        updated = _next("runs", run)
        dest = prepared_path(run["id"])
        if dest.exists():
            raise LoomError("conflict")
        store.atomic_write_text(dest, json.dumps(updated, ensure_ascii=False, allow_nan=False))
        return updated


def prepared_completion(ident):
    return _read("runs", ident, prepared_path(ident), True, False)


def prepared_ids():
    """Only interrupted transitions need a publication pass during a sweep."""
    return {p.stem for p in path("runs", "probe").parent.glob("*.ready")
            if IDENTIFIER.fullmatch(p.stem)}


def publish_completion(prepared):
    """Copy first so a crash during publication always leaves a recovery record."""
    with LOCK:
        ident = prepared["id"]
        current = get("runs", ident)
        if current["checksum"] != prepared["checksum"]:
            check_rev(current, prepared["rev"] - 1)
            if prepared_completion(ident) != prepared:
                raise LoomError("stale")
            store.atomic_write_text(path("runs", ident), json.dumps(prepared, ensure_ascii=False, allow_nan=False))
            if get("runs", ident)["checksum"] != prepared["checksum"]:
                raise LoomError("corrupt_state")
        prepared_path(ident).unlink(missing_ok=True)
        return prepared


def items(kind: str) -> list[dict]:
    folder = path(kind, "probe").parent
    return sorted((item for p in folder.glob("*.json") if (item := get(kind, p.stem, optional=True))),
                  key=lambda item: item["updated"], reverse=True)


def check_rev(item, revision):
    if type(revision) is not int or item.get("rev", 0) != revision:
        raise LoomError("stale")


def _check_presentation(value, preview: dict) -> None:
    """Labels describe a compiled version. They never enter the engine document."""
    def invalid(field):
        raise LoomError("invalid_presentation", field)

    def location(parent, key):
        # Bound error paths and never reflect arbitrary JSON keys.
        return f"{parent}.{key}" if isinstance(key, str) and IDENTIFIER.fullmatch(key) else parent

    def text(label, field, limit):
        if not isinstance(label, str) or len(label) > limit:
            invalid(field)
        try:
            label.encode("utf-8")
        except UnicodeEncodeError:
            invalid(field)

    if not isinstance(value, dict):
        invalid("presentation")
    allowed = {"inputs": preview["inputs"], "outputs": preview["plan"]["outputs"],
               "steps": {node["id"] for node in preview["plan"]["nodes"]}}
    for section, entries in value.items():
        path = location("presentation", section)
        if section not in allowed or not isinstance(entries, dict):
            invalid(path)
        for name, item in entries.items():
            field = location(path, name)
            if name not in allowed[section]:
                invalid(field)
            if section != "steps":
                text(item, field, PRESENTATION_LABEL_LIMIT)
                continue
            if not isinstance(item, dict):
                invalid(field)
            for key, label in item.items():
                at = location(field, key)
                if key not in ("title", "description", "group"):
                    invalid(at)
                text(label, at, PRESENTATION_DESCRIPTION_LIMIT if key == "description" else PRESENTATION_LABEL_LIMIT)
    if len(json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode()) > PRESENTATION_BYTE_LIMIT:
        invalid("presentation")


def external_profile(value):
    """Saved fixtures select a single execution protocol. No inference by name."""
    fields = {"http", "browser"}.intersection(value)
    if len(fields) > 1:
        raise LoomError("invalid_input", "browser")
    return next(iter(fields), None)


def evidence_matches(version):
    profile = external_profile(version)
    return version["evidence"] == key(version["sample"], version["expected"],
                                      *([version[profile]] if profile else []))


def replay_profile(version, inputs):
    from server import loom_http_skill, loom_browser
    module = {"http": loom_http_skill, "browser": loom_browser}[external_profile(version)]
    return module.simulate(version, inputs)


def draft(document: dict, sample: dict, expected: dict, rev: int, *,
          purpose: str = "", provenance: str = "manual", presentation=_UNSET, save_id=_UNSET,
          connectors=_UNSET, http=_UNSET, browser=_UNSET) -> dict:
    from server import loom_connectors
    links = [] if connectors is _UNSET else connectors
    fixtures = {k: v for k, v in (("http", http), ("browser", browser)) if v is not _UNSET}
    profile = external_profile(fixtures)
    if not isinstance(links, list) or links and profile:
        raise LoomError("invalid_input", "connectors")
    if not all(isinstance(x, dict) for x in (document, sample, expected)):
        raise LoomError("invalid_input")
    # The receipt lives in the same atomic write as the version. A lost
    # response must be recoverable even after the definition has advanced.
    def replay(definition):
        for previous in reversed(definition.get("versions", [])):
            if previous.get("save_id") == save_id:
                if previous.get("save_hash") != fingerprint:
                    raise LoomError("conflict")
                return True
        return False

    if save_id is not _UNSET:
        if not isinstance(save_id, str) or not re.fullmatch(
                r"[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}", save_id):
            raise LoomError("invalid_input", "save_id")
        fingerprint = key(document, sample, expected, rev, purpose, provenance,
                          [] if presentation is _UNSET else [presentation], *([links] if links else []))
        if profile:
            fingerprint = key(fingerprint, profile, fixtures[profile])
        with LOCK:
            existing = get("definitions", document.get("name"), optional=True)
            if existing and replay(existing):
                return existing
    if profile:
        from server import loom_http_skill, loom_browser
        module = {"http": loom_http_skill, "browser": loom_browser}[profile]
        preview = module.validate(document, sample, expected, fixtures[profile])
    else:
        bundle = loom_connectors.resolve(document, links)
        preview = LocalEngine().validate(document, inputs=sample, dependencies=bundle)
    if presentation is not _UNSET:
        _check_presentation(presentation, preview)
    name = preview["name"]
    with LOCK:
        definition = get("definitions", name, optional=True) or {
            "id": name, "active": None, "versions": [], "history": [], "paused": False}
        if save_id is not _UNSET and replay(definition):
            return definition
        check_rev(definition, rev)
        version = len(definition["versions"]) + 1
        nodes = preview["plan"]["nodes"]
        capabilities = sorted({cap for n in nodes for cap in n["atom"].get("capabilities", [])})
        definition["versions"].append(dict(
            version=version, status="draft", document=document, sample=sample, expected=expected,
            plan=preview["plan"], inputs=preview["inputs"], scope=capabilities,
            evidence=key(sample, expected), purpose=purpose[:300], origin=provenance,
            hybrid="assistant.reason" in capabilities,
        ))
        if presentation is not _UNSET:
            definition["versions"][-1]["presentation"] = presentation
        if profile:
            definition["versions"][-1].update(fixtures, evidence=key(sample, expected, fixtures[profile]))
        if links:
            definition["versions"][-1].update(connectors=links, connector_pins=[p for p, _ in bundle])
        if save_id is not _UNSET:
            definition["versions"][-1].update(save_id=save_id, save_hash=fingerprint)
        definition["history"].append(dict(version=version, action="draft", at=store.now_iso()))
        return save("definitions", definition)


def version_of(definition, number):
    if type(number) is not int or not 1 <= number <= len(definition["versions"]):
        raise LoomError("invalid_version")
    return definition["versions"][number - 1]


def revise(name: str, version: int, rev: int, action: str) -> dict:
    with LOCK:
        d = get("definitions", name)
        check_rev(d, rev)
        v = version_of(d, version)
    if "browser" in v and action in ("test", "approve", "publish", "rollback"):
        if not evidence_matches(v):
            raise LoomError("verification_failed")
        if action != "test":
            trial = replay_profile(v, v["sample"])
            if key(trial["outputs"]) != key(v["expected"]):
                raise LoomError("verification_failed")
    if action == "test":
        from server import loom_connectors
        if external_profile(v):
            result = replay_profile(v, v["sample"])
        else:
            result = LocalEngine().call("simulate", document=v["document"], input=v["sample"],
                                        run=key("test", name, version, rev), expect_plan=v["plan"]["hash"],
                                        **loom_connectors.fields(v))
        if (result["hash"] != v["plan"]["hash"]
                or key(result["outputs"]) != key(v["expected"])):
            raise LoomError("verification_failed")
        if v["status"] in ("draft", "tested"):
            v["status"] = "tested"
    elif action == "approve" and v.get("shadow") and v["shadow"]["matches"] != v["shadow"]["total"]:
        raise LoomError("verification_failed")
    elif action == "approve" and v["status"] == "tested":
        v["status"] = "approved"
    elif action in ("publish", "rollback") and v["status"] in ("approved", "published"):
        if action == "rollback" and v["status"] != "published":
            raise LoomError("not_published")
        d["active"] = version
        v["status"] = "published"
    elif action == "archive":
        if d["active"] == version:
            d["active"] = None
        v["status"] = "archived"
    elif action in ("pause", "enable"):
        d["paused"] = action == "pause"
    else:
        raise LoomError("transition_denied")
    d["history"].append(dict(action=action, version=version, at=store.now_iso()))
    return save("definitions", d)


def detach(skill: str, rev: int) -> dict:
    """Retain the revision fence, without retaining input values or inherited permissions."""
    from server import inbox_rules, skill_routes
    with LOCK, inbox_rules._LOCK, store._WRITE_LOCK:
        current = get("skills", key(skill))
        check_rev(current, rev)
        source = store.read_skill(skill)
        if (not source or current["skill"] != skill or skill in skill_routes.POLICIES
                or source["settings"].get("event_only")):
            raise LoomError("policy_denied")
        if source.get("run_mode") == "schedule":
            raise LoomError("schedule_enabled")
        if any(r.get("skill") == skill and r.get("enabled") for r in inbox_rules.load_rules(strict=True)):
            raise LoomError("rules_enabled")
        return save("skills", dict(id=current["id"], skill=skill, rev=rev, detached=True))


def bind(skill: str, name: str, version: int, mapping: dict, defaults: dict, rev: int,
         *, allow_hybrid=False, json_inputs=(), inbox_link=_UNSET) -> dict:
    if not isinstance(skill, str) or not re.fullmatch(r"[a-zа-яё0-9-]+", skill):
        raise LoomError("missing_skill")
    with LOCK, store._WRITE_LOCK:
        source = store.read_skill(skill)
        if not source:
            raise LoomError("missing_skill")
        d = get("definitions", name)
        v = version_of(d, version)
        if "browser" in v and (source.get("run_mode", "manual") != "manual"
                or source.get("settings", {}).get("event_only") or allow_hybrid or not evidence_matches(v)):
            raise LoomError("incompatible_skill")
        if (d["active"] != version or d["paused"] or v["status"] != "published"
                or v["hybrid"] and not allow_hybrid):
            raise LoomError("not_published")
        if not isinstance(mapping, dict) or not isinstance(defaults, dict):
            raise LoomError("invalid_input")
        if inbox_link is not _UNSET:
            from server import loom, loom_inbox_browser, skill_routes
            if (skill in skill_routes.POLICIES or mapping or json_inputs or not source["enabled"]
                    or source.get("runner") not in (None, "", "any") or loom.event_inputs_required(source)
                    or any(source.get(k) for k in ("needs", "success_criteria", "email_result"))
                    or store.read_skill_workflow(skill)):
                raise LoomError("incompatible_skill")
            loom_inbox_browser.example(v, inbox_link, defaults)
        elif set(mapping) & set(defaults) or set(mapping) | set(defaults) != set(v["inputs"]):
            raise LoomError("invalid_mapping")
        if not all(isinstance(x, str) for x in mapping.values()):
            raise LoomError("invalid_mapping")
        binding = get("skills", key(skill), optional=True, include_detached=True) or {"id": key(skill)}
        check_rev(binding, rev)
        binding.pop("detached", None)
        if inbox_link is not _UNSET:
            binding["inbox_link"] = inbox_link
        else:
            binding.pop("inbox_link", None)
        binding.update(skill=skill, name=name, version=version, mapping=mapping, defaults=defaults,
                       hash=v["plan"]["hash"], outputs=v["plan"]["outputs"],
                       uncertainty="wait_owner", allow_hybrid=allow_hybrid)
        if json_inputs:
            binding["json_inputs"] = sorted(json_inputs)
        else:
            binding.pop("json_inputs", None)
        return save("skills", binding)


def shadow(task_ids: list, rev: int):
    """Compare a candidate with consented, structured snapshots of prior skill results."""
    if (not isinstance(task_ids, list) or not 2 <= len(task_ids) <= 10
            or not all(isinstance(t, str) and re.fullmatch(r"[\w-]{1,64}", t) for t in task_ids)
            or len(set(task_ids)) != len(task_ids)):
        raise LoomError("invalid_input")
    from server.loom_planner import template
    case = template()
    matches, sources = 0, []
    for tid in task_ids:
        task = store.read_task(tid)
        if (not task or task.get("skill") != "new-open-items" or task.get("status") != "done"
                or task.get("loom_run")):
            raise LoomError("history_denied")
        snapshot = task.get("skill_inputs") or {}
        if set(snapshot) != {"before", "now"}:
            raise LoomError("history_denied")
        for rows in snapshot.values():
            if not isinstance(rows, list) or len(rows) > 200 or not all(
                    isinstance(row, dict) and set(row) == {"id", "status"}
                    and isinstance(row["id"], str) and re.fullmatch(r"[A-Za-z0-9_-]{1,48}", row["id"])
                    and row["status"] in ("open", "closed") for row in rows):
                raise LoomError("history_denied")
        result = LocalEngine().call("simulate", document=case["document"], input=snapshot,
                                    run=key("shadow", tid))
        try:
            previous = json.loads(task["result"])
        except (KeyError, TypeError, ValueError) as exc:
            raise LoomError("history_denied") from exc
        matches += key(previous) == key(result["outputs"])
        sources.append(key(tid, task["rev"]))
    case["document"]["name"] = "suggested-open-items"
    with LOCK:
        d = draft(**case, rev=rev, provenance="history", purpose="Сравнение открытых обращений")
        d["versions"][-1]["shadow"] = dict(matches=matches, total=len(sources), sources=sources)
        return save("definitions", d)
