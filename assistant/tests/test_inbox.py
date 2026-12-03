"""Универсальный Inbox (промпт 08/30, задача T1507): очередь triage
событий из почты/чата/документов.

Обязательные кейсы промпта (раздел 7):
- одинаковое письмо обрабатывается дважды → один item;
- личное письмо недоступно рабочей роли (scope);
- классификация uncertain не создаёт Task;
- недоступный источник обозначен как degraded;
- большой файл получает контролируемое сообщение об ошибке.
Плюс: классификация владельцем, linking-подсказки и link, создание задачи
с трассировкой (и повтор без дубля), bulk archive/classify с undo, 403
агенту, переживание рестарта, валидация API.
"""
import pytest
from fastapi.testclient import TestClient

from server import config, inbox, main, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "LEASES", tmp_path / "leases")
    monkeypatch.setattr(config, "RESULTS", tmp_path / "results")
    monkeypatch.setattr(config, "ARTIFACTS", tmp_path / "artifacts")
    monkeypatch.setattr(config, "CLAIMS", tmp_path / "claims")
    monkeypatch.setattr(config, "UNCERTAINTY", tmp_path / "uncertainty")
    monkeypatch.setattr(config, "ATTENTION", tmp_path / "attention")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "ROOT", tmp_path)
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.LEASES, config.RESULTS, config.ARTIFACTS,
              config.CLAIMS, config.UNCERTAINTY, config.ATTENTION):
        d.mkdir(parents=True, exist_ok=True)


