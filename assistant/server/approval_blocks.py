"""Reusable request builders and the original pinned approval connector versions."""
from __future__ import annotations

from copy import deepcopy
from urllib.parse import quote


# The adapter dispatches these nine requests. Conditions and receipt checks
# remain ordinary visible atoms in the calling formula.
ACTIONS = {
    "inspect_post": "chatzone-read-post",
    "open_mr": "safari-open-page",
    "find_approve": "safari-find-button",
    "click_approve": "safari-click-button",
    "read_mr": "gitlab-read-mr",
    "list_reactions": "chatzone-list-reactions",
    "react_approved": "chatzone-add-reaction",
    "verify_reaction": "chatzone-verify-reaction",
    "resolve_inbox": "inbox-archive-item",
}


# Local step IDs are independent of the skill. The right hand side is the
# exact copy in the caller; even the order of the original atoms is retained.
_CALLS = {
    "inspect_post": ("ChatZone", "Прочитать сообщение", dict(
        segment="cz_get_segment", path="cz_get_path", get="cz_get_request", request="inspect_post")),
    "open_mr": ("Safari", "Открыть страницу по ссылке", dict(request="open_mr")),
    "find_approve": ("Safari", "Найти кнопку на странице", dict(request="find_approve")),
    "click_approve": ("Safari", "Нажать найденную кнопку", dict(page="click_url", request="click_approve")),
    "read_mr": ("GitLab", "Прочитать merge request", dict(
        project="gl_get_project", base="gl_get_base", prefix="gl_get_prefix",
        number="gl_get_number", path="gl_get_path", request="gl_get_request")),
    "list_reactions": ("ChatZone", "Прочитать реакции на сообщение", dict(
        post_path="post_path", path="reactions_path", get="reactions_get", request="list_reactions")),
    "react_approved": ("ChatZone", "Добавить реакцию к сообщению", dict(
        post="cz_post_post", author="cz_post_owner", reaction="cz_post_reaction",
        post_request="cz_post_request", request="react_approved")),
    "verify_reaction": ("ChatZone", "Повторно прочитать реакции", dict(request="verify_reaction")),
    "resolve_inbox": ("Входящие", "Перенести сообщение в архив", dict(request="resolve_inbox")),
}

# External references and skill-specific constants both become input ports.
# A browser selector, action label or emoji never enters a reusable document.
_PORTS = {
    "steps.post_input": ("post_id", "ID сообщения"),
    "steps.url": ("url", "Адрес страницы"),
    "steps.obs_target": ("target", "Найденная кнопка и данные страницы"),
    "steps.project_input": ("project", "Путь к проекту"),
    "steps.iid_number": ("iid", "Номер MR в проекте"),
    "steps.inspect_post": ("post_request", "Запрос с путём к сообщению"),
    "steps.post": ("post_id", "ID сообщения"),
    "steps.owner": ("user_id", "ID автора реакции"),
    "steps.reactions_get": ("get", "Запрос на чтение реакций"),
    "steps.item": ("item_id", "ID входящего сообщения"),
    "open_mr.object": ("options", "Браузер и имя операции"),
    "find_approve.object": ("query", "Поиск кнопки · селектор (selector) и допустимые надписи (labels)"),
    "click_url.object": ("options", "Параметры нажатия"),
    "cz_post_reaction.value": ("emoji_name", "Название реакции"),
    "resolve_inbox.object": ("options", "Параметры архивации"),
}

def references(steps):
    """Pin just the request-building atoms, without altering the compiled plan."""
    positions = {s["id"]: i for i, s in enumerate(steps)}
    links = []
    for action, (_, _, ids) in _CALLS.items():
        indices = [positions[k] for k in ids.values()]
        if indices != list(range(indices[0], indices[0] + len(indices))):
            raise ValueError("connector atoms must be contiguous")
        links.append(dict(name=ACTIONS[action], version=1, steps=dict(ids)))
    return links


