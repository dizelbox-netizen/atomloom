"""Хранилище заявок на SQLite. Для демо и малых нагрузок этого достаточно."""
import sqlite3
from datetime import datetime
from pathlib import Path

DB_PATH = Path(__file__).parent / "orders.db"


def _connect() -> sqlite3.Connection:
    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    return conn


def init_db() -> None:
    with _connect() as conn:
        conn.execute(
            """
            CREATE TABLE IF NOT EXISTS orders (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                user_id INTEGER NOT NULL,
                username TEXT,
                name TEXT NOT NULL,
                contact TEXT NOT NULL,
                description TEXT NOT NULL,
                created_at TEXT NOT NULL
            )
            """
        )


def add_order(user_id: int, username: str | None, name: str, contact: str, description: str) -> int:
    with _connect() as conn:
        cur = conn.execute(
            "INSERT INTO orders (user_id, username, name, contact, description, created_at) VALUES (?, ?, ?, ?, ?, ?)",
            (user_id, username, name, contact, description, datetime.now().isoformat(timespec="seconds")),
        )
        return cur.lastrowid


def last_orders(limit: int = 10) -> list[sqlite3.Row]:
    with _connect() as conn:
        return conn.execute(
            "SELECT * FROM orders ORDER BY id DESC LIMIT ?", (limit,)
        ).fetchall()


def count_orders() -> int:
    with _connect() as conn:
        return conn.execute("SELECT COUNT(*) FROM orders").fetchone()[0]
