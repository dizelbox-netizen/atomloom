"""Resolve exact connector copies. Only public documents and opaque config revisions cross the socket."""
from __future__ import annotations

from copy import deepcopy
import hashlib
import re
import threading

from fastapi import HTTPException

from server import config, loom_repo as repo
from server.loom_blocks import DEFAULT_CONNECTOR
from server.loom_client import LocalEngine, LoomError

MAX_COPIES = 32
HEX = re.compile("[0-9a-f]{64}")
_LOAD_LOCKS = tuple(threading.Lock() for _ in range(32))


def _digest(text):
    return hashlib.sha256(text.encode()).hexdigest()


def _profiles():
    """Keep adapter credentials on this side of the boundary, even in a cold cache."""
    from server import email
    if config.DEMO_FORMULA_SKILLS or config.EVAL_REPLAY:
        return
    for item in email._accounts():
        if not item.get("send") or not isinstance(item.get("id"), str):
            continue
        try:
            profile = email.smtp_profile(item["id"])
        except (HTTPException, TypeError, ValueError):
            continue
        yield item, profile


def connections():
    return [dict(id=p["profile"], kind=p["kind"], title=a.get("label") or "SMTP · " + p["profile"][:6])
            for a, p in _profiles()]


def _config(link, block, saved=None):
    connector = block.get("connector", DEFAULT_CONNECTOR)
    if "connection" not in link:
        return dict(id=_digest("formula:" + connector), revision=_digest("no-connection-v1"))
    ident = link["connection"]
    kind = block.get("connection_kind")
    # A revision pinned before connection types existed can still resolve
    # its exact opaque profile. A new binding must declare its provider.
    pin = saved.get("config") if isinstance(saved, dict) else None
    legacy = "connection_kind" not in block and isinstance(pin, dict) and pin.get("id") == ident
    if isinstance(ident, str) and HEX.fullmatch(ident) and (kind or legacy):
        for _, profile in _profiles():
            if profile["profile"] == ident and (legacy or profile["kind"] == kind):
                return dict(id=ident, revision=profile["revision"])
    raise LoomError("connection_unavailable", "connection")


def _block(name, number):
    from server.loom_connector_examples import builtin
    if not isinstance(name, str) or not repo.IDENTIFIER.fullmatch(name) or type(number) is not int or number < 1:
        raise LoomError("invalid_input", "connectors")
    record = repo.get("blocks", name, optional=True)
    if record:
        return repo.version_of(record, number)
    if number == 1 and (item := builtin(name)):
        return item
    raise LoomError("connector_unknown", name)


def _check_copy(source, remap, steps, seen):
    """External input links can change. Operations, literals and internal edges must match."""
    if (not isinstance(remap, dict) or not remap or set(remap) != {s["id"] for s in source["steps"]}
            or not all(isinstance(k, str) and k in steps for k in remap.values())
            or len(set(remap.values())) != len(remap) or seen.intersection(remap.values())):
        raise LoomError("connector_mismatch", "steps")
    seen.update(remap.values())
    inputs = {}
    for item in source["steps"]:
        expected = deepcopy(item)
        expected["id"] = local = remap[item["id"]]
        actual = steps[local]
        if "depends_on" in expected:
            expected["depends_on"] = [remap[k] for k in expected["depends_on"]]
        for port, link in expected.get("with", {}).items():
            if "ref" not in link:
                continue
            scope, key = link["ref"].split(".", 1)
            if scope == "steps":
                link["ref"] = "steps." + remap[key]
                continue
            replaced = actual.get("with", {}).get(port)
            if (not isinstance(replaced, dict) or set(replaced) not in ({"ref"}, {"value"})
                    or "ref" in replaced and not isinstance(replaced["ref"], str)
                    or replaced.get("ref", "").removeprefix("steps.") in remap.values()
                    or inputs.setdefault(key, repo.key(replaced)) != repo.key(replaced)):
                raise LoomError("connector_mismatch", local)
            expected["with"][port] = replaced
        if not expected.get("with"):
            expected["with"] = {}
            actual = {"with": {}, **actual}
        if repo.key(expected) != repo.key(actual):
            raise LoomError("connector_mismatch", local)


