"""A pure approval decision. Only the trusted inbox adapter can satisfy a request."""
from __future__ import annotations

from copy import deepcopy

from server.loom_connector_examples import examples


def initial_observations() -> dict:
    """An empty receipt is typed even when its producing step has not run."""
    return dict(inspected=False, opened=False, target={"button": "", "sha": ""}, clicked="",
                read=False, mr={"sha": "", "state": "", "draft": True, "viewer": "", "approvers": []},
                listed=False, reactions=[], submitted=False, checked=False, resolved=False)


def _v(value):
    return {"value": value}


def _s(name):
    return {"ref": "steps." + name}


class _Graph:
    def __init__(self, case):
        doc, labels = case["document"], case["presentation"]
        self.original = {step["id"]: step for step in doc["steps"]}
        self.titles = labels["steps"]
        self.steps = doc["steps"] = doc["steps"][:51]
        self.labels = labels["steps"] = {s["id"]: self.titles[s["id"]] for s in self.steps}
        self.blocks = {b["name"]: b for b in examples()}
        self.group = ""

    def step(self, name, atom, title, *, description="", **ports):
        self.steps.append({"id": name, "use": atom + "@1.0.0", "with": ports})
        self.labels[name] = dict(title=title, group=self.group)
        if description:
            self.labels[name]["description"] = description
        return _s(name)

    def observation(self, name, kind, title):
        return self.step("obs_" + name, "object.get_" + kind, title,
                         object={"ref": "inputs.observations"}, field=_v(name))

    def both(self, name, a, b, title):
        return self.step(name, "logic.and", title, a=a, b=b)

    def choose(self, name, condition, yes, no, title):
        return self.step(name, "logic.choose_object", title, condition=condition, yes=yes, no=no)

    def original_step(self, ident, *, rename=None, refs=None):
        step = deepcopy(self.original[ident])
        step["id"] = rename or ident
        for key, link in step["with"].items():
            if link.get("ref") in (refs or {}):
                step["with"][key] = refs[link["ref"]]
        self.steps.append(step)
        # Reuse the calculation, not its old position in a different recipe.
        self.labels[step["id"]] = dict(self.titles[ident], group=self.group)
        return _s(step["id"])

    def include(self, name, prefix, **inputs):
        """Copy a public document with local step IDs and explicit input links."""
        block = self.blocks["demo-" + name]
        doc = block["document"]
        if inputs.keys() != doc["inputs"].keys():
            raise ValueError("connector input contract changed")

        def remap(link):
            if "value" in link:
                return deepcopy(link)
            scope, key = link["ref"].split(".", 1)
            return deepcopy(inputs[key]) if scope == "inputs" else _s(prefix + key)

        for original in doc["steps"]:
            key = original["id"]
            step = deepcopy(original)
            step["id"] = prefix + key
            step["with"] = {k: remap(link) for k, link in original["with"].items()}
            if "depends_on" in original:
                step["depends_on"] = [prefix + dep for dep in original["depends_on"]]
            self.steps.append(step)
            self.labels[step["id"]] = dict(block["presentation"]["steps"][key],
                                           group=self.group, description=block["connector"] + " · " + block["title"])
        return {key: remap(link) for key, link in doc["outputs"].items()}

    def request(self, name, obj, title, description=""):
        return self.step(name, "object.set_string", title, description=description,
                         object=obj, field=_v("step"), value=_v(name))


