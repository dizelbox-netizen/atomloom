"""Owner-only API. The browser submits documents, never policy or checkpoints."""
from __future__ import annotations

import json
import secrets
from urllib.parse import urlsplit

from fastapi import APIRouter, Depends, HTTPException, Request, Response
from starlette.concurrency import run_in_threadpool

from server import attention, loom, loom_connectors, loom_planner as planner, loom_repo as repo, security, store
from server.loom_client import LocalEngine, LoomError, enabled, readiness


def owner(request: Request, response: Response):
    ok, code, message = security.api_access(request)
    if not ok:
        raise HTTPException(code, message)
    origin = request.headers.get("origin")
    if origin and urlsplit(origin).netloc != request.headers.get("host"):
        raise HTTPException(403, "foreign_origin")
    op = request.path_params.get("action", "read")
    if op not in {"read", "draft", "validate", "gaps", "explain", "simulate", "propose", "shadow",
                  "version", "bind", "event", "run", "control", "install-inbox", "inbox-rule", "inbox-parameters", "inbox-preview",
                  "prepare-approval", "select-approval", "managed-template", "try-binding", "select-execution", "detach",
                  "save-block", "inspect-delivery", "browser-plan", "browser-replay", "sequence-plan", "sequence-replay",
                  "http-plan", "http-replay", "http-sequence-replay", "http-action-replay"}:
        raise HTTPException(404, "unknown_operation")
    security.require_owner_decision(request, "atomloom." + op)
    response.headers["Cache-Control"] = "no-store"


router = APIRouter(prefix="/api/atomloom", dependencies=[Depends(owner)])


def http_error(exc: LoomError):
    code = {"not_found": 404, "stale": 409, "conflict": 409, "expired": 409,
            "policy_denied": 403, "disabled": 503, "host_unavailable": 503, "host_upgrade_required": 503,
            "limit": 413, "model_unavailable": 503, "incompatible": 503}.get(exc.code, 422)
    security.audit("atomloom", ok=False, status_code=code, error=exc.code)
    detail = {"code": exc.code, "field": exc.node}
    if exc.stage in {"lookup", "parse", "compile", "inputs", "policy"}:
        detail.update(stage=exc.stage, message=exc.message)
    return HTTPException(code, detail)


def checked(fn, *args):
    try:
        return fn(*args)
    except LoomError as exc:
        raise http_error(exc) from exc
    except store.RevisionConflict as exc:
        raise HTTPException(409, "stale") from exc
    except (KeyError, ValueError, TypeError, RecursionError, OverflowError) as exc:
        raise HTTPException(422, "invalid_input") from exc
    except OSError as exc:
        raise HTTPException(503, "storage_unavailable") from exc


def required():
    if not enabled():
        raise LoomError("disabled")


def _managed_version(name, version):
    from server.approval_skill import is_managed
    return is_managed(name, version)


def managed_templates():
    """Trusted adapters register recipes here. The UI never supplies a path or a handler."""
    from server import approval_skill, inbox_automation
    from functools import partial
    return {"oms-mr-approve-v2": dict(skill=approval_skill.NAME, legacy=True,
                                      example=approval_skill.template_v2,
                                      prepare=inbox_automation.prepare_approval,
                                      select=inbox_automation.select_approval),
            "oms-mr-approve-v3": dict(skill=approval_skill.NAME, legacy=True,
                                      example=approval_skill.template_v3,
                                      prepare=partial(inbox_automation.prepare_approval, recipe=approval_skill.template_v3),
                                      select=inbox_automation.select_approval),
            "oms-mr-approve-v4": dict(skill=approval_skill.NAME, generation=approval_skill.generation,
                                      editor_min_generation=2, expanded_generation=4,
                                      dispatcher=inbox_automation.approval_dispatcher,
                                      message_source=("chatzone", "ChatZone"),
                                      previous="oms-mr-approve-v2",
                                      example=approval_skill.template_v4,
                                      has_connectors=approval_skill.has_connectors,
                                      operations=approval_skill.capabilities, ports=approval_skill.ports,
                                      connection_issue=approval_skill.connection_issue,
                                      prepare=partial(inbox_automation.prepare_approval, recipe=approval_skill.template_v4),
                                      select=inbox_automation.select_approval)}