def blocks():
    """Expose reusable pure requests. Only the authorized adapter performs I/O."""
    from server.approval_skill import template_v4
    case = template_v4()
    steps = {s["id"]: s for s in case["document"]["steps"]}
    values, _ = _examples(case, steps)
    values.update(post_input=values["post"], project_input=values["project"], iid_number=int(values["iid"]),
                  item=values["data"]["item_id"])
    for action, (connector, title, ids) in _CALLS.items():
        name = ACTIONS[action]
        local = {v: k for k, v in ids.items()}
        sample, inputs, captions, atoms, labels = {}, {}, {}, [], {}
        for key, source in ids.items():
            atom = deepcopy(steps[source])
            atom["id"] = key
            for port, link in atom["with"].items():
                ref = link.get("ref")
                if ref and ref.removeprefix("steps.") in local:
                    link["ref"] = "steps." + local[ref.removeprefix("steps.")]
                    continue
                if ref:
                    label = _PORTS[ref]
                    value = values[ref.removeprefix("steps.")]
                elif source + "." + port in _PORTS:
                    label = _PORTS[source + "." + port]
                    value = link["value"]
                elif port == "value" and link["value"] == action:
                    label, value = ("action", "Имя операции у исполнителя"), action
                else:
                    continue
                input_id, caption = label
                captions[input_id] = caption
                sample[input_id] = deepcopy(value)
                inputs[input_id] = {dict: "object", str: "string", int: "int64"}[type(value)]
                atom["with"][port] = {"ref": "inputs." + input_id}
            atoms.append(atom)
            # Keep grouping and the author's labels separate from execution.
            # The editor reads the current atom's contract on every change.
            label = {"group": title}
            if key != "request":
                label["title"] = case["presentation"]["steps"][source]["title"]
            labels[key] = label
        expected = {"request": deepcopy(values[action])}
        outputs = {"request": "Запрос для исполнителя"}
        if action == "read_mr":
            # The caller checks the number and tags the request after the GET is built.
            del expected["request"]["step"]
        if action == "list_reactions":
            expected["get"] = deepcopy(values["reactions_get"])
            outputs["get"] = "Запрос для повторного чтения"
        doc = dict(schema=1, name=name, inputs=inputs, steps=atoms,
                   outputs={k: {"ref": "steps." + k} for k in outputs})
        yield dict(name=name, connector=connector, title=title, rev=0, version=1, builtin=True,
                   document=doc, presentation=dict(inputs=captions, steps=labels, outputs=outputs),
                   sample=sample, expected=expected, outputs={k: "object" for k in outputs})


# Historical versions pin these 13 documents. Keep deriving them from the
# unchanged computation, without including them in the current catalog.
_LEGACY_GROUPS = {
    "data": ("mr-check-channel", "ChatZone", "Проверить канал или личный чат"),
    "author": ("mr-check-sender", "ChatZone", "Проверить автора сообщения"),
    "url": ("mr-check-project", "GitLab", "Сверить проект и ссылку на MR"),
    "trusted": ("mr-check-target", "Правила", "Проверить адресата и разрешить обработку MR"),
    "post_input": ("mr-inspect-post", "ChatZone", "Подготовить проверку исходного сообщения"),
    "open_mr": ("mr-find-approve", "Safari", "Подготовить открытие MR и поиск кнопки Approve"),
    "click_url": ("mr-click-approve", "Safari", "Проверить условия и подготовить одно нажатие Approve"),
    "project_input": ("mr-read-state", "GitLab", "Собрать запрос на чтение MR и одобрений"),
    "after_sha": ("mr-confirm-approval", "GitLab", "Проверить автора одобрения и коммит"),
    "post_path": ("mr-list-reactions", "ChatZone", "Подготовить чтение реакций и найти мою отметку"),
    "cz_post_post": ("mr-approve-reaction", "ChatZone", "Подготовить реакцию approved и проверить ответ"),
    "item": ("mr-resolve-inbox", "Входящие", "Подготовить закрытие входящего и проверить результат"),
    "close": ("mr-next-action", "Правила", "Выбрать одно следующее действие или остановиться"),
}

_REQUESTS = {
    "inspect_post": "Запрос на проверку сообщения в ChatZone",
    "open_mr": "Запрос на открытие ссылки MR в Safari",
    "find_approve": "Запрос на поиск кнопки Approve или «Одобрить»",
    "click_approve": "Запрос на одно нажатие Approve для проверенного коммита",
    "read_mr": "Запрос на чтение MR и одобрений",
    "list_reactions": "Запрос на чтение реакций",
    "react_approved": "Запрос на добавление реакции approved",
    "verify_reaction": "Запрос на проверку реакции после отправки",
    "resolve_inbox": "Запрос на закрытие входящего",
}


def legacy_names():
    return tuple(group[0] for group in _LEGACY_GROUPS.values())


def legacy_references(steps):
    links = []
    for step in steps:
        key = step["id"]
        if key in _LEGACY_GROUPS:
            links.append(dict(name=_LEGACY_GROUPS[key][0], version=1, steps={}))
        links[-1]["steps"][key] = key
    return links