def _inspect(g):
    g.group = "Проверить адресата и ссылку"
    for ident in ("trusted", "allowed", "post"):
        g.labels[ident] = dict(g.labels[ident], group=g.group)
    owner = g.step("valid_owner", "text.regex_match", "Проверить мой ID в ChatZone",
                   text=_s("owner"), pattern=_v("^[a-zA-Z0-9_-]+$"))
    post = g.step("valid_post", "text.regex_match", "Проверить ID сообщения",
                  text=_s("post"), pattern=_v("^[a-zA-Z0-9_-]+$"))
    ids = g.both("chat_ids", owner, post, "Оба ID в ChatZone известны?")
    project = g.step("project_path", "text.regex_match", "Проверить путь к проекту GitLab",
                     text=_s("project"), pattern=_v("^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)+$"))
    dots = g.step("double_dot", "text.contains", "Есть ли в пути две точки подряд?",
                  text=_s("project"), part=_v(".."))
    safe = g.step("safe_path", "logic.not", "Исключить пути с двумя точками подряд", a=dots)
    project_ok = g.both("valid_project", project, safe, "Путь к проекту допустим?")
    valid = g.both("valid_target", project_ok, ids, "Проверить адреса ChatZone и GitLab")
    permitted = g.both("permitted", _s("allowed"), valid, "Все правила запуска выполнены?")

    g.group = "Проверить сообщение в ChatZone"
    # All pure branches are evaluated. Keep malformed IDs out of the encoders
    # even when the final decision will discard every request.
    encoded = g.step("post_input", "logic.choose_string", "Передать в адрес только проверенный ID",
                     condition=post, yes=_s("post"), no=_v("invalid"))
    read = g.include("chatzone-get-post", "cz_get_", post_id=encoded)["request"]
    g.request("inspect_post", read, "Сверить исходное сообщение в ChatZone",
              "Перед открытием MR проверить автора, канал и текст сообщения.")
    inspected = g.observation("inspected", "bool", "Сообщение совпало с исходным?")

    g.group = "Открыть MR в Safari и найти кнопку Approve"
    g.step("open_mr", "object.set_string", "Открыть MR в Safari", object=_v({"step": "open_mr", "browser": "Safari"}),
           field=_v("url"), value=_s("url"), description="Открыть проверенную ссылку MR в авторизованном сеансе.")
    opened = g.observation("opened", "bool", "Страница открыта в Safari?")
    query = g.original["find_approve"]["with"]
    g.step("find_approve", "object.set_string", "Найти кнопку Approve на странице MR",
           object=_v({"step": "find_approve", "selector": query["selector"]["value"], "labels": query["labels"]["value"]}),
           field=_v("url"), value=_s("url"), description=g.titles["find_approve"]["description"])
    target = g.observation("target", "object", "Прочитать состояние кнопки и SHA коммита")
    g.original_step("button", refs={"steps.find_approve": target})
    sha = g.original_step("before_sha", refs={"steps.find_approve": target})
    ready = g.original_step("ready")
    existing = g.original_step("existing")
    valid_sha = g.step("valid_before", "text.regex_match", "Проверить SHA перед нажатием",
                       text=sha, pattern=deepcopy(g.original["valid_sha"]["with"]["pattern"]))
    empty = g.step("not_inspected", "logic.equal_object", "Поиск кнопки ещё не запускали?",
                   a=target, b=_v(initial_observations()["target"]))
    trusted = g.both("trusted_post", permitted, inspected, "Подтверждены и правила, и сообщение?")
    in_browser = g.both("in_browser", trusted, opened, "Открыта страница для проверенного сообщения?")
    pinned = g.both("pinned", in_browser, valid_sha, "Коммит проверенной страницы известен?")

    g.group = "Подготовить одно нажатие Approve"
    target_url = g.step("click_url", "object.set_string", "Связать нажатие с адресом MR",
                        object=_v({"step": "click_approve"}), field=_v("url"), value=_s("url"))
    g.step("click_approve", "object.set_object", "Нажать Approve один раз", object=target_url,
           field=_v("target"), value=target, description=g.titles["click_approve"]["description"])
    clicked = g.observation("clicked", "string", "Прочитать результат нажатия")
    untouched = g.step("untouched", "logic.equal_string", "Нажатия ещё не было?", a=clicked, b=_v(""))
    clickable = g.both("clickable", ready, pinned, "Кнопка активна на проверенном коммите?")
    can_click = g.both("can_click", clickable, untouched, "Разрешить единственное нажатие")
    accepted = g.step("click_ok", "logic.in", "Получено подтверждение или одобрение уже было?",
                      text=clicked, set=_v(["approved", "existing"]))
    approved = g.both("clicked_here", ready, accepted, "Получен ответ после доступной кнопки?")
    skipped = g.step("no_click", "logic.in", "Подтвердить, что повторного нажатия не было",
                     text=clicked, set=_v(["", "existing"]))
    prior = g.both("prior_approval", existing, skipped, "Вы уже одобрили этот MR до запуска?")
    known = g.step("approval_seen", "logic.or", "Есть одобрение для независимой проверки?", a=approved, b=prior)
    can_read = g.both("can_read", pinned, known, "Проверить одобрение именно на этом коммите")
    return permitted, inspected, opened, empty, can_click, can_read


