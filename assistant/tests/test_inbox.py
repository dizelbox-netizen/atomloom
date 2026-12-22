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
from datetime import datetime, timedelta, timezone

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
    assert page["summary"]["total"] == page["summary"]["new"] == 1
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


def test_literal_routes_not_shadowed_by_file_route(client):
    """T3616: файловый роут /api/inbox/{file:path}, перенесённый в начало
    секции, затенял литеральные GET-роуты — UI получал 404 "file not
    found" на count/items (бейдж и triage-панель)."""
    for path in ("/api/inbox/items", "/api/inbox/count", "/api/inbox/sources",
                 "/api/inbox/settings", "/api/inbox/rules"):
        r = client.get(path)
        assert r.status_code == 200, path
    # файлы по-прежнему отдаются файловым роутом
    (config.INBOX / "t3616-attachment.txt").write_bytes(b"hello")
    r = client.get("/api/inbox/t3616-attachment.txt")
    assert r.status_code == 200 and r.content == b"hello"


def test_item_routes_and_nested_attachments(client):
    iid = inbox.ingest(_letter(scope="personal"))["item"]["item_id"]
    url = "/api/inbox/" + iid
    assert client.get(url).json()["item_id"] == iid
    assert client.get(url + "?scope=work").status_code == 404
    assert client.get(url + "/links").json() == {"suggestions": []}
    # Письмо доходит до проверки типа в обработчике треда, без вызова MCP.
    assert client.get(url + "/thread").status_code == 400
    (config.INBOX / "docs").mkdir()
    (config.INBOX / "docs" / "a.txt").write_bytes(b"test")
    assert client.get("/api/inbox/docs/a.txt").content == b"test"


def test_archive_snoozed_item_and_undo(client):
    iid = inbox.ingest(dict(source="manual", external_id="one", title="Заметка"))["item"]["item_id"]
    inbox.snooze(iid, _SNOOZE_UNTIL_S)
    inbox.archive(iid)
    assert inbox.list_items("archived")["count"] == 1
    assert inbox.list_items("snoozed")["count"] == 0
    inbox.undo(iid)
    assert inbox.list_items("snoozed")["count"] == 1
    inbox.classify_item(iid, "idea")
    assert inbox.list_items("triaged")["count"] == 1
    assert inbox.list_items("snoozed")["count"] == 0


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


def test_email_seen_mail_error_is_502(client, monkeypatch):
    """Сбой почтового сервера (MailError) - 502 с текстом, а не 400:
    MailError - наследник ValueError, ветка 502 должна идти раньше
    (бага T3182: владелец получал бессмысленный 400)."""
    from server import email as email_mod
    from server import exchange_mail as em
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])

    def boom(account, message_id):
        raise em.MailError("Почтовый сервер вернул HTTP 500.")

    monkeypatch.setattr(em, "mark_read", boom)
    item = client.post("/api/inbox/ingest", json=_letter(
        account="edudorov@ozon.ru")).json()["item"]
    r = client.post("/api/inbox/%s/email-seen" % item["item_id"], json={})
    assert r.status_code == 502 and "HTTP 500" in r.json()["detail"]


def test_email_seen_unknown_account(client):
    item = client.post("/api/inbox/ingest", json=_letter(
        account="ghost@ozon.ru")).json()["item"]
    r = client.post("/api/inbox/%s/email-seen" % item["item_id"], json={})
    assert r.status_code == 400 and "ghost@ozon.ru" in r.json()["detail"]


def test_bulk_email_seen_marks_letters_read(client, monkeypatch):
    """Bulk email-seen: выбранные письма помечены прочитанными в ящике и
    убраны в архив (T3437 — карточки исчезают из «Новых»), не-почтовые
    элементы дают по-элементную ошибку, история фиксируется."""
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
    assert all(r["mailbox_seen"] for r in res["results"] if r["ok"])
    assert sorted(marked) == sorted(["bulk-1@imap", "bulk-2@imap"])
    for iid in (a, b):
        entry = inbox.get(iid)
        assert entry["processing_status"] == "archived"
        actions = [h["action"] for h in entry["history"]]
        assert "email_seen" in actions and "archived" in actions
    bad = [r for r in res["results"] if not r["ok"]]
    assert len(bad) == 1 and "не из почты" in bad[0]["error"]
    # неизвестное bulk-действие по-прежнему отклоняется
    with pytest.raises(ValueError):
        inbox.bulk([a], "wipe", actor="owner")


