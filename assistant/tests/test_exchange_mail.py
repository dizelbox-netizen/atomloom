import base64
import json
import xml.etree.ElementTree as ET

import pytest
from urllib.parse import parse_qs, urlsplit

from fastapi.testclient import TestClient

from server import email, exchange_mail
from server.main import app


def test_exchange_checks_old_account_before_replacing_it(monkeypatch):
    account = {"id": "existing-id", "login": "pilot@ozon.ru", "label": "Рабочая",
               "provider": "custom", "collect": True, "send": False}
    settings = {"email_accounts": [account]}
    monkeypatch.setattr(email, "read_settings", settings.copy)
    monkeypatch.setattr(email, "write_settings", settings.update)
    checked = []

    def inbox(candidate, folder, limit, **kwargs):
        checked.append((candidate["ews_url"], folder, limit))
        if candidate["password"] != "app-code:domain-password":
            raise exchange_mail.MailError("Доступ отклонён.")
        return [], 0

    monkeypatch.setattr(exchange_mail, "messages", inbox)
    client = TestClient(app)
    path = "/api/email/accounts"
    payload = {"provider": "exchange", "login": "pilot@ozon.ru", "replace_id": account["id"],
               "password": "invalid:credential", "collect": True, "send": True}
    assert client.post(path, json=dict(payload, password="plain")).status_code == 400
    assert client.post(path, json=payload).status_code == 400
    assert settings["email_accounts"] == [account]
    response = client.post(path, json=dict(payload, password="app-code:domain-password"))
    assert response.is_success, response.text
    view = response.json()["account"]
    assert view["id"] == "existing-id" and view["provider"] == "exchange"
    assert not {"password", "token"}.intersection(view)
    assert view["collect"] is view["send"] is False
    assert client.patch(f"{path}/{view['id']}", json={"collect": True}).is_success
    assert client.patch(f"{path}/{view['id']}", json={"send": True}).status_code == 400
    assert client.patch(f"{path}/{view['id']}", json={"password": "x:y"}).status_code == 400
    assert settings["email_accounts"][0]["collect"] is True
    settings["email_accounts"][0]["collect"] = False
    assert client.post(f"{path}/{view['id']}/send", json={}).status_code == 403
    assert client.post(f"{path}/{view['id']}/check").json()["ok"]
    assert client.get(f"{path}/{view['id']}/messages").json()["messages"] == []
    assert checked == [(exchange_mail.OZON_EWS, "INBOX", n) for n in (1, 1, 1, 15)]


def test_ews_sorts_inbox_gets_bodies_and_preserves_read_flags(monkeypatch):
    ns = exchange_mail._EWS_NS
    urls = []

    def reply(body):
        return (f'<s:Envelope xmlns:s="{ns["s"]}" xmlns:m="{ns["m"]}" xmlns:t="{ns["t"]}">'
                f'<s:Body>{body}</s:Body></s:Envelope>').encode()

    def request(url, *, body, headers):
        urls.append(url)
        assert headers["Authorization"] == "Basic " + base64.b64encode(
            b"pilot@ozon.ru:app-code:domain-password").decode()
        request = ET.fromstring(body).find("s:Body/*", ns)
        if request.tag.endswith("FindItem"):
            assert request.find("m:IndexedPageItemView", ns).get("MaxEntriesReturned") == "5"
            assert request.find("m:SortOrder/t:FieldOrder", ns).get("Order") == "Descending"
            assert request.find("m:ParentFolderIds/*", ns).get("Id") == "inbox"
            return reply("<m:FindItemResponse><m:ResponseMessages><m:FindItemResponseMessage>"
                         "<m:ResponseCode>NoError</m:ResponseCode><m:RootFolder><t:Items>"
                         '<t:Message><t:ItemId Id="n1"/><t:IsRead>false</t:IsRead>'
                         "<t:Subject>Непрочитанное</t:Subject></t:Message>"
                         '<t:Message><t:ItemId Id="n2"/><t:IsRead>true</t:IsRead></t:Message>'
                         "</t:Items></m:RootFolder></m:FindItemResponseMessage>"
                         "</m:ResponseMessages></m:FindItemResponse>")
        assert request.tag.endswith("GetItem")
        assert request.findtext("m:ItemShape/t:BodyType", namespaces=ns) == "Text"
        assert [item.get("Id") for item in request.findall("m:ItemIds/t:ItemId", ns)] == ["n1", "n2"]
        return reply("<m:GetItemResponse><m:ResponseMessages><m:GetItemResponseMessage>"
                     "<m:ResponseCode>NoError</m:ResponseCode><m:Items>"
                     '<t:Message><t:ItemId Id="n1"/><t:Body BodyType="Text">Ответ</t:Body>'
                     "</t:Message></m:Items></m:GetItemResponseMessage>"
                     "<m:GetItemResponseMessage><m:ResponseCode>ErrorItemNotFound</m:ResponseCode>"
                     "</m:GetItemResponseMessage></m:ResponseMessages></m:GetItemResponse>")

    monkeypatch.setattr(exchange_mail, "_request", request)
    account = {"provider": "exchange", "login": "pilot@ozon.ru",
               "ews_url": exchange_mail.OZON_EWS, "password": "app-code:domain-password"}
    rows, missed = exchange_mail.messages(account, "INBOX", 5, include_body=True)
    assert urls == [exchange_mail.OZON_EWS] * 2
    assert rows[0]["body"] == "Ответ" and rows[0]["seen"] is False
    assert rows[1]["seen"] is rows[1]["body_partial"] is True
    assert missed == 1


