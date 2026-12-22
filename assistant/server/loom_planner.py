"""Select an authorized execution path. A generated proposal never activates itself."""
from __future__ import annotations

import json
import os
from datetime import datetime, timezone
from pathlib import Path
from statistics import median

from server import checkpoints, llm, loom_repo as repo, policy, store
from server.approval_skill import is_managed
from server.loom_client import LocalEngine, LoomError
from server.loom_selection import PROPOSAL_SYSTEM, proposal_context


def _observations(binding):
    """Read a bounded tail of this skill's journal, never the global run archive."""
    path = store._skill_dir(binding["skill"]) / "runs.jsonl"
    try:
        with path.open("rb") as stream:
            start = max(0, stream.seek(0, os.SEEK_END) - 8192)
            stream.seek(start)
            lines = stream.read(8192).splitlines()[int(start > 0):]
    except FileNotFoundError:
        return []
    seen, runs = set(), []
    for line in reversed(lines[-12:]):
        try:
            entry = json.loads(line)
        except ValueError:
            continue
        tid = entry.get("task_id") if isinstance(entry, dict) else None
        if not isinstance(tid, str) or not tid or tid in seen:
            continue
        seen.add(tid)
        origin, command = "skill", tid
        if entry.get("trigger") == "inbox" and "inbox_link" in binding:
            command = entry.get("schedule_occurrence")
            if not isinstance(command, str) or not command:
                continue
            origin = "inbox"
        run = repo.get("runs", repo.key(origin, command), optional=True)
        if (run and run.get("task") == tid and run.get("origin") == origin
                and all(run.get(k) == binding[k] for k in ("name", "version", "hash"))
                and run["status"] in ("succeeded", "failed")):
            if origin == "inbox":
                task = store.read_task(tid)
                if (not task or task.get("skill") != binding["skill"] or task.get("loom_run") != run["id"]
                        or task.get("schedule_occurrence") != command or not run.get("browser")):
                    continue
            runs.append({k: run.get(k) for k in ("status", "reason", "verified", "matched_reference", "elapsed_ms")})
    return runs