def test_bulk_email_seen_mailbox_failure_still_archives(client, monkeypatch):
    """Сбой ящика (шлюз read-only, T3182/T3437): bulk email-seen всё равно
    архивирует карточки, в истории — email_seen_failed с причиной."""
    from server import email as email_mod
    from server import exchange_mail as em
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])

    def boom(account, message_id):
        raise em.MailError("Почтовый сервер вернул HTTP 500.")

    monkeypatch.setattr(em, "mark_read", boom)
    a = inbox.ingest(_letter(external_id="bulk-fail@imap",
                             account="edudorov@ozon.ru"))["item"]["item_id"]
    res = inbox.bulk([a], "email-seen", actor="owner")
    assert res["ok_count"] == 1
    assert res["results"][0]["mailbox_seen"] is False
    entry = inbox.get(a)
    assert entry["processing_status"] == "archived"
    actions = [h["action"] for h in entry["history"]]
    assert "email_seen_failed" in actions and "email_seen" not in actions


# --- счётчики и синхронизация с ящиком (уточнение владельца 04.12, T3182) -----

def test_new_counts_exclude_snoozed(client):
    """Счётчик «Новых» совпадает с фильтром «new»: отложенные (snoozed_until
    в будущем) не считаются новыми — иначе «46 сообщений» при пустом списке."""
    item = inbox.ingest(_letter(external_id="cnt-1@imap"))["item"]
    until = (datetime.now(timezone.utc)
             + timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%S+00:00")
    inbox.snooze(item["item_id"], until, actor="owner")
    page = inbox.list_items("new")
    assert page["items"] == []
    assert page["summary"]["new"] == 0
    assert page["summary"]["snoozed"] == 1
    assert inbox.count()["new"] == 0


def _mailbox_client(monkeypatch, marked):
    from server import email as email_mod
    from server import exchange_mail as em
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])

    def fake_mark_read(account, message_id):
        marked.append(message_id)
        return dict(marked=True, message_id=message_id)

    monkeypatch.setattr(em, "mark_read", fake_mark_read)


def test_archive_email_marks_read_in_mailbox(client, monkeypatch):
    """«Решено»/«Архив» у письма помечает его прочитанным в ящике (синхро-
    низация), факт — в истории элемента; не-почтовые элементы не трогаются."""
    marked: list = []
    _mailbox_client(monkeypatch, marked)
    item = inbox.ingest(_letter(external_id="arch-1@imap",
                                account="edudorov@ozon.ru"))["item"]
    res = inbox.archive(item["item_id"], actor="owner")
    assert marked == ["arch-1@imap"]
    actions = [h["action"] for h in res["item"]["history"]]
    assert "email_seen" in actions
    # повторный архив не дёргает ящик
    inbox.archive(item["item_id"], actor="owner")
    assert marked == ["arch-1@imap"]
    # чатзон-пост: синхронизации нет
    post = inbox.ingest(dict(source="chatzone", external_id="post-11",
                             title="тред", text="текст",
                             channel="oms-local"))["item"]
    inbox.archive(post["item_id"], actor="owner")
    assert marked == ["arch-1@imap"]


