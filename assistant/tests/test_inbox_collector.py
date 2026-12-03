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


@pytest.fixture()
def env(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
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
    now = datetime.now(timezone.utc)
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
