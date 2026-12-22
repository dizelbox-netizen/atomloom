"""Standalone schema 1 examples. The results describe requests but never send them."""
from __future__ import annotations

from copy import deepcopy
from functools import lru_cache


def _value(value):
    return {"value": value}


class _Example:
    """Build the editable document and its captions together. Only Go evaluates it."""

    def __init__(self, connector, name, title):
        self.connector, self.title = connector, title
        self.doc = dict(schema=1, name="demo-" + name, inputs={}, steps=[], outputs={})
        self.presentation = dict(inputs={}, steps={}, outputs={})
        self.outputs = {}
        self.sample = {}
        self.expected = {}

    def input(self, key, kind, title, sample):
        self.doc["inputs"][key] = kind
        self.presentation["inputs"][key] = title
        self.sample[key] = sample
        return {"ref": "inputs." + key}

    def step(self, key, atom, title, *, group="", **ports):
        self.doc["steps"].append({"id": key, "use": atom + "@1.0.0", "with": ports})
        label = self.presentation["steps"][key] = {"title": title}
        if group:
            label["group"] = group
        return {"ref": "steps." + key}

    def output(self, key, kind, title, link, expected):
        self.doc["outputs"][key] = link
        self.presentation["outputs"][key] = title
        self.outputs[key] = kind
        self.expected[key] = expected

    def build(self):
        return dict(name=self.doc["name"], connector=self.connector, title=self.title,
                    rev=0, version=1, builtin=True, document=self.doc, presentation=self.presentation,
                    outputs=self.outputs, sample=self.sample, expected=self.expected)


def _message_request():
    f = _Example("ChatZone", "chatzone-get-post", "Собрать запрос на чтение сообщения")
    post = f.input("post_id", "string", "ID сообщения", "post42")
    part = f.step("segment", "url.encode_path_segment", "Закодировать ID для адреса", segment=post)
    path = f.step("path", "text.concat", "Собрать путь к сообщению", left=_value("/api/v4/posts/"), right=part)
    request = f.step("request", "object.set_string", "Подставить путь в запрос GET",
                     object=_value({"method": "GET"}), field=_value("path"), value=path)
    f.output("request", "object", "Запрос для чтения сообщения", request,
             {"method": "GET", "path": "/api/v4/posts/post42"})
    return f.build()


def _message_fields():
    f = _Example("ChatZone", "chatzone-read-post", "Извлечь текст и автора сообщения")
    post = f.input("post", "object", "Ответ на GET сообщения",
                   {"id": "post42", "user_id": "author7", "message": "Проверьте изменения"})
    text = f.step("text", "object.get_string", "Прочитать текст", object=post, field=_value("message"))
    author = f.step("author", "object.get_string", "Прочитать ID автора", object=post, field=_value("user_id"))
    f.output("message", "string", "Текст сообщения", text, "Проверьте изменения")
    f.output("user_id", "string", "ID автора", author, "author7")
    return f.build()


def _reaction_fields(f):
    post = f.input("post_id", "string", "ID сообщения", "post42")
    user = f.input("user_id", "string", "Мой ID в ChatZone", "me17")
    emoji = f.input("emoji_name", "string", "Название реакции без двоеточий", "approved")
    target = f.step("post", "object.set_string", "Указать сообщение",
                    object=_value({}), field=_value("post_id"), value=post)
    owner = f.step("owner", "object.set_string", "Указать автора реакции",
                   object=target, field=_value("user_id"), value=user)
    return f.step("reaction", "object.set_string", "Добавить название реакции",
                  object=owner, field=_value("emoji_name"), value=emoji)


def _my_reaction():
    f = _Example("ChatZone", "chatzone-has-reaction", "Проверить мою реакцию на сообщение")
    rows = f.input("reactions", "records", "Реакции на сообщение", [
        {"post_id": "post42", "user_id": "author7", "emoji_name": "eyes"},
        {"post_id": "post42", "user_id": "me17", "emoji_name": "approved", "create_at": 1000},
    ])
    fields = _reaction_fields(f)
    present = f.step("present", "records.contains_fields", "Найти реакцию с совпадением всех трёх полей",
                     rows=rows, fields=fields)
    f.output("present", "bool", "Моя реакция уже есть", present, True)
    return f.build()


