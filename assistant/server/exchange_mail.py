"""Чтение Exchange Server по EWS и Exchange Online через Microsoft Graph."""
from __future__ import annotations

import base64
import json
import re
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET
from datetime import datetime, timedelta, timezone
from uuid import UUID

EWS_PROVIDER = "exchange"
GRAPH_PROVIDER = "microsoft365"
PROVIDERS = (EWS_PROVIDER, GRAPH_PROVIDER)
OZON_EWS = "https://mailsec.o3t.ru/EWS/Exchange.asmx"
_EWS_NS = {
    "s": "http://schemas.xmlsoap.org/soap/envelope/",
    "m": "http://schemas.microsoft.com/exchange/services/2006/messages",
    "t": "http://schemas.microsoft.com/exchange/services/2006/types",
}
_EWS_FIELDS = ("item:Subject", "item:DateTimeReceived", "message:From", "message:IsRead",
               "message:InternetMessageId", "item:HasAttachments")
_GRAPH_FIELDS = ("id", "subject", "receivedDateTime", "from", "isRead",
                 "internetMessageId", "hasAttachments")
_GRAPH = "https://graph.microsoft.com/v1.0"
_SCOPES = "offline_access https://graph.microsoft.com/Mail.Read https://graph.microsoft.com/User.Read"
_MAX_RESPONSE = 2 * 1024 * 1024


class MailError(ValueError):
    pass


class OAuthError(MailError):
    def __init__(self, code: str):
        self.code = code
        super().__init__("Microsoft отклонил вход. Проверьте настройки приложения и разрешение Mail.Read.")


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


_OPENER = urllib.request.build_opener(_NoRedirect())


def ews_url(value: str) -> str:
    try:
        url = urllib.parse.urlsplit(value)
        valid = (url.scheme == "https" and url.hostname and not url.username
                 and url.netloc.isascii() and re.fullmatch(r"[a-zA-Z0-9.:-]+", url.netloc)
                 and not url.query and not url.fragment and url.port != 0
                 and url.path.lower() == "/ews/exchange.asmx")
    except ValueError:
        valid = False
    if not valid:
        raise MailError("Укажите HTTPS-адрес в формате https://сервер/EWS/Exchange.asmx.")
    return value


def application(tenant: str, client_id: str) -> tuple[str, str]:
    tenant = tenant.lower() or "organizations"
    if tenant != "organizations" and not re.fullmatch(r"[a-z0-9][a-z0-9.-]{0,252}", tenant):
        raise MailError("Укажите идентификатор или домен организации Microsoft Entra.")
    try:
        client_id = str(UUID(client_id))
    except ValueError as exc:
        raise MailError("Укажите Application (client) ID приложения Microsoft Entra.") from exc
    return tenant, client_id


def _request(url: str, *, body: bytes | None = None, headers: dict | None = None) -> bytes:
    req = urllib.request.Request(url, data=body, headers=headers or {})
    try:
        with _OPENER.open(req, timeout=15) as response:
            data = response.read(_MAX_RESPONSE + 1)
    except urllib.error.HTTPError as exc:
        with exc:
            if url.startswith("https://login.microsoftonline.com/") and exc.code in (400, 401):
                try:
                    code = json.loads(exc.read(8192)).get("error", "")
                except (AttributeError, ValueError):
                    code = ""
                raise OAuthError(code) from exc
        if exc.code in (401, 403):
            raise MailError("Сервер отклонил вход или доступ к ящику (HTTP %s)." % exc.code) from exc
        raise MailError("Почтовый сервер вернул HTTP %s." % exc.code) from exc
    except OSError as exc:
        raise MailError("Почтовый сервер недоступен по HTTPS.") from exc
    if len(data) > _MAX_RESPONSE:
        raise MailError("Почтовый сервер вернул слишком большой ответ.")
    return data


def _element(parent, prefix: str, name: str, **attributes):
    return ET.SubElement(parent, f"{{{_EWS_NS[prefix]}}}{name}", attributes)