def _verify(g, can_read):
    g.group = "Запросить состояние MR и список одобрений"
    project = g.step("project_input", "logic.choose_string", "Использовать проверенный путь проекта",
                     condition=_s("valid_project"), yes=_s("project"), no=_v("invalid"))
    number = g.step("iid_input", "logic.choose_string", "Использовать проверенный номер MR",
                    condition=_s("valid_iid"), yes=_s("iid"), no=_v("0"))
    iid = g.step("iid_number", "integer.parse_decimal", "Прочитать номер MR как число", text=number)
    get = g.include("gitlab-get-mr", "gl_get_", project=project, iid=iid)
    g.request("read_mr", get["request"], "Прочитать MR и список одобрений",
              "В текущем сеансе сравнить коммит до и после чтения списка одобрений.")
    read = g.observation("read", "bool", "Свежий ответ GitLab получен?")
    snapshot = g.observation("mr", "object", "Взять данные MR из ответа GitLab")
    g.group = "Проверить автора одобрения и коммит в GitLab"
    for ident in ("after_sha", "same_commit", "state", "open", "draft", "published", "valid_state",
                  "viewer", "approvers", "approved_by_me", "valid_mr", "valid_sha", "valid_viewer",
                  "valid_ids", "verified_owner", "confirmed"):
        g.original_step(ident, refs={"steps.read_mr": snapshot},
                        rename="snapshot_confirmed" if ident == "confirmed" else None)
    fresh = g.both("fresh_mr", read, can_read, "Ответ получен для проверенного MR?")
    confirmed = g.both("confirmed", fresh, _s("snapshot_confirmed"), "GitLab подтвердил одобрение владельца?")
    return read, confirmed


def _reaction(g, confirmed):
    g.group = "Проверить мою реакцию в ChatZone"
    base = g.step("post_path", "object.get_string", "Взять путь к исходному сообщению",
                  object=_s("inspect_post"), field=_v("path"))
    path = g.step("reactions_path", "text.concat", "Собрать путь к реакциям",
                  left=base, right=_v("/reactions"))
    get = g.step("reactions_get", "object.set_string", "Подготовить GET реакций",
                 object=_v({"method": "GET"}), field=_v("path"), value=path)
    g.request("list_reactions", get, "Прочитать реакции до отправки")
    listed = g.observation("listed", "bool", "Список реакций получен?")
    rows = g.observation("reactions", "records", "Взять последний список реакций")
    fields = dict(post_id=_s("post"), user_id=_s("owner"), emoji_name=_v("approved"))
    present = g.include("chatzone-has-reaction", "cz_has_", reactions=rows, **fields)["present"]

    g.group = "Поставить реакцию и проверить результат"
    post = g.include("chatzone-post-reaction", "cz_post_", **fields)["request"]
    g.request("react_approved", post, "Поставить реакцию approved", "Только если моей реакции ещё нет.")
    submitted = g.observation("submitted", "bool", "Запрос реакции уже отправлен?")
    g.request("verify_reaction", get, "Заново прочитать реакции после отправки")
    checked = g.observation("checked", "bool", "Получен список после отправки?")
    untouched = g.step("not_sent", "logic.not", "Обошлись без отправки?", a=submitted)
    current = g.step("latest", "logic.or", "Список учитывает отправку реакции?", a=untouched, b=checked)
    seen = g.both("seen", listed, present, "Моя реакция есть на исходном сообщении?")
    verified = g.both("reaction_proof", seen, current, "Реакция подтверждена чтением из ChatZone?")
    reacted = g.both("reacted", confirmed, verified, "И одобрение, и реакция подтверждены?")

    g.group = "Закрыть входящее"
    item = g.original_step("item")
    g.step("resolve_inbox", "object.set_string", "Закрыть проверенное входящее",
           object=_v({"step": "resolve_inbox"}), field=_v("item"), value=item)
    closed = g.observation("resolved", "bool", "Входящее перенесено в архив?")
    g.both("resolved", reacted, closed, "Все действия подтверждены?")
    return listed, submitted, checked, reacted, closed