@pytest.fixture()
def client(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    return TestClient(main.app)


def _letter(**over):
    payload = dict(
        source="email",
        external_id="msg-0001@imap",
        title="Спецификация фичи 08",
        text="Пришли, пожалуйста, спецификацию. Нужно срочно: дедлайн в пятницу.",
        sender="ivanov@example.com",
        received_at="2026-11-30T12:00:00+03:00",
        content_ref="state/inbox/2026/11/30/msg-0001.eml",
        scope="work",
    )
    payload.update(over)
    return payload


def _agent_headers():
    h = dict()
    h["X-Assistant-Agent"] = "claude"
    return h


# --- обязательные кейсы промпта (раздел 7) ------------------------------------

def test_same_email_ingested_twice_one_item(client):
    r1 = inbox.ingest(_letter())
    r2 = inbox.ingest(_letter())
    assert r1["created"] is True
    assert r2["repeated"] is True and r2["created"] is False
    assert r2["item"]["item_id"] == r1["item"]["item_id"]
    assert len(inbox.list_items("all")["items"]) == 1


def test_personal_letter_hidden_from_work_scope(client):
    inbox.ingest(_letter(external_id="priv@mail", scope="personal",
                         title="Личное: билеты на дачу"))
    inbox.ingest(_letter(external_id="work@mail", scope="work"))
    page = inbox.list_items("all", "work")
    assert page["count"] == 1
    pid = inbox.item_id("email", "priv@mail")
    # прямой доступ с чужим скоупом — как 404
    with pytest.raises(LookupError):
        inbox.get_scoped(pid, "work")
    # владелец с обзором all видит оба
    assert inbox.list_items("all", "all")["count"] == 2


def test_uncertain_classification_creates_no_task(client):
    r = inbox.ingest(_letter(external_id="vague@mail",
                             title="Какие-то мысли",
                             text="Ну, посмотрим. Как-нибудь потом."))
    assert r["item"]["classification"] == "unclassified"
    assert r["item"]["confidence"] == "low"
    # никаких автоматических действий из uncertain: created_task_id нет,
    # история — только ingest
    assert not r["item"].get("created_task_id")
    assert [h["action"] for h in r["item"]["history"]] == ["ingested"]
    assert inbox.list_items("new")["summary"]["unclassified"] == 1


def test_unavailable_source_marked_degraded(client):
    res = inbox.set_source_status("email", ok=False,
                                  error="IMAP timeout", watermark="2026-11-30")
    assert res["ok"] is False and res["degraded_changed"] is True
    srcs = dict((s["source"], s) for s in inbox.get_sources())
    assert srcs["email"]["ok"] is False
    assert srcs["email"]["watermark"] == "2026-11-30"
    # восстановление: watermark сохраняется (переживает «рестарт»)
    inbox.set_source_status("email", ok=True)
    srcs = dict((s["source"], s) for s in inbox.get_sources())
    assert srcs["email"]["ok"] is True
    assert srcs["email"]["watermark"] == "2026-11-30"
    # неизвестный источник — отказ
    with pytest.raises(ValueError):
        inbox.set_source_status("fax", ok=True)


def test_oversized_content_controlled_error(client):
    big = "x" * (inbox._MAX_INGEST_TEXT + 1)
    with pytest.raises(ValueError) as ei:
        inbox.ingest(_letter(text=big, external_id="big@mail"))
    msg = str(ei.value)
    assert "контролируемый отказ" in msg
    assert len(msg) < 400
    assert inbox.list_items("all")["count"] == 0


# --- классификатор ---------------------------------------------------------------

def test_classifier_deterministic_classes():
    task = inbox.classify_text("Задача", "Нужно срочно исправить баг")
    assert task["classification"] == "task" and task["confidence"] == "high"
    assert task["evidence"]
    idea = inbox.classify_text("", "Предлагаю новую идею: давай переедем")
    assert idea["classification"] == "idea"
    event = inbox.classify_text("", "Приглашение: встреча по проекту завтра")
    assert event["classification"] == "event"
    ref = inbox.classify_text("", "Статья с ссылкой https://example.com/a")
    assert ref["classification"] == "reference"
    ign = inbox.classify_text("", "Реклама: акция и промо, отписаться")
    assert ign["classification"] == "ignore"


# --- действия владельца ------------------------------------------------------------

def test_owner_classify_and_archive_via_api(client):
    r = client.post("/api/inbox/ingest", json=_letter())
    assert r.status_code == 200
    iid = r.json()["item"]["item_id"]
    # агент не решает за владельца
    ra = client.post("/api/inbox/%s/classify" % iid,
                     headers=_agent_headers(),
                     json=dict(classification="idea"))
    assert ra.status_code == 403
    # владелец (loopback не-агент) классифицирует
    ro = client.post("/api/inbox/%s/classify" % iid,
                     json=dict(classification="idea"))
    assert ro.status_code == 200
    assert ro.json()["item"]["classification"] == "idea"
    assert ro.json()["item"]["processing_status"] == "triaged"
    # архив + undo восстанавливает
    client.post("/api/inbox/%s/archive" % iid, json=dict())
    page = client.get("/api/inbox/items?filter=archived").json()
    assert page["count"] == 1
    ru = client.post("/api/inbox/%s/undo" % iid, json=dict()).json()
    assert ru["reverted"] == "archived"
    assert ru["item"]["processing_status"] == "triaged"


def test_link_suggestions_and_link_unlink(client):
    t = store.create_task(text="Подготовить спецификацию фичи 08 и прислать",
                          source="web")
    r = inbox.ingest(_letter())
    iid = r["item"]["item_id"]
    sugg = inbox.suggest_links(iid)
    assert sugg and sugg[0]["task_id"] == t["id"]
    res = inbox.link(iid, t["id"], actor="owner")
    assert res["repeated"] is False
    assert t["id"] in res["item"]["linked_task_ids"]
    # несуществующая задача — отказ
    with pytest.raises(ValueError):
        inbox.link(iid, "no-such-task", actor="owner")
    res2 = inbox.unlink(iid, t["id"], actor="owner")
    assert t["id"] not in res2["item"]["linked_task_ids"]


def test_create_task_with_trace_and_idempotent_retry(client):
    r = inbox.ingest(_letter())
    iid = r["item"]["item_id"]
    res1 = inbox.create_task(iid, actor="owner")
    assert res1["repeated"] is False
    tid = res1["task_id"]
    task = store.read_task(tid)
    assert task is not None and "inbox" in (task.get("tags") or [])
    # трассировка первоисточника в теле задачи
    raw = next(config.TASKS.rglob(tid + ".md")).read_text("utf-8")
    assert iid in raw and "msg-0001@imap" in raw
    # повторный вызов — та же задача, дубля нет
    res2 = inbox.create_task(iid, actor="owner")
    assert res2["repeated"] is True and res2["task_id"] == tid


def test_bulk_archive_and_classify_with_undo(client):
    a = inbox.ingest(_letter(external_id="a@1"))["item"]["item_id"]
    b = inbox.ingest(_letter(external_id="b@2",
                             text="Реклама и промо"))["item"]["item_id"]
    res = inbox.bulk([a, b], "archive", actor="owner")
    assert res["ok_count"] == 2
    assert inbox.list_items("archived")["count"] == 2
    # undo по одному элементу
    inbox.undo(a, actor="owner")
    assert inbox.get(a)["processing_status"] == "new"
    # bulk classify как решение владельца: в API агенту отказано
    rb = client.post("/api/inbox/bulk", headers=_agent_headers(),
                     json=dict(ids=[a, b], action="classify", value="ignore"))
    assert rb.status_code == 403
    # лимит и пустой список
    with pytest.raises(ValueError):
        inbox.bulk([], "archive", actor="owner")
    with pytest.raises(ValueError):
        inbox.bulk(["x"] * 101, "archive", actor="owner")


# --- надёжность и API -----------------------------------------------------------

def test_state_survives_restart(client):
    r = inbox.ingest(_letter())
    iid = r["item"]["item_id"]
    inbox.set_source_status("email", ok=True, watermark="w-42")
    # «перезапуск»: свежее чтение из файлов возвращает элемент с историей,
    # watermark источников перечитывается из файла
    entry = inbox.get(iid)
    assert entry is not None and entry["history"]
    srcs = dict((s["source"], s) for s in inbox.get_sources())
    assert srcs["email"]["watermark"] == "w-42"


def test_api_validation_and_filters(client):
    # битые входы
    assert client.post("/api/inbox/ingest",
                       json=dict(source="email")).status_code == 400
    assert client.post("/api/inbox/ingest",
                       json=dict(source="fax", external_id="x",
                                 title="t")).status_code == 400
    assert client.get("/api/inbox/items?filter=bogus").status_code == 400
    assert client.get("/api/inbox/items?scope=bogus").status_code == 400
    assert client.get("/api/inbox/no-such-item").status_code == 404
    assert client.get("/api/inbox/count").status_code == 200
    assert client.get("/api/inbox/sources").status_code == 200
    # фильтры работают
    client.post("/api/inbox/ingest", json=_letter())
    page = client.get("/api/inbox/items?filter=new&scope=work").json()
    assert page["count"] == 1 and page["scope"] == "work"


def test_disabled_flag_hides_api(client, monkeypatch):
    monkeypatch.setattr(inbox, "enabled", lambda: False)
    assert client.get("/api/inbox/items").status_code == 404
    assert client.post("/api/inbox/ingest",
                       json=_letter()).status_code == 404


# --- ответ в чатзон и пометка письма прочитанным (T2916, «точка входа») -------

def test_reply_endpoint_sends_post_and_is_owner_only(client, monkeypatch):
    from server import mcp as mcp_mod
    item = client.post("/api/inbox/ingest", json=dict(
        source="chatzone", external_id="post-1", title="тред · ~oms-local",
        text="нужно прислать отчёт", channel="oms-local",
        thread_ref="post-1", received_at="2026-12-03T12:00:00+00:00",
    )).json()["item"]
    calls = []

    def fake_call(server, tool, arguments, timeout_s=None):
        calls.append((server, tool, dict(arguments)))
        return dict(ok=True, text="{}")

    monkeypatch.setattr(mcp_mod, "call", fake_call)
    # агент не решает за владельца
    r = client.post("/api/inbox/%s/reply" % item["item_id"],
                    headers=_agent_headers(), json={"message": "готово"})
    assert r.status_code == 403 and not calls
    # владелец отправляет в тред поста
    r = client.post("/api/inbox/%s/reply" % item["item_id"],
                    json={"message": "готово, вышлю сегодня"})
    assert r.status_code == 200 and r.json()["sent"] is True
    assert calls == [("chatzone", "send_post",
                      {"message": "готово, вышлю сегодня", "reply_to": "post-1"})]
    # пустой текст — 400
    assert client.post("/api/inbox/%s/reply" % item["item_id"],
                       json={"message": "  "}).status_code == 400


def test_reply_endpoint_requires_chatzone_item(client):
    letter = client.post("/api/inbox/ingest", json=_letter()).json()["item"]
    r = client.post("/api/inbox/%s/reply" % letter["item_id"],
                    json={"message": "привет"})
    assert r.status_code == 400


def test_email_seen_endpoint_marks_letter_read(client, monkeypatch):
    from server import email as email_mod
    from server import exchange_mail as em
    item = client.post("/api/inbox/ingest", json=_letter(
        account="edudorov@ozon.ru")).json()["item"]
    marked = []

    def fake_mark_read(account, message_id):
        marked.append((account["login"], message_id))
        return dict(marked=True, message_id=message_id)

    monkeypatch.setattr(em, "mark_read", fake_mark_read)
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])
    # агент не решает за владельца
    r = client.post("/api/inbox/%s/email-seen" % item["item_id"],
                    headers=_agent_headers(), json={})
    assert r.status_code == 403 and not marked
    r = client.post("/api/inbox/%s/email-seen" % item["item_id"], json={})
    assert r.status_code == 200 and r.json()["marked"] is True
    assert marked == [("edudorov@ozon.ru", item["external_id"])]
    # не почтовый элемент — 400
    other = client.post("/api/inbox/ingest", json=dict(
        source="chatzone", external_id="post-9", title="тред",
        text="текст", channel="oms-local")).json()["item"]
    assert client.post("/api/inbox/%s/email-seen" % other["item_id"],
                       json={}).status_code == 400


