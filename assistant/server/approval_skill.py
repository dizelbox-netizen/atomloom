"""Private input contract of the OMS approval skill."""
from __future__ import annotations

import json
from functools import lru_cache
from copy import deepcopy
from pathlib import Path
import re

from server.loom_client import LoomError

NAME = "oms-mr-approve"
TEAM = "oms-local"
# Ordered, trusted operations of the adapter, separate from the legacy
# three-item public receipt. Each requires one request from the running plan.
STEPS = {
    "inspect_post": ("chatzone.inspect", "read"),
    "open_mr": ("safari.open", "read"),
    "find_approve": ("safari.inspect", "read"),
    "click_approve": ("safari.approve", "external"),
    "confirm_approval": ("safari.verify", "read"),
    "react_approved": ("chatzone.approved", "external"),
    "resolve_inbox": ("inbox.resolve", "write"),
}
# Preserve the legacy receipt order using the actual dispatcher contract.
ACTIONS = [action for action, effect in STEPS.values() if effect in ("external", "write")]
CAPABILITIES = frozenset("assistant." + step for step in STEPS)
# The standalone plan requests a fresh MR snapshot and separate reads of
# reactions. Keep v2's atom capabilities and historical receipts unchanged.
REQUEST_STEPS = {
    **{key: value for key, value in STEPS.items() if key != "confirm_approval"},
    "read_mr": STEPS["confirm_approval"],
    "list_reactions": ("chatzone.inspect_reactions", "read"),
    "verify_reaction": ("chatzone.verify", "read"),
}
PORTS = {
    "inspect_post": "messaging.check_post", "open_mr": "browser.open",
    "find_approve": "browser.find_button", "click_approve": "browser.click_once",
    "read_mr": "gitlab.read_merge_request", "react_approved": "messaging.ensure_reaction",
    "resolve_inbox": "inbox.archive",
}
INTEGRATIONS = frozenset(PORTS.values())
SOURCE = "urn:assistant:chatzone"
PROJECT = re.compile(r"[A-Za-z0-9_][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_][A-Za-z0-9_.-]*)+")
# A single canonical target, optionally wrapped in Markdown or angle brackets.
# Do not interpret a valid prefix as an MR when the URL has an unsafe suffix.
_MR = re.compile(r"(?:^|(?<=[\s<(\[\"“«]))https://gitlab\.ozon\.ru/("
                 + PROJECT.pattern + r")/-/merge_requests/([1-9][0-9]{0,11})(?:/diffs)?/?"
                 r"(?=$|[\s>)\]\"”»]|[.,;!?](?=$|[\s>)\]\"”»]))")
CONSENT = ("Скил может одобрить MR без проверки кода, поставить реакцию approved "
           "и закрыть входящее. Список проектов задаётся отдельно для каждой группы условий.")


@lru_cache(maxsize=4)
def _recipe(number):
    # Keep the authorization baseline immutable for the lifetime of this process.
    if number == 4:
        from server.approval_formula import template
        return template()
    filename = "flow.json" if number == 1 else f"flow-v{number}.json"
    return json.loads((Path(__file__).with_name("skills") / NAME / filename).read_text())


def template_v1():
    """The original four checks, only for existing bindings and replay."""
    return deepcopy(_recipe(1))


def template_v2():
    return deepcopy(_recipe(2))


def template_v3():
    return deepcopy(_recipe(3))


def template_v4():
    return deepcopy(_recipe(4))


def has_connectors(version):
    """A legacy flat graph or one unrelated extra block is not a connected recipe."""
    links = version.get("connectors") or []
    pins = version.get("connector_pins") or []
    return (len(links) == len(pins) and all(pin.get("name") == link["name"] for link, pin in zip(links, pins))
            and all(link in links for link in _recipe(4)["connectors"]))


def bound_operations(links, dependencies):
    """Associate the exact checked copies with the adapter's permitted requests."""
    from server import approval_blocks, loom_connector_examples
    names = set(approval_blocks.ACTIONS.values())
    if not any(link.get("name") in names for link in links):
        return {}  # Older flat recipes and archived connector groups.
    if len(links) != len(dependencies):
        raise LoomError("connector_mismatch", "connectors")
    by_name = {link["name"]: (link, pin, doc) for link, (pin, doc) in zip(links, dependencies)
               if link["name"] in names}
    expected = {link["name"]: link for link in _recipe(4)["connectors"]}
    operations = {}
    for step, name in approval_blocks.ACTIONS.items():
        link, pin, doc = by_name.get(name, (None, None, None))
        block = loom_connector_examples.builtin(name)
        if (link != expected[name] or pin["name"] != name or doc != block["document"]):
            raise LoomError("connector_mismatch", name)
        operations[step] = {k: block[k] for k in ("connector", "name", "version", "title")}
    return operations


def ports():
    """Expose adapter identities only. A recipe caption belongs to its own step."""
    recipe = _recipe(3)
    nodes = {node["id"]: node for node in recipe["document"]["steps"]}
    return [dict(atom=nodes[step]["use"], step=step, action=op,
                 effect=STEPS.get(step, ("", "read"))[1])
            for step, op in PORTS.items()]