def _route(g, permitted, inspected, opened, empty, can_click, can_read, read, confirmed,
           listed, submitted, checked, reacted, closed):
    """Select one continuation. Later observations fence off earlier writes."""
    g.group = "Выбрать следующий шаг"
    none = _v({})
    close = g.choose("close", reacted, _s("resolve_inbox"), none, "Закрыть входящее только после подтверждений")
    verify = g.choose("after_post", checked, close, _s("verify_reaction"), "После POST только проверить результат")
    send = g.choose("if_missing", submitted, verify, _s("react_approved"), "Исключить повторную отправку реакции")
    done = g.step("reaction_done", "logic.or", "Получен окончательный ответ ChatZone?", a=reacted, b=checked)
    reaction = g.choose("if_listed", done, close, send, "Пропустить отправку, если реакция уже есть")
    chat = g.choose("chat", listed, reaction, _s("list_reactions"), "Сначала запросить реакции")
    follow = g.choose("after_read", confirmed, chat, none, "При отказе GitLab остановиться")
    check = g.choose("check", can_read, _s("read_mr"), none, "Перейти к подтверждению в GitLab")
    click = g.choose("click", can_click, _s("click_approve"), check, "Нажать Approve или проверить готовое одобрение")
    find = g.choose("find", empty, _s("find_approve"), click, "Сначала определить состояние кнопки")
    opened_mr = g.choose("browser", opened, find, _s("open_mr"), "Сначала открыть ссылку в Safari")
    start = g.choose("start", inspected, opened_mr, _s("inspect_post"), "Сначала сверить исходное сообщение")
    after = g.step("reaction_started", "logic.or", "Работа с реакциями уже началась?", a=listed, b=submitted)
    later = g.step("late_stage", "logic.or", "Обработка дошла до проверки реакции?", a=after, b=checked)
    advanced = g.step("advanced", "logic.or", "Завершить работу с кнопкой после чтения MR", a=read, b=later)
    active = g.choose("active", advanced, follow, start, "Не возвращаться к нажатой кнопке")
    pending = g.choose("pending", closed, none, active, "Завершить обработку после архивации")
    g.choose("request", permitted, pending, none, "Вернуть одно разрешённое действие или остановиться")


def template(*, original_groups=False) -> dict:
    """Build an editable, self-contained decision from the existing checks and public examples."""
    from server.approval_blocks import references
    from server.approval_skill import template_v3

    case = template_v3()
    graph = _Graph(case)
    doc, labels = case["document"], case["presentation"]
    doc["inputs"]["observations"] = "object"
    labels["inputs"]["observations"] = "Что уже проверил исполнитель"
    case["sample"]["observations"] = initial_observations()
    start = _inspect(graph)
    read, confirmed = _verify(graph, start[-1])
    reaction = _reaction(graph, confirmed)
    _route(graph, *start, read, confirmed, *reaction)
    labels["outputs"] = dict(channel="Канал разрешён", sender="Автор разрешён", repository="Проект разрешён",
                             allowed="Проверки пройдены", confirmed="GitLab подтвердил одобрение",
                             reacted="ChatZone подтвердил реакцию", resolved="Входящее закрыто",
                             request="Следующее действие исполнителя")
    doc["outputs"] = {k: _s("permitted" if k == "allowed" else k) for k in labels["outputs"]}
    case["expected"] = dict(channel=True, sender=True, repository=True, allowed=True, confirmed=False,
                            reacted=False, resolved=False,
                            request=dict(step="inspect_post", method="GET", path="/api/v4/posts/example"))
    case["connectors"] = references(doc["steps"])
    if not original_groups:
        # The operation now has its own row. Name the adjacent calculations
        # after the decision made by the caller, not after another external call.
        captions = {
            "Открыть MR в Safari и найти кнопку Approve": "Проверить найденную кнопку и коммит",
            "Подготовить одно нажатие Approve": "Проверить условия и результат нажатия",
            "Запросить состояние MR и список одобрений": "Проверить номер MR и ответ GitLab",
            "Поставить реакцию и проверить результат": "Подтвердить реакцию после отправки",
            "Закрыть входящее": "Проверить архивацию входящего",
        }
        for row in labels["steps"].values():
            if row.get("group") in captions:
                row["group"] = captions[row["group"]]
    return case