def _reaction_request():
    f = _Example("ChatZone", "chatzone-post-reaction", "Собрать запрос на добавление реакции")
    fields = _reaction_fields(f)
    request = f.step("request", "object.set_object", "Собрать запрос с данными реакции",
                     object=_value({"method": "POST", "path": "/api/v4/reactions"}),
                     field=_value("body"), value=fields)
    f.output("request", "object", "Запрос для добавления реакции", request,
             {"method": "POST", "path": "/api/v4/reactions",
              "body": {"post_id": "post42", "user_id": "me17", "emoji_name": "approved"}})
    return f.build()


def _thread_reply():
    f = _Example("ChatZone", "chatzone-thread-reply", "Подготовить ответ в тред")
    channel = f.input("channel_id", "string", "ID канала", "channel5")
    post = f.input("post_id", "string", "ID сообщения, на которое отвечаем", "post42")
    root = f.input("root_id", "string", "ID начала треда или пустая строка для первого сообщения", "post10")
    text = f.input("message", "string", "Текст ответа", "Спасибо, посмотрю.")
    first = f.step("first", "logic.equal_string", "Проверить, начинается ли тред с этого сообщения",
                   a=root, b=_value(""))
    thread = f.step("thread", "logic.choose_string", "Выбрать ID первого сообщения треда",
                    condition=first, yes=post, no=root)
    target = f.step("channel", "object.set_string", "Указать канал",
                    object=_value({}), field=_value("channel_id"), value=channel)
    reply = f.step("reply", "object.set_string", "Привязать ответ к треду",
                   object=target, field=_value("root_id"), value=thread)
    body = f.step("body", "object.set_string", "Добавить текст ответа",
                  object=reply, field=_value("message"), value=text)
    request = f.step("request", "object.set_object", "Собрать запрос для ответа",
                     object=_value({"method": "POST", "path": "/api/v4/posts"}),
                     field=_value("body"), value=body)
    f.output("request", "object", "Запрос для ответа в тред", request,
             {"method": "POST", "path": "/api/v4/posts",
              "body": {"channel_id": "channel5", "root_id": "post10", "message": "Спасибо, посмотрю."}})
    return f.build()


def _status_request():
    f = _Example("ChatZone", "chatzone-status", "Подготовить смену статуса")
    user = f.input("user_id", "string", "Мой ID в ChatZone", "me17")
    status = f.input("status", "string", "Новый статус (online, away, dnd или offline)", "away")
    allowed = f.step("valid", "logic.in", "Проверить статус по списку допустимых",
                     text=status, set=_value(["online", "away", "dnd", "offline"]))
    segment = f.step("segment", "url.encode_path_segment", "Закодировать ID для адреса", segment=user)
    path = f.step("user", "text.concat", "Собрать путь к профилю", left=_value("/api/v4/users/"), right=segment)
    path = f.step("path", "text.concat", "Добавить путь к статусу", left=path, right=_value("/status"))
    target = f.step("target", "object.set_string", "Подставить путь в запрос PUT",
                    object=_value({"method": "PUT"}), field=_value("path"), value=path)
    account = f.step("account", "object.set_string", "Указать владельца статуса",
                     object=_value({}), field=_value("user_id"), value=user)
    body = f.step("body", "object.set_string", "Указать новый статус",
                  object=account, field=_value("status"), value=status)
    request = f.step("request", "object.set_object", "Собрать запрос", object=target, field=_value("body"), value=body)
    result = f.step("checked", "logic.choose_object", "Вернуть запрос только для допустимого статуса",
                    condition=allowed, yes=request, no=_value({}))
    f.output("valid", "bool", "Статус допустим", allowed, True)
    f.output("request", "object", "Запрос или пустой объект при неверном статусе", result,
             {"method": "PUT", "path": "/api/v4/users/me17/status", "body": {"user_id": "me17", "status": "away"}})
    return f.build()