def test_email_seen_unknown_account(client):
    item = client.post("/api/inbox/ingest", json=_letter(
        account="ghost@ozon.ru")).json()["item"]
    r = client.post("/api/inbox/%s/email-seen" % item["item_id"], json={})
    assert r.status_code == 400 and "ghost@ozon.ru" in r.json()["detail"]


def test_bulk_email_seen_marks_letters_read(client, monkeypatch):
    """Bulk email-seen: выбранные письма помечены прочитанными в ящике,
    не-почтовые элементы дают по-элементную ошибку, история фиксируется."""
    from server import email as email_mod
    from server import exchange_mail as em
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])
    marked = []

    def fake_mark_read(account, message_id):
        marked.append(message_id)
        return dict(marked=True, message_id=message_id)

    monkeypatch.setattr(em, "mark_read", fake_mark_read)
    a = inbox.ingest(_letter(external_id="bulk-1@imap",
                             account="edudorov@ozon.ru"))["item"]["item_id"]
    b = inbox.ingest(_letter(external_id="bulk-2@imap",
                             account="edudorov@ozon.ru"))["item"]["item_id"]
    c = inbox.ingest(dict(source="chatzone", external_id="post-10",
                          title="тред", text="текст",
                          channel="oms-local"))["item"]["item_id"]
    res = inbox.bulk([a, b, c], "email-seen", actor="owner")
    assert res["ok_count"] == 2
    ok_ids = {r["item_id"] for r in res["results"] if r["ok"]}
    assert ok_ids == {a, b}
    assert sorted(marked) == sorted(["bulk-1@imap", "bulk-2@imap"])
    for iid in (a, b):
        actions = [h["action"] for h in inbox.get(iid)["history"]]
        assert "email_seen" in actions
    bad = [r for r in res["results"] if not r["ok"]]
    assert len(bad) == 1 and "не из почты" in bad[0]["error"]
    # неизвестное bulk-действие по-прежнему отклоняется
    with pytest.raises(ValueError):
        inbox.bulk([a], "wipe", actor="owner")