def _examples(case, steps):
    """Expected boundary values in the offline scenario. No engine or adapter calls."""
    from server.approval_replay import example_receipts
    sample = case["sample"]
    post, data = sample["event"]["id"], sample["event"]["data"]
    url, project, iid = data["url"], data["repository"], data["iid"]
    receipts = example_receipts(sample)
    obs = dict(sample["observations"])
    for reply in receipts.values():
        obs.update(reply)
    target = obs["target"]
    inspect = case["expected"]["request"]
    reactions = dict(method="GET", path=inspect["path"] + "/reactions")
    click = dict(step="click_approve", url=url, target=target)
    values = dict(
        sample, observations=obs, data=data, channel=True, owner=sample["policy"]["owner_id"], sender=True,
        url=url, project=project, iid=iid, valid_iid=True, repository=True, post=post, valid_post=True,
        valid_project=True, permitted=True, inspect_post=inspect, obs_inspected=True,
        open_mr=dict(step="open_mr", browser="Safari", url=url), obs_opened=True,
        find_approve=dict(steps["find_approve"]["with"]["object"]["value"], url=url),
        obs_target=target, before_sha=target["sha"], ready=True, existing=False, not_inspected=False, pinned=True,
        click_approve=click, can_click=False, can_read=True,
        read_mr=dict(step="read_mr", method="GET",
                     path=f"/api/v4/projects/{quote(project, safe='')}/merge_requests/{iid}"),
        obs_read=True, obs_mr=obs["mr"], confirmed=True, reactions_get=reactions,
        list_reactions=dict(reactions, step="list_reactions"), obs_listed=True, cz_has_present=True,
        react_approved=dict(step="react_approved", method="POST", path="/api/v4/reactions", body=obs["reactions"][0]),
        obs_submitted=True, verify_reaction=dict(reactions, step="verify_reaction"), obs_checked=True, reacted=True,
        resolve_inbox=dict(step="resolve_inbox", item=data["item_id"]), obs_resolved=True, resolved=True,
    )
    # Show the decision just before the click. The other examples demonstrate
    # successful receipts, including GitLab's independent confirmation.
    ready = dict(values, observations={"clicked": ""}, can_click=True, can_read=False, obs_read=False,
                 confirmed=False, obs_listed=False, obs_submitted=False, obs_checked=False, reacted=False,
                 obs_resolved=False, request=click)
    return values, ready


def legacy_blocks():
    """Extract only references crossing a group boundary as typed inputs and outputs."""
    from server.approval_skill import template_v4
    case = template_v4()
    doc, labels = case["document"], case["presentation"]
    steps = {s["id"]: s for s in doc["steps"]}
    values, ready = _examples(case, steps)
    links = legacy_references(doc["steps"])
    owner = {k: link["name"] for link in links for k in link["steps"]}
    exposed = {link["ref"].removeprefix("steps.") for link in doc["outputs"].values()}
    for key, step in steps.items():
        for port in step["with"].values():
            ref = port.get("ref", "")
            if ref.startswith("steps.") and owner[ref[6:]] != owner[key]:
                exposed.add(ref[6:])

    def caption(key):
        return _REQUESTS.get(key) or labels["inputs"].get(key) or labels["steps"][key]["title"]

    def kind(value):
        return {dict: "object", bool: "bool", str: "string"}[type(value)]

    for link in links:
        ids = link["steps"]
        name, connector, title = _LEGACY_GROUPS[next(iter(ids))]
        example = ready if name in ("mr-click-approve", "mr-next-action") else values
        local = [deepcopy(steps[k]) for k in ids]
        inputs, observations = {}, {}
        for step in local:
            for port in step["with"].values():
                if "ref" not in port:
                    continue
                scope, key = port["ref"].split(".", 1)
                if scope == "steps" and key in ids:
                    continue
                port["ref"] = "inputs." + key
                inputs[key] = doc["inputs"][key] if scope == "inputs" else kind(example[key])
                if key == "observations":
                    field = step["with"]["field"]["value"]
                    observations[field] = example[key][field]
        outputs = {k: {"ref": "steps." + k} for k in ids if k in exposed}
        block = dict(schema=1, name=name, steps=local, inputs=inputs, outputs=outputs)
        presentation = dict(inputs={k: caption(k) for k in inputs}, outputs={k: caption(k) for k in outputs},
                            steps={k: dict(labels["steps"][k], title=caption(k), group=title) for k in ids})
        yield dict(name=name, connector=connector, title=title, rev=0, version=1, builtin=True,
                   document=block, presentation=presentation, outputs={k: kind(example[k]) for k in outputs},
                   sample={k: observations if k == "observations" else example[k] for k in inputs},
                   expected={k: deepcopy(example[k]) for k in outputs})