def capabilities():
    """The host reads a receipt. The registered adapter may have its own effect."""
    nodes = {node["id"]: node for node in _recipe(2)["document"]["steps"]}
    return [dict(atom=nodes[step]["use"], step=step, action=action, effect=effect)
            for step, (action, effect) in STEPS.items()]


def is_managed(name, version):
    # Renaming a copy of the approval protocol must not turn a request
    # for the next action into a successful task receipt.
    doc = version.get("document") or {}
    protocol = ({"event", "policy", "observations"} <= doc.get("inputs", {}).keys()
                and {"allowed", "request", "confirmed", "reacted", "resolved"} <= doc.get("outputs", {}).keys()
                and {"inspect_post", "find_approve", "click_approve", "resolve_inbox"}
                <= {step["id"] for step in doc["steps"]})
    return name == NAME or protocol or any(
        node["atom"]["name"] in CAPABILITIES | INTEGRATIONS or node["atom"]["name"] == "assistant.approval_plan"
        for node in version["plan"]["nodes"])


def generation(version):
    """Keep all required checks and effects intact when adding pure calculations."""
    from server import loom_repo as repo
    scope = version["scope"]
    if not scope:
        number = 4 if "observations" in version["document"]["inputs"] else 1
        base = _recipe(number)["document"]
    elif scope == sorted(CAPABILITIES):
        number, base = 2, _recipe(2)["document"]
    elif scope == sorted(INTEGRATIONS):
        number, base = 3, _recipe(3)["document"]
    else:
        raise LoomError("policy_denied", "scope")
    doc = version["document"]
    if repo.key(doc) == repo.key(base):
        return number
    if (set(doc) != set(base) or any(doc[k] != base[k] for k in ("name", "schema", "inputs"))):
        raise LoomError("policy_denied", "inputs")
    for name, link in base["outputs"].items():
        if doc["outputs"].get(name) != link:
            raise LoomError("policy_denied", "outputs." + name)
    required = {s["id"]: s for s in base["steps"]}
    steps = {s["id"]: s for s in doc["steps"]}
    nodes = {n["id"]: n for n in version["plan"]["nodes"]}
    if len(steps) != len(doc["steps"]) or nodes.keys() != steps.keys():
        raise LoomError("policy_denied", "steps")
    for ident, original in required.items():
        # A new dependency may block a sensitive step, but cannot replace
        # its inputs, its operation or the checks that precede it.
        actual = dict(steps.get(ident, {}))
        extra = actual.pop("depends_on", [])
        before = dict(original)
        previous = before.pop("depends_on", [])
        if (repo.key(actual) != repo.key(before) or not set(previous).issubset(extra)
                or any(k not in steps or k in required and k not in previous for k in extra)):
            raise LoomError("policy_denied", ident)
    for ident in steps.keys() - required.keys():
        node = nodes[ident]
        if number == 4 and node.get("plans"):
            raise LoomError("policy_denied", ident)
        for atom in (node["atom"], *(node.get("targets") or {}).values()):
            if (atom.get("effect") != "pure" or atom.get("capabilities")
                    or number == 4 and atom["name"].startswith(("assistant.", "host."))
                    or number == 3 and atom["name"] in {"assistant.approval_plan", "assistant.match_channel",
                                                        "assistant.match_sender", "assistant.match_repository"}):
                raise LoomError("policy_denied", ident)
    return number


def connection_issue(version):
    """Explain why a saved draft cannot become an authorized inbox recipe."""
    from server import loom_repo as repo
    try:
        number = generation(version)
    except LoomError as exc:
        return "Изменены обязательные проверки, входы или действия. Проверьте поле " + (exc.node or "steps") + "."
    case = _recipe(number)
    if number == 4:
        names = {link["name"] for link in case["connectors"]}
        linked = [link for link in version.get("connectors", []) if link.get("name") in names]
        if linked and (len(linked) != len(names) or not has_connectors(version)):
            return "Восстановите все операции внешних систем и их связи с шагами формулы."
    if repo.key(version["sample"]) != repo.key(case["sample"]):
        return "Для подключения восстановите исходный пример проверки. Свои данные можно проверять отдельно."
    if any(k not in version["expected"] or repo.key(version["expected"][k]) != repo.key(v)
           for k, v in case["expected"].items()):
        return "Восстановите обязательные поля эталона. Собственные результаты можно добавить к ним."
    return ""


def review(text, direct=None):
    """A unique valid MR link is the signal, not the surrounding prose.

    The rule and the trusted worker still enforce source, member, project and
    message freshness before AtomLoom can execute any effect.
    """
    links = {(m[1], m[2]) for m in _MR.finditer(text)}
    if len(links) != 1:
        return {}
    project, iid = next(iter(links))
    if ".." in project:
        return {}
    return dict(repository=project, iid=iid, request=True,
                url=f"https://gitlab.ozon.ru/{project}/-/merge_requests/{iid}")


