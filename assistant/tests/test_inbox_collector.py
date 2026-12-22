"""Коллектор живых входящих (T2916, этапы 1–2, 4): почта/чатзон/JIT/календарь
→ универсальный Inbox.

Обязательные кейсы:
- новые письма попадают в Inbox и видны через выборку;
- повторный проход не плодит дублей (идемпотентный ingest);
- watermark: письма не новее последнего ingest-нутого пропускаются;
- остаток сверх max_per_pass добирается следующим проходом;
- первый запуск без watermark: старьё за пределами lookback не заливается;
- сбой источника фиксируется как degraded и восстанавливается;
- выключатель enabled=false останавливает сбор;
- чатзон: посты по белому списку, mention_only_in режет без упоминания,
  свои посты владельца не заносятся, дедуп по id поста;
- JIT: тикеты с content_version=updated, повтор без дубля;
- календарь: события EWS, дедуп по ItemId+Start.
"""
import json
from datetime import datetime, timedelta, timezone

import pytest

from server import config, exchange_mail, inbox, inbox_collector
from server import email as email_mod


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME,
              config.SKILLS, config.STATE):
        d.mkdir(parents=True, exist_ok=True)
    # настройки коллектора — только явные в тестах, боевой settings.json не читаем
    monkeypatch.setattr(inbox_collector, "read_settings", lambda: {})


def _account():
    return dict(id="f25f760f", provider="exchange", login="edudorov@ozon.ru",
                collect=True, password="app-password",
                ews_url="https://mailsec.o3t.ru/EWS/Exchange.asmx")


def _row(uid, received, subject="Тема", mid="", body="Текст письма"):
    return dict(uid=uid, from_name="Иванов", from_addr="ivanov@example.com",
                subject=subject, date=received, seen=False,
                message_id=mid, thread_id="conv-1", body=body,
                body_html=False, files_omitted=False)


def _page(rows):
    return lambda account, folder, limit, include_body=False: (rows, 0)


def _items():
    return inbox.list_items(filter="all")["items"]


def _cfg(**over):
    cfg = dict(enabled=True, poll_s=180, lookback_h=24, max_per_pass=10,
               owner_handle="edudorov",
               chatzone=dict(enabled=True,
                             channels=["oms-public", "oms-local"],
                             mention_only_in=["oms-public"], poll_s=300),
               jit=True, calendar=True, calendar_days=7)
    cfg.update(over)
    return cfg


class _CollectorClock(datetime):
    # Время первого опроса относительно писем и постов в тестовых выборках.
    @classmethod
    def now(cls, tz=None):
        return cls(2026, 12, 3, 13, tzinfo=timezone.utc).astimezone(tz)


@pytest.fixture()
def env(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(inbox_collector, "datetime", _CollectorClock)
    monkeypatch.setattr(email_mod, "_accounts", lambda: [_account()])
    monkeypatch.setattr(inbox_collector, "_cz_identity",
                        lambda: dict(user_id="me-id", username="edudorov"))
    return monkeypatch


# --- основной поток -----------------------------------------------------------

def test_new_letters_ingested_and_visible(env):
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:00:00Z", mid="m1@x",
                            subject="Спецификация фичи", body="Нужно прислать спеку")]))
    st = inbox_collector.poll_once(_cfg())
    assert st["accounts"] == 1 and st["ingested"] == 1 and st["errors"] == 0
    items = _items()
    assert len(items) == 1
    assert items[0]["source"] == "email"
    assert items[0]["sender"] == "ivanov@example.com"
    assert items[0]["title"] == "Спецификация фичи"


@pytest.mark.parametrize("subject,body", [
    ("s2s: заявка одобрена", "Результат проверки"),
    ("Заявка одобрена", "Подробности " * 30 + "S2S"),
    pytest.param("Заявка", "Детали. " * 2600 + "S2S", id="match-after-storage-limit"),
])
def test_s2s_rules_archive_before_exchange_even_on_failure(env, subject, body):
    from server import inbox_rules
    rule = inbox_rules.add_rule(dict(source="email", field="subject", op="contains",
                                      value="s2s", action="seen_archive"))
    other = inbox_rules.add_rule(dict(source="email", field="sender", op="starts",
                                       value="ivanov@", action="seen"))
    row = _row("uid", "2026-12-03T10:00:00Z", subject=subject, body=body, mid="s2s@x")
    env.setattr(exchange_mail, "messages", _page([row]))
    writes, attempts = [], []
    dump = inbox._dump

    def record_write(entry):
        writes.append(entry["processing_status"])
        dump(entry)

    def fail(account, mid):
        attempts.append((mid, inbox.count()["new"], inbox.list_items("archived")["count"]))
        raise exchange_mail.MailError("HTTP 500")

    env.setattr(inbox, "_dump", record_write)
    env.setattr(exchange_mail, "mark_read", fail)
    stats = inbox_collector.poll_once(_cfg())
    assert stats["ingested"] == 1 and stats["errors"] == 0
    assert attempts == [("s2s@x", 0, 1)]
    assert writes == ["archived", "archived"]
    assert inbox.list_items("new")["items"] == [] and inbox.count()["new"] == 0
    item, = _items()
    assert len(item["body"]) <= inbox._MAX_TEXT
    assert [h["action"] for h in item["history"]] == ["ingested", "archived", "email_seen_failed"]
    assert item["history"][1]["rule_ids"] == [rule["id"], other["id"]]
    assert item["history"][2]["error"] == "HTTP 500"
    inbox.undo(item["item_id"])
    row["date"] = "2026-12-03T10:10:00Z"
    assert inbox_collector.poll_once(_cfg())["duplicates"] == 1
    assert inbox.count()["new"] == 1 and len(attempts) == 1