def template_info(bindings):
    from server import config, inbox_rules
    for name, entry in managed_templates().items():
        if entry.get("legacy"):
            continue
        binding = next((b for b in bindings if b["skill"] == entry["skill"]), None)
        definition = None
        current = False
        editor_version = None
        connector_version = None
        editor_generation = 0
        active_generation = 0
        expanded = entry.get("expanded_generation")
        editable = entry.get("editor_min_generation", 1)
        issues = {}
        if binding:
            definition = repo.get("definitions", binding["name"], optional=True)
            if definition and 1 <= binding["version"] <= len(definition["versions"]):
                for v in definition["versions"]:
                    if v["status"] == "archived":
                        continue
                    issue = entry["connection_issue"](v)
                    if issue:
                        issues[v["version"]] = issue
                    else:
                        generation = entry["generation"](v)
                        if generation >= max(editable, editor_generation):
                            editor_version, editor_generation = v["version"], generation
                        if generation == expanded and entry["has_connectors"](v):
                            connector_version = v["version"]
                        if v["version"] == binding["version"] and v["plan"]["hash"] == binding["hash"]:
                            active_generation = generation
                            current = generation >= editable
        preview = None
        if (binding and active_generation and entry.get("message_source")
                and not config.EVAL_REPLAY and not config.DEMO_FORMULA_SKILLS):
            source, label = entry["message_source"]
            rules = [dict(id=r["id"], rev=r.get("rev", 1), name=r.get("name") or r["id"],
                          enabled=r.get("enabled", True)) for r in inbox_rules.load_rules()
                     if r.get("skill") == entry["skill"] and r.get("source") == source and r.get("action") == "skill"]
            if rules:
                preview = dict(source=source, label=label, rules=rules)
        executor = loom_connectors.executor_binding(binding, definition, entry.get("dispatcher"))
        yield dict(skill=entry["skill"], template=entry.get("previous", name), editor_template=name,
                   executor_binding=executor,
                   message_preview=preview,
                   operations=entry["operations"](),
                   ports=entry["ports"](), expanded=active_generation == expanded,
                   expanded_version=editor_version if editor_generation == expanded else None,
                   connector_version=connector_version,
                   current=current, editor_version=editor_version, connection_issues=issues,
                   read_only=config.EVAL_REPLAY)


def summary():
    if not enabled():
        return {"state": "disabled"}
    from server import config, loom_runtime
    bindings = repo.items("skills")
    runs = repo.items("runs")
    definitions = []
    for d in repo.items("definitions"):
        schedules = []
        for b in bindings:
            if b["name"] == d["id"] and b["version"] == d["active"]:
                s = store.read_skill(b["skill"]) or {}
                schedules.append({"skill": b["skill"], "next": s.get("schedule_next")})
        versions = [dict({k: v[k] for k in ("version", "status", "hybrid", "purpose", "inputs")},
                         managed=_managed_version(d["id"], v))
                    for v in d["versions"]]
        definitions.append(dict(id=d["id"], active=d["active"], rev=d["rev"],
                                paused=d["paused"], versions=versions, schedules=schedules))
    return dict(state=readiness(), host_sha256=loom_runtime.managed_host_sha256,
                host_reload=bool(loom_runtime.managed_host_sha256),
                editor_schema=1, draft_receipts=True, binding_preview=True, can_detach=True,
                managed_templates=list(template_info(bindings)), demo=bool(config.DEMO_FORMULA_SKILLS),
                definitions=definitions, model=planner.model_enabled(),
                bindings=[dict({k: b[k] for k in ("skill", "rev", "name", "version", "hash")},
                               **({"inbox_link": True} if "inbox_link" in b else {})) for b in bindings],
                runs=[loom.public(r) for r in runs[:100]], metrics=loom.metrics(runs))