def test_snooze_email_marks_read_unsnooze_does_not(client, monkeypatch):
    """«Отложено» у письма помечает прочитанным в ящике; снятие отложки
    повторно письмо не трогает."""
    marked: list = []
    _mailbox_client(monkeypatch, marked)
    item = inbox.ingest(_letter(external_id="snz-1@imap",
                                account="edudorov@ozon.ru"))["item"]
    until = (datetime.now(timezone.utc)
             + timedelta(hours=1)).strftime("%Y-%m-%dT%H:%M:%S+00:00")
    inbox.snooze(item["item_id"], until, actor="owner")
    assert marked == ["snz-1@imap"]
    actions = [h["action"] for h in inbox.get(item["item_id"])["history"]]
    assert "email_seen" in actions
    inbox.snooze(item["item_id"], "", actor="owner")
    assert marked == ["snz-1@imap"]


def test_mailbox_sync_failure_recorded_in_history(client, monkeypatch):
    """Ящик недоступен: решение владельца (архив) не откатывается,
    в истории появляется email_seen_failed с причиной."""
    from server import email as email_mod
    from server import exchange_mail as em
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])

    def boom(account, message_id):
        raise em.MailError("EWS недоступен")

    monkeypatch.setattr(em, "mark_read", boom)
    item = inbox.ingest(_letter(external_id="fail-1@imap",
                                account="edudorov@ozon.ru"))["item"]
    res = inbox.archive(item["item_id"], actor="owner")
    assert res["item"]["processing_status"] == "archived"
    actions = [h["action"] for h in res["item"]["history"]]
    assert "email_seen_failed" in actions and "email_seen" not in actions


# --- отложенные (snooze, уточнение владельца 03.12) ---------------------------

# до захардкоженной даты тест доживает: дата в прошлом даёт ValueError
# («until: дата в прошлом»), поэтому срок всегда в будущем
_SNOOZE_UNTIL = (datetime.now(timezone.utc) + timedelta(hours=1))
_SNOOZE_UNTIL_S = _SNOOZE_UNTIL.strftime("%Y-%m-%dT%H:00:00+00:00")


def test_snooze_hides_from_new_and_returns(client):
    item = inbox.ingest(_letter())["item"]
    iid = item["item_id"]
    # отложено на час — скрыто из «Новых», видно в «snoozed» и «all»
    until = _SNOOZE_UNTIL_S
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
    past = inbox.list_items("new", now=_SNOOZE_UNTIL + timedelta(minutes=1))
    assert iid in {i["item_id"] for i in past["items"]}
    assert past["summary"]["new"] == 1 and past["summary"]["snoozed"] == 0
    # снятие отложения
    inbox.snooze(iid, "", actor="owner")
    assert "snoozed_until" not in inbox.get(iid)
    assert inbox.list_items("snoozed")["items"] == []


def test_snooze_validation_and_permissions(client):
    iid = inbox.ingest(_letter())["item"]["item_id"]
    with pytest.raises(PermissionError):
        inbox.snooze(iid, _SNOOZE_UNTIL_S, actor="agent")
    with pytest.raises(ValueError):
        inbox.snooze(iid, "не-дата", actor="owner")
    with pytest.raises(ValueError):
        inbox.snooze(iid, "2020-01-01T00:00:00+00:00", actor="owner")
    with pytest.raises(LookupError):
        inbox.snooze("inb-unknown", _SNOOZE_UNTIL_S, actor="owner")


def test_snooze_api_and_undo(client):
    iid = inbox.ingest(_letter())["item"]["item_id"]
    r = client.post("/api/inbox/%s/snooze" % iid,
                    json={"until": _SNOOZE_UNTIL_S})
    assert r.status_code == 200 and r.json()["item"]["snoozed_until"]
    # фильтр «snoozed» в API
    r = client.get("/api/inbox/items?filter=snoozed")
    assert r.status_code == 200 and r.json()["count"] == 1
    # undo возвращает элемент без отложения
    client.post("/api/inbox/%s/undo" % iid, json={})
    restored = client.get("/api/inbox/%s" % iid)
    assert restored.status_code == 200
    assert "snoozed_until" not in restored.json()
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