def test_second_poll_no_duplicates(env):
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:00:00Z", mid="m1@x")]))
    inbox_collector.poll_once(_cfg())
    # то же письмо в новой выборке (то же время) — мимо watermark
    st = inbox_collector.poll_once(_cfg())
    assert st["ingested"] == 0 and st["skipped_old"] == 1
    # то же письмо с более новым временем (движение в папке) — дедуп ingest'ом
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:05:00Z", mid="m1@x")]))
    st = inbox_collector.poll_once(_cfg())
    assert st["ingested"] == 0 and st["duplicates"] == 1
    assert len(_items()) == 1


# --- watermark и флуд-защита ---------------------------------------------------

def test_watermark_skips_not_newer(env):
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:00:00Z", mid="m1@x")]))
    inbox_collector.poll_once(_cfg())
    # письмо со СТАРЫМ временем пришло в выборку после — мимо watermark
    env.setattr(exchange_mail, "messages",
                _page([_row("u2", "2026-12-03T09:00:00Z", mid="m2@x")]))
    st = inbox_collector.poll_once(_cfg())
    assert st["ingested"] == 0 and st["skipped_old"] == 1
    assert len(_items()) == 1


def test_max_per_pass_pickup_next_run(env):
    rows = [_row("u%d" % i, "2026-12-03T%02d:00:00Z" % (8 + i), mid="m%d@x" % i)
            for i in range(4)]
    env.setattr(exchange_mail, "messages", _page(rows))
    # watermark заранее: свежее только 10:00 и 11:00, за проход берём 1
    inbox.set_source_status("email", ok=True, watermark="2026-12-03T09:30:00+00:00")
    st = inbox_collector.poll_once(_cfg(max_per_pass=1))
    assert st["ingested"] == 1 and st["skipped_old"] == 2
    st = inbox_collector.poll_once(_cfg(max_per_pass=1))
    assert st["ingested"] == 1
    assert len(_items()) == 2


def test_first_run_without_watermark_lookback(env):
    now = _CollectorClock.now(timezone.utc)
    fmt = "%Y-%m-%dT%H:%M:%S+00:00"
    old = (now - timedelta(days=5)).strftime(fmt)
    fresh = (now - timedelta(minutes=5)).strftime(fmt)
    env.setattr(exchange_mail, "messages",
                _page([_row("u-old", old, mid="m-old@x"),
                       _row("u-new", fresh, mid="m-new@x")]))
    st = inbox_collector.poll_once(_cfg())
    assert st["ingested"] == 1 and st["skipped_old"] == 1
    assert [i["external_id"] for i in _items()] == ["m-new@x"]


# --- устойчивость --------------------------------------------------------------

def test_source_degraded_on_error(env):
    def _boom(account, folder, limit, include_body=False):
        raise exchange_mail.MailError("Exchange вернул ошибку ErrorAccessDenied.")
    env.setattr(exchange_mail, "messages", _boom)
    st = inbox_collector.poll_once(_cfg())
    assert st["errors"] == 1 and st["ingested"] == 0
    src = next(s for s in inbox.get_sources() if s["source"] == "email")
    assert src["ok"] is False and "ErrorAccessDenied" in src["error"]


def test_recovers_to_ok_after_error(env):
    def _boom(account, folder, limit, include_body=False):
        raise exchange_mail.MailError("Exchange вернул ошибку ErrorServerBusy.")
    env.setattr(exchange_mail, "messages", _boom)
    inbox_collector.poll_once(_cfg())
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:00:00Z", mid="m1@x")]))
    inbox_collector.poll_once(_cfg())
    src = next(s for s in inbox.get_sources() if s["source"] == "email")
    assert src["ok"] is True and src["error"] == ""


def test_disabled_config_skips_collection(env):
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:00:00Z", mid="m1@x")]))
    st = inbox_collector.poll_once(_cfg(enabled=False))
    assert st["accounts"] == 0 and st["ingested"] == 0
    assert _items() == []


def test_settings_key_overrides_defaults(tmp_path, monkeypatch):
    import json
    _prep(tmp_path, monkeypatch)
    cfg_file = tmp_path / "settings.json"
    cfg_file.write_text(json.dumps({"inbox": {"poll_s": 30, "enabled": False}}),
                        encoding="utf-8")
    monkeypatch.setattr(inbox_collector, "read_settings",
                        lambda: json.loads(cfg_file.read_text(encoding="utf-8")))
    cfg = inbox_collector.config()
    assert cfg["enabled"] is False
    assert cfg["poll_s"] == 60  # минимум 60: короткий интервал не убивает EWS


# --- чатзон (этап 2) ------------------------------------------------------------

def _post(pid, created, message, author="a1"):
    return dict(id=pid, author_id=author, create_at=created, message=message,
                reply_count=2)


def test_chatzone_posts_ingested(env):
    posts = [_post("p1", "2026-12-03T11:00:00.000Z", "Нужно прислать отчёт, дедлайн"),
             _post("p2", "2026-12-03T12:00:00.000Z", "Обсуждаем релиз")]
    env.setattr(inbox_collector, "_cz_posts", lambda channel: posts)
    st = inbox_collector.poll_chatzone(_cfg())
    assert st["channels"] == 2 and st["ingested"] == 2 and st["errors"] == 0
    items = [i for i in _items() if i["source"] == "chatzone"]
    assert len(items) == 2
    assert items[0]["channel"] in ("oms-public", "oms-local")
    assert items[0]["thread_ref"] == items[0]["external_id"]