def bound_copies(rows):
    """Describe the exact published copies. Never export literals, sample data or credentials."""
    lookup = {(row["name"], row["version"]): row for row in rows}
    for binding in repo.items("skills"):
        definition = repo.get("definitions", binding["name"], optional=True)
        if not definition or definition.get("active") != binding["version"]:
            continue
        version = repo.version_of(definition, binding["version"])
        if version["status"] != "published" or version["plan"]["hash"] != binding["hash"]:
            continue
        nodes = version["document"]["steps"]
        steps = {s["id"]: s for s in nodes}
        numbers = {step: i for i, step in enumerate(steps, 1)}
        seen = set()
        for link in version.get("connectors", []):
            row = lookup.get((link["name"], link["version"]))
            if not row:
                continue
            remap = link["steps"]
            usage = dict(skill=binding["skill"], formula=binding["name"], version=binding["version"],
                         hash=binding["hash"], binding_rev=binding["rev"], paused=definition["paused"])
            row.setdefault("used_by", []).append(usage)
            try:
                _check_copy(row["document"], remap, steps, seen)
            except LoomError:
                # Preserve visibility of a stale binding. Never claim that the
                # current library document is the one in its published plan.
                usage["mismatch"] = True
                continue
            usage["steps"] = [dict(id=k, step=v, number=numbers[v]) for k, v in
                              sorted(remap.items(), key=lambda pair: numbers[pair[1]])]
            sources = {}
            for node in row["document"]["steps"]:
                actual = steps[remap[node["id"]]]
                for port, source in node.get("with", {}).items():
                    ref = source.get("ref", "")
                    if ref.startswith("inputs."):
                        sources[ref[7:]] = actual["with"][port].get("ref")
            usage["sources"] = sources
    return [row for row in rows if row.get("used_by")]


def _exported_steps(doc, remap):
    """Only declared step results cross the connector boundary."""
    for target in doc["outputs"].values():
        ref = target.get("ref", "")
        if ref.startswith("steps."):
            local = ref[6:]
            yield local, remap[local]


def _output_sources(version, dependencies):
    """Index only declared outputs, preserving distinct insertions of the same block."""
    boundary = set()
    outputs = {}
    for link, (pin, doc) in zip(version["connectors"], dependencies, strict=True):
        remap = link["steps"]
        boundary.update(remap.values())
        block = _block(link["name"], link["version"])
        if block.get("archived") or repo.key(doc) != repo.key(block["document"]):
            raise LoomError("connector_mismatch")
        for local, source in _exported_steps(doc, remap):
            outputs[source] = dict(name=link["name"], version=link["version"],
                connector=block.get("connector", DEFAULT_CONNECTOR), title=block["title"],
                output_step=local, source_step=source, source_hash=repo.key(doc), pin_hash=pin["hash"])
    return boundary, outputs


def _action_source(step, nodes, boundary, outputs):
    """Follow values through wrappers. An ordering edge cannot establish provenance."""
    pending, visited, found = [step], set(), set()
    while pending:
        current = pending.pop()
        if not isinstance(current, str) or current not in nodes:
            return None
        if current in visited:
            continue
        visited.add(current)
        if current in boundary:
            found.add(current)
            continue
        for port in nodes[current].get("with", {}).values():
            ref = port.get("ref", "")
            if ref.startswith("steps."):
                pending.append(ref[6:])
    # An internal value or several different sources cannot be attributed to
    # a single connector output. Never guess from a name or a nearby step.
    return outputs.get(found.pop()) if len(found) == 1 else None


def executor_binding(binding, definition, dispatcher):
    """Project registered operations through the same published graph for every skill.

    The trusted dispatcher supplies only its step IDs and operation contracts.
    It cannot supply UI text, version pins, output attribution or step numbers.
    """
    if not dispatcher or not binding or not definition or config.EVAL_REPLAY or config.DEMO_FORMULA_SKILLS:
        return None
    try:
        skill, formula, number = binding["skill"], binding["name"], binding["version"]
        version = repo.version_of(definition, number)
        doc = version["document"]
        if (binding["id"] != repo.key(skill) or definition["id"] != formula or doc["name"] != formula
                or type(definition["active"]) is not int or type(version["version"]) is not int
                or definition["active"] != number or version["version"] != number or definition["paused"]
                or version["status"] != "published" or version["plan"]["hash"] != binding["hash"]
                or not version.get("connectors")):
            return None
        bundle = fields(version)
        contracts = dispatcher(binding, version, bundle["dependencies"])
        if not contracts:
            return None
        LocalEngine().check_plan(doc, binding["hash"], **bundle)
        nodes = {s["id"]: s for s in doc["steps"]}
        positions = {step: i for i, step in enumerate(nodes, 1)}
        boundary, outputs = _output_sources(version, bundle["dependencies"])
        actions = []
        for step, contract in contracts.items():
            if not isinstance(contract, tuple) or len(contract) != 2:
                return None
            action, effect = contract
            source = _action_source(step, nodes, boundary, outputs)
            if not source or not isinstance(action, str) or not action or effect not in ("read", "write", "external"):
                return None
            actions.append(dict(step=step, number=positions[step], action=action, effect=effect, **source))
        # The host validation may have waited behind another request. Do not
        # mix versions if the binding or definition changed in the meantime.
        with repo.LOCK:
            if not repo.snapshot_current("skills", binding) or not repo.snapshot_current("definitions", definition):
                return None
        return dict(skill=skill, formula=formula, version=number, hash=binding["hash"],
                    binding_rev=binding["rev"], actions=actions)
    except (LoomError, OSError, ValueError, TypeError, KeyError, IndexError, AttributeError):
        return None