def test_rule_ids_distinguish_legacy_and_new_collisions(client):
    from server import inbox_rules
    first = inbox_rules.add_rule(dict(source="email", field="subject", op="contains",
                                      value="один", action="archive"))
    # Раньше все три значения получали id «rule-----».
    inbox_rules._save([first, dict(first, value="пять")])
    second = inbox_rules.load_rules()[1]
    third = inbox_rules.add_rule(dict(first, value="ноль"))
    assert len({r["id"] for r in (first, second, third)}) == 3
    inbox_rules.delete_rule(first["id"])
    assert inbox_rules.load_rules() == [second, third]


def test_invalid_rules_cannot_archive_everything(client):
    from server import inbox_rules
    rule = dict(source="any", field="subject", op="contains", value="s2s", action="archive")
    inbox_rules._save([None, dict(rule, value=" "), dict(rule, enabled="false"),
                       dict(rule, value=["s2s"]), dict(rule, op="broken")])
    assert inbox.ingest(_letter(title="s2s"))["item"]["processing_status"] == "new"
    inbox_rules._path().write_text('{"rules":null}', encoding="utf-8")
    assert inbox_rules.load_rules() == []


@pytest.mark.parametrize("op,needle,matched", [
    ("contains", "ЗАЯВКА", True), ("starts", "s2s", True),
    ("starts", "заявка", False), ("equals", "S2S: заявка", True),
    ("equals", "s2s", False), ("equals", "Тема", True),
    ("contains", "", False), ("invalid", "s2s", False),
])
def test_subject_rule_checks_title_and_body_separately(op, needle, matched):
    from server import inbox_rules
    rule = dict(source="email", field="subject", op=op, value=needle, action="archive")
    for fields in (dict(body="s2s: заявка", preview="s2s"),
                   dict(text="s2s: заявка"), dict(preview="s2s: заявка")):
        assert inbox_rules.matches(rule, dict(source="email", title="Тема", **fields)) is matched


def test_seen_only_and_non_email_rules(client, monkeypatch):
    from server import email, exchange_mail, inbox_rules
    monkeypatch.setattr(email, "_accounts", lambda: [dict(id="test")])
    marked = []
    monkeypatch.setattr(exchange_mail, "mark_read", lambda a, mid: marked.append(mid))
    rule = inbox_rules.add_rule(dict(source="email", field="subject", op="contains",
                                      value="s2s", action="seen"))
    item = inbox.ingest(_letter(title="S2S", account="test"))["item"]
    assert item["processing_status"] == "new" and marked == [item["external_id"]]
    assert item["history"][-2]["rule_ids"] == [rule["id"]]
    assert item["history"][-1]["action"] == "email_seen"
    chat = _letter(source="chatzone", title="s2s")
    assert inbox.ingest(chat)["item"]["processing_status"] == "new"
    inbox_rules.add_rule(dict(rule, source="any", action="seen_archive"))
    chat["external_id"] = "post2"
    assert inbox.ingest(chat)["item"]["processing_status"] == "archived"
    assert len(marked) == 1


def test_slow_exchange_does_not_block_other_incoming_items(client, monkeypatch):
    from concurrent.futures import ThreadPoolExecutor
    from threading import Event
    from server import email, exchange_mail, inbox_rules
    entered, resume = Event(), Event()

    def mark_read(account, mid):
        entered.set()
        resume.wait(timeout=10)
        return dict(marked=True, message_id=mid)

    monkeypatch.setattr(email, "_accounts", lambda: [dict(id="test")])
    monkeypatch.setattr(exchange_mail, "mark_read", mark_read)
    inbox_rules.add_rule(dict(source="email", field="subject", op="contains",
                              value="s2s", action="seen_archive"))
    with ThreadPoolExecutor(max_workers=2) as pool:
        first = pool.submit(inbox.ingest, _letter(title="s2s", account="test"))
        try:
            assert entered.wait(timeout=3)
            second = pool.submit(inbox.ingest, _letter(external_id="other"))
            assert second.result(timeout=3)["created"]
            assert inbox.count()["new"] == 1
        finally:
            resume.set()
        assert first.result(timeout=3)["item"]["processing_status"] == "archived"


