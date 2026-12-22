"""Routing and skill parameters share one revision, but have separate editing APIs.

The trusted server registers policies. A skill file or browser cannot grant
itself an effect by supplying a name, a prompt, an input or a consent label.
"""
from __future__ import annotations

from dataclasses import dataclass
from typing import Callable

from server import approval_skill
from server.loom_client import LoomError


@dataclass(frozen=True)
class SkillPolicy:
    source: str
    consent: str
    fields: frozenset[str]
    validate_field: Callable[[str, str, list], None]
    read_field: Callable[[str, dict, str], list]
    event_data: Callable[[dict], dict]
    validate: Callable[[dict], None]
    parameters: Callable[[list], dict]
    conditions: Callable[[dict], list]


POLICIES = {
    approval_skill.NAME: SkillPolicy(
        source="chatzone",
        consent=approval_skill.CONSENT,
        fields=frozenset({"repository", "review"}),
        validate_field=approval_skill.validate_field,
        read_field=approval_skill.read_field,
        event_data=approval_skill.event_data,
        validate=approval_skill.validate,
        parameters=approval_skill.parameters,
        conditions=approval_skill.conditions,
    )
}


FIELD_POLICIES = {field: policy for policy in POLICIES.values() for field in policy.fields}


def policy_for(rule):
    return POLICIES.get(rule.get("skill")) if rule.get("action") == "skill" else None


def split(groups, policy):
    routes, guards = [], []
    for group in groups:
        routes.append([c for c in group if c["field"] not in policy.fields])
        guards.append([c for c in group if c["field"] in policy.fields])
    return routes, guards


def route_view(rule):
    """Only expose source conditions and references to the previous groups."""
    policy = policy_for(rule)
    if not policy:
        return rule
    routes, guards = split(rule["groups"], policy)
    return dict(rule, groups=routes, group_refs=list(range(len(routes))),
                configured=all(guards))


def parameters_view(rule):
    policy = policy_for(rule)
    if not policy:
        return rule
    routes, guards = split(rule["groups"], policy)
    return dict(rule, groups=routes, parameters=[policy.parameters(g) for g in guards])


def restore(body, old):
    """Never infer a union of permissions when groups differ or are reordered."""
    refs = body.pop("group_refs", None)
    body.pop("configured", None)
    policy = policy_for(body)
    if not policy:
        return
    if body.get("source") != policy.source:
        raise LoomError("wrong_source")
    routes, supplied = split(body["groups"], policy)
    if any(supplied):
        raise LoomError("invalid_input")
    guards = []
    if old and old.get("skill") == body.get("skill"):
        _, guards = split(old["groups"], policy)
    if refs is None:
        refs = [None] * len(routes)
    if not isinstance(refs, list) or len(refs) != len(routes):
        raise LoomError("invalid_input")
    for route, ref in zip(routes, refs):
        if ref is not None:
            if type(ref) is not int or not 0 <= ref < len(guards):
                raise LoomError("stale")
            route.extend(guards[ref])
        elif guards and all(g == guards[0] for g in guards):
            route.extend(guards[0])
        elif body.get("enabled"):
            raise LoomError("configure_skill")
    body["groups"] = routes


def configure(rule, values):
    policy = policy_for(rule)
    if not policy or not isinstance(values, list) or len(values) != len(rule["groups"]):
        raise LoomError("invalid_input")
    routes, previous = split(rule["groups"], policy)
    for group, old, settings in zip(routes, previous, values):
        if policy.parameters(old).get("locked"):
            raise LoomError("complex_scope")
        group.extend(policy.conditions(settings))
    return dict(rule, groups=routes, enabled=False)