@router.get("")
def index():
    return checked(summary)


@router.get("/atoms")
def atoms():
    return checked(LocalEngine().call, "atoms")


@router.get("/inbox")
def inbox_rules():
    from server import inbox_automation
    return checked(inbox_automation.overview, "skills")


@router.get("/atoms/{key}")
def atom(key: str):
    return checked(lambda: LocalEngine().call("atom", key=key))


@router.get("/catalog")
def catalog():
    return checked(LocalEngine().catalog)


@router.get("/browser-profiles")
def browser_profiles():
    from server import loom_browser
    return checked(loom_browser.profiles)


@router.get("/http-profiles")
def http_profiles():
    from server.loom_http import profiles
    return checked(profiles)


@router.get("/http-examples")
def http_examples():
    """Separate offline workspaces. None is evidence about a bound skill."""
    from server.loom_http import examples
    return checked(examples)


@router.get("/blocks")
def blocks(include_archived: bool = False, in_use: bool = False):
    from server import loom_blocks, loom_connector_examples

    def inventory():
        with repo.LOCK:
            rows = [*loom_connector_examples.library(include_archived=include_archived),
                    *loom_blocks.inventory()]
            if not in_use:
                return rows
            copies = loom_connectors.bound_copies(rows)
        # Host validation can wait on a socket. Do not hold the store lock.
        adapters = {entry["skill"]: entry["dispatcher"] for entry in managed_templates().values()
                    if not entry.get("legacy") and entry.get("dispatcher")}
        loom_connectors.attach_executor(copies, adapters)
        return copies
    return checked(inventory)


@router.get("/blocks/{name}/{version}/activity")
def block_activity(name: str, version: int):
    return checked(loom_connectors.activity, name, version)


@router.get("/connections")
def connections():
    return checked(loom_connectors.connections)


@router.get("/operators")
def operators():
    return checked(LocalEngine().call, "operators")


@router.get("/schema")
def schema():
    return checked(LocalEngine().call, "schema")


@router.get("/templates/{name}")
def example(name: str):
    checked(required)
    if entry := managed_templates().get(name):
        return checked(entry["example"])
    return checked(planner.template, name)


@router.get("/saved/{kind}/{ident}")
def saved_formula(kind: str, ident: str):
    """Read-only, including when execution is disabled. Never infer a task's version from the current skill."""
    def read():
        if kind == "skills":
            binding = repo.get("skills", repo.key(ident), optional=True)
            if not binding or binding["skill"] != ident:
                return None
            name, version, digest = binding["name"], binding["version"], binding["hash"]
        elif kind == "runs":
            run = repo.get("runs", ident)
            name, version, digest = run["name"], run["version"], run["hash"]
        else:
            raise LoomError("not_found")
        definition = repo.get("definitions", name)
        v = repo.version_of(definition, version)
        if v["plan"]["hash"] != digest:
            raise LoomError("stale")
        return dict(formula=name, version=version, hash=digest, document=v["document"], plan=v["plan"],
                    presentation=v.get("presentation", {}),
                    **({"inbox_link": binding["inbox_link"]} if kind == "skills" and "inbox_link" in binding else {}),
                    **({"profile": profile} if (profile := repo.external_profile(v)) else {}),
                    **({"connectors": v["connectors"]} if v.get("connectors") else {}),
                    **({"connector_pins": [{k: pin.get(k) for k in ("name", "hash")}
                                             for pin in v["connector_pins"]]}
                       if kind == "skills" and v.get("connector_pins") else {}),
                    hybrid=v["hybrid"], status=v["status"], paused=definition["paused"])
    return checked(read)


@router.get("/definitions/{name}")
def definition(name: str):
    checked(required)
    return checked(repo.get, "definitions", name)


binding_options = loom.binding_options


@router.get("/binding-options/{skill}")
def skill_options(skill: str):
    return checked(binding_options, skill)


