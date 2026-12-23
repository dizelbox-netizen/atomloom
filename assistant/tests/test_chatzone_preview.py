"""Точечное чтение одного поста ChatZone (server/chatzone_preview.py):
пагинация треда, валидация ссылки и поста, каналы и отправители.
"""
import pytest

from server import chatzone_preview
from server.loom_client import LoomError

OWNER = dict(user_id="u" * 26, self_dm_channel_id="d" * 26, username="owner")
TS = "2026-12-20T10:00:00+00:00"


def _post(post_id="a" * 26, **over):
    post = dict(id=post_id, channel_id="c" * 26, author_id="u" * 26,
                message="Привет, посмотрите MR", create_at=TS,
                type="", attachments=[], files=[])
    post.update(over)
    return post


def _page(*posts, next_cursor=None):
    root = posts[0] if posts else None
    return dict(root_post=root, posts=list(posts), next_cursor=next_cursor)


def _read(pages, channels=None, users=None):
    calls = []

    def read(op, **kw):
        calls.append((op, kw))
        if op == "get_thread":
            assert pages, "лишний запрос треда"
            return pages.pop(0)
        if op == "find_channels":
            return dict(channels=channels or [])
        if op == "find_users":
            return dict(users=users or [])
        raise AssertionError("неожиданный вызов " + op)

    read.calls = calls
    return read


URL = "https://chatzone.o3t.ru/ozon/pl/" + "a" * 26 + "/"


def test_permalink_regex():
    assert chatzone_preview.PERMALINK.fullmatch(URL)
    assert not chatzone_preview.PERMALINK.fullmatch("https://chatzone.o3t.ru/ozon/pl/short")
    assert not chatzone_preview.PERMALINK.fullmatch("https://evil.example/ozon/pl/" + "a" * 26)


def test_selected_post_found_in_root():
    post = _post()
    read = _read([_page(post)])
    assert chatzone_preview.selected_post(post["id"], read) is post
    assert read.calls == [("get_thread", dict(thread_id=post["id"], limit=30))]


def test_selected_post_follows_pagination():
    p3 = _post("c" * 26)
    read = _read([_page(_post("b" * 26), next_cursor="p2"),
                  _page(p3)])
    assert chatzone_preview.selected_post("c" * 26, read) is p3
    assert read.calls[1] == ("get_thread", dict(thread_id="c" * 26, limit=30, next="p2"))


def test_selected_post_gives_up_without_cursor():
    read = _read([_page(_post("b" * 26))])
    assert chatzone_preview.selected_post("c" * 26, read) is None


def test_selected_post_stops_on_repeated_cursor():
    read = _read([_page(_post("b" * 26), next_cursor="same"),
                  _page(next_cursor="same")])
    assert chatzone_preview.selected_post("c" * 26, read) is None


def test_selected_post_tolerates_bad_root():
    read = _read([dict(root_post="text", posts=[_post("b" * 26)], next_cursor=None)])
    assert chatzone_preview.selected_post("c" * 26, read) is None


def test_linked_item_invalid_url():
    with pytest.raises(LoomError):
        chatzone_preview.linked_item("https://chatzone.o3t.ru/ozon/pl/xyz", OWNER,
                                     _read([]))


def test_linked_item_post_unavailable():
    read = _read([_page(None)])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_unsupported_post():
    for over in (dict(type="bot"), dict(attachments=["f"]), dict(files=["f"]),
                 dict(message=None)):
        read = _read([_page(_post(**over))])
        with pytest.raises(LoomError):
            chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_bad_ids():
    read = _read([_page(_post(channel_id="short"))])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)
    read = _read([_page(_post(author_id="short"))])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_self_dm_foreign_author():
    read = _read([_page(_post(channel_id=OWNER["self_dm_channel_id"]))])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_channel_changed():
    read = _read([_page(_post())],
                 channels=[dict(id="c" * 26, type="open", name="oms", is_archived=True)])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)
    read = _read([_page(_post())],
                 channels=[dict(id="c" * 26, type="open", name="oms", is_archived=False),
                           dict(id="other", type="open", name="x")])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_unsupported_channel_type():
    read = _read([_page(_post())],
                 channels=[dict(id="c" * 26, type="group", name="g", is_archived=False)])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_unknown_sender():
    read = _read([_page(_post())],
                 channels=[dict(id="c" * 26, type="open", name="oms", is_archived=False)],
                 users=[])
    with pytest.raises(LoomError):
        chatzone_preview.linked_item(URL, OWNER, read)


def test_linked_item_direct_channel_ok():
    post = _post(channel_id=OWNER["self_dm_channel_id"], author_id=OWNER["user_id"])
    read = _read([_page(post)], users=[dict(id=OWNER["user_id"], full_name="Владелец")])
    item = chatzone_preview.linked_item(URL, OWNER, read)
    assert item["channel"] == "Чат с собой"
    assert item["scope"] == "personal"
    assert item["body"] == "Привет, посмотрите MR"
    assert isinstance(item["item_id"], str) and item["item_id"]
    assert "find_channels" not in [op for op, _ in read.calls]


def test_linked_item_open_channel_with_label():
    post = _post()
    read = _read([_page(post)],
                 channels=[dict(id="c" * 26, type="open", name="oms-chat", is_archived=False)],
                 users=[dict(id=OWNER["user_id"], username="author1")])
    item = chatzone_preview.linked_item(URL, OWNER, read)
    assert item["channel"] == "oms-chat"
    assert item["scope"] == "work"
    assert item["author_name"] == "author1"


def test_linked_item_channel_name_not_required_for_direct():
    post = _post(channel_id=OWNER["self_dm_channel_id"], author_id=OWNER["user_id"])
    read = _read([_page(post)], users=[dict(id=OWNER["user_id"])])
    item = chatzone_preview.linked_item(URL, OWNER, read)
    assert item["channel"] == "Чат с собой"