def test_chatzone_mention_filter_and_own_threads(env):
    posts = [
        _post("p-own", "2026-12-03T11:00:00.000Z", "мой тред", author="me-id"),
        _post("p-noise", "2026-12-03T11:05:00.000Z", "без упоминаний"),
        _post("p-mention", "2026-12-03T11:10:00.000Z", "@edudorov глянь, нужно"),
    ]
    env.setattr(inbox_collector, "_cz_posts", lambda channel: posts)
    # oms-public в mention_only_in: только упоминания и треды с участием
    st = inbox_collector.poll_chatzone(_cfg())
    assert st["filtered"] == 1 and st["ingested"] == 3
    ids = sorted(i["external_id"] for i in _items() if i["source"] == "chatzone")
    assert ids == ["p-mention", "p-noise", "p-own"]


def test_chatzone_post_markdown_cleaned(env):
    """Пост бота MR-approval с markdown-экранированием и автолинком:
    заголовок без URL и без бэкслешей, текст без экранирования."""
    post = _post("p-md", "2026-12-03T12:00:00.000Z",
                 "\\[core\\] Фиск автоинкрементных полей при разрахивировании\n"
                 "<https://gitlab.ozon.ru/oms/go/service/core/-/merge_requests/1725/diffs>")
    assert inbox_collector._ingest_post(post, "oms-mr-approval") is True
    items = [i for i in _items() if i["source"] == "chatzone"]
    assert len(items) == 1
    assert items[0]["title"].startswith("[core] Фиск автоинкрементных полей")
    assert "https://" not in items[0]["title"]
    assert "\\[" not in items[0]["body"]
    assert "<https://" not in items[0]["body"]
    assert "gitlab.ozon.ru/oms/go/service/core" in items[0]["body"]


def test_link_only_title_for_new_and_existing_direct_messages(env):
    url = "https://gitlab.ozon.ru/qa/clients/ozoms/-/merge_requests/512"
    title = "MR !512 · qa/clients/ozoms"
    assert inbox_collector._cz_title("<" + url + "/diffs>") == title
    assert inbox_collector._cz_title("https://example.org/private?q=hidden") == "Ссылка · example.org"
    assert inbox_collector._cz_title("Нужен ответ\n" + url) == "Нужен ответ"
    assert inbox_collector._cz_title("https://gitlab.ozon.ru.other/qa/clients/ozoms/-/merge_requests/512") == (
        "Ссылка · gitlab.ozon.ru.other")
    assert inbox_collector._ingest_post(dict(_post("fresh", "2026-12-03T12:30:00Z", url),
                                             channel_type="direct"), "Автор")
    old = inbox.ingest(dict(source="chatzone", channel_type="direct", scope="personal",
                            external_id="old", title="(без текста)", text=url))["item"]
    assert old["title"] == "(без текста)"
    assert all(row["title"] == title and row["body"] == url for row in _items())
    assert inbox.get(old["item_id"])["version"] == 1


def test_chatzone_ingest_idempotent(env):
    post = _post("p1", "2026-12-03T11:00:00.000Z", "тред про релиз")
    assert inbox_collector._ingest_post(post, "oms-local") is True
    # повторный проход и тот же пост из другого канала — дубля нет
    assert inbox_collector._ingest_post(post, "oms-local") is False
    assert inbox_collector._ingest_post(post, "oms-public") is False
    assert len([i for i in _items() if i["source"] == "chatzone"]) == 1


def test_chatzone_disabled_skips(env):
    st = inbox_collector.poll_chatzone(_cfg(chatzone=dict(enabled=False)))
    assert st["channels"] == 0 and st["ingested"] == 0


def test_chatzone_expired_login_preserves_cursor_and_skips_channel_retries(env):
    from server import mcp
    before = "2026-12-03T09:00:00+00:00"
    inbox.set_source_status("chatzone", ok=True, watermark=before)
    def unauthorized():
        raise mcp.MCPError("MCP tools/call: HTTP Error 401: private details")
    env.setattr(inbox_collector, "_cz_identity", unauthorized)
    env.setattr(inbox_collector, "_cz_posts", lambda _: pytest.fail("duplicate 401"))
    assert inbox_collector.poll_chatzone(_cfg())["errors"] == 1
    source = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    assert not source["ok"] and source["watermark"] == before
    assert "401" in source["error"] and "private details" not in source["error"]


def test_chatzone_degraded_on_error(env):
    def _boom(channel):
        raise RuntimeError("mcp timeout")
    env.setattr(inbox_collector, "_cz_posts", _boom)
    st = inbox_collector.poll_chatzone(_cfg())
    assert st["errors"] == 2 and st["ingested"] == 0
    src = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    assert src["ok"] is False and "RuntimeError" in src["error"]


def _cz_cfg_simple(**over):
    cz = dict(enabled=True, channels=["oms-local"], mention_only_in=[],
              poll_s=300)
    return _cfg(chatzone=cz, **over)


def test_chatzone_watermark_moves_to_last_ingested(env):
    posts = [_post("p1", "2026-12-03T11:00:00.000Z", "Нужно прислать отчёт"),
             _post("p2", "2026-12-03T12:00:00.000Z", "Обсуждаем релиз")]
    env.setattr(inbox_collector, "_cz_posts", lambda channel: posts)
    inbox_collector.poll_chatzone(_cz_cfg_simple())
    src = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    assert src["ok"] is True
    # watermark — дата последнего успешно ingest-нутого поста, а не now()
    assert src["watermark"].startswith("2026-12-03T12:00:00")