def test_pending_rule_only_replays_matching_untouched_items(client):
    from server import inbox_rules
    payload = _letter(source="chatzone", title="s2s")
    iid = inbox.ingest(payload)["item"]["item_id"]
    rule = inbox_rules.add_rule(dict(source="chatzone", field="subject", op="contains",
                                      value="s2s", action="archive"))
    assert inbox.apply_pending_rule(iid, dict(rule, value="s2"))["repeated"]
    assert inbox.apply_pending_rule(iid, rule)["item"]["processing_status"] == "archived"
    assert inbox.apply_pending_rule(iid, rule)["repeated"]
    inbox.undo(iid)
    assert inbox.apply_pending_rule(iid, rule)["repeated"]
    assert inbox.ingest(payload)["item"]["processing_status"] == "new"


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
    assert base["chatzone"]["direct_messages"] and base["chatzone"]["mentions"]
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
    r = client.post("/api/inbox/settings", json={"chatzone": {
        "channels": [], "direct_messages": False, "mentions": True}})
    assert r.status_code == 200
    cfg = client.get("/api/inbox/settings").json()["settings"]["chatzone"]
    assert not cfg["channels"] and not cfg["direct_messages"] and cfg["mentions"]


def _direct(post, minute, **overrides):
    payload = dict(source="chatzone", channel_type="direct", external_id=post,
                   sender="alice", scope="personal", thread_ref="root-" + post,
                   title="Сообщение " + post, text="Текст " + post,
                   classification="task", received_at=f"2026-12-01T10:{minute:02d}:00Z")
    return inbox.ingest({**payload, **overrides})["item"]["item_id"]


def test_direct_rows_preserve_posts_and_only_resolve_explicit_ids(client):
    first = _direct("one", 1, author_name="Имя", classification="unclassified")
    _direct("two", 2, is_mention=True, classification="unclassified")
    last = _direct("three", 3, author_name="Другое имя")
    page = client.get("/api/inbox/items").json()
    assert page["count"] == page["summary"]["total"] == page["summary"]["new"] == 1
    assert client.get("/api/inbox/count").json() == dict(total=1, new=1, unclassified=1)
    row, = page["items"]
    assert row["item_id"] == last and row["thread_ref"] == "root-three"
    assert [p["external_id"] for p in row["direct_earlier"]] == ["two", "one"]
    assert row["direct_earlier"][0]["is_mention"] is True
    raw = client.get("/api/inbox/items?group_direct=false").json()
    assert raw["count"] == raw["summary"]["new"] == 3
    assert all("direct_earlier" not in item for item in raw["items"])
    assert inbox.get(first)["thread_ref"] == "root-one"
    assert client.get("/api/inbox/items?scope=work").json()["count"] == 0

    # Решение отдельного MR, затем приход нового сообщения во время массового действия.
    inbox.archive(last)
    remaining, = client.get("/api/inbox/items").json()["items"]
    assert remaining["external_id"] == "two" and len(remaining["direct_earlier"]) == 1
    snapshot = [remaining["item_id"], first]
    arriving = _direct("four", 4)
    assert inbox.bulk(snapshot, "archive")["ok_count"] == 2
    assert [i["item_id"] for i in client.get("/api/inbox/items").json()["items"]] == [arriving]
    assert inbox.count() == dict(total=4, new=1, unclassified=0)
    assert client.get("/api/inbox/items?filter=archived").json()["count"] == 3