def attach_executor(rows, adapters):
    """Join only a verified dispatcher to the exact published insertion."""
    checked = {}
    for row in rows:
        if row.get("archived"):
            continue
        for usage in row["used_by"]:
            skill = usage["skill"]
            if skill not in adapters or usage.get("mismatch") or usage["paused"]:
                continue
            if skill not in checked:
                binding = repo.get("skills", repo.key(skill), optional=True)
                definition = repo.get("definitions", usage["formula"], optional=True)
                checked[skill] = executor_binding(binding, definition, adapters[skill])
            executor = checked[skill]
            if not executor or any(usage[k] != executor[k] for k in ("skill", "formula", "version", "hash", "binding_rev")):
                continue
            matches = [a for a in executor["actions"]
                       if a["name"] == row["name"] and a["version"] == row["version"]
                       and a["source_hash"] == repo.key(row["document"])
                       and (not row.get("hash") or a["pin_hash"] == row["hash"])
                       and any(s["id"] == a["output_step"] and s["step"] == a["source_step"]
                               for s in usage["steps"])]
            if matches:
                usage["executor"] = dict(executor, actions=matches)


def resolve(document, links, saved=None):
    """Return a request-local deployment bundle. Never trust a caller-supplied digest."""
    if not isinstance(links, list) or len(links) > MAX_COPIES:
        raise LoomError("invalid_input", "connectors")
    if saved is not None and (not isinstance(saved, list) or len(saved) != len(links)):
        raise LoomError("version_drift", "connectors")
    if not links:
        return []
    if (not isinstance(document, dict) or not isinstance(document.get("steps"), list)
            or any(not isinstance(s, dict) or not isinstance(s.get("id"), str)
                   or not isinstance(s.get("with", {}), dict) for s in document["steps"])):
        raise LoomError("invalid_input", "document")
    steps = {s["id"]: s for s in document["steps"]}
    seen, sources, bundle = set(), {}, []
    for i, link in enumerate(links):
        if not isinstance(link, dict) or set(link) - {"connection"} != {"name", "version", "steps"}:
            raise LoomError("invalid_input", "connectors")
        name, number = link["name"], link["version"]
        if not isinstance(name, str) or type(number) is not int:
            raise LoomError("invalid_input", "connectors")
        if (name, number) not in sources:
            sources[name, number] = _block(name, number)
        block = sources[name, number]
        doc = block["document"]
        # Built-in sources ship with the application and can change across
        # upgrades. A warm host may still have the previous hash cached.
        _check_copy(doc, link["steps"], steps, seen)
        cfg = _config(link, block, saved[i] if saved is not None else None)
        if saved is not None and (not isinstance(saved[i], dict)
                                  or not isinstance(saved[i].get("hash"), str)
                                  or not HEX.fullmatch(saved[i]["hash"])):
            raise LoomError("version_drift", name)
        digest = block.get("hash")
        if not digest:
            # Built-ins are shipped as standalone source, without a machine-specific plan.
            digest = (saved[i]["hash"] if saved is not None else LocalEngine().validate(doc)["hash"])
        pin = dict(name=name, hash=digest, config=cfg)
        if saved is not None and saved[i] != pin:
            raise LoomError("connection_changed" if saved[i].get("config") != cfg else "version_drift", name)
        bundle.append((pin, doc))
    return bundle


def fields(version):
    if not version.get("connectors"):
        return {}
    if not isinstance(version.get("connector_pins"), list):
        raise LoomError("version_drift", "connectors")
    return {"dependencies": resolve(version["document"], version["connectors"], version["connector_pins"])}