def choose_execution(binding, definition=None, version=None, args=None, *, task=None, skill=None):
    """Decide between the *one* authorized pin, ordinary routing and owner review.

    Confidence refers to applicability. Even a high-confidence selection still
    has to pass the host, lease, output and goal checks before completion.
    """
    from server import loom

    def stop(reason, message, **facts):
        return dict(mode="wait_owner", confidence="low", reason=reason, message=message, **facts)

    if task:
        try:
            effects = checkpoints.summary(task["id"])
        except checkpoints.CheckpointConflict:
            return stop("unknown_outcome", "Сначала сверьте историю действий задачи.")
        if effects["pending"] or effects["verified"] or task.get("loom_run"):
            return stop("unknown_outcome", "Перед повторным запуском сверьте результат предыдущих действий.")
    if not binding:
        return dict(mode="agent", reason="no_binding", confidence=None,
                    message="Формула не подключена. Задача пойдёт в обычную очередь.")
    v = version
    if (binding["name"] != definition["id"] or definition["active"] != v["version"]
            or binding["version"] != v["version"] or binding["hash"] != v["plan"]["hash"]
            or binding["outputs"] != v["plan"]["outputs"] or not loom.applicable(definition, v, args)):
        return stop("not_applicable", "Проверьте версию, входы и выходы подключённой формулы.")
    if is_managed(definition["id"], v):
        return stop("inbox_event_required", "Этот сценарий запускается только по правилу входящих.")
    atoms = [node["atom"] for node in v["plan"]["nodes"]]
    scope = {cap for atom in atoms for cap in atom.get("capabilities", [])}
    hybrid = "assistant.reason" in scope
    reads = {"assistant.owner", "assistant.reason", "assistant.statuses"}
    profile = repo.external_profile(v)
    if profile == "browser":
        from server import loom_browser
        if scope != set(v["scope"]) or not loom_browser.valid_scope(v, scope):
            return stop("scope_changed", "Проверьте состав и разрешения браузерной формулы.")
    elif profile == "http":
        from server import loom_http_skill
        if scope != set(v["scope"]) or not loom_http_skill.valid_scope(v, scope):
            return stop("scope_changed", "Проверьте состав и разрешения HTTP-формулы.")
    elif (scope != set(v["scope"]) or not scope <= reads
            or any(atom["effect"] != "pure" and
                   not (atom["effect"] == "read" and atom["name"] in scope) for atom in atoms)
            or hybrid != v["hybrid"] or hybrid and binding.get("allow_hybrid") is not True):
        return stop("scope_changed", "Проверьте разрешения формулы и доступ к модели.")
    skill = skill or store.read_skill(binding["skill"])
    if (not skill or skill["name"] != binding["skill"] or not skill["enabled"]
            or profile and skill.get("run_mode", "manual") != "manual"
            or skill["runner"] not in (None, "", "any") or skill["settings"].get("event_only")
            or any(skill.get(k) for k in ("success_criteria", "email_result", "needs"))):
        return stop("incompatible_skill", "Настройки скила не позволяют запустить формулу.")

    # A test, explicit approval and publication are the cold-start evidence.
    # Matching a schema alone says nothing about the quality of the answer.
    actions = {item["action"] for item in definition["history"] if item["version"] == v["version"]}
    shadow = v.get("shadow")
    if (not {"test", "approve", "publish"} <= actions
            or not repo.evidence_matches(v)
            or shadow and shadow["matches"] != shadow["total"]):
        return stop("verification_required", "Проверьте пример и одобрите версию формулы.")
    try:
        runs = _observations(binding)
    except (OSError, LoomError):
        return stop("history_unavailable", "Не удалось проверить историю запусков этой версии.")
    checked = [r for r in runs if r["verified"] and r["status"] == "succeeded"]
    references = sum(r.get("matched_reference") is True for r in checked)
    wrong = sum(r.get("reason") in ("verification_failed", "output_mismatch") for r in runs)
    quality = dict(runs=len(runs), checked=len(checked), matched_reference=references, wrong=wrong)
    if wrong:
        return stop("low_confidence", "Результат этой версии расходился с эталоном или схемой. "
                    "Проверьте и подключите новую версию.", quality=quality)

    # The host reports no price. Only the permitted number of model calls and
    # observed execution time (excluding owner wait time) are knowable here.
    durations = [r["elapsed_ms"] for r in checked if type(r.get("elapsed_ms")) is int and r["elapsed_ms"] >= 0]
    elapsed = median(durations) if durations else None
    estimates = dict(quality=quality, model_calls_limit=int(hybrid), median_elapsed_ms=elapsed,
                     risk="write" if "post" in v.get("http", {}) or "browser.click" in scope else "model" if hybrid else "read" if scope else "pure")
    if hybrid and task and task.get("max_cost_tier") is not None:
        return stop("cost_unknown", "Нельзя подтвердить, что модель уложится в бюджет задачи.", **estimates)
    until = store.skill_active_until(skill)
    if until and (until - datetime.now(timezone.utc)).total_seconds() * 1000 <= (elapsed or 0):
        return stop("time_limit", "Срок действия скила истёк или времени на запуск недостаточно.", **estimates)
    exact = not scope and repo.key(args) == repo.key(v["sample"])
    return dict(mode="hybrid" if hybrid else "formula", confidence="high" if exact else "contract",
                reason="tested_example" if exact else "published_binding",
                message=("На интеллектуальном шаге потребуется ваше решение." if hybrid else
                         "Входы подходят для проверенной версии формулы."), **estimates)


