"""Read personal ChatZone feeds independently of the configured channel list."""
from __future__ import annotations

import hashlib
import json
import re
from datetime import datetime, timedelta
from typing import Callable
from urllib.parse import urlsplit

from server import config
from server.store import atomic_write_text

# Logical page limits per pass. Transport retries are separate.
_BUDGET = {"direct": 8, "mentions": 3}


def link_title(text: str) -> str:
    """Подпись для поста со ссылкой. Не участвует в разрешении на апрув."""
    match = re.search(r"https?://[^\s<>]+", text, re.I)
    if not match:
        return ""
    try:
        url = urlsplit(match[0])
        host = url.hostname
    except ValueError:
        return ""
    if not host:
        return ""
    mr = re.fullmatch(r"/([\w./-]+)/-/merge_requests/([1-9][0-9]*)(?:/.*)?", url.path)
    if host == "gitlab.ozon.ru" and mr:
        return f"MR !{mr[2]} · {mr[1]}"[:120]
    return f"Ссылка · {host}"[:120]


def mentioned(text: str, username: str) -> bool:
    """Match a complete handle, excluding email addresses and longer handles."""
    return bool(username and re.search(
        r"(?<![\w@.+-])@" + re.escape(username) + r"(?![\w-]|\.[\w])", text, re.I))


def message_text(post: dict) -> str:
    parts = [str(post.get("message") or "")]
    for card in post.get("attachments") or []:
        if isinstance(card, dict):
            parts.extend(str(card[k]) for k in ("pretext", "title", "text") if card.get(k))
            for field in card.get("fields") or []:
                if isinstance(field, dict):
                    parts.extend(str(field[k]) for k in ("title", "value") if field.get(k))
    return "\n".join(s for s in parts if s).strip()


def _rows(page: dict, field: str) -> list[dict]:
    if field in page and page[field] is None:
        return []
    rows = page.get(field)
    if not isinstance(rows, list) or not all(isinstance(r, dict) for r in rows):
        raise ValueError("invalid ChatZone page")
    return rows


def _cursor(page: dict, current: str) -> str:
    next_page = page.get("next_cursor") or ""
    if not isinstance(next_page, str) or next_page and next_page == current:
        raise ValueError("invalid ChatZone cursor")
    return next_page


def _author(page: dict, post: dict) -> str:
    for user in page.get("users") or []:
        if isinstance(user, dict) and user.get("id") == post["author_id"]:
            return str(user.get("full_name") or user.get("username") or "")[:120]
    return ""


def _save_posts(page, posts, identity, direct, since, parse_date, ingest, stats):
    channels = {row["id"]: row for row in page.get("channels") or []
                if isinstance(row, dict) and row.get("id")}
    reached_old = False
    for post in posts:
        stats["fetched"] += 1
        created = parse_date(post.get("create_at") or "")
        if not created or not post.get("id") or not post.get("author_id"):
            raise ValueError("incomplete ChatZone post")
        if created < since:
            reached_old = True
            continue
        if post["author_id"] == identity["user_id"] or str(post.get("type", "")).startswith("system_"):
            stats["filtered"] += 1
            continue
        text = message_text(post)
        match = mentioned(text, identity["username"])
        if not direct and not match:
            stats["filtered"] += 1
            continue
        channel = channels.get(post.get("channel_id"), {})
        kind = "direct" if direct else channel.get("type")
        if kind not in {"open", "private", "direct", "group"}:
            # Never put an unclassified private conversation in the work scope.
            raise ValueError("missing ChatZone channel type")
        author = _author(page, post)
        if kind == "direct":
            label = author or channel.get("display_name") or "Личный диалог"
        elif kind == "group":
            label = channel.get("display_name") or "Групповой чат"
        else:
            label = channel.get("name") or channel.get("display_name") or "Канал"
        row = dict(post, message=text, channel_type=kind, is_mention=match, author_name=author,
                   channel_id=page.get("channel_id") if direct else post.get("channel_id"))
        created_item = ingest(row, str(label)[:160])
        stats["ingested" if created_item else "duplicates"] += 1
        if created_item:
            stats["direct"] += int(kind == "direct")
            stats["mentions"] += int(match)
    return reached_old


def _dialogs(state, identity, since, read, parse_date):
    args = {"types": ["direct"]}
    if state.get("channels_next"):
        args["next"] = state["channels_next"]
    page = read("find_channels", args)
    pending = []
    older = False
    for channel in _rows(page, "channels"):
        if channel.get("type") != "direct" or channel.get("is_archived"):
            continue
        last = parse_date(channel.get("last_post_at") or "")
        if last and last < since:
            older = True
            continue
        cid = channel.get("id")
        if cid and cid != identity.get("self_dm_channel_id") and cid not in state["retry"]:
            pending.append(cid)
    state["channels_next"] = "" if older else _cursor(page, args.get("next", ""))
    if not state["channels_next"]:
        # Retry previously failed dialogs after fresh ones. They have their
        # own lower bounds even if they have since fallen off the first page.
        pending.extend(state["retry"])
    state["pending"] = pending