def dispatch(engine, action, bundle, payload):
    """Retry only the host's explicit, pre-dispatch cache miss. Never retry uncertain execution."""
    unique = {repo.key(pin): (pin, doc) for pin, doc in bundle}
    pins = [p for p, _ in unique.values()]
    attempted = set()
    loaded = 0
    if action in ("simulate", "run") and "expect_plan" not in payload:
        preview = dispatch(engine, "validate", bundle, {"document": payload["document"]})
        if preview.get("valid") is not True or preview.get("inputs_checked") is not False:
            raise LoomError("invalid_response")
        payload["expect_plan"] = preview["hash"]
        loaded = preview["connector_cache"]["loaded"]
    while True:
        try:
            response = engine._request(action, connectors=pins, **payload)
        except LoomError as err:
            if (err.code != "connector_missing" or err.stage != "connectors" or err.node in attempted
                    or not any(p["name"] == err.node for p in pins)):
                raise
            attempted.add(err.node)
            for key, (pin, doc) in unique.items():
                if pin["name"] != err.node:
                    continue
                # Coalesce concurrent cold starts. Once the lock is ours the previous
                # caller may already have filled this exact revision.
                with _LOAD_LOCKS[int(key[1:3], 16) % len(_LOAD_LOCKS)]:
                    try:
                        check = engine._request("connector_check", connectors=[pin])
                    except LoomError as miss:
                        if (miss.code, miss.stage, miss.node) != ("connector_missing", "connectors", pin["name"]):
                            raise
                    else:
                        if check.get("valid") is not True or check.get("connectors") != [pin]:
                            raise LoomError("invalid_response")
                        continue
                    ack = engine._request("connector_put", document=doc, config=pin["config"], expect_plan=pin["hash"])
                    if ack != dict(pin, cached=True) or ack["cached"] is not True:
                        raise LoomError("invalid_response")
                    loaded += 1
            continue
        if response.get("connectors") != pins or type(response.get("connector_plan_reused")) is not bool:
            raise LoomError("invalid_response")
        response["connector_cache"] = dict(count=len(pins), loaded=loaded, reused=response["connector_plan_reused"])
        return response


def _journal_calls(calls):
    """Resolve a step before filtering by connector, without discarding trace retries."""
    by_step = {}
    fields = ("name", "version", "title", "connector", "step")
    for call in calls:
        if not isinstance(call, dict) or not isinstance(step := call.get("step"), str) or not step:
            continue
        if (type(call.get("version")) is not int or call["version"] < 1
                or not all(isinstance(call.get(k), str) and call[k] for k in ("name", "title", "connector"))):
            by_step[step] = None
            continue
        record = {k: call[k] for k in fields}
        if by_step.setdefault(step, record) != record:
            by_step[step] = None
    return by_step


def activity(name: str, version: int):
    """Read only attributed journal entries. Selecting an operation is not evidence of delivery."""
    block = _block(name, version)
    matches = []
    definitions = {}
    for run in repo.items("runs"):
        if run.get("example") or run.get("mode") in ("simulate", "replay"):
            continue
        by_step = _journal_calls(run.get("connector_calls") or ())
        calls = [c for c in by_step.values() if c and (c["name"], c["version"]) == (name, version)]
        if not calls and not run.get("skipped"):
            continue
        if run["name"] not in definitions:
            definitions[run["name"]] = repo.get("definitions", run["name"], optional=True)
        definition = definitions[run["name"]]
        if not definition or type(run["version"]) is not int or not 1 <= run["version"] <= len(definition["versions"]):
            continue
        saved = repo.version_of(definition, run["version"])
        if (type(saved["version"]) is not int or saved["version"] != run["version"]
                or saved["plan"]["hash"] != run.get("hash")):
            continue
        copies = [link for link in saved.get("connectors", [])
                  if type(link["version"]) is int and (link["name"], link["version"]) == (name, version)]
        if not copies:
            continue
        seen = set()
        nodes = {s["id"]: s for s in saved["document"]["steps"]}
        try:
            for link in copies:
                _check_copy(block["document"], link["steps"], nodes, seen)
        except LoomError:
            continue
        # Historical versions need no current dispatcher or live credentials.
        # Use the same output boundary as the plan, including for skipped calls.
        boundary = {s for link in saved["connectors"] for s in link["steps"].values()}
        if len(boundary) != sum(len(link["steps"]) for link in saved["connectors"]):
            continue
        exports = {source: source for link in copies
                   for _, source in _exported_steps(block["document"], link["steps"])}
        calls = [c for c in calls if _action_source(c.get("step"), nodes, boundary, exports) is not None]
        selected = {c["step"] for c in calls}
        skipped = {k: v for k, v in run.get("skipped", {}).items()
                   if (k not in by_step or k in selected) and _action_source(k, nodes, boundary, exports) is not None}
        if not selected and not skipped:
            continue
        trace = [dict(step=e["step"], method=e["method"], status=e["status"], target=e["target"])
                 for e in run.get("execution_trace", [])
                 if e["step"] in selected or (e["step"] in skipped and e["method"] == "SKIP")]
        matches.append(dict(id=run["id"], task=run["task"], name=run["name"], version=run["version"],
                            updated=run["updated"], status=run["status"], skipped=skipped,
                            execution_trace=trace, connector_calls=calls))
        if len(matches) == 5:
            break
    return dict(name=name, version=version, runs=matches)