def explain_execution(skill, revision, inputs, *, rule_id=None):
    """Owner preview. Only identifiers, routing reasons and aggregate facts leave the server."""
    from server import loom
    options = loom.binding_options(skill)
    binding = repo.get("skills", repo.key(skill), optional=True)
    repo.check_rev(binding or {"rev": options["binding_rev"]}, revision)
    source = store.read_skill(skill)
    if not source:
        raise LoomError("missing_skill")
    incoming = binding and "inbox_link" in binding
    if rule_id is not None and not incoming:
        raise LoomError("invalid_input", "rule_id")
    if not incoming:
        supplied = store._validated_skill_inputs(source, inputs)
    definition = repo.get("definitions", binding["name"]) if binding else None
    v = repo.version_of(definition, binding["version"]) if binding else None
    if (options["event_only"] or "managed" in options["blocks"]
            or v and v["inputs"] == {"event": "object"} and binding["mapping"] == {"event": "event"}
            and not binding.get("json_inputs")):
        return dict(mode="wait_owner", reason="inbox_event_required", confidence="low",
                    message="Этот сценарий запускается только по правилу входящих.")
    if "disabled" in options["blocks"] or binding and options["blocks"]:
        return dict(mode="wait_owner", reason="incompatible_skill", confidence="low",
                    message="Настройки скила не позволяют запустить формулу.")
    if not binding:
        return choose_execution(None)
    if incoming:
        from server import loom_inbox_browser
        args, resource_id = loom_inbox_browser.preview_inputs(binding, inputs)
    else:
        args = loom._resolve_inputs(binding, v, supplied)
    decision = choose_execution(binding, definition, v, args, skill=source)
    profile = repo.external_profile(v)
    if profile and decision["mode"] == "formula":
        from server import loom_http_skill
        try:
            if incoming:
                scope = loom_inbox_browser.rule_scope(binding, v, rule_id)
                check = loom_http_skill.preflight(binding, v, args, scope=scope, resource_id=resource_id)
                if scope != loom_inbox_browser.rule_scope(binding, v, rule_id):
                    raise LoomError("stale")
            else:
                check = loom_http_skill.preflight(binding, v, args)
        except LoomError as exc:
            decision.update(mode="wait_owner", reason=profile+"_grant_required", confidence="low",
                            message=("Сервис не подтвердил доступ к браузеру для этой версии и этих входов. Браузер не запускался."
                                     if profile == "browser" else
                                     "Сервис не подтвердил разрешение на HTTP для этой версии и этих входов. Сеть не использовалась."))
            if incoming and exc.code in ("inbox_rule_required", "binding_changed", "stale"):
                decision.update(reason="inbox_rule_required",
                                message="Выберите включённое правило входящих для этой привязки. Действия не выполнялись.")
        else:
            decision[profile + "_expires"] = check["expires"]
            decision.update(message="Сервис подтвердил разрешение. Действия ещё не выполнялись.")
    elif decision["mode"] in ("formula", "hybrid"):
        LocalEngine().check_plan(v["document"], binding["hash"])
    repo.check_rev(repo.get("skills", binding["id"]), revision)
    repo.check_rev(repo.get("definitions", definition["id"]), definition["rev"])
    if (store.read_skill(skill) or {}).get("skill") != source["skill"]:
        raise LoomError("stale")
    return dict(decision, formula=definition["id"], version=v["version"], binding_rev=revision)