# --- отложенные (snooze, уточнение владельца 03.12) ---------------------------

def test_snooze_hides_from_new_and_returns(client):
    item = inbox.ingest(_letter())["item"]
    iid = item["item_id"]
    # отложено на час — скрыто из «Новых», видно в «snoozed» и «all»
    until = "2026-12-03T18:00:00+00:00"
    res = inbox.snooze(iid, until, actor="owner")
    assert res["repeated"] is False
    assert inbox.get(iid)["snoozed_until"] == until
    assert iid not in {i["item_id"] for i in inbox.list_items("new")["items"]}
    snoozed = inbox.list_items("snoozed")["items"]
    assert [i["item_id"] for i in snoozed] == [iid]
    assert inbox.list_items("all")["summary"]["snoozed"] == 1
    # повтор с тем же сроком — no-op
    assert inbox.snooze(iid, until, actor="owner")["repeated"] is True
    # срок прошёл — снова виден в «Новых»
    past = inbox.list_items("new", now=__import__("datetime").datetime(
        2026, 12, 3, 19, 0, tzinfo=__import__("datetime").timezone.utc))
    assert iid in {i["item_id"] for i in past["items"]}
    # снятие отложения
    inbox.snooze(iid, "", actor="owner")
    assert "snoozed_until" not in inbox.get(iid)
    assert inbox.list_items("snoozed")["items"] == []