def test_chatzone_rejected_post_retried_next_pass(env):
    posts = [_post("p1", "2026-12-03T11:00:00.000Z", "Нужно прислать отчёт"),
             _post("p2", "2026-12-03T12:00:00.000Z", "Обсуждаем релиз")]
    env.setattr(inbox_collector, "_cz_posts", lambda channel: posts)
    orig = inbox_collector._ingest_post

    def _flaky(post, channel):
        if post["id"] == "p2":
            raise ValueError("validate fail")
        return orig(post, channel)

    env.setattr(inbox_collector, "_ingest_post", _flaky)
    st = inbox_collector.poll_chatzone(_cz_cfg_simple())
    assert st["ingested"] == 1 and st["errors"] == 1
    src = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    # watermark не ушёл в now() — упавший пост остаётся в окне следующего прохода
    assert src["watermark"].startswith("2026-12-03T11:00:00")
    env.setattr(inbox_collector, "_ingest_post", orig)
    st2 = inbox_collector.poll_chatzone(_cz_cfg_simple())
    assert st2["ingested"] == 1 and st2["errors"] == 0


# --- JIT (этап 2б) ----------------------------------------------------------------

def _issue(key, updated, summary="Починить ручку"):
    return dict(key=key, fields=dict(summary=summary, updated=updated,
                                     description="нужно сделать",
                                     status=dict(name="In Progress"),
                                     reporter=dict(name="ivanov")))


def test_jira_issues_ingested_with_version(env):
    env.setattr(inbox_collector, "_jira_issues",
                lambda: [_issue("OMS-10153", "2026-12-03T10:00:00.000+0000")])
    st = inbox_collector.poll_jira(_cfg())
    assert st["fetched"] == 1 and st["ingested"] == 1 and st["errors"] == 0
    items = [i for i in _items() if i["source"] == "jira"]
    assert len(items) == 1 and items[0]["external_id"] == "OMS-10153"


def test_jira_updated_issue_creates_new_version(env):
    env.setattr(inbox_collector, "_jira_issues",
                lambda: [_issue("OMS-1", "2026-12-03T10:00:00.000+0000")])
    inbox_collector.poll_jira(_cfg())
    env.setattr(inbox_collector, "_jira_issues",
                lambda: [_issue("OMS-1", "2026-12-03T12:00:00.000+0000")])
    st = inbox_collector.poll_jira(_cfg())
    assert st["ingested"] == 1
    assert len([i for i in _items() if i["source"] == "jira"]) == 2


def test_jira_disabled_skips(env):
    st = inbox_collector.poll_jira(_cfg(jit=False))
    assert st["fetched"] == 0 and st["errors"] == 0


def test_jira_degraded_on_error(env):
    def _boom():
        raise RuntimeError("jit not ok")
    env.setattr(inbox_collector, "_jira_issues", _boom)
    st = inbox_collector.poll_jira(_cfg())
    assert st["errors"] == 1
    src = next(s for s in inbox.get_sources() if s["source"] == "jira")
    assert src["ok"] is False


# --- календарь (этап 4) -------------------------------------------------------------

def _event(uid, start, subject="Созвон по релизу"):
    end = "2026-12-03T" + start.split("T")[1]
    return dict(uid=uid, subject=subject, start=start, end=end,
                location="Zoom", organizer="boss@ozon.ru")


def test_calendar_events_ingested(env):
    env.setattr(exchange_mail, "calendar_events",
                lambda acc, days=7: [_event("e1", "2026-12-04T10:00:00.000Z")])
    st = inbox_collector.poll_calendar(_cfg())
    assert st["accounts"] == 1 and st["ingested"] == 1 and st["errors"] == 0
    items = [i for i in _items() if i["source"] == "calendar"]
    assert len(items) == 1 and items[0]["title"] == "Созвон по релизу"


def test_calendar_dedup_on_second_pass(env):
    env.setattr(exchange_mail, "calendar_events",
                lambda acc, days=7: [_event("e1", "2026-12-04T10:00:00.000Z")])
    inbox_collector.poll_calendar(_cfg())
    st = inbox_collector.poll_calendar(_cfg())
    assert st["ingested"] == 0 and st["duplicates"] == 1
    assert len([i for i in _items() if i["source"] == "calendar"]) == 1


def test_calendar_disabled_skips(env):
    st = inbox_collector.poll_calendar(_cfg(calendar=False))
    assert st["accounts"] == 0 and st["ingested"] == 0


def test_calendar_degraded_on_error(env):
    def _boom(acc, days=7):
        raise exchange_mail.MailError("Exchange вернул ошибку ErrorAccessDenied.")
    env.setattr(exchange_mail, "calendar_events", _boom)
    st = inbox_collector.poll_calendar(_cfg())
    assert st["errors"] == 1
    src = next(s for s in inbox.get_sources() if s["source"] == "calendar")
    assert src["ok"] is False


# --- разбор ответа MCP -----------------------------------------------------------

def test_mcp_json_parses_text_and_structured():
    assert inbox_collector._mcp_json({"ok": True, "text": '{"posts": [1]}'}) == {"posts": [1]}
    assert inbox_collector._mcp_json(
        {"ok": True, "raw": {"structuredContent": {"issues": []}}}) == {"issues": []}
    assert inbox_collector._mcp_json({"ok": True, "text": "не json"}) == {}


