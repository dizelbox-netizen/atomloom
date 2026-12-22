"""Bounded, process-local reuse of authenticated SMTP/TLS connections."""
from __future__ import annotations

from contextlib import suppress
from dataclasses import dataclass
from hashlib import blake2b
import json
import secrets
import smtplib
import threading
import time


class SMTPUnavailable(RuntimeError):
    """No message was submitted for delivery."""

    message = "Не удалось подключиться к SMTP. Письмо не отправлено."

    def __init__(self):
        super().__init__(self.message)


class SMTPRecipientRejected(SMTPUnavailable):
    """All addresses were refused before DATA."""

    message = "SMTP отклонил адрес получателя. Письмо не отправлено."


class SMTPOutcomeUnknown(RuntimeError):
    """Never fall back to another sender after entering send_message."""

    def __init__(self):
        super().__init__("SMTP не подтвердил отправку. Перед повтором проверьте, принято ли письмо.")


# A private, per-process key also detects changes to legacy account records.
# No credential, login or reusable password digest belongs in the public profile.
_SALT = secrets.token_bytes(32)


def connection_key(account: dict) -> bytes:
    params = [account.get(k) for k in ("id", "provider", "smtp_host", "smtp_port",
                                        "login", "password", "send", "smtp_revision")]
    return blake2b(json.dumps(params).encode(), key=_SALT, digest_size=32).digest()


@dataclass(eq=False, repr=False)
class _Slot:
    account_id: str
    key: bytes
    smtp: smtplib.SMTP_SSL | None = None
    expiry: threading.Timer | None = None
    expires_at: float = 0
    busy: bool = True
    retired: bool = False


class SMTPPool:
    """Exclusive checkout per message. Connecting and sending never hold the pool lock."""

    def __init__(self, *, limit=8, per_account=2, ttl=120, wait=5):
        self.limit = limit
        self.per_account = per_account
        self.ttl = ttl
        self.wait = wait
        self._condition = threading.Condition()
        self._slots: list[_Slot] = []

    @staticmethod
    def _disconnect(slot):
        if slot.expiry:
            slot.expiry.cancel()
            slot.expiry = None
        if slot.smtp is not None:
            # Close the socket locally. QUIT would add a blocking round trip
            # and its failure cannot change a prior response to DATA.
            with suppress(Exception):
                slot.smtp.close()
            slot.smtp = None

    def _retire(self, slot):
        with self._condition:
            slot.retired = True
            if not slot.busy and slot in self._slots:
                self._slots.remove(slot)
                self._disconnect(slot)
                self._condition.notify_all()

    def retain(self, accounts):
        """Invalidate removed or reconfigured accounts, including checked-out sessions."""
        valid = {a["id"]: connection_key(a) for a in accounts if a.get("id") and a.get("send")}
        with self._condition:
            for slot in self._slots.copy():
                if valid.get(slot.account_id) != slot.key:
                    self._retire(slot)

    def close(self):
        self.retain([])

    def _acquire(self, account_id, key):
        deadline = time.monotonic() + self.wait
        with self._condition:
            while True:
                own = [s for s in self._slots if s.account_id == account_id]
                for slot in own:
                    if slot.key != key or slot.expires_at and time.monotonic() >= slot.expires_at:
                        self._retire(slot)
                    elif not slot.busy:
                        slot.busy = True
                        return slot
                if sum(s.account_id == account_id for s in self._slots) < self.per_account:
                    if len(self._slots) >= self.limit:
                        idle = next((s for s in self._slots if not s.busy), None)
                        if idle:
                            self._retire(idle)
                    if len(self._slots) < self.limit:
                        slot = _Slot(account_id, key)
                        self._slots.append(slot)
                        return slot
                remaining = deadline - time.monotonic()
                if remaining <= 0:
                    raise SMTPUnavailable()
                self._condition.wait(remaining)

    def send(self, account, message, *, context, current):
        slot = self._acquire(account.get("id") or "", connection_key(account))
        submitted = accepted = False
        try:
            if not current():
                raise SMTPUnavailable()
            if slot.smtp is not None:
                try:
                    if slot.smtp.noop()[0] != 250:
                        self._disconnect(slot)
                except (smtplib.SMTPException, OSError):
                    self._disconnect(slot)
            if slot.smtp is None:
                slot.smtp = smtplib.SMTP_SSL(account["smtp_host"], int(account.get("smtp_port") or 465),
                                             context=context, timeout=30)
                slot.smtp.login(account.get("login") or "", account.get("password") or "")
                # smtplib keeps these attributes after AUTH. They are no longer needed.
                slot.smtp.user = slot.smtp.password = None
                if slot.account_id:
                    slot.expires_at = time.monotonic() + self.ttl
                    slot.expiry = threading.Timer(self.ttl, self._retire, args=(slot,))
                    slot.expiry.daemon = True
                    slot.expiry.start()
            # Settings may have changed while waiting on TLS, AUTH or NOOP.
            if not current() or slot.retired:
                raise SMTPUnavailable()
            submitted = True
            refused = slot.smtp.send_message(message)
            if refused:
                # A subset may already have accepted the message.
                raise SMTPOutcomeUnknown()
            accepted = True
        except smtplib.SMTPRecipientsRefused:
            raise SMTPRecipientRejected() from None
        except Exception:
            if submitted:
                raise SMTPOutcomeUnknown() from None
            raise SMTPUnavailable() from None
        finally:
            with self._condition:
                slot.busy = False
                if not accepted or slot.retired or not slot.account_id:
                    self._retire(slot)
                self._condition.notify_all()
