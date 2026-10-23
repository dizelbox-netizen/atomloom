"""Инструмент db_query: SQL к PostgreSQL через /api/bridge/db (server/pgdb.py).

Подключения — ASSISTANT_DB_<ИМЯ> в .env (псевдоним в conn) либо DSN прямо в
conn. По умолчанию read-only, один оператор, таймаут и лимит строк.
"""
from server import pgdb
from server.tools.registry import register


@register("db_query",
          "Выполнить SQL к PostgreSQL (/api/bridge/db). По умолчанию read-only; "
          "запись — write=true. Подключения: ASSISTANT_DB_<ИМЯ> в .env (или DSN в conn).",
          {"conn": {"type": "string", "description": "псевдоним подключения или DSN"},
           "sql": {"type": "string"},
           "params": {"type": "array"},
           "write": {"type": "boolean"},
           "timeout_s": {"type": "integer"},
           "max_rows": {"type": "integer"}},
          ["sql"])
def handler(args: dict, ctx: dict):
    return pgdb.run_query(
        conn=str(args.get("conn") or "default"),
        sql=str(args.get("sql") or ""),
        params=args.get("params"),
        write=bool(args.get("write", False)),
        timeout_s=int(args.get("timeout_s") or pgdb._TIMEOUT_S_DEFAULT),
        max_rows=int(args.get("max_rows") or pgdb._MAX_ROWS_DEFAULT),
    )