def test_direct_groups_respect_identity_scope_and_snooze_deadline(client):
    now = datetime.now(timezone.utc)
    _direct("one", 1)
    _direct("two", 2)
    later = _direct("later", 3, thread_ref="root-one")
    inbox.snooze(later, (now + timedelta(hours=1)).isoformat())
    for n, override in enumerate((dict(account="second"), dict(sender="bob"),
                                  dict(scope="work"), dict(channel_type="group"),
                                  dict(channel_type="open", is_mention=True),
                                  dict(sender=""), dict(sender="")), 4):
        _direct(str(n), n, **override)
    page = inbox.list_items("all", now=now, group_direct=True)
    assert page["count"] == page["summary"]["total"] == inbox.count(now=now)["total"] == 9
    assert page["summary"]["snoozed"] == 1
    assert page["summary"]["new"] == inbox.count(now=now)["new"] == 8
    future = now + timedelta(hours=2)
    page = inbox.list_items(now=future, group_direct=True)
    assert page["count"] == page["summary"]["total"] == inbox.count(now=future)["total"] == 8
    row, = [r for r in page["items"] if "direct_earlier" in r]
    assert row["item_id"] == later and len(row["direct_earlier"]) == 2


def test_badge_reads_only_changed_files_and_honours_snooze_expiry(client, monkeypatch):
    item = inbox.ingest(_letter(source="manual"))["item"]
    other = inbox.ingest(_letter(source="manual", external_id="second"))["item"]
    now = datetime.now(timezone.utc)
    inbox.snooze(item["item_id"], (now + timedelta(hours=1)).isoformat())
    reads = []
    read = inbox._read

    def track(path):
        reads.append(path.name)
        return read(path)

    monkeypatch.setattr(inbox, "_read", track)
    assert inbox.count(now=now)["new"] == 1
    assert len(reads) == 2
    assert inbox.count(now=now + timedelta(hours=2))["new"] == 2
    assert len(reads) == 2
    inbox.archive(other["item_id"])
    reads.clear()
    assert inbox.count(now=now)["new"] == 0
    assert reads == [other["item_id"] + ".md"]
    (inbox._dir() / (item["item_id"] + ".md")).unlink()
    assert inbox.count()["total"] == 1


def test_inbox_page_revalidates_and_keeps_scopes_separate(client):
    work = inbox.ingest(_letter(source="manual", text="Подробности " * 500))["item"]
    inbox.ingest(_letter(source="manual", external_id="private", scope="personal"))
    url = "/api/inbox/items?filter=all&scope=work"
    response = client.get(url, headers={"Accept-Encoding": "gzip"})
    assert response.status_code == 200
    assert response.headers["content-encoding"] == "gzip"
    assert response.headers["cache-control"] == "no-store"
    assert [m["item_id"] for m in response.json()["items"]] == [work["item_id"]]
    headers = {"If-None-Match": response.headers["etag"], "Accept-Encoding": "identity"}
    same = client.get(url, headers=headers)
    assert same.status_code == 304 and not same.content
    personal = client.get(url.replace("work", "personal"), headers=headers)
    assert personal.status_code == 200
    assert [m["scope"] for m in personal.json()["items"]] == ["personal"]
    path = inbox._dir() / (work["item_id"] + ".md")
    path.write_text(path.read_text(encoding="utf-8").replace("Подробности", "Дополнения"),
                    encoding="utf-8")
    changed = client.get(url, headers=headers)
    assert changed.status_code == 200 and "content-encoding" not in changed.headers
    assert "Дополнения" in changed.json()["items"][0]["body"]


def test_inbox_list_and_badge_share_reads_but_not_mutable_results(client, monkeypatch):
    inbox.ingest(_letter(source="manual"))
    assert inbox.count()["new"] == 1
    monkeypatch.setattr(inbox, "_read", lambda path: pytest.fail("повторное чтение файла"))
    first = inbox.list_items()["items"][0]
    first["history"].clear()
    first["processing_status"] = "archived"
    second = inbox.list_items()["items"][0]
    assert second["processing_status"] == "new"
    assert second["history"][0]["action"] == "ingested"