def test_snooze_validation_and_permissions(client):
    iid = inbox.ingest(_letter())["item"]["item_id"]
    with pytest.raises(PermissionError):
        inbox.snooze(iid, "2026-12-03T18:00:00+00:00", actor="agent")
    with pytest.raises(ValueError):
        inbox.snooze(iid, "не-дата", actor="owner")
    with pytest.raises(ValueError):
        inbox.snooze(iid, "2020-01-01T00:00:00+00:00", actor="owner")
    with pytest.raises(LookupError):
        inbox.snooze("inb-unknown", "2026-12-03T18:00:00+00:00", actor="owner")


def test_snooze_api_and_undo(client):
    iid = inbox.ingest(_letter())["item"]["item_id"]
    r = client.post("/api/inbox/%s/snooze" % iid,
                    json={"until": "2026-12-03T18:00:00+00:00"})
    assert r.status_code == 200 and r.json()["item"]["snoozed_until"]
    # фильтр «snoozed» в API
    r = client.get("/api/inbox/items?filter=snoozed")
    assert r.status_code == 200 and r.json()["count"] == 1
    # undo возвращает элемент без отложения
    client.post("/api/inbox/%s/undo" % iid, json={})
    assert "snoozed_until" not in client.get(
        "/api/inbox/%s" % iid).json()
    # кривая дата — 400
    r = client.post("/api/inbox/%s/snooze" % iid, json={"until": "вчера"})
    assert r.status_code == 400


# --- правила входящих (Outlook-подобные, уточнение владельца 03.12) ------------

def test_rules_crud_and_validation(client):
    from server import inbox_rules
    rule = inbox_rules.add_rule(dict(source="email", field="sender",
                                     op="contains", value="noreply@ozon.ru",
                                     action="seen_archive"))
    assert rule["id"].startswith("rule-")
    assert inbox_rules.load_rules() == [rule]
    # повторное значение с тем же id — контролируемая ошибка
    with pytest.raises(ValueError):
        inbox_rules.add_rule(dict(source="email", field="sender",
                                  op="contains", value="noreply@ozon.ru",
                                  action="archive"))
    with pytest.raises(ValueError):
        inbox_rules.add_rule(dict(source="carrier-pigeon", field="sender",
                                  op="contains", value="x", action="archive"))
    assert inbox_rules.delete_rule(rule["id"])["deleted"] == rule["id"]
    with pytest.raises(LookupError):
        inbox_rules.delete_rule(rule["id"])


