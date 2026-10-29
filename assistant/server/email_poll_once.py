"""Однократный пасс опроса почты — запускается как подпроцесс из
email._poll_pass_subprocess (изоляция: зависший IMAP не убивает цикл поллера).
Печатает JSON-счётчики последней строкой stdout."""
import json

if __name__ == "__main__":
    from server import email as email_mod
    print(json.dumps(email_mod.poll_accounts_once()))