def test_microsoft_device_login_requires_mailbox_match_before_saving(monkeypatch):
    settings = {"email_accounts": []}
    monkeypatch.setattr(email, "read_settings", settings.copy)
    monkeypatch.setattr(email, "write_settings", settings.update)
    monkeypatch.setattr(email, "_DEVICE_LOGINS", {})
    device_code = "private-device-code"
    authenticated = False
    mailbox = "other@example.org"
    refresh_uses = []

    def request(url, *, body=None, headers=None):
        nonlocal authenticated
        path = urlsplit(url).path
        if path.endswith("/devicecode"):
            scope = parse_qs(body.decode())["scope"][0].split()
            assert "https://graph.microsoft.com/Mail.Read" in scope
            assert "offline_access" in scope
            assert "https://graph.microsoft.com/Mail.ReadWrite" not in scope
            result = {"device_code": device_code, "user_code": "ABC", "interval": 5}
        elif path.endswith("/token"):
            fields = parse_qs(body.decode())
            if fields["grant_type"] == ["refresh_token"]:
                refresh_uses.append(fields["refresh_token"][0])
                result = {"access_token": "renewed-access", "refresh_token": "renewed-refresh"}
            elif authenticated:
                assert fields["device_code"] == [device_code]
                result = {"access_token": "private-access", "refresh_token": "private-refresh"}
            else:
                raise exchange_mail.OAuthError("authorization_pending")
        elif path.endswith("/me"):
            assert headers["Authorization"] == "Bearer private-access"
            result = {"mail": mailbox}
        else:
            assert path == "/v1.0/me/mailFolders/inbox/messages"
            assert headers["Authorization"] in ("Bearer private-access", "Bearer renewed-access")
            result = {"value": [{"id": "m1", "subject": "Вопрос", "isRead": False}]}
        return json.dumps(result).encode()

    monkeypatch.setattr(exchange_mail, "_request", request)
    client = TestClient(app)
    path = "/api/email/accounts"
    device_path = f"{path}/microsoft365/device"
    payload = {"login": "pilot@example.org", "client_id": "a275b78b-78ca-479a-8847-2d6a2549cfbb"}
    start = client.post(device_path, json=payload).json()
    assert "private" not in json.dumps(start) and start["user_code"] == "ABC"
    completion = {"login_id": start["login_id"]}
    flow = email._DEVICE_LOGINS[start["login_id"]]
    assert client.post(f"{device_path}/complete", json=completion).json()["pending"]
    flow["next_poll"] = 0
    assert client.post(f"{device_path}/complete", json=completion).json()["pending"]
    authenticated = True
    flow["next_poll"] = 0
    assert client.post(f"{device_path}/complete", json=completion).status_code == 400
    assert settings["email_accounts"] == []
    mailbox = payload["login"]
    start = client.post(device_path, json=payload).json()
    completion = {"login_id": start["login_id"]}
    email._DEVICE_LOGINS[start["login_id"]]["next_poll"] = 0
    response = client.post(f"{device_path}/complete", json=completion)
    assert response.is_success, response.text
    assert "private" not in response.text
    result = response.json()["account"]
    assert result["provider"] == "microsoft365" and result["collect"] is result["send"] is False
    headers = client.get(f"{path}/{result['id']}/messages").json()["messages"]
    assert headers[0]["uid"] == "m1" and headers[0]["seen"] is False
    assert refresh_uses == ["private-refresh"]
    assert settings["email_accounts"][0]["token"] == "renewed-refresh"
    assert "renewed-refresh" not in client.get(path).text