def _ews_request(account: dict, action: str, build, *, allow_partial: bool = False) -> ET.Element:
    if not account.get("password"):
        raise MailError("Подключите ящик заново с паролем приложения Exchange.")
    url = ews_url(account["ews_url"])
    envelope = ET.Element(f"{{{_EWS_NS['s']}}}Envelope")
    header = _element(envelope, "s", "Header")
    _element(header, "t", "RequestServerVersion", Version="Exchange2013")
    request = _element(_element(envelope, "s", "Body"), "m", action)
    build(request)
    auth = base64.b64encode(f"{account['login']}:{account['password']}".encode()).decode()
    data = _request(url, body=ET.tostring(envelope, encoding="utf-8", xml_declaration=True),
                    headers={"Authorization": f"Basic {auth}", "Content-Type": "text/xml; charset=utf-8",
                             "SOAPAction": f"{_EWS_NS['m']}/{action}"})
    try:
        root = ET.fromstring(data)
    except ET.ParseError as exc:
        raise MailError("Сервер вернул ответ в формате, отличном от EWS.") from exc
    codes = root.findall(".//m:ResponseCode", _EWS_NS)
    if not codes or (not allow_partial and any(code.text != "NoError" for code in codes)):
        code = next((c.text for c in codes if c.text != "NoError"), "")
        if not re.fullmatch(r"[a-zA-Z]{1,64}", code or ""):
            code = "UnknownError"
        raise MailError(f"Exchange вернул ошибку {code}.")
    return root


def _item_shape(request, *, include_body: bool) -> None:
    shape = _element(request, "m", "ItemShape")
    _element(shape, "t", "BaseShape").text = "IdOnly"
    if include_body:
        _element(shape, "t", "BodyType").text = "Text"
    properties = _element(shape, "t", "AdditionalProperties")
    fields = (*_EWS_FIELDS, "item:Body", "item:ConversationId") if include_body else _EWS_FIELDS
    for field in fields:
        _element(properties, "t", "FieldURI", FieldURI=field)


def _ews_row(node: ET.Element) -> dict:
    def get(path: str) -> str:
        return node.findtext(path, default="", namespaces=_EWS_NS)

    item_id = node.find("t:ItemId", _EWS_NS)
    body = node.find("t:Body", _EWS_NS)
    conversation = node.find("t:ConversationId", _EWS_NS)
    return {
        "uid": item_id.get("Id", "") if item_id is not None else "",
        "from_name": get("t:From/t:Mailbox/t:Name"),
        "from_addr": get("t:From/t:Mailbox/t:EmailAddress"),
        "subject": get("t:Subject"), "date": get("t:DateTimeReceived"),
        "seen": get("t:IsRead").lower() == "true",
        "message_id": get("t:InternetMessageId"),
        "thread_id": conversation.get("Id", "") if conversation is not None else "",
        "body": (body.text or "") if body is not None else "",
        "body_html": body is not None and body.get("BodyType") == "HTML",
        "files_omitted": get("t:HasAttachments").lower() == "true",
    }


def _ews_messages(account: dict, limit: int, include_body: bool) -> tuple[list[dict], int]:
    def find(request):
        request.set("Traversal", "Shallow")
        _item_shape(request, include_body=False)
        _element(request, "m", "IndexedPageItemView", MaxEntriesReturned=str(limit),
                 Offset="0", BasePoint="Beginning")
        order = _element(_element(request, "m", "SortOrder"), "t", "FieldOrder",
                         Order="Descending")
        _element(order, "t", "FieldURI", FieldURI="item:DateTimeReceived")
        _element(_element(request, "m", "ParentFolderIds"), "t", "DistinguishedFolderId",
                 Id="inbox")

    root = _ews_request(account, "FindItem", find)
    folder = root.find(".//m:RootFolder", _EWS_NS)
    if folder is None:
        raise MailError("Exchange не вернул папку «Входящие».")
    headers = [_ews_row(item) for item in folder.findall("t:Items/*", _EWS_NS)[:limit]]
    rows = [row for row in headers if row["uid"]]
    missed = len(headers) - len(rows)
    if include_body and rows:
        def get(request):
            _item_shape(request, include_body=True)
            ids = _element(request, "m", "ItemIds")
            for row in rows:
                _element(ids, "t", "ItemId", Id=row["uid"])

        details = {}
        try:
            result = _ews_request(account, "GetItem", get, allow_partial=True)
            for item in result.findall(".//m:Items/*", _EWS_NS):
                full = _ews_row(item)
                details[full["uid"]] = full
        except MailError:
            pass
        for row in rows:
            if full := details.get(row["uid"]):
                row.update(body=full["body"], body_html=full["body_html"], thread_id=full["thread_id"])
            else:
                row["body_partial"] = True
                missed += 1
    return rows, missed