def save_binding(body):
    skill, name, version = body["skill"], body["name"], body["version"]
    mapping, defaults = body["mapping"], body["defaults"]
    hybrid = body.get("hybrid", False)
    encoded = body.get("json_inputs", [])
    if type(hybrid) is not bool or not isinstance(mapping, dict) or not isinstance(defaults, dict):
        raise LoomError("invalid_input")
    if (not isinstance(encoded, list) or not all(isinstance(k, str) and k in mapping for k in encoded)
            or len(set(encoded)) != len(encoded)):
        raise LoomError("invalid_mapping")
    if "inbox_link" in body:
        from server import loom_browser, loom_inbox_browser
        if mapping or encoded or hybrid:
            raise LoomError("invalid_mapping")
        definition = repo.get("definitions", name)
        v = repo.version_of(definition, version)
        args, _ = loom_inbox_browser.example(v, body["inbox_link"], defaults)
        # Compiling can take a socket round trip. Never hold the task lock here.
        plan = loom_browser.inspect_saved(v, args, replay=False)
        loom_inbox_browser.check_ports(v, body["inbox_link"], plan["actions"])
        with repo.LOCK:
            repo.check_rev(repo.get("definitions", name), definition["rev"])
            return repo.bind(skill, name, version, mapping, defaults, body["rev"], inbox_link=body["inbox_link"])
    with repo.LOCK:
        options = binding_options(skill)
        definition = repo.get("definitions", name)
        v = repo.version_of(definition, version)
        if options["blocks"] or _managed_version(name, v):
            raise LoomError("incompatible_skill")
        if repo.external_profile(v) and (options["event_only"] or (store.read_skill(skill) or {}).get("run_mode") == "schedule"):
            raise LoomError("incompatible_skill")
        if not encoded and mapping == {"event": "event"} and v["inputs"] == {"event": "object"}:
            if options["event_inputs_required"]:
                raise LoomError("event_inputs_required", options["event_inputs_required"][0])
            if v["scope"]:
                raise LoomError("invalid_mapping")
        else:
            if options["event_only"] or options["runner"] != "any":
                raise LoomError("incompatible_skill")
            kinds = {i["name"]: i["kind"] for i in options["parameters"]}
            shapes = {}
            for field, src in mapping.items():
                if not isinstance(src, str) or src not in kinds:
                    raise LoomError("invalid_mapping", field)
                if field in encoded:
                    if kinds[src] != "string" or v["inputs"].get(field) not in loom.JSON_KINDS:
                        raise LoomError("invalid_mapping", field)
                    kind = v["inputs"][field]
                    shape = {"records": "array", "money": "object"}.get(kind, kind)
                    if shapes.setdefault(src, shape) != shape:
                        raise LoomError("invalid_mapping", field)
                elif v["inputs"].get(field) != kinds[src]:
                    raise LoomError("invalid_mapping", field)
        args = {**{k: v["sample"].get(k) for k in mapping}, **defaults}
        if not loom.applicable(definition, v, args):
            raise LoomError("invalid_mapping")
        return repo.bind(skill, name, version, mapping, defaults, body["rev"], allow_hybrid=hybrid,
                         json_inputs=encoded)


@router.get("/runs/{ident}")
def status(ident: str):
    checked(required)
    run = checked(repo.get, "runs", ident)
    data = loom.public(run, detail=True)
    if run.get("write_intents"):
        from server import approval_evidence
        data["can_inspect_delivery"] = approval_evidence.available(run)
    if run.get("transfer"):
        data["attached"] = checked(loom.result_attached, run)
    data["model_available"] = planner.model_enabled() and not run["models"]
    if run["status"] == "running":
        try:
            active = LocalEngine().call("status", run=ident)
            if active.get("status") == "running":
                completed, total, step = (active.get(k) for k in ("completed", "total", "step"))
                if (type(completed) is int and type(total) is int and total == run.get("total")
                        and 0 <= completed <= total and isinstance(step, str)
                        and (step in run.get("steps", []) or not step and not completed)):
                    data.update(completed=completed, total=total, step=step)
        except LoomError:
            data["reason"] = "host_unavailable"
    return data