def validate(rule):
    from server import inbox_triggers as predicates
    # A rule may narrow a privileged skill, never remove its safety boundaries.
    if rule["source"] != "chatzone":
        raise ValueError("Для этого скила выберите Чатзон.")
    for group in rule["groups"]:
        if not (TEAM in predicates.exact(group, "member_of")
                and predicates.exact(group, "repository")
                and ("direct" in predicates.exact(group, "channel_type") or predicates.exact(group, "channel"))
                and "true" in predicates.exact(group, "review")):
            raise ValueError("Для апрува в каждой группе нужны директ или точный канал, "
                             "участие в ~oms-local, ссылка на MR и точный список проектов.")


def parameters(guard):
    """Only editable when a simple project list represents the entire guard."""
    from server import inbox_triggers as predicates
    if not guard:
        return {"repositories": []}
    simple = (len(guard) == 2 and "true" in predicates.exact(guard, "review")
              and bool(predicates.exact(guard, "repository")))
    return {"repositories": sorted(predicates.exact(guard, "repository")), "locked": not simple}


def conditions(values):
    if not isinstance(values, dict) or set(values) != {"repositories"}:
        raise LoomError("invalid_input")
    names = values["repositories"]
    if not isinstance(names, list) or not 1 <= len(names) <= 50 or not all(
            isinstance(s, str) and len(s) <= 300 and PROJECT.fullmatch(s)
            and ".." not in s for s in names):
        raise LoomError("invalid_projects")
    return [dict(field="repository", op="in", value=", ".join(dict.fromkeys(names))),
            dict(field="review", op="equals", value="true")]


def validate_field(field, op, parts):
    if field == "repository" and op in ("in", "equals") and not all(
            PROJECT.fullmatch(p) and ".." not in p for p in parts):
        raise ValueError("Укажите пути проектов GitLab, например group/project.")
    if field == "review" and (op not in ("equals", "not_equals") or parts not in (["true"], ["false"])):
        raise ValueError("Выберите значение из списка.")


def read_field(field, item, body):
    target = review(item.get("body") or "")
    if field == "repository":
        return [target["repository"]] if target else []
    return [str(bool(target))]


def event_data(item):
    return review(item.get("body") or "")


def legacy_groups(rule):
    """Convert pre-builder routing without widening an existing authorization."""
    if "groups" in rule:
        return rule["groups"]
    if "field" in rule:
        return [[{k: rule[k] for k in ("field", "op", "value")}]]
    common = [dict(field="member_of", op="equals", value=rule["team"])]
    if rule["repositories"]:
        common += [dict(field="repository", op="in", value=", ".join(rule["repositories"])),
                   dict(field="review", op="equals", value="true")]
    groups = []
    if rule["direct"]:
        groups.append([dict(field="channel_type", op="equals", value="direct"), *common])
    if rule["channels"]:
        groups.append([dict(field="channel", op="in", value=", ".join(rule["channels"])), *common])
    return groups


def approval_summary(run, reason=""):
    e = run.get("evidence", {})
    lines = [f"MR !{e['iid']} · {e['repository']}"] if e.get("iid") else []
    if e.get("approval") and e.get("verified") is not False:
        label = "Уже одобрен владельцем" if e["approval"] == "existing" else "Апрув владельца подтверждён"
        lines.append(f"{label} · SHA {e['sha']}")
    else:
        lines.append("Подтверждения апрува нет.")
    lines.append("Реакция approved подтверждена." if e.get("reaction") else "Подтверждения реакции нет.")
    lines.append("Входящее решено." if e.get("resolved") else "Закрытие входящего не подтверждено.")
    if reason:
        why = {"no_button": "Нет доступной кнопки Approve", "wrong_account": "Открыта другая учётная запись",
               "reaction_failed": "Чатзон не подтвердил реакцию", "review_changed": "Изменилась версия MR",
               "not_open": "MR закрыт или в черновиках", "unknown_outcome": "Исход действия неизвестен",
               "message_changed": "Исходное сообщение изменилось", "safari_unavailable": "Safari недоступен"}
        lines.append("Остановлено. " + why.get(reason, reason) + ". Автоматического повтора не будет.")
    return "\n\n".join(lines)


def is_approval_receipt(task, result):
    """Only the exact completion receipt for this pinned inbox event is free of report data."""
    if (task.get("skill") != NAME or task.get("source") != "skill"
            or task.get("runner") != "fastpath" or not task.get("loom_run")):
        return False
    pin, event = task.get("formula_pin"), task.get("inbox_event")
    if (not isinstance(pin, dict) or pin.get("formula") != NAME
            or not isinstance(event, dict) or event.get("source") != SOURCE):
        return False
    data = event.get("data")
    if not isinstance(data, dict):
        return False
    iid, project = data.get("iid"), data.get("repository")
    if (not isinstance(iid, str) or not re.fullmatch("[1-9][0-9]{0,11}", iid)
            or not isinstance(project, str) or not PROJECT.fullmatch(project) or ".." in project):
        return False
    sha = re.search(r" · SHA ([0-9a-f]{40}(?:[0-9a-f]{24})?)\n", result)
    if not sha:
        return False
    evidence = dict(iid=iid, repository=project, sha=sha[1], reaction=True, resolved=True)
    return any(result == approval_summary({"evidence": dict(evidence, approval=kind)})
               for kind in ("approved", "existing"))