def _json_response(data: bytes) -> dict:
    try:
        value = json.loads(data)
        if isinstance(value, dict):
            return value
    except ValueError:
        pass
    raise MailError("Microsoft вернул некорректный ответ.")


def _oauth(tenant: str, action: str, **fields: str) -> dict:
    return _json_response(_request(
        f"https://login.microsoftonline.com/{tenant}/oauth2/v2.0/{action}",
        body=urllib.parse.urlencode(fields).encode(),
        headers={"Content-Type": "application/x-www-form-urlencoded"},
    ))


def begin_login(tenant: str, client_id: str) -> dict:
    return _oauth(tenant, "devicecode", client_id=client_id, scope=_SCOPES)


def complete_login(account: dict, device_code: str) -> dict:
    result = _oauth(account["tenant"], "token", client_id=account["client_id"],
                    grant_type="urn:ietf:params:oauth:grant-type:device_code",
                    device_code=device_code)
    if not result.get("access_token") or not result.get("refresh_token"):
        raise MailError("Microsoft не выдал токен для подключения.")
    profile = _graph(result["access_token"], "/me", {"$select": "mail,userPrincipalName"})
    address = profile.get("mail") or profile.get("userPrincipalName") or ""
    if address.lower() != account["login"].lower():
        raise MailError("В Microsoft выполнен вход под другим адресом.")
    return result


def refresh(account: dict) -> dict:
    if not account.get("token"):
        raise MailError("Подключите ящик заново через Microsoft.")
    result = _oauth(account["tenant"], "token", client_id=account["client_id"],
                    grant_type="refresh_token", refresh_token=account["token"], scope=_SCOPES)
    if not result.get("access_token"):
        raise MailError("Microsoft не выдал токен. Подключите ящик заново.")
    return result


def _graph(access_token: str, path: str, params: dict, prefer: str = "") -> dict:
    headers = {"Authorization": f"Bearer {access_token}", "Accept": "application/json"}
    if prefer:
        headers["Prefer"] = prefer
    return _json_response(_request(f"{_GRAPH}{path}?{urllib.parse.urlencode(params)}", headers=headers))


def _graph_messages(access_token: str, limit: int, include_body: bool) -> list[dict]:
    fields = (*_GRAPH_FIELDS, "body", "conversationId") if include_body else _GRAPH_FIELDS
    data = _graph(access_token, "/me/mailFolders/inbox/messages", {
        "$top": str(limit), "$select": ",".join(fields), "$orderby": "receivedDateTime desc",
    }, 'outlook.body-content-type="text"' if include_body else "")
    if not isinstance(data.get("value"), list):
        raise MailError("Microsoft Graph не вернул список писем.")
    rows = []
    for message in data["value"][:limit]:
        sender = (message.get("from") or {}).get("emailAddress") or {}
        body = message.get("body") or {}
        rows.append({
            "uid": message.get("id") or "", "from_name": sender.get("name") or "",
            "from_addr": sender.get("address") or "", "subject": message.get("subject") or "",
            "date": message.get("receivedDateTime") or "", "seen": message.get("isRead") is True,
            "message_id": message.get("internetMessageId") or "",
            "thread_id": message.get("conversationId") or "",
            "body": body.get("content") or "", "body_html": body.get("contentType") == "html",
            "files_omitted": message.get("hasAttachments") is True,
        })
    return rows


def _ews_message_by_id(account: dict, message_id: str) -> ET.Element:
    """Письмо из «Входящих» вместе с актуальным ChangeKey и флагом IsRead."""
    message_id = str(message_id or "").strip()
    if not message_id:
        raise MailError("У письма нет InternetMessageId — пометка невозможна.")

    def find(request):
        request.set("Traversal", "Shallow")
        _item_shape(request, include_body=False)
        restriction = _element(request, "m", "Restriction")
        equal = _element(restriction, "t", "IsEqualTo")
        _element(equal, "t", "FieldURI", FieldURI="message:InternetMessageId")
        constant = _element(equal, "t", "FieldURIOrConstant")
        _element(constant, "t", "Constant", Value=message_id)
        _element(_element(request, "m", "ParentFolderIds"), "t",
                 "DistinguishedFolderId", Id="inbox")

    root = _ews_request(account, "FindItem", find)
    message = root.find(".//t:Items/t:Message", _EWS_NS)
    if message is None:
        raise MailError("Письмо с таким InternetMessageId не найдено во «Входящих».")
    return message


