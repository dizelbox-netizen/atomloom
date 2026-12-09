"""Агрегированные метрики HTTP-запросов в памяти (T3469, уточнение владельца
«нужно метрики вводить и отображать»).

Спаны observability (T520) пишут каждый запрос в файл — для разбора инцидентов;
здесь поверх — дешёвая агрегация по шаблону маршрута: счётчики, ошибки,
средняя и перцентили латентности. Данные живут только в памяти процесса
(сбрасываются рестартом), отдаются ручкой GET /api/reqmetrics и показываются
в диагностике веб-морды. Ничего не блокирует обработку запроса: ошибки
агрегации глушатся.
"""

import threading
import time
from collections import deque

# Сколько последних латентностей держим на маршрут (для перцентилей)
_LAT_SAMPLE = 256
# Капа числа маршрутов: аномальные пути (404 с id) нормализуем, но на всякий
# случай не даём словарю расти бесконечно
_MAX_ROUTES = 128

_since = time.time()
_lock = threading.Lock()
_routes: dict[str, dict] = {}


def normalize_path(path: str) -> str:
    """Шаблон маршрута для неспанированных запросов (404 и пр.): цифровые
    и UUID-сегменты пути сворачиваются в <id>, чтобы карточка метрики была
    низкой кардинальности."""
    import re
    p = re.sub(r"[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}", "<id>", path)
    p = re.sub(r"/\d{4,}", "/<id>", p)
    return p


def _new_stat() -> dict:
    return {"count": 0, "errors": 0, "total_s": 0.0, "max_s": 0.0,
            "lat": deque(maxlen=_LAT_SAMPLE), "long_poll": False}


def record(name: str, status_code: int, duration_s: float,
           long_poll: bool = False) -> None:
    try:
        with _lock:
            st = _routes.get(name)
            if st is None:
                if len(_routes) >= _MAX_ROUTES:
                    return  # переполнение: не ломаем сервер ради метрики
                st = _routes.setdefault(name, _new_stat())
            st["count"] += 1
            if status_code >= 500:
                st["errors"] += 1
            st["total_s"] += duration_s
            if duration_s > st["max_s"]:
                st["max_s"] = duration_s
            st["long_poll"] = st["long_poll"] or bool(long_poll)
            st["lat"].append(duration_s)
    except Exception:
        pass  # телеметрия не ломает обработку запроса


def _pct(sorted_lat: list[float], q: float) -> float:
    if not sorted_lat:
        return 0.0
    idx = min(len(sorted_lat) - 1, max(0, round(q * (len(sorted_lat) - 1))))
    return sorted_lat[idx]


def _stat_row(name: str, st: dict) -> dict:
    lats = sorted(st["lat"])
    count = st["count"]
    return {
        "route": name,
        "count": count,
        "errors": st["errors"],
        "avg_ms": round(1000 * st["total_s"] / count, 1) if count else 0.0,
        "p50_ms": round(1000 * _pct(lats, 0.50), 1),
        "p95_ms": round(1000 * _pct(lats, 0.95), 1),
        "max_ms": round(1000 * st["max_s"], 1),
        "total_s": round(st["total_s"], 2),
    }


def snapshot(limit: int = 20) -> dict:
    """Сводка по маршрутам: топ по суммарному времени (total_s) — где сервер
    проводит время обработки. Long-poll маршруты (ручка очереди держит
    соединение в ожидании задачи, rework F001) в топ не попадают: их total_s —
    это время ожидания клиента, а не работы сервера; они отдаются отдельным
    списком `long_poll`."""
    regular, long_poll = [], []
    with _lock:
        for name, st in _routes.items():
            (long_poll if st.get("long_poll") else regular).append(
                _stat_row(name, st))
    regular.sort(key=lambda x: (-x["total_s"], -x["count"]))
    long_poll.sort(key=lambda x: (-x["total_s"], -x["count"]))
    return {"since": _since, "window_s": round(time.time() - _since, 1),
            "routes": regular[:limit], "long_poll": long_poll[:limit]}
