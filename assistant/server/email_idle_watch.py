"""IDLE-наблюдатель ящика (T235 24.10, реальное время): сидит в IMAP IDLE и
при push-событии сервера (новое письмо) выходит с кодом 42 — родительский
цикл поллера тут же запускает обработку. Без писем выходит по таймауту
(код 0), что означает «можно спать до следующего цикла».

Каждый вызов — отдельный подпроцесс (изоляция зависаний, как у пасса).
Gmail рвёт IDLE через ~29 минут — живём не дольше _IDLE_MAX_S.
"""
import socket
import sys

_IDLE_WAIT_S = 240       # сколько ждём push в одном заходе
_EXIT_EVENT = 42         # «письмо пришло — обработай сейчас»


def _watch(acc: dict) -> bool:
    """True — сервер сообщил о новой почте во время IDLE."""
    import imaplib
    from server.email import _imap_connect
    m = _imap_connect(acc)
    try:
        m.login(acc.get("login") or "", acc.get("password") or "")
        m.select("INBOX")
        tag = "WIDLE1"
        m.send(f"{tag} IDLE\r\n".encode())
        resp = m.readline()
        if not resp.startswith(b"+"):
            return False  # IDLE не поддержан — родитель продолжит опросом
        # пуш приходит между 30 с и 29 мин; ждём _IDLE_WAIT_S
        m.sock.settimeout(_IDLE_WAIT_S)
        try:
            line = m.readline()
        except (socket.timeout, OSError):
            return False  # тишина — норма
        finally:
            try:
                m.sock.settimeout(15)
                m.send(b"DONE\r\n")
                m.readline()
            except Exception:
                pass
        return b"EXISTS" in line or b"RECENT" in line
    finally:
        try:
            m.logout()
        except Exception:
            pass


if __name__ == "__main__":
    from server import email as email_mod
    had_error = False
    for acc in email_mod._poll_accounts():
        if email_mod._imap_backoff_active(acc):
            continue  # бэкофф Gmail-лимита соединений (T852)
        try:
            if _watch(acc):
                raise SystemExit(_EXIT_EVENT)
        except SystemExit:
            raise
        except Exception as ex:
            # сбой виден родителю: причина в stderr, код 125 отличим от тишины
            # (раньше сбой выглядел как «тишина», и лог молчал)
            if email_mod._IMAP_LIMIT_MARK in str(ex).lower():
                email_mod._imap_backoff_set(acc)
            had_error = True
            print(f"idle watch {acc.get('label') or acc.get('login')}: "
                  f"{type(ex).__name__}: {ex}", file=sys.stderr)
    raise SystemExit(125 if had_error else 0)