def test_rules_matching(client):
    from server import inbox_rules
    rule = dict(source="email", field="sender", op="contains",
                value="NOREPLY@ozon.ru", action="archive")
    assert inbox_rules.matches(rule, dict(source="email",
                                          sender="noreply@ozon.ru"))
    assert not inbox_rules.matches(rule, dict(source="email",
                                              sender="other@ozon.ru"))
    assert not inbox_rules.matches(rule, dict(source="chatzone",
                                              sender="noreply@ozon.ru"))
    assert not inbox_rules.matches(dict(rule, enabled=False),
                                   dict(source="email",
                                        sender="noreply@ozon.ru"))
    eq = dict(rule, op="equals")
    assert inbox_rules.matches(eq, dict(source="email",
                                        sender="noreply@ozon.ru"))
    assert not inbox_rules.matches(eq, dict(source="email",
                                            sender="x-noreply@ozon.ru"))


def test_rule_applied_on_ingest_sees_and_archives(client, monkeypatch):
    """Правило при сборе: письмо сразу помечено прочитанным в ящике и в
    архиве — в «Новых» не показывается (решение владельца через настройку)."""
    from server import email as email_mod
    from server import exchange_mail as em
    from server import inbox_rules
    marked = []

    def fake_mark_read(account, message_id):
        marked.append(message_id)
        return dict(marked=True, message_id=message_id)

    monkeypatch.setattr(em, "mark_read", fake_mark_read)
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="spam@example.com",
                              action="seen_archive"))
    r = client.post("/api/inbox/rules", json=dict(
        source="email", field="subject", op="contains", value="рассылка",
        action="archive"))
    assert r.status_code == 200
    item = inbox.ingest(_letter(external_id="spam-1@imap",
                                sender="spam@example.com",
                                account="edudorov@ozon.ru"))["item"]
    assert marked == ["spam-1@imap"]
    assert item["processing_status"] == "archived"
    assert item["item_id"] not in {i["item_id"]
                                   for i in inbox.list_items("new")["items"]}
    actions = [h["action"] for h in inbox.get(item["item_id"])["history"]]
    assert "email_seen" in actions and "archived" in actions
    # удаление через API
    rules = client.get("/api/inbox/rules").json()["rules"]
    r = client.post("/api/inbox/rules/delete",
                    json={"id": rules[0]["id"]})
    assert r.status_code == 200 and client.get(
        "/api/inbox/rules").json()["rules"] == [rules[1]]


def test_inbox_settings_api_roundtrip(client, monkeypatch, tmp_path):
    """GET/POST /api/inbox/settings: ключ «inbox» в settings.json
    обновляется, коллекторская конфигурация валидируется на чтении."""
    monkeypatch.setattr(config, "SETTINGS_JSON", tmp_path / "settings.json")
    (tmp_path / "settings.json").write_text("{}", encoding="utf-8")
    r = client.get("/api/inbox/settings")
    assert r.status_code == 200
    base = r.json()["settings"]
    assert base["chatzone"]["channels"]  # дефолтный белый список на месте
    r = client.post("/api/inbox/settings", json=dict(
        chatzone=dict(channels=["~oms-local", "~oms-core"],
                      mention_only_in=["oms-core"]),
        owner_handle="dudorov", jit_limit=80))
    assert r.status_code == 200
    saved = r.json()["settings"]
    assert saved["chatzone"]["channels"] == ["oms-local", "oms-core"]
    assert saved["chatzone"]["mention_only_in"] == ["oms-core"]
    assert saved["owner_handle"] == "dudorov" and saved["jit_limit"] == 80
    # перечитано из settings.json (без рестарта)
    cfg = client.get("/api/inbox/settings").json()["settings"]
    assert cfg["chatzone"]["channels"] == ["oms-local", "oms-core"]
    # частичное обновление не стирает остальные ключи
    r = client.post("/api/inbox/settings", json=dict(poll_s=240))
    assert r.status_code == 200
    cfg = client.get("/api/inbox/settings").json()["settings"]
    assert cfg["poll_s"] == 240
    assert cfg["owner_handle"] == "dudorov"