def mark_read(account: dict, message_id: str) -> dict:
    """Пометить письмо прочитанным. EWS: поиск по InternetMessageId +
    UpdateItem (IsRead=true). Microsoft 365 (Graph) не поддерживается —
    пометка требует Mail.ReadWrite, у read-only флоу его нет."""
    if account["provider"] != EWS_PROVIDER:
        raise MailError("Пометка прочитанной поддержана для Exchange (EWS); "
                        "для Microsoft 365 подключите ящик через EWS.")
    item = _ews_message_by_id(account, message_id)
    if item.findtext("t:IsRead", default="", namespaces=_EWS_NS).lower() == "true":
        return dict(marked=True, message_id=message_id)
    node = item.find("t:ItemId", _EWS_NS)
    if node is None or not node.get("Id"):
        raise MailError("Exchange не вернул идентификатор письма.")
    identity = {"Id": node.get("Id")}
    if node.get("ChangeKey"):
        identity["ChangeKey"] = node.get("ChangeKey")

    def build(request):
        request.set("MessageDisposition", "SaveOnly")
        request.set("ConflictResolution", "AutoResolve")
        changes = _element(request, "m", "ItemChanges")
        change = _element(changes, "t", "ItemChange")
        _element(change, "t", "ItemId", **identity)
        # В схеме EWS Updates описан в types.xsd, как и сам ItemChange.
        updates = _element(change, "t", "Updates")
        field = _element(updates, "t", "SetItemField")
        _element(field, "t", "FieldURI", FieldURI="message:IsRead")
        message = _element(field, "t", "Message")
        _element(message, "t", "IsRead").text = "true"

    _ews_request(account, "UpdateItem", build)
    return dict(marked=True, message_id=message_id)


_CAL_FIELDS = ("item:Subject", "calendar:Start", "calendar:End", "calendar:Location",
               "calendar:Organizer", "item:DateTimeCreated")


def calendar_events(account: dict, days: int = 7, limit: int = 50) -> list[dict]:
    """События календаря EWS за ближайшие days дней (FindItem + CalendarView,
    только чтение). Recurring-встречи разворачиваются сервером: у каждого
    вхождения свой Start."""
    days = max(1, min(30, int(days)))
    start = datetime.now(timezone.utc)
    end = start + timedelta(days=days)

    def find(request):
        request.set("Traversal", "Shallow")
        shape = _element(request, "m", "ItemShape")
        _element(shape, "t", "BaseShape").text = "IdOnly"
        properties = _element(shape, "t", "AdditionalProperties")
        for field in _CAL_FIELDS:
            _element(properties, "t", "FieldURI", FieldURI=field)
        _element(request, "m", "CalendarView", StartDate=start.strftime("%Y-%m-%dT%H:%M:%SZ"),
                 EndDate=end.strftime("%Y-%m-%dT%H:%M:%SZ"), MaxEntriesReturned=str(limit))
        _element(_element(request, "m", "ParentFolderIds"), "t",
                 "DistinguishedFolderId", Id="calendar")

    root = _ews_request(account, "FindItem", find)
    events = []
    for node in root.findall(".//t:Items/*", _EWS_NS):
        item_id = node.find("t:ItemId", _EWS_NS)

        def get(path: str) -> str:
            return node.findtext(path, default="", namespaces=_EWS_NS)

        organizer = node.find("t:Organizer/t:Mailbox", _EWS_NS)
        events.append({
            "uid": item_id.get("Id", "") if item_id is not None else "",
            "subject": get("t:Subject"),
            "start": get("t:Start"),
            "end": get("t:End"),
            "location": get("t:Location"),
            "organizer": organizer.findtext("t:EmailAddress", default="", namespaces=_EWS_NS)
            if organizer is not None else "",
        })
    return [e for e in events if e["uid"] and e["start"]]


def messages(account: dict, folder: str, limit: int, *, include_body: bool = False,
             access_token: str = "") -> tuple[list[dict], int]:
    if folder.upper() != "INBOX":
        raise MailError("Для этого типа ящика доступны «Входящие».")
    if account["provider"] == EWS_PROVIDER:
        return _ews_messages(account, limit, include_body)
    return _graph_messages(access_token, limit, include_body), 0