def test_history_preview_and_versioned_apply(client, monkeypatch):
    from server import inbox_rules
    calls = []
    monkeypatch.setattr(inbox, "_sync_read_if_needed", lambda e, actor: calls.append(e) or e)
    first, second, personal = [inbox.ingest(_letter(title="S2S: заявка одобрена",
        scope="personal" if i == 2 else "work", external_id="test-%s" % i))["item"] for i in range(3)]
    rule = dict(source="email", field="subject", op="contains", value="s2s", action="archive")
    preview = client.post("/api/inbox/rules/preview", json=dict(rule=rule, scope="work")).json()
    assert preview["matches"] == len(preview["targets"]) == 2
    assert inbox.get(first["item_id"])["version"] == 1
    saved = inbox_rules.add_rule(rule)
    target = "/api/inbox/" + first["item_id"]
    assert "Сейчас подходит" in client.get(target + "/rules").json()["rows"][0]["reason"]
    client.post("/api/inbox/" + second["item_id"] + "/classify", json={"classification": "task"}).raise_for_status()
    body = dict(rule=saved, scope="work", targets=preview["targets"])
    path = "/api/inbox/rules/apply"
    assert client.post(path, json=body, headers=_agent_headers()).status_code == 403
    assert client.post(path, json=dict(body, targets=preview["targets"] * 51)).status_code == 400
    assert client.post(path, json=dict(body, rule=dict(saved, action="seen"))).status_code == 400
    res = client.post(path, json=body).json()
    assert res["applied"] == res["skipped"] == 1
    assert not calls and inbox.get(personal["item_id"])["processing_status"] == "new"
    assert "Сработало" in client.get(target + "/rules").json()["rows"][0]["reason"]
    assert client.post(path, json=body).json()["applied"] == 0
    assert client.post(target + "/undo", json=dict(expected_version=1)).json()["repeated"]
    assert not client.post(target + "/undo", json=dict(expected_version=res["reversible"][0]["version"])).json()["repeated"]
    assert client.post(target + "/undo", json={}).json()["repeated"]
    assert inbox.get(first["item_id"])["processing_status"] == "new"
    assert inbox.ingest(_letter(title="s2s", external_id="new"))["item"]["processing_status"] == "archived"
    assert not calls


# --- принудительный прогон правил (кнопка «Обработать по правилам») -----------

def _skill_trigger(rule_id: str = "trigger-x") -> dict:
    return {"id": rule_id, "rev": 1, "enabled": True, "name": "t",
            "source": "chatzone", "action": "skill", "skill": "oms-mr-approve",
            "since": "2099-01-01T00:00:00+00:00",
            "groups": [[{"field": "channel_type", "op": "equals", "value": "direct"}]]}


def test_apply_rules_now_applies_legacy_and_records_history(client):
    from server import inbox, inbox_rules
    # правило добавлено ПОСЛЕ сбора — как в реальном кейсе MR !200
    iid = inbox.ingest(_letter(external_id="a@mail", sender="noreply@ozon.ru"))["item"]["item_id"]
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="noreply@ozon.ru", action="archive"))
    res = inbox.apply_rules_now(iid)
    assert res["applied"] and not res["queued"]
    entry = inbox.get(iid)
    assert entry["processing_status"] == "archived"
    assert any(h.get("action") == "rules_applied_forced" for h in entry["history"])


def test_apply_rules_now_skill_queues_despite_since(client, monkeypatch):
    from server import inbox, inbox_rules
    monkeypatch.setattr(inbox_rules, "load_rules", lambda: [_skill_trigger()])
    iid = inbox.ingest(_letter(source="chatzone", external_id="v-test",
                               channel_type="direct", channel="A.T.",
                               received_at="2026-12-21T18:00:00+00:00",
                               text="https://gitlab.ozon.ru/g/p/-/merge_requests/1",
                               title="MR"))["item"]["item_id"]
    res = inbox.apply_rules_now(iid)
    assert res["queued"] == ["trigger-x"]
    entry = inbox.get(iid)
    assert entry["processing_status"] == "new"  # скил сам решит исход