def unique(pairs):
    obj = dict(pairs)
    if len(obj) != len(pairs):
        raise ValueError("duplicate")
    return obj


def invalid_number(_):
    raise ValueError("invalid number")


def parse(raw):
    obj = json.loads(raw.decode("utf-8"), object_pairs_hook=unique,
                     parse_constant=invalid_number, parse_float=invalid_number)
    if not isinstance(obj, dict):
        raise LoomError("invalid_input")
    return obj


def decide(body):
    run = repo.get("runs", body["id"])
    repo.check_rev(run, body["rev"])
    if run["status"] != "waiting":
        raise LoomError("stale")
    aid = attention._attention_id("task_clarify", run["task"] + ":clarify")
    attention.act(aid, "answer", note=body["answer"], expected_revision=run["task_rev"])
    return repo.get("runs", body["id"])


def _simulate(body):
    from server.approval_replay import example_trace

    sample = body.get("sample")
    if not isinstance(sample, dict):
        raise LoomError("invalid_input")
    fields = {}
    if "saved" in body:
        # Only the sample may change. Use the reviewed version of each
        # connection even if a newer one is available in the local profile.
        pin = body["saved"]
        if (set(body) != {"saved", "sample"} or not isinstance(pin, dict)
                or set(pin) != {"name", "version", "hash"}):
            raise LoomError("invalid_input")
        v = repo.version_of(repo.get("definitions", pin["name"]), pin["version"])
        if v["plan"]["hash"] != pin["hash"]:
            raise LoomError("version_drift")
        document = v["document"]
        if repo.external_profile(v):
            return repo.replay_profile(v, sample)
        fields.update(expect_plan=pin["hash"], **loom_connectors.fields(v))
    else:
        document = body["document"]
        if "connectors" in body:
            fields["dependencies"] = loom_connectors.resolve(document, body["connectors"])
    response = LocalEngine().call("simulate", document=document, input=sample,
                                  run=secrets.token_hex(16), **fields)
    trace = example_trace(document, sample, response, dependencies=fields.get("dependencies"),
                          links=(v if "saved" in body else body).get("connectors"))
    if trace:
        response["replay"] = trace
    return response