def template(name="new-open-items"):
    if name == "oms-mr-approve":
        from server import approval_skill
        return approval_skill.template_v4()
    if name == "new-open-items":
        root = Path(__file__).with_name("loom_examples")
        doc, sample, expected = (
            json.loads((root / f"{n}.json").read_text())
            for n in ("flow.loom", "input", "expected"))
        return dict(document=doc, sample=sample, expected=expected)
    if name == "triage":
        case = template()
        doc = case["document"]
        doc["name"] = name
        doc["inputs"]["instruction"] = "string"
        rows = {"ref": "steps.delta"}
        doc["steps"].extend([
            {"id": "prompt", "use": "assistant.review_prompt@1.0.0",
             "with": {"rows": rows, "instruction": {"ref": "inputs.instruction"}}},
            {"id": "review", "use": "assistant.reason@1.0.0",
             "with": {"request": {"ref": "steps.prompt"}}},
            {"id": "check", "use": "assistant.review_check@1.0.0",
             "with": {"rows": rows, "answer": {"ref": "steps.review"}}},
        ])
        doc["outputs"]["triage"] = {"ref": "steps.check"}
        case["sample"]["instruction"] = "Найди новые обращения и объясни, какие срочные"
        case["sample"]["now"][1]["category"] = "сбой оплаты"
        case["sample"]["now"][2]["category"] = "документация"
        case["expected"].update(items=case["sample"]["now"][1:3],
                                triage={"C": "Проверить сразу", "B": "Плановая обработка"})
        return case
    if name not in ("owner-review", "hybrid-review"):
        raise LoomError("not_found")
    step = "assistant.owner" if name == "owner-review" else "assistant.reason"
    doc = {"schema": 1, "name": name, "inputs": {"text": "string"}, "steps": [
        {"id": "clean", "use": "text.trim@1.0.0", "with": {"text": {"ref": "inputs.text"}}},
        {"id": "review", "use": step + "@1.0.0",
         "with": {"request": {"ref": "steps.clean"}}},
        {"id": "answer", "use": "text.trim@1.0.0",
         "with": {"text": {"ref": "steps.review"}}}],
        "outputs": {"answer": {"ref": "steps.answer"}}}
    return dict(document=doc, sample={"text": "  Проверьте учебную заявку  "},
                expected={"answer": "simulated approval" if name == "owner-review"
                          else "simulated interpretation"})


def model_call(system: str, text: str) -> str:
    if not model_enabled():
        raise LoomError("model_unavailable")
    if policy.secret_findings(text):
        raise LoomError("policy_denied")
    if len(text) > 8192:
        raise LoomError("limit")
    try:
        result = llm.chat("", [{"role": "user", "content": text}], system=system,
                          tools=[], temperature=0)
    except Exception as exc:
        raise LoomError("model_unavailable") from exc
    if result.calls or len(result.text) > 32768:
        raise LoomError("invalid_proposal")
    return result.text


def propose(description: str) -> dict:
    if not isinstance(description, str) or not description.strip() or len(description) > 1000:
        raise LoomError("invalid_input")
    engine = LocalEngine()
    prompt, allowed, allowed_ops = proposal_context(description, engine.catalog())
    raw = model_call(PROPOSAL_SYSTEM, prompt)

    def unique(pairs):
        if len(dict(pairs)) != len(pairs):
            raise LoomError("invalid_proposal")
        return dict(pairs)

    try:
        proposal = json.loads(raw, object_pairs_hook=unique)
        doc = proposal["document"]
        if (not isinstance(proposal["sample"], dict) or not isinstance(proposal["expected"], dict)
                or not isinstance(doc["steps"], list) or not 1 <= len(doc["steps"]) <= 24):
            raise LoomError("invalid_proposal")
        for step in doc["steps"]:
            if not isinstance(step, dict) or step["use"] not in allowed:
                raise LoomError("invalid_proposal")
            if "control" in step:
                control = step["control"]
                if not isinstance(control, dict) or control.get("op") not in allowed_ops:
                    raise LoomError("invalid_proposal")
                cases = control.get("cases", {})
                if not isinstance(cases, dict) or any(target not in allowed for target in cases.values()):
                    raise LoomError("invalid_proposal")
        validation = engine.validate(doc, inputs=proposal["sample"])
        if set(proposal["expected"]) != set(validation["plan"]["outputs"]):
            raise LoomError("invalid_proposal")
        return {k: proposal[k] for k in ("document", "sample", "expected")}
    except (KeyError, ValueError, TypeError) as exc:
        raise LoomError("invalid_proposal") from exc


def model_enabled():
    return os.getenv("ASSISTANT_ATOMLOOM_MODEL") == "1"