def test_apply_rules_now_skill_dedup(client, monkeypatch):
    """Повторный клик не ставит второй скил-эвент (дедуп capture)."""
    from server import inbox, inbox_automation, inbox_rules
    monkeypatch.setattr(inbox_rules, "load_rules", lambda: [_skill_trigger()])
    iid = inbox.ingest(_letter(source="chatzone", external_id="v-dup",
                               channel_type="direct", channel="A.T.",
                               received_at="2026-12-21T18:00:00+00:00",
                               text="https://gitlab.ozon.ru/g/p/-/merge_requests/2",
                               title="MR"))["item"]["item_id"]
    inbox.apply_rules_now(iid)
    res2 = inbox.apply_rules_now(iid)
    assert res2["queued"] == ["trigger-x"]
    saved = inbox_automation.repo.get(
        "incoming",
        inbox_automation.repo.key("urn:assistant:chatzone", "v-dup", "trigger-x"),
        optional=True)
    assert saved and saved["status"] in ("queued", "processed")


def test_apply_rules_now_skips_non_matching(client):
    from server import inbox, inbox_rules
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="other@x.ru", action="archive"))
    iid = inbox.ingest(_letter(external_id="b@mail"))["item"]["item_id"]
    res = inbox.apply_rules_now(iid)
    assert not res["applied"] and not res["queued"]
    assert res["skipped"] and inbox.get(iid)["processing_status"] == "new"


def test_apply_rules_now_rejects_processed(client):
    from server import inbox
    iid = inbox.ingest(_letter(external_id="c@mail"))["item"]["item_id"]
    inbox.archive(iid, actor="owner")
    with pytest.raises(ValueError):
        inbox.apply_rules_now(iid)


def test_apply_rules_endpoint_owner_only(client):
    from server import inbox, inbox_rules
    iid = inbox.ingest(_letter(external_id="d@mail", sender="noreply@ozon.ru"))["item"]["item_id"]
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="noreply@ozon.ru", action="archive"))
    r = client.post(f"/api/inbox/{iid}/apply-rules")
    assert r.status_code == 200
    assert r.json()["applied"]
    # агент решать за владельца не может
    r2 = client.post(f"/api/inbox/{iid}/apply-rules", headers=_agent_headers())
    assert r2.status_code == 403


def test_apply_rules_now_capture_outside_inbox_lock(client, monkeypatch):
    """capture берёт repo.LOCK, а воркер доставки (_resolve) держит repo.LOCK
    и берёт inbox._LOCK — вызов capture под inbox._LOCK инвертирует порядок
    блокировок и даёт дедлок (ревью 21.12, находка 3)."""
    from server import inbox, inbox_automation
    iid = inbox.ingest(_letter(external_id="lock@mail"))["item"]["item_id"]
    # RLock не умеет locked(); подменяем на обычный Lock — детекция честная
    import threading
    monkeypatch.setattr(inbox, "_LOCK", threading.Lock())
    locked_at_capture = []
    real = inbox_automation.capture

    def spy(item, **kw):
        locked_at_capture.append(inbox._LOCK.locked())
        return real(item, **kw)

    monkeypatch.setattr(inbox_automation, "capture", spy)
    inbox.apply_rules_now(iid)
    assert locked_at_capture == [False]


def test_apply_rules_now_marks_letter_read_for_seen_rules(client, monkeypatch):
    """seen/seen_archive при принудительном прогоне помечают письмо
    прочитанным в ящике — тот же пайплайн, что при сборе (ревью 21.12,
    находка 2)."""
    from server import email as email_mod, exchange_mail as em, inbox, inbox_rules
    iid = inbox.ingest(_letter(external_id="seen@mail", account="edudorov@ozon.ru",
                               sender="noreply@ozon.ru"))["item"]["item_id"]
    marked = []
    monkeypatch.setattr(em, "mark_read", lambda a, mid: marked.append(mid)
                        or dict(marked=True, message_id=mid))
    monkeypatch.setattr(email_mod, "_accounts", lambda: [dict(
        id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
        collect=True, password="p", ews_url=em.OZON_EWS)])
    inbox_rules.add_rule(dict(source="email", field="sender", op="contains",
                              value="noreply@ozon.ru", action="seen_archive"))
    res = inbox.apply_rules_now(iid)
    assert res["applied"]
    assert marked == ["seen@mail"]