def _mr_request():
    f = _Example("GitLab", "gitlab-get-mr", "Собрать запрос на чтение MR")
    project = f.input("project", "string", "Путь проекта без домена", "team/service")
    iid = f.input("iid", "int64", "Номер MR внутри проекта", 42)
    valid = f.step("positive", "logic.greater", "Проверить, что номер MR больше нуля", a=iid, b=_value(0))
    part = f.step("project", "url.encode_path_segment", "Закодировать весь путь проекта как один сегмент",
                  segment=project)
    base = f.step("base", "text.concat", "Собрать путь к проекту", left=_value("/api/v4/projects/"), right=part)
    prefix = f.step("prefix", "text.concat", "Добавить раздел merge requests",
                    left=base, right=_value("/merge_requests/"))
    number = f.step("number", "json.encode_int64", "Преобразовать номер MR в строку", value=iid)
    path = f.step("path", "text.concat", "Добавить номер MR", left=prefix, right=number)
    request = f.step("request", "object.set_string", "Подставить путь в запрос GET",
                     object=_value({"method": "GET"}), field=_value("path"), value=path)
    result = f.step("checked", "logic.choose_object", "Вернуть запрос только для положительного номера",
                    condition=valid, yes=request, no=_value({}))
    f.output("valid", "bool", "Номер MR допустим", valid, True)
    f.output("request", "object", "Запрос или пустой объект при неверном номере", result,
             {"method": "GET", "path": "/api/v4/projects/team%2Fservice/merge_requests/42"})
    return f.build()


def _mr_approved():
    f = _Example("GitLab", "gitlab-check-approval", "Проверить моё одобрение текущего коммита")
    mr = f.input("mr", "object", "Свежий ответ GET merge request после проверки одобрений",
                 {"id": 508, "iid": 42, "sha": "a" * 40, "state": "opened", "draft": False})
    approvals = f.input("approvals", "object", "Ответ GET merge request / approvals",
                        {"id": 508, "approved_by": [{"user": {"id": 17, "username": "reviewer"}}]})
    expected = f.input("expected_sha", "string", "SHA коммита до проверки одобрений", "a" * 40)
    owner = f.input("owner_id", "int64", "Мой числовой ID в GitLab", 17)

    identity = "Проверить MR и коммит"
    mr_id = f.step("mr_id", "object.get_int64", "Прочитать ID merge request", group=identity,
                   object=mr, field=_value("id"))
    source_id = f.step("source_id", "object.get_int64", "Прочитать ID MR в ответе об одобрениях",
                       group=identity, object=approvals, field=_value("id"))
    same = f.step("same", "logic.equal_int64", "Убедиться, что оба ответа относятся к одному MR",
                  group=identity, a=mr_id, b=source_id)
    current = f.step("sha", "object.get_string", "Прочитать SHA последнего коммита", group=identity,
                     object=mr, field=_value("sha"))
    valid = f.step("valid_sha", "text.regex_match", "Проверить полный SHA из 40 или 64 символов",
                   group=identity, text=expected, pattern=_value("^[0-9a-f]{40}([0-9a-f]{24})?$"))
    unchanged = f.step("unchanged", "logic.equal_string", "Сверить SHA до и после проверки",
                       group=identity, a=current, b=expected)
    pinned = f.step("pinned", "logic.and", "Подтвердить, что проверен тот же коммит",
                    group=identity, a=valid, b=unchanged)
    bound = f.step("bound", "logic.and", "Связать одобрение с конкретным MR и коммитом",
                   group=identity, a=same, b=pinned)

    state_group = "Проверить состояние MR"
    state = f.step("state", "object.get_string", "Прочитать состояние MR",
                   group=state_group, object=mr, field=_value("state"))
    opened = f.step("opened", "logic.equal_string", "Убедиться, что MR открыт",
                    group=state_group, a=state, b=_value("opened"))
    draft = f.step("draft", "object.get_bool", "Прочитать признак черновика",
                   group=state_group, object=mr, field=_value("draft"))
    ready = f.step("ready", "logic.not", "Исключить черновик", group=state_group, a=draft)
    active = f.step("active", "logic.and", "Проверить, что MR открыт и готов к рассмотрению",
                    group=state_group, a=opened, b=ready)

    author = "Проверить автора одобрения"
    entries = f.step("entries", "object.get_records", "Прочитать список одобрений", group=author,
                     object=approvals, field=_value("approved_by"))
    users = f.step("users", "records.collect_pointer_objects", "Извлечь пользователей из списка",
                   group=author, rows=entries, pointer=_value("/user"), skip_null=_value(True))
    fields = f.step("owner", "object.set_int64", "Подготовить поиск по моему ID", group=author,
                    object=_value({}), field=_value("id"), value=owner)
    found = f.step("found", "records.contains_fields", "Найти мой ID среди одобривших",
                   group=author, rows=users, fields=fields)
    known = f.step("known", "logic.greater", "Исключить пустой ID пользователя", group=author, a=owner, b=_value(0))
    mine = f.step("mine", "logic.and", "Убедиться, что одобрение принадлежит мне", group=author, a=known, b=found)
    checked = f.step("checked", "logic.and", "Сверить состояние MR и коммит", group="Результат", a=bound, b=active)
    approved = f.step("approved", "logic.and", "Подтвердить моё одобрение на этом коммите",
                      group="Результат", a=checked, b=mine)
    f.output("approved", "bool", "Я одобрил этот коммит в открытом MR", approved, True)
    return f.build()