def test_ews_mark_read_finds_by_internet_message_id(monkeypatch):
    ns = exchange_mail._EWS_NS

    def reply(body):
        return (f'<s:Envelope xmlns:s="{ns["s"]}" xmlns:m="{ns["m"]}" xmlns:t="{ns["t"]}">'
                f'<s:Body>{body}</s:Body></s:Envelope>').encode()

    def request(url, *, body, headers):
        request = ET.fromstring(body).find("s:Body/*", ns)
        if request.tag.endswith("FindItem"):
            equal = request.find("m:Restriction/t:IsEqualTo", ns)
            assert equal.find("t:FieldURI", ns).get("FieldURI") == "message:InternetMessageId"
            assert equal.find("t:FieldURIOrConstant/t:Constant", ns).get("Value") == "m-1@x"
            assert request.find("m:ParentFolderIds/*", ns).get("Id") == "inbox"
            return reply("<m:FindItemResponse><m:ResponseMessages><m:FindItemResponseMessage>"
                         "<m:ResponseCode>NoError</m:ResponseCode><m:RootFolder><t:Items>"
                         '<t:Message><t:ItemId Id="abc" ChangeKey="v2"/>'
                         '<t:IsRead>false</t:IsRead></t:Message>'
                         "</t:Items></m:RootFolder></m:FindItemResponseMessage>"
                         "</m:ResponseMessages></m:FindItemResponse>")
        assert request.tag.endswith("UpdateItem")
        assert request.get("MessageDisposition") == "SaveOnly"
        change = request.find("m:ItemChanges/t:ItemChange", ns)
        assert change.find("t:ItemId", ns).get("Id") == "abc"
        assert change.find("t:ItemId", ns).get("ChangeKey") == "v2"
        field = change.find("t:Updates/t:SetItemField", ns)
        assert field.find("t:FieldURI", ns).get("FieldURI") == "message:IsRead"
        assert field.find("t:Message/t:IsRead", ns).text == "true"
        return reply("<m:UpdateItemResponse><m:ResponseMessages><m:UpdateItemResponseMessage>"
                     "<m:ResponseCode>NoError</m:ResponseCode>"
                     "</m:UpdateItemResponseMessage></m:ResponseMessages></m:UpdateItemResponse>")

    monkeypatch.setattr(exchange_mail, "_request", request)
    account = {"provider": "exchange", "login": "pilot@ozon.ru",
               "ews_url": exchange_mail.OZON_EWS, "password": "app-code:domain-password"}
    assert exchange_mail.mark_read(account, "m-1@x") == {"marked": True, "message_id": "m-1@x"}


def test_ews_mark_read_skips_update_for_read_message(monkeypatch):
    ns = exchange_mail._EWS_NS
    actions = []

    def request(account, action, build):
        actions.append(action)
        return ET.fromstring(
            f'<root xmlns:t="{ns["t"]}"><t:Items><t:Message><t:ItemId Id="abc"/>'
            '<t:IsRead>true</t:IsRead></t:Message></t:Items></root>')

    monkeypatch.setattr(exchange_mail, "_ews_request", request)
    assert exchange_mail.mark_read({"provider": "exchange"}, "m-1@x")["marked"]
    assert actions == ["FindItem"]


def test_ews_mark_read_requires_message_id_and_rejects_graph(monkeypatch):
    account = {"provider": "exchange", "login": "pilot@ozon.ru",
               "ews_url": exchange_mail.OZON_EWS, "password": "p"}
    with pytest.raises(exchange_mail.MailError):
        exchange_mail.mark_read(account, " ")
    graph = {"provider": "microsoft365", "login": "p@x", "tenant": "t", "client_id": "c"}
    with pytest.raises(exchange_mail.MailError):
        exchange_mail.mark_read(graph, "m-1@x")


def test_ews_calendar_events_read_calendar_folder(monkeypatch):
    ns = exchange_mail._EWS_NS

    def reply(body):
        return (f'<s:Envelope xmlns:s="{ns["s"]}" xmlns:m="{ns["m"]}" xmlns:t="{ns["t"]}">'
                f'<s:Body>{body}</s:Body></s:Envelope>').encode()

    def request(url, *, body, headers):
        request = ET.fromstring(body).find("s:Body/*", ns)
        assert request.tag.endswith("FindItem")
        view = request.find("m:CalendarView", ns)
        assert view is not None and view.get("MaxEntriesReturned") == "50"
        assert request.find("m:ParentFolderIds/*", ns).get("Id") == "calendar"
        return reply("<m:FindItemResponse><m:ResponseMessages><m:FindItemResponseMessage>"
                     "<m:ResponseCode>NoError</m:ResponseCode><m:RootFolder><t:Items>"
                     '<t:CalendarItem><t:ItemId Id="ev1"/><t:Subject>Созвон</t:Subject>'
                     "<t:Start>2026-12-04T10:00:00Z</t:Start><t:End>2026-12-04T11:00:00Z</t:End>"
                     "<t:Location>Zoom</t:Location>"
                     '<t:Organizer><t:Mailbox><t:EmailAddress>boss@ozon.ru</t:EmailAddress>'
                     "</t:Mailbox></t:Organizer></t:CalendarItem>"
                     "</t:Items></m:RootFolder></m:FindItemResponseMessage>"
                     "</m:ResponseMessages></m:FindItemResponse>")

    monkeypatch.setattr(exchange_mail, "_request", request)
    account = {"provider": "exchange", "login": "pilot@ozon.ru",
               "ews_url": exchange_mail.OZON_EWS, "password": "app-code:domain-password"}
    events = exchange_mail.calendar_events(account, days=7)
    assert len(events) == 1
    assert events[0]["uid"] == "ev1" and events[0]["start"] == "2026-12-04T10:00:00Z"
    assert events[0]["organizer"] == "boss@ozon.ru" and events[0]["location"] == "Zoom"
