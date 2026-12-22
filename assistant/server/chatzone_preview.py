"""Read one selected post. No inbox delivery, persistent state or arbitrary URLs."""
from __future__ import annotations

import re

from server import inbox, inbox_chatzone, inbox_collector
from server.loom_client import LoomError

PERMALINK = re.compile(r"https://chatzone\.o3t\.ru/ozon/pl/([a-z0-9]{26})/?")


def selected_post(post_id, read):
    # get_thread can return a different root and several pages of replies.
    args = dict(thread_id=post_id, limit=30)
    for _ in range(5):
        page = read("get_thread", **args)
        for post in (page.get("root_post"), *(page.get("posts") or [])):
            if isinstance(post, dict) and post.get("id") == post_id:
                return post
        cursor = page.get("next_cursor")
        if not cursor or cursor == args.get("next") or not page.get("posts"):
            break
        args["next"] = cursor
    return None


def linked_item(url, owner, read):
    match = isinstance(url, str) and PERMALINK.fullmatch(url)
    if not match:
        raise LoomError("invalid_post_url")
    post = selected_post(match[1], read)
    if not post:
        raise LoomError("post_unavailable")
    if post.get("type") or post.get("attachments") or post.get("files") or not isinstance(post.get("message"), str):
        raise LoomError("unsupported_post")
    cid, author = post.get("channel_id"), post.get("author_id")
    if not all(isinstance(key, str) and re.fullmatch("[a-z0-9]{26}", key) for key in (cid, author)):
        raise LoomError("post_unavailable")
    if cid == owner.get("self_dm_channel_id"):
        if author != owner["user_id"]:
            raise LoomError("channel_changed")
        kind, label = "direct", "Чат с собой"
    else:
        channels = read("find_channels", channel_ids=[cid]).get("channels") or []
        if len(channels) != 1 or channels[0].get("id") != cid or channels[0].get("is_archived"):
            raise LoomError("channel_changed")
        kind = channels[0].get("type")
        if kind not in ("direct", "private", "open"):
            raise LoomError("unsupported_channel")
        label = "" if kind == "direct" else channels[0].get("name") or ""
    users = read("find_users", user_ids=[author]).get("users") or []
    if len(users) != 1 or users[0].get("id") != author:
        raise LoomError("unknown_sender")
    payload = inbox_collector.post_payload(dict(
        post, channel_type=kind, author_name=users[0].get("full_name") or users[0].get("username"),
        is_mention=inbox_chatzone.mentioned(post["message"], owner["username"])), label)
    if not payload:
        raise LoomError("post_unavailable")
    return dict(payload, body=payload["text"], item_id=inbox.item_id("chatzone", post["id"]),
                classification=inbox.classify_text(payload["title"], payload["text"])["classification"])