def _header():
    # The messages array from email.fetch_messages contains headers only.
    return {"uid": "107", "from_name": "Команда", "from_addr": "team@example.invalid",
            "subject": "План встречи", "date": "Mon, 12 Jan 2026 10:00:00 +0000", "seen": False}


def _unread():
    f = _Example("Почта", "mail-unread", "Отобрать непрочитанные письма")
    messages = f.input("messages", "records", "Заголовки входящих писем", [
        _header(), dict(_header(), uid="106", subject="Отчёт", seen=True),
    ])
    rows = f.step("unread", "records.where_bool", "Оставить письма без отметки о прочтении",
                  rows=messages, field=_value("seen"), equals=_value(False))
    count = f.step("count", "records.count", "Посчитать непрочитанные письма", rows=rows)
    f.output("unread", "records", "Заголовки непрочитанных писем", rows, [_header()])
    f.output("count", "int64", "Сколько писем осталось прочитать", count, 1)
    return f.build()


def _mail_reply():
    f = _Example("Почта", "mail-reply", "Подготовить черновик ответа")
    message = f.input("message", "object", "Заголовок входящего письма", _header())
    text = f.input("body", "string", "Текст ответа", "Спасибо, буду на встрече.")
    sender = f.step("sender", "object.get_string", "Прочитать адрес отправителя",
                    object=message, field=_value("from_addr"))
    valid = f.step("valid", "text.regex_match", "Проверить, что указан один адрес для ответа",
                   text=sender, pattern=_value(r"^[^@\s<>;,]+@[^@\s<>;,]+$"))
    original = f.step("original", "object.get_string", "Прочитать тему письма",
                      object=message, field=_value("subject"))
    subject = f.step("subject", "text.collapse_space", "Собрать тему в одну строку", text=original)
    reply = f.step("reply", "text.regex_match", "Проверить, есть ли в начале темы Re",
                   text=subject, pattern=_value(r"(?i)^re\s*:"))
    prefixed = f.step("prefixed", "text.concat", "Подготовить тему ответа", left=_value("Re: "), right=subject)
    title = f.step("title", "logic.choose_string", "Оставить только один префикс Re",
                   condition=reply, yes=subject, no=prefixed)
    target = f.step("target", "object.set_string", "Адресовать ответ отправителю",
                    object=_value({}), field=_value("to"), value=sender)
    envelope = f.step("envelope", "object.set_string", "Указать тему ответа",
                      object=target, field=_value("subject"), value=title)
    draft = f.step("draft", "object.set_string", "Добавить текст в черновик",
                   object=envelope, field=_value("body"), value=text)
    result = f.step("checked", "logic.choose_object", "Вернуть черновик только при наличии адресата",
                    condition=valid, yes=draft, no=_value({}))
    f.output("valid", "bool", "Указан один адрес получателя", valid, True)
    f.output("draft", "object", "Черновик ответа без отправки", result,
             {"to": "team@example.invalid", "subject": "Re: План встречи", "body": "Спасибо, буду на встрече."})
    return dict(f.build(), connection_kind="smtp")


def examples() -> list[dict]:
    """Return fresh examples, independent of the user's saved versions."""
    return [_message_request(), _message_fields(), _my_reaction(), _reaction_request(),
            _thread_reply(), _status_request(), _mr_request(), _mr_approved(), _unread(), _mail_reply()]


@lru_cache(maxsize=2)
def _builtins(archived):
    from server.approval_blocks import blocks, legacy_blocks
    if archived:
        return {b["name"]: dict(b, archived=True) for b in (*examples(), *legacy_blocks())}
    return {b["name"]: b for b in blocks()}


def library(include_archived=False):
    rows = [deepcopy(b) for b in _builtins(False).values()]
    if include_archived:
        rows.extend(deepcopy(b) for b in _builtins(True).values())
    return rows


def builtin(name):
    return deepcopy(_builtins(False).get(name) or _builtins(True).get(name))
