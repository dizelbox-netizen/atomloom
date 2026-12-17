from datetime import datetime, timezone
from server import briefing


def test_day_stays_within_work_scope_and_distinguishes_requests(monkeypatch):
    def work(status, scope):
        assert status == "new" and scope == "work"
        return dict(items=[dict(source="calendar", title="План DOCINDEX", received_at="2026-12-15T11:00:00Z"),
                           dict(source="email", preview="Поможете?", title="Тест", received_at="2026-12-13T11:00:00Z")])
    monkeypatch.setattr(briefing.inbox, "list_items", work)
    monkeypatch.setattr(briefing.meetings, "list_meetings", lambda: [])
    monkeypatch.setattr(briefing, "registry", lambda: dict(threads=[]))
    monkeypatch.setattr(briefing.commitments, "list_commitments", lambda _: dict(items=[
        dict(subject="план", other_party="Я"), dict(subject="ответ", other_party="Иван"),
        dict(subject="личное", other_party="Я", scope="personal")]))
    data = briefing.overview(datetime(2026,12,15,10,tzinfo=timezone.utc))
    assert [p["mine"] for p in data["promises"]] == [True,False]
    assert data["waiting_count"] == len(data["events"]) == 1