def test_settings_chatzone_overrides(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    cfg_file = tmp_path / "settings.json"
    cfg_file.write_text(json.dumps({"inbox": {
        "owner_handle": "@dudorov",
        "chatzone": {"channels": ["oms-local"], "poll_s": 120},
        "jit": False, "calendar_days": 3}}), encoding="utf-8")
    monkeypatch.setattr(inbox_collector, "read_settings",
                        lambda: json.loads(cfg_file.read_text(encoding="utf-8")))
    cfg = inbox_collector.config()
    assert cfg["owner_handle"] == "dudorov"
    assert cfg["chatzone"]["channels"] == ["oms-local"]
    assert cfg["chatzone"]["poll_s"] == 120
    assert cfg["jit"] is False and cfg["calendar_days"] == 3


def test_settings_chatzone_poll_s_short_interval(tmp_path, monkeypatch):
    # Задержка сообщений чатзона не больше 30 с: интервал 25 с допустим,
    # слишком короткий срезается до 20.
    import json
    _prep(tmp_path, monkeypatch)
    cfg_file = tmp_path / "settings.json"
    cfg_file.write_text(json.dumps({"inbox": {"chatzone": {"poll_s": 25}}}),
                        encoding="utf-8")
    monkeypatch.setattr(inbox_collector, "read_settings",
                        lambda: json.loads(cfg_file.read_text(encoding="utf-8")))
    cfg = inbox_collector.config()
    assert cfg["chatzone"]["poll_s"] == 25
    cfg_file.write_text(json.dumps({"inbox": {"chatzone": {"poll_s": 5}}}),
                        encoding="utf-8")
    assert inbox_collector.config()["chatzone"]["poll_s"] == 20


def test_chatzone_loop_backoff_grows_and_resets(env, monkeypatch):
    """Бэкофф короткого интервала (rework T4249 F001/F002): ошибка прохода
    удваивает паузу до 300 с и не обнуляется при длинном интервале,
    исключение прохода тоже наращивает паузу, чистый проход сбрасывает."""
    import asyncio as aio

    waits = []

    async def fake_wait_for(fut, timeout):
        waits.append(timeout)
        raise aio.TimeoutError

    monkeypatch.setattr(aio, "wait_for", fake_wait_for)
    monkeypatch.setattr(inbox_collector, "config", lambda: dict(
        enabled=True, chatzone=dict(enabled=True, poll_s=25)))
    seq = [dict(fetched=3, ingested=0, errors=1),
           dict(fetched=3, ingested=0, errors=2),
           None,  # исключение прохода
           dict(fetched=3, ingested=0, errors=0),
           dict(fetched=3, ingested=0, errors=0)]

    def poll(cfg):
        if not seq:
            return dict(fetched=3, ingested=0, errors=0)
        r = seq.pop(0)
        if r is None:
            raise RuntimeError("mcp down")
        return r

    monkeypatch.setattr(inbox_collector, "poll_chatzone", poll)

    async def run():
        task = aio.get_event_loop().create_task(
            inbox_collector._chatzone_loop(aio.Event()))
        deadline = aio.get_event_loop().time() + 5
        while len(waits) < 5 and aio.get_event_loop().time() < deadline:
            await aio.sleep(0.01)
        task.cancel()
        try:
            await task
        except aio.CancelledError:
            pass

    aio.run(run())
    # первый wait_for идёт после первого прохода, начальный 25 не записывается
    assert waits[:5] == [50, 100, 200, 25, 25]


def test_chatzone_loop_backoff_long_interval_keeps_interval(env, monkeypatch):
    """F001: при interval >= 300 множитель не обнуляется — пауза не короче
    самого интервала, цикл не крутится без сна."""
    import asyncio as aio

    waits = []

    async def fake_wait_for(fut, timeout):
        waits.append(timeout)
        raise aio.TimeoutError

    monkeypatch.setattr(aio, "wait_for", fake_wait_for)
    monkeypatch.setattr(inbox_collector, "config", lambda: dict(
        enabled=True, chatzone=dict(enabled=True, poll_s=900)))
    monkeypatch.setattr(inbox_collector, "poll_chatzone",
                        lambda cfg: dict(fetched=3, ingested=0, errors=1))

    async def run():
        task = aio.get_event_loop().create_task(
            inbox_collector._chatzone_loop(aio.Event()))
        deadline = aio.get_event_loop().time() + 5
        while len(waits) < 2 and aio.get_event_loop().time() < deadline:
            await aio.sleep(0.01)
        task.cancel()
        try:
            await task
        except aio.CancelledError:
            pass

    aio.run(run())
    assert waits[:2] == [900, 900]  # бэкофф не делает паузу короче интервала


# --- JIT-выборка и правила (уточнение владельца 03.12) ----------------------------

def test_jit_jql_default_covers_all_unresolved(tmp_path, monkeypatch):
    """Дефолтный JQL — все нерешённые на владельце, не только обновлённые
    за 7 дней (уточнение: «только 6 задач, а их больше»)."""
    _prep(tmp_path, monkeypatch)
    cfg = inbox_collector.config()
    assert "resolution = Unresolved" in cfg["jit_jql"]
    assert "updated >= -7d" not in cfg["jit_jql"]
    assert cfg["jit_limit"] == 50


def test_jit_jql_and_limit_configurable(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    cfg_file = tmp_path / "settings.json"
    cfg_file.write_text(json.dumps({"inbox": {
        "jit_jql": "assignee = currentUser() AND updated >= -30d",
        "jit_limit": 100}}), encoding="utf-8")
    monkeypatch.setattr(inbox_collector, "read_settings",
                        lambda: json.loads(cfg_file.read_text(encoding="utf-8")))
    cfg = inbox_collector.config()
    assert "updated >= -30d" in cfg["jit_jql"] and cfg["jit_limit"] == 100
    seen = {}

    def fake_call(server, tool, arguments, timeout_s=30):
        seen.update(arguments)
        return dict(ok=True, text=json.dumps({"issues": []}))

    from server import mcp as mcp_mod
    monkeypatch.setattr(mcp_mod, "call", fake_call)
    assert inbox_collector._jira_issues() == []
    assert seen["jql"].endswith("updated >= -30d") and seen["limit"] == 100


# --- чистка текста письма и треды чатзона (уточнение владельца 03.12 19:33) ----

def test_email_clean_text_strips_utm_and_logo_links():
    """Ozon-рассылка: `[logo]<url utm>` отбрасывается, текстовая ссылка
    превращается в `[текст](url)` без UTM, пустые строки схлопываются."""
    raw = ("[logo]<https://www.ozon.ru/?utm_mid=123&utm_content=header>        "
           "[logo] <https://www.ozon.ru/?utm_mid=456>\n\n\n"
           "Запланированы работы\n"
           "[MSSQL][LOZON] Плановое переключение кластера"
           "<https://s.ozon.ru/r/abc?utm_source=mail>\n"
           "Критичное       2026-12-03 20:05\n")
    out = inbox_collector._email_clean_text(raw)
    assert "utm_" not in out and "logo" not in out
    assert "[MSSQL][LOZON] Плановое переключение кластера](https://s.ozon.ru/r/abc)" in out
    assert "\n\n\n" not in out
    assert "Запланированы работы" in out and "Критичное" in out


def test_email_clean_text_strips_icon_tokens_keeps_text_brackets():
    """Иконко-подобные токены HTML-письма (icon-*, hand-*, *.png, [✖])
    вычищаются; текстовые скобки ([GitLab], [core], [OMS-10091]) остаются."""
    raw = ("[icon-user]     Координатор\n"
           "[icon-settings] Затрагиваемые сервисы\n"
           "[hand-warning]\n"
           "[information.png]\n"
           "[\u2716] [\u2713]\n"
           "[Avatar]<https://x.ru/a>\n"
           "[GitLab] merge request [core]\n"
           "[OMS-10091] закрыта\n")
    out = inbox_collector._email_clean_text(raw)
    for bad in ("icon-", "hand-", "information.png", "\u2716", "\u2713", "Avatar"):
        assert bad not in out, bad
    for good in ("Координатор", "Затрагиваемые сервисы", "[GitLab] merge request [core]", "[OMS-10091] закрыта"):
        assert good in out, good
    # идемпотентность
    assert inbox_collector._email_clean_text(out) == out


def test_email_letter_cleaned_on_ingest(env):
    body = "[logo]<https://x.ru/?utm_mid=1>\nТекст письма [Спека]<https://x.ru/doc>"
    env.setattr(exchange_mail, "messages",
                _page([_row("u1", "2026-12-03T10:00:00Z", mid="m1@x", body=body)]))
    st = inbox_collector.poll_once(_cfg())
    assert st["ingested"] == 1
    item = _items()[0]
    assert "[logo]" not in item["body"] and "utm_" not in item["body"]
    assert "[Спека](https://x.ru/doc)" in item["body"]


def _thread_payload():
    return {
        "next_cursor": "cur-2",
        "participants": [
            {"id": "a1", "full_name": "Иван Иванов", "username": "iivanov"},
            {"id": "a2", "full_name": "", "username": "petrov"},
        ],
        "posts": [
            {"id": "r1", "author_id": "a1", "create_at": "2026-12-03T11:05:00.000Z",
             "message": "первый ответ"},
            {"id": "r2", "author_id": "a2", "create_at": "2026-12-03T11:06:00.000Z",
             "message": "второй <https://gitlab.ozon.ru/x/diffs>"},
        ],
        "root_post": {"id": "p1", "author_id": "a1",
                      "create_at": "2026-12-03T11:00:00.000Z",
                      "message": "корневой пост", "reply_count": 5},
    }


def test_chatzone_thread_returns_root_replies_and_names(env):
    """Полный тред: имена из participants, чистка текста, next_cursor и
    счётчик ответов — для «Подгрузить ещё» (уточнение 03.12 19:33)."""
    assert inbox_collector._ingest_post(
        _post("p1", "2026-12-03T11:00:00.000Z", "корневой пост"), "oms-local") is True
    item = [i for i in _items() if i["source"] == "chatzone"][0]
    seen = {}

    def fake_call(server, tool, arguments, timeout_s=30):
        seen["server"], seen["tool"] = server, tool
        seen["arguments"] = dict(arguments)
        return dict(ok=True, text=json.dumps(_thread_payload()))

    from server import mcp as mcp_mod
    env.setattr(mcp_mod, "call", fake_call)
    th = inbox_collector.chatzone_thread(item["item_id"])
    assert seen["tool"] == "get_thread"
    assert seen["arguments"]["thread_id"] == "p1" and "next" not in seen["arguments"]
    assert th["channel"] == "oms-local" and th["reply_count"] == 5
    assert th["root"]["author"] == "Иван Иванов" and th["root"]["id"] == "p1"
    assert [m["author"] for m in th["replies"]] == ["Иван Иванов", "petrov"]
    assert "gitlab.ozon.ru/x/diffs" in th["replies"][1]["text"]
    assert "<https://" not in th["replies"][1]["text"]
    assert th["next_cursor"] == "cur-2"


def test_chatzone_thread_cursor_pagination(env):
    assert inbox_collector._ingest_post(
        _post("p1", "2026-12-03T11:00:00.000Z", "корневой"), "oms-local") is True
    item = [i for i in _items() if i["source"] == "chatzone"][0]
    seen = []

    def fake_call(server, tool, arguments, timeout_s=30):
        seen.append(dict(arguments))
        return dict(ok=True, text=json.dumps(
            dict(posts=[], root_post=dict(id="p1", reply_count=2))))

    from server import mcp as mcp_mod
    env.setattr(mcp_mod, "call", fake_call)
    first = inbox_collector.chatzone_thread(item["item_id"])
    second = inbox_collector.chatzone_thread(item["item_id"], cursor="cur-2")
    assert "next" not in first or not first["next_cursor"]
    assert seen[1]["next"] == "cur-2"
    assert second["replies"] == []


def test_chatzone_thread_guards(env):
    # не чатзон → ValueError; несуществующий элемент → LookupError
    inbox.ingest(dict(source="email", external_id="m9", title="Письмо",
                      text="текст", sender="a@b.c",
                      received_at="2026-12-03T10:00:00+00:00", scope="work"),
                 actor="collector")
    email_item = [i for i in _items() if i["source"] == "email"][0]
    with pytest.raises(ValueError):
        inbox_collector.chatzone_thread(email_item["item_id"])
    with pytest.raises(LookupError):
        inbox_collector.chatzone_thread("inb-nosuch00")


def test_channel_rate_limit_retries_read_once(env):
    from server import mcp
    waits = []
    attempts = []

    def limited(server, tool, arguments, timeout_s):
        attempts.append(tool)
        if len(attempts) == 1:
            raise mcp.MCPError("HTTP Error 429: Too Many Requests Retry-After: 12")
        return {"ok": True, "text": '{"posts":[{"id":"one"}]}'}

    env.setattr(mcp, "call", limited)
    env.setattr(inbox_collector.time, "sleep", waits.append)
    assert inbox_collector._cz_posts("channel") == [{"id": "one"}]
    assert waits == [12]
    assert attempts == ["get_channel_posts", "get_channel_posts"]


def test_missing_channel_keeps_cursor_and_error_until_next_poll(env):
    before = "2026-12-03T09:00:00+00:00"
    inbox.set_source_status("chatzone", ok=True, watermark=before)
    first = _post("one", "2026-12-03T10:00:00Z", "@edudorov вопрос")
    second = _post("two", "2026-12-03T11:00:00Z", "Ответ")

    def partial(channel):
        if channel == "oms-public":
            raise RuntimeError("Канал недоступен")
        return [second]

    env.setattr(inbox_collector, "_cz_posts", partial)
    assert inbox_collector.poll_chatzone(_cfg())["ingested"] == 1
    source = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    assert not source["ok"] and source["watermark"] == before
    env.setattr(inbox_collector, "_cz_posts", lambda c: [first] if c == "oms-public" else [second])
    assert inbox_collector.poll_chatzone(_cfg())["ingested"] == 1
    assert len(_items()) == 2
    assert next(s for s in inbox.get_sources() if s["source"] == "chatzone")["ok"]


def test_email_links_after_avatar_and_inline_preserve_targets():
    raw = ("[Avatar] Автор письма<https://example.org/user?utm_source=mail&id=42#card>\n"
           "Запрос !12<https://example.org/12> одобрен")
    cleaned = inbox_collector._email_clean_text(raw)
    assert cleaned == ("[Автор письма](https://example.org/user?id=42#card)\n"
                       "Запрос !12 https://example.org/12 одобрен")
    assert inbox_collector._email_clean_text(cleaned) == cleaned


def test_channel_short_rate_limit_backs_off_then_recovers(env):
    from server import mcp
    waits = []

    def limited(*args, **kwargs):
        if len(waits) < 2:
            raise mcp.MCPError("MCP tools/call: HTTP Error 429: Retry-After: 1")
        return {"ok": True, "text": '{"posts":[{"id":"ok"}]}'}

    env.setattr(mcp, "call", limited)
    env.setattr(inbox_collector.time, "sleep", waits.append)
    assert inbox_collector._cz_posts("channel") == [{"id": "ok"}]
    assert waits == [1, 4]


def test_persistent_rate_limit_stops_pass_without_advancing_watermark(env):
    from server import mcp
    before = "2026-12-03T09:00:00+00:00"
    inbox.set_source_status("chatzone", ok=True, watermark=before)
    calls = []
    waits = []

    def limited(server, tool, arguments, timeout_s):
        calls.append(arguments["channel"])
        raise mcp.MCPError("HTTP Error 429: Retry-After: 45")

    env.setattr(mcp, "call", limited)
    env.setattr(inbox_collector.time, "sleep", waits.append)
    cfg = _cfg(chatzone=dict(enabled=True, channels=["a", "b"], mention_only_in=[]))
    assert inbox_collector.poll_chatzone(cfg)["errors"] == 1
    assert waits == [45] and calls == ["a", "a"]
    src = next(s for s in inbox.get_sources() if s["source"] == "chatzone")
    assert not src["ok"] and src["watermark"] == before


def _personal(**overrides):
    return _cfg(chatzone=dict({"enabled": True, "channels": [], "mention_only_in": [],
                               "direct_messages": True, "mentions": True}, **overrides))


def test_direct_and_mentions_everywhere(env):
    when = "2026-12-03T12:30:00Z"
    channels = [dict(id=kind, type=kind, name="other", last_post_at=when)
                for kind in ("open", "private", "group", "direct")]
    users = [dict(id="a1", username="author")]
    posts = [dict(_post("reply-" + c["id"], when, "(@EDUDOROV), ответ"), channel_id=c["id"],
                  root_id="old-" + c["id"]) for c in channels]
    dm = dict(_post("same", when, "@edudorov."), channel_id="direct")
    env.setattr(inbox_collector, "_cz_identity", lambda: dict(
        user_id="me-id", username="edudorov", self_dm_channel_id="self"))
    def read(tool, args):
        if tool == "search_posts":
            assert args["query"] == "@edudorov"
            return dict(channels=channels, users=users, posts=posts + [dm,
                _post("own", when, "@edudorov", "me-id"),
                _post("noise", when, "q@edudorov.ru @edudorov-1 @edudorov.test @edudorov2"),
                dict(_post("attached", when, ""), channel_id="private",
                     attachments=[{"fields": [{"value": "@edudorov текст"}]}])])
        if tool == "find_channels":
            assert args == {"types": ["direct"]}
            return dict(channels=channels + [dict(type="direct", id="self"),
                                            dict(type="direct", id="arch", is_archived=True)])
        assert tool == "get_channel_posts" and args["channel"] == "direct"
        return dict(channel_id="direct", users=users, posts=[
            _post("own-dm", when, "привет", "me-id"), _post("plain", when, "сообщение"),
            dict(_post("system", when, "test"), type="system_add_to_channel"), dm])
    env.setattr(inbox_collector, "_cz_read", read)
    s = inbox_collector.poll_chatzone(_personal())
    assert (s["errors"], s["ingested"], s["duplicates"]) == (0, 7, 1)
    by_id = {i["external_id"]: i for i in _items()}
    assert by_id["plain"]["is_mention"] is False and by_id["plain"]["author_name"] == "author"
    assert by_id["attached"]["is_mention"] is True
    assert by_id["reply-private"]["thread_ref"] == "old-private"
    assert {i["external_id"] for i in inbox.list_items(scope="work")["items"]} == {
        "attached", "reply-open", "reply-private"}
    assert by_id["reply-group"]["scope"] == by_id["same"]["scope"] == "personal"
    assert inbox_collector.poll_chatzone(_personal())["ingested"] == 0
    rows = inbox.list_items(scope="personal", group_direct=True)["items"]
    assert len(rows) == 2 and inbox.count()["new"] == 5
    dialog, = [row for row in rows if row["channel_type"] == "direct"]
    assert {m["external_id"] for m in [dialog, *dialog["direct_earlier"]]} == {
        "same", "plain", "reply-direct"}
    assert next(s for s in inbox.get_sources() if s["source"] == "chatzone")["generation"] == 1


def test_search_continuation_and_delayed_index(env):
    from server import inbox_chatzone
    env.setitem(inbox_chatzone._BUDGET, "mentions", 1)
    inbox.set_source_status("chatzone", ok=True, watermark="2026-12-03T12:59:59Z")
    requests = []
    def read(tool, args):
        assert tool == "search_posts"
        requests.append(args.get("next"))
        page = len(requests)
        when = "2026-12-03T12:45:00Z" if page == 3 else "2026-12-03T10:00:00Z"
        return dict(channels=[dict(id="c", type="private", name="x")],
                    posts=[dict(_post(str(page), when, "@edudorov"), channel_id="c")],
                    next_cursor="further" if page == 1 else "")
    env.setattr(inbox_collector, "_cz_read", read)
    for _ in range(3):
        assert inbox_collector.poll_chatzone(_personal(direct_messages=False))["ingested"] == 1
    assert requests == [None, "further", None]


def test_direct_unavailable_does_not_block_other_dialogs(env):
    when = "2026-12-03T08:00:00Z"
    attempts = []
    def read(tool, args):
        if tool == "find_channels":
            return {"channels": [dict(type="direct", id=cid, last_post_at=when)
                                 for cid in ("failed", "other")]}
        assert tool == "get_channel_posts"
        cid = args["channel"]
        attempts.append(cid)
        if len(attempts) == 1:
            raise RuntimeError("private contents")
        return dict(channel_id=cid, posts=[_post(cid, when, "text")])
    env.setattr(inbox_collector, "_cz_read", read)
    first = inbox_collector.poll_chatzone(_personal(mentions=False))
    assert first["errors"] == first["ingested"] == 1
    assert "private contents" not in str(inbox.get_sources())
    assert inbox_collector.poll_chatzone(_personal(mentions=False))["ingested"] == 1
    assert attempts == ["failed", "other", "failed"]


def test_direct_continues_pages_and_stops_at_old_dialog(env):
    from server import inbox_chatzone
    env.setitem(inbox_chatzone._BUDGET, "direct", 2)
    seen = []
    def read(tool, args):
        seen.append((tool, args.get("next")))
        if tool == "find_channels" and not args.get("next"):
            return dict(channels=[dict(type="direct", id="a")], next_cursor="channels")
        if tool == "find_channels":
            return dict(channels=[dict(id="old", type="direct", last_post_at="2026-11-01T00:00:00Z")],
                        next_cursor="skip")
        if not args.get("next"):
            return dict(channel_id="a", posts=None, next_cursor="older")
        return dict(channel_id="a", posts=[_post("older", "2026-12-03T09:00:00Z", "test")])
    env.setattr(inbox_collector, "_cz_read", read)
    for _ in range(2):
        inbox_collector.poll_chatzone(_personal(mentions=False))
    assert seen == [("find_channels", None), ("get_channel_posts", None),
                    ("get_channel_posts", "older"), ("find_channels", "channels")]
    assert len(_items()) == 1


def test_personal_feeds_off_and_no_identity(env):
    env.setattr(inbox_collector, "_cz_read", lambda *a: pytest.fail("unexpected read"))
    env.setattr(inbox_collector, "_cz_identity", lambda: {})
    assert inbox_collector.poll_chatzone(_personal(mentions=False, direct_messages=False))["errors"] == 0
    assert inbox_collector.poll_chatzone(_personal())["errors"] == 1
    assert not _items()


@pytest.mark.parametrize("error,opens", [("HTTP 401", True), ("no oauth token", True), ("HTTP 403", False)])
def test_only_expired_chatzone_credentials_request_a_browser(env, error, opens):
    from server import gateway_auth, mcp
    calls = []
    env.setattr(gateway_auth, "start", lambda *, automatic: calls.append(automatic))
    env.setattr(inbox_collector, "_cz_identity", lambda: {"user_id": "owner"})

    def fail(_):
        raise mcp.MCPError(error)

    env.setattr(inbox_collector, "_cz_posts", fail)
    result = inbox_collector.poll_chatzone(_cfg())
    assert result["errors"]
    assert calls == ([True] if opens else [])
