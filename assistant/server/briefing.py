"""Read-only daily overview. Uses local work data, never polls or sends messages."""
import json
import re
from datetime import datetime, timezone, timedelta

from server import commitments, config, inbox, meetings


def registry():
    try:
        data = json.loads((config.SKILLS / "дежурство-oms-duty" / "threads.json").read_text(encoding="utf-8"))
    except FileNotFoundError:
        return {"threads": []}
    if not isinstance(data, dict) or not isinstance(data.get("threads"), list):
        raise ValueError("Не удалось прочитать реестр дежурства")
    return data


def _terms(title):
    return set(re.findall(r"[a-zа-яё0-9-]{4,}", (title or "").lower())) - {
        "встреча", "еженедельная", "обсуждение", "статус", "статусы", "weekly", "daily", "команды"}


def _time(raw):
    try:
        dt = datetime.fromisoformat(str(raw).replace("Z", "+00:00"))
        return dt if dt.tzinfo else dt.replace(tzinfo=timezone.utc)
    except ValueError:
        return None


def overview(now=None):
    now = now or datetime.now(timezone.utc)
    promises = []
    for c in commitments.list_commitments("waiting")["items"]:
        snooze = _time(c.get("snooze_until"))
        if snooze and snooze > now:
            continue
        if c.get("scope") not in (None, "", "work", "global"):
            continue
        party = str(c.get("other_party") or "").strip()
        mine = party.casefold() in ("я", "мне", "me", "owner", "self", "владелец")
        promises.append(dict(mine=mine, who=party, text=c["subject"], due=c.get("due_at")))
    events, waiting = [], []
    for item in inbox.list_items("new", "work")["items"]:
        at = _time(item.get("received_at"))
        if not at:
            continue
        if item["source"] == "calendar" and now <= at < now + timedelta(hours=36):
            events.append(dict(title=item["title"], at=at.astimezone(timezone.utc).isoformat(), host=item.get("sender"),
                               tasks=item.get("linked_task_ids") or [], history=[]))
        elif (item["source"] in ("chatzone", "email") and now-at >= timedelta(hours=24)
              and re.search(r"\?|подскажите|прошу ответить", item.get("preview", ""), re.I)):
            waiting.append(dict(title=item["title"], at=at.astimezone(timezone.utc).isoformat(), source="inbox", id=item.get("item_id")))
    try:
        threads = registry()["threads"]
    except (OSError, ValueError):
        threads = None
    for t in threads or []:
        at = _time(t.get("last_at"))
        if t.get("needs_reply") and t.get("status") not in ("resolved", "sent", "answered") and at and now-at >= timedelta(hours=2):
            waiting.append(dict(title=t.get("title"), at=at.astimezone(timezone.utc).isoformat(), source="duty", id=t.get("id")))
    events.sort(key=lambda ev: ev["at"])
    past = meetings.list_meetings() if events else []
    for ev in events[:5]:
        terms = _terms(ev["title"])
        for m in past:
            if not terms.intersection(_terms(m.get("title"))):
                continue
            try:
                record = meetings.get_meeting(m["meeting_id"], viewer="owner")
            except (KeyError, PermissionError, ValueError):
                continue
            if record.get("scope") not in (None, "", "work", "global"):
                continue
            ev["history"].append(dict(title=m["title"], at=m.get("occurred_at"), findings=m["findings_total"]))
            if len(ev["history"]) == 2:
                break
    waiting.sort(key=lambda t: t["at"])
    return dict(promises=promises, events=events[:5], waiting=waiting[:8], waiting_count=len(waiting),
                registry_ok=threads is not None)