def dispatch(action, b):
    if action in ("install-inbox", "inbox-rule", "inbox-parameters", "inbox-preview"):
        from server import inbox_automation
        if action == "install-inbox":
            return inbox_automation.install()
        if action == "inbox-rule":
            return inbox_automation.save_rule(b)
        if action == "inbox-parameters":
            return inbox_automation.save_parameters(b)
        return inbox_automation.preview(b)
    required()
    if action in ("sequence-plan", "sequence-replay"):
        from server import loom_sequence
        return loom_sequence.inspect(b, replay=action == "sequence-replay")
    if action in ("browser-plan", "browser-replay"):
        from server import loom_browser
        return loom_browser.inspect(b, replay=action == "browser-replay")
    if action == "http-plan":
        from server.loom_http import plan
        return plan(b)
    if action in ("http-replay", "http-sequence-replay", "http-action-replay"):
        from server.loom_http import replay, replay_sequence
        return replay(b) if action == "http-replay" else replay_sequence(b, action=action == "http-action-replay")
    if action == "inspect-delivery":
        from server import approval_evidence
        return approval_evidence.inspect(b)
    if action == "save-block":
        from server import loom_blocks
        return loom_blocks.save(b)
    if action == "managed-template":
        entry = managed_templates().get(b.get("template"))
        op = b.get("action")
        if not entry or entry["skill"] != b.get("skill") or op not in ("prepare", "select"):
            raise LoomError("policy_denied")
        return entry[op]({k: v for k, v in b.items() if k not in {"skill", "template", "action"}})
    if action in ("prepare-approval", "select-approval"):
        from server import inbox_automation
        if action == "prepare-approval":
            return inbox_automation.prepare_approval(b)
        return inbox_automation.select_approval(b)
    if action == "try-binding":
        if set(b) != {"skill", "rev", "inputs"} or not isinstance(b["inputs"], dict):
            raise LoomError("invalid_input")
        return loom.try_binding(b["skill"], b["rev"], b["inputs"])
    if action == "select-execution":
        if (set(b) - {"rule_id"} != {"skill", "rev", "inputs"} or not isinstance(b["inputs"], dict)
                or "rule_id" in b and (not isinstance(b["rule_id"], str) or not b["rule_id"])):
            raise LoomError("invalid_input")
        return planner.explain_execution(b["skill"], b["rev"], b["inputs"], rule_id=b.get("rule_id"))
    if action == "validate":
        if "document" not in b or set(b) - {"document", "inputs", "sample", "expected", "connectors"}:
            raise LoomError("invalid_input", "$", stage="parse",
                            message="expected document with optional inputs or sample")
        supplied = [k for k in ("inputs", "sample") if k in b]
        if len(supplied) > 1 or (supplied and not isinstance(b[supplied[0]], dict)):
            raise LoomError("invalid_input", "inputs", stage="inputs",
                            message="expected one input object")
        bundle = loom_connectors.resolve(b["document"], b.get("connectors", []))
        return LocalEngine().validate(b["document"], inputs=b[supplied[0]] if supplied else None,
                                      dependencies=bundle)
    if action in ("explain", "gaps"):
        return LocalEngine().call(action, document=b["document"])
    if action == "simulate":
        return _simulate(b)
    if action == "propose":
        return planner.propose(b["description"])
    if action == "draft":
        if (set(b) - {"document", "sample", "expected", "rev", "purpose", "presentation", "save_id", "connectors", "http", "browser"}
                or not isinstance(b.get("purpose", ""), str)):
            raise LoomError("invalid_input")
        return repo.draft(b["document"], b["sample"], b["expected"], b["rev"],
                          purpose=b.get("purpose", ""), presentation=b.get("presentation", {}),
                          **{k: b[k] for k in ("save_id", "connectors", "http", "browser") if k in b})
    if action == "shadow":
        return repo.shadow(b["tasks"], b["rev"])
    if action == "version":
        if b["action"] != "test":
            d = repo.get("definitions", b["name"])
            if _managed_version(d["id"], repo.version_of(d, b["version"])):
                raise LoomError("policy_denied")
        return repo.revise(b["name"], b["version"], b["rev"], b["action"])
    if action == "detach":
        if set(b) != {"skill", "rev"} or not isinstance(b["skill"], str):
            raise LoomError("invalid_input")
        return repo.detach(b["skill"], b["rev"])
    if action == "bind":
        return save_binding(b)
    if action in ("run", "event"):
        if action == "event":
            run = loom.submit_event(b["command"], b["name"], b["version"], b["inputs"])
        else:
            text = b.get("text", "")
            if not isinstance(text, str) or len(text) > 4096:
                raise LoomError("invalid_input")
            run = loom.start(b["name"], b["version"], b["inputs"], b["command"], text=text)
        return loom.public(run, detail=True)
    if action == "control":
        if b["action"] == "answer":
            run = decide(b)
        elif b["action"] == "recover":
            run = loom.recover(b["id"], b["rev"])
        elif b["action"] in ("pause", "stop", "resume", "reason"):
            run = loom.control(b["id"], b["rev"], b["action"])
        else:
            raise LoomError("policy_denied")
        return loom.public(run, detail=True)
    raise LoomError("not_found")


async def request_body(request: Request):
    if request.headers.get("content-type", "").split(";")[0].strip() != "application/json":
        raise HTTPException(415, "json_required")
    buf = bytearray()
    async for part in request.stream():
        if len(buf) + len(part) > 1 << 20:
            raise HTTPException(413, "limit")
        buf.extend(part)
    return checked(parse, buf)


@router.post("/{action}")
async def command(action: str, request: Request):
    return await run_in_threadpool(checked, dispatch, action, await request_body(request))