def _post_page(state, identity, direct, since, read, parse_date, ingest, stats):
    args = {"limit": 30}
    if state.get("posts_next"):
        args["next"] = state["posts_next"]
    if direct:
        cid = state["pending"][0]
        args["channel"] = cid
        page = read("get_channel_posts", args)
        if page.get("channel_id") != cid:
            raise ValueError("ChatZone dialog changed")
        if cid in state["retry"]:
            since = parse_date(state["retry"][cid])
    else:
        args["query"] = "@" + identity["username"]
        page = read("search_posts", args)
    posts = _rows(page, "posts")
    older = _save_posts(page, posts, identity, direct, since, parse_date, ingest, stats)
    # A short search page can have a continuation. A DM page can be
    # empty after service posts have been removed.
    if older or (not direct and not posts):
        return ""
    return _cursor(page, args.get("next", ""))


def poll(feed: str, *, identity: dict, now: datetime, lookback_h: int,
         read: Callable, parse_date: Callable, ingest: Callable, stats: dict) -> None:
    """Resume a bounded scan, retaining separate windows for failed dialogs.

    The search index can lag behind new posts. Overlap windows and deduplicate
    by post ID, including replies that arrived under an old root.
    """
    uid = identity["user_id"]
    username = identity["username"]
    if not uid or not re.fullmatch(r"[\w.-]{1,128}", username):
        raise ValueError("ChatZone identity unavailable")
    owner = hashlib.sha256(uid.encode()).hexdigest()[:20]
    path = config.STATE / "inbox_items" / f"_cz_{owner}_{feed}.json"
    try:
        state = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        state = {}
    if not isinstance(state, dict):
        raise ValueError("invalid ChatZone checkpoint")
    if not state.get("start"):
        previous = parse_date(state.get("completed") or "")
        overlap = timedelta(minutes=30 if feed == "mentions" else 2)
        since = previous - overlap if previous else now - timedelta(hours=lookback_h)
        state = {"start": now.isoformat(), "since": since.isoformat(),
                 "retry": state.get("retry", {}), "failed": {}}
    since = parse_date(state["since"])
    if since is None:
        raise ValueError("invalid ChatZone checkpoint date")
    direct = feed == "direct"
    path.parent.mkdir(parents=True, exist_ok=True)
    failed = False
    for _ in range(_BUDGET[feed]):
        if direct and not state.get("pending"):
            _dialogs(state, identity, since, read, parse_date)
        else:
            try:
                state["posts_next"] = _post_page(
                    state, identity, direct, since, read, parse_date, ingest, stats)
            except Exception as ex:
                if not direct or re.search(r"HTTP (?:Error )?429\b", str(ex)):
                    raise
                # Do not let one inaccessible dialog block every other DM.
                cid = state["pending"][0]
                state["failed"][cid] = state["retry"].get(cid, state["since"])
                state["posts_next"] = ""
                failed = True
            if direct and not state["posts_next"]:
                state["pending"].pop(0)
        done = not (state.get("pending") or state.get("channels_next") or state.get("posts_next"))
        if done:
            state = {"completed": state["start"], "retry": state["failed"]}
        atomic_write_text(path, json.dumps(state))
        if done:
            break
    if failed:
        raise RuntimeError("some ChatZone dialogs unavailable")


def poll_channel(info, *, now, lookback_h, read, parse_date, accept):
    """Page through a rule's channel independently of traffic in other channels."""
    cid = info["id"]
    digest = hashlib.sha256(cid.encode()).hexdigest()[:20]
    path = config.STATE / "inbox_items" / f"_cz_subscription_{digest}.json"
    path.parent.mkdir(parents=True, exist_ok=True)
    try:
        state = json.loads(path.read_text(encoding="utf-8"))
    except FileNotFoundError:
        state = {}
    if not state.get("start"):
        last = parse_date(state.get("completed", ""))
        since = last - timedelta(minutes=2) if last else now - timedelta(hours=lookback_h)
        state = {"start": now.isoformat(), "since": since.isoformat()}
    since = parse_date(state["since"])
    for _ in range(3):
        args = {"channel": cid, "limit": 30}
        if state.get("cursor"):
            args["next"] = state["cursor"]
        page = read("get_channel_posts", args)
        if page.get("channel_id") != cid or page.get("is_archived"):
            raise ValueError("ChatZone channel changed")
        older = False
        for post in _rows(page, "posts"):
            at = parse_date(post.get("create_at"))
            if not at or not post.get("id") or not post.get("author_id"):
                raise ValueError("invalid ChatZone post")
            if at < since:
                older = True
                continue
            if not str(post.get("type", "")).startswith("system_"):
                accept(dict(post, channel_id=cid, channel_type=info["type"], author_name=_author(page, post)))
        cursor = "" if older else _cursor(page, args.get("next", ""))
        if cursor:
            state["cursor"] = cursor
        else:
            state = {"completed": state["start"]}
        atomic_write_text(path, json.dumps(state))
        if not cursor:
            return
