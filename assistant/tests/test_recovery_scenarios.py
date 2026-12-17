"""Сценарии восстановления и надёжность жизненного цикла (T514, этап 02).

Покрывает сценарии 02.4 родительской задачи T510:
  - убит процесс CLI (pid мёртв, lease_until жив) - аренда переживает;
  - убит сервер FastAPI - состояние аренд/задач восстанавливается с диска;
  - процесс продолжил работу после потери lease - fencing отклоняет его
    heartbeat/release;
  - два агента взяли одну задачу - выигрывает один, второй получает LeaseHeld;
  - событие доставлено дважды - heartbeat/release идемпотентны;
  - запись задачи оборвалась - atomic_write_text не портит прежний файл;
  - рестарт во время работы - ревизии задач (rev) не дают затереть чужие
    изменения (оптимистическая блокировка expected_rev).
Плюс резервные копии: манифест sha256, тренировка восстановления (drill),
ярусное хранение (prune), восстановление (restore).
"""
import json
import tarfile
from datetime import datetime, timedelta, timezone

import pytest

from server import backup, config, leases, queue_service, store


@pytest.fixture()
def prep(tmp_path, monkeypatch):
    # раскладка как в проде: всё состояние под state/, бэкап ходит
    # относительно state.parent — иначе drill/restore не находят задачи
    state = tmp_path / "state"
    monkeypatch.setattr(config, "STATE", state)
    monkeypatch.setattr(config, "LOGS", state / "logs")
    monkeypatch.setattr(config, "AUDIT", state / "logs/audit")
    monkeypatch.setattr(config, "ASSISTANT_DB_DIR", state / "databases/assistant")
    config.ASSISTANT_DB_DIR.mkdir(parents=True)
    monkeypatch.setattr(config, "TASKS", state / "tasks")
    monkeypatch.setattr(config, "META", state / "meta")
    monkeypatch.setattr(config, "RUNTIME", state / "runtime")
    monkeypatch.setattr(config, "LEASES", state / "leases")
    monkeypatch.setattr(config, "SKILLS", state / "skills")
    monkeypatch.setattr(config, "KNOWLEDGE", state / "knowledge")
    monkeypatch.setattr(config, "CONTEXT", state / "context")
    monkeypatch.setattr(config, "INBOX", state / "inbox")
    monkeypatch.setattr(config, "SETTINGS_JSON", state / "settings.json")
    monkeypatch.setattr(config, "BACKUPS_DIR", state / "backups")
    for d in (config.TASKS, config.META, config.RUNTIME, config.LOGS, config.LEASES,
              config.BACKUPS_DIR):
        d.mkdir(parents=True)


def _task(text="задача", **kw):
    return store.create_task(text=text, **kw)


def _fake_backup(name: str, body: bytes = b"x") -> None:
    """Тестовая копия с манифестом: валидная копия всегда имеет .sha256
    (T687: архив без манифеста = процесс бэкапа убит на полпути)."""
    pth = config.BACKUPS_DIR / name
    pth.write_bytes(body)
    (config.BACKUPS_DIR / (name + ".sha256")).write_text(
        "0" * 64 + "  " + name + "\n")


# --- 02.2: устойчивые идентификаторы попыток (fencing) -----------------------

def test_claim_issues_run_id_and_generation(prep):
    t = _task()
    lease = leases.claim(t["id"], "claude")
    assert lease["run_id"]
    assert lease["gen"] == 1
    task = store.read_task(t["id"])
    assert task["run_id"] == lease["run_id"]
    assert task["lease_gen"] == 1


@pytest.mark.parametrize("token", ["71e652496868", "123456789012"])
def test_legacy_run_id_is_always_text(token):
    header, _ = store._parse_frontmatter(f"---\nrun_id: {token}\nlease_gen: 1\n---\n")
    assert header["run_id"] == token
    assert header["lease_gen"] == 1


def test_generation_grows_across_attempts(prep, monkeypatch):
    # попытки нумеруются монотонно даже после полного сноса каталога аренды
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 99)
    t = _task()
    first = leases.claim(t["id"], "claude", lease_s=1)
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    leases.sweep()
    second = leases.claim(t["id"], "opencode", lease_s=1)
    assert second["gen"] == first["gen"] + 1
    assert second["run_id"] != first["run_id"]


def test_stale_heartbeat_of_lost_lease_is_rejected(prep, monkeypatch):
    """Процесс продолжил работу после потери lease: задачу взяли заново -
    старая попытка не может продлевать чужую аренду (fencing)."""
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 99)
    t = _task()
    old = leases.claim(t["id"], "claude", lease_s=1)
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    leases.sweep()
    new = leases.claim(t["id"], "claude", lease_s=600)
    assert new["run_id"] != old["run_id"]
    with pytest.raises(leases.LeaseHeld, match="устарела"):
        leases.heartbeat(t["id"], "claude", run_id=old["run_id"])


def test_stale_release_of_lost_lease_is_rejected(prep, monkeypatch):
    """Зомби-сессия не сносит аренду новой попытки release-ом (инцидент 23.10,
    T216: сессия с отвалившейся арендой перезаписала результат другого)."""
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 99)
    t = _task()
    old = leases.claim(t["id"], "claude", lease_s=1)
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    leases.sweep()
    new = leases.claim(t["id"], "opencode", lease_s=600)
    assert leases.release(t["id"], "claude", run_id=old["run_id"]) is False
    assert leases.info(t["id"])["agent"] == "opencode"
    assert leases.release(t["id"], "opencode", run_id=new["run_id"]) is True


def test_two_agents_claim_same_task(prep):
    t = _task()
    first = leases.claim(t["id"], "claude")
    with pytest.raises(leases.LeaseHeld):
        leases.claim(t["id"], "opencode")
    assert leases.info(t["id"])["run_id"] == first["run_id"]


def test_duplicate_heartbeat_is_idempotent(prep):
    """Событие доставлено дважды: два heartbeat одной попытки с одним
    run_id - оба продлевают, конфликта нет."""
    t = _task()
    lease = leases.claim(t["id"], "claude", lease_s=600)
    leases.heartbeat(t["id"], "claude", run_id=lease["run_id"])
    leases.heartbeat(t["id"], "claude", run_id=lease["run_id"])
    assert leases.info(t["id"])["agent"] == "claude"


def test_heartbeat_without_run_id_rejected(prep):
    """Строгий fencing (assistant-006): claim выдаёт run_id, переходы БЕЗ
    обязательного идентификатора отклоняются - иначе старый worker с тем же
    именем мог продлить/завершить более новую попытку (аудит 12.11:
    omitted_run_id_can_renew/release_new_attempt = true)."""
    t = _task()
    leases.claim(t["id"], "claude")
    with pytest.raises(leases.LeaseHeld):
        leases.heartbeat(t["id"], "claude")
    assert leases.release(t["id"], "claude") is False
    # со своим run_id попытка управляет арендой как обычно
    rid = leases.info(t["id"])["run_id"]
    assert leases.heartbeat(t["id"], "claude", run_id=rid)["agent"] == "claude"
    assert leases.release(t["id"], "claude", run_id=rid) is True


def test_file_fallback_owner_without_run_id_still_works(prep):
    """Файловый fallback (owner.json без run_id, ограничение T512/№3 -
    mkdir-fallback не удалять) сохраняет прежнее поведение: heartbeat/release
    без run_id не отклоняются, живость решает lease_until."""
    import json as _json
    from datetime import timedelta
    t = _task()
    d = config.LEASES / t["id"]
    d.mkdir(parents=True, exist_ok=True)
    now = store.parse_dt(store.now_iso())
    (d / "owner.json").write_text(_json.dumps(
        {"agent": "claude", "pid": 0,
         "started": store.fmt_dt(now),
         "lease_until": store.fmt_dt(now + timedelta(seconds=600))}),
        encoding="utf-8")
    hb = leases.heartbeat(t["id"], "claude")
    assert hb["agent"] == "claude"
    assert leases.release(t["id"], "claude") is True


# --- 02.4: сценарии отказов --------------------------------------------------

def test_killed_cli_pid_does_not_drop_lease_until_ttl(prep):
    """Убили процесс CLI: pid в owner.json мёртв, но lease_until жив -
    аренда НЕ отбирается (инцидент T407/T408: мёртвый pid короткоживущего
    помощника не делает аренду протухшей)."""
    t = _task()
    leases.claim(t["id"], "claude", pid=999999)
    assert leases.stale(t["id"]) is False
    assert leases.info(t["id"])["pid"] == 999999


def test_killed_fastapi_state_survives_restart(prep):
    """Завершили FastAPI: аренды и задачи - файлы, новый процесс читает их
    с диска (проверяем через свежее чтение того же состояния)."""
    t = _task()
    lease = leases.claim(t["id"], "claude")
    owner = leases._read_owner(t["id"])
    assert owner["agent"] == "claude"
    assert owner["run_id"] == lease["run_id"]
    assert store.read_task(t["id"])["status"] == "in_progress"


def test_phantom_lease_requeued_by_sweep(prep, monkeypatch):
    """Задача in_progress, каталог аренды исчез (крэш между rmtree и записью
    статуса): призрачный sweep возвращает её в очередь."""
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 5)
    t = _task()
    store.update_task(t["id"], status="in_progress", assignee="claude",
                      lease_until="2000-01-01T00:00:00")
    touched = queue_service.sweep()
    assert t["id"] in touched
    task = store.read_task(t["id"])
    assert task["status"] == "open"
    assert task["assignee"] == ""


def test_torn_write_keeps_previous_task_file(prep, monkeypatch):
    """Запись задачи оборвалась (краш между write и replace): прежнее
    содержимое карточки остаётся целым, обрывок остаётся в .tmp."""
    t = _task()
    before = store.read_task(t["id"])
    import os
    orig_replace = os.replace

    def boom_replace(src, dst):
        raise OSError(5, "Input/Output error")  # краш посреди записи

    os.replace = boom_replace
    try:
        with pytest.raises(OSError):
            store.update_task(t["id"], status="blocked",
                              result="не должно попасть")
    finally:
        os.replace = orig_replace
    after = store.read_task(t["id"])
    assert after["status"] == before["status"]
    assert after.get("result", "") == before.get("result", "")


def test_sweep_extends_lease_of_working_agent(prep, monkeypatch):
    """Ложное срабатывание: агент жив, пишет в лог, но heartbeat пропустил -
    sweep продлевает аренду вместо возврата задачи в очередь."""
    monkeypatch.setattr(config, "LEASE_ACTIVITY_S", 60)
    monkeypatch.setattr(config, "LEASE_MAX_ATTEMPTS", 5)
    t = _task()
    leases.claim(t["id"], "claude", lease_s=1)
    log = config.LOGS / (t["id"] + ".log")
    log.write_text("работа идёт\n", encoding="utf-8")
    owner = leases._read_owner(t["id"])
    owner["lease_until"] = "2000-01-01T00:00:00"
    leases._write_owner(t["id"], owner)
    touched = leases.sweep()
    assert t["id"] not in touched  # задача НЕ возвращена в очередь
    assert leases.info(t["id"])["agent"] == "claude"


# --- 02.3: ревизии задач (оптимистическая блокировка) ------------------------

def test_revision_increments_on_update(prep):
    t = _task()
    assert t["rev"] == 1
    u1 = store.update_task(t["id"], importance="high")
    assert u1["rev"] == 2
    u2 = store.update_task(t["id"], tags=["x"])
    assert u2["rev"] == 3


def test_expected_rev_conflict_raises(prep):
    t = _task()
    stale_rev = store.read_task(t["id"])["rev"]
    store.update_task(t["id"], importance="high")  # ревизия ушла вперёд
    with pytest.raises(store.RevisionConflict):
        store.update_task(t["id"], status="blocked", expected_rev=stale_rev)
    # конфликт НЕ изменил задачу
    assert store.read_task(t["id"])["status"] == "open"


def test_expected_rev_success_path(prep):
    t = _task()
    rev = store.read_task(t["id"])["rev"]
    u = store.update_task(t["id"], importance="low", expected_rev=rev)
    assert u["rev"] == rev + 1


def test_owner_note_mid_work_bumps_rev(prep):
    """Уточнение владельца посреди работы агента - тоже мутация карточки:
    ревизия растёт, параллельный писатель с ожиданием старой rev получит
    конфликт вместо молчаливой потери уточнения."""
    t = _task()
    rev = store.read_task(t["id"])["rev"]
    store.append_note(t["id"], "уточнение владельца")
    r = store.read_task(t["id"])
    assert r["rev"] == rev + 1


# --- 02.5: резервные копии ----------------------------------------------------

def test_backup_sanitized_settings_strips_llm_api_key(prep):
    """assistant-014 (аудит 12.11): _sanitized_settings оставляла
    llm.*.api_key в бэкапе. Секретные поля вычищаются по структуре настроек:
    контрольные маркеры секретов отсутствуют в результате sanitizer."""
    config.SETTINGS_JSON.parent.mkdir(parents=True, exist_ok=True)
    settings = dict(
        notify=dict(telegram=dict(enabled=True, bot_token="TG-MARKER",
                                  chat_id="1")),
        llm=dict(providers=dict(openai=dict(api_key="SK-MARKER",
                                            model="gpt-4o-mini"))),
        email_accounts=[dict(login="a@b.c", password="PW-MARKER")],
    )
    config.SETTINGS_JSON.write_text(json.dumps(settings), encoding="utf-8")
    out = backup._sanitized_settings()
    assert out is not None
    text = out.decode("utf-8")
    for marker in ("TG-MARKER", "SK-MARKER", "PW-MARKER"):
        assert marker not in text
    # не-секретные поля остаются
    assert "gpt-4o-mini" in text


def test_backup_manifest_and_verify(prep):
    _task()
    created = backup.create_backup("test")
    v = backup.verify_backup(created["file"])
    assert v["ok"] is True
    # порча байта архива детектится
    archive = config.BACKUPS_DIR / created["file"]
    data = bytearray(archive.read_bytes())
    data[len(data) // 2] ^= 0xFF
    archive.write_bytes(bytes(data))
    v2 = backup.verify_backup(created["file"])
    assert v2["ok"] is False


def test_backup_drill_restores_to_temp(prep):
    _task()
    created = backup.create_backup("test")
    stats = backup.drill(created["file"])
    assert stats["ok"] is True
    assert stats["tasks"] >= 1


def test_backup_restore_recovers_deleted_task(prep):
    t = _task()
    created = backup.create_backup("test")
    store._task_path(t["id"]).unlink()
    assert store.read_task(t["id"]) is None
    backup.restore(created["file"], confirm=True)
    assert store.read_task(t["id"]) is not None


def test_backup_prune_two_tiers(prep, monkeypatch):
    monkeypatch.setattr(config, "BACKUP_KEEP", 2)
    monkeypatch.setattr(config, "BACKUP_KEEP_DAILY", 0)
    for i in range(5):
        _fake_backup("assistant-state-2026110%d0000-tier.tar.gz" % (i + 1))
    backup.prune()
    names = [p.name for p in sorted(config.BACKUPS_DIR.glob("*.tar.gz"))]
    assert names == ["assistant-state-202611040000-tier.tar.gz",
                     "assistant-state-202611050000-tier.tar.gz"]


def test_backup_prune_keeps_daily_tier(prep, monkeypatch):
    monkeypatch.setattr(config, "BACKUP_KEEP", 1)
    monkeypatch.setattr(config, "BACKUP_KEEP_DAILY", 14)
    today = datetime.now(timezone.utc).date()
    week_ago = (today - timedelta(days=7)).strftime("%Y%m%d")
    expired_day = (today - timedelta(days=15)).strftime("%Y%m%d")
    for i in range(5):
        _fake_backup("assistant-state-%s00000-%d.tar.gz" % (today.strftime("%Y%m%d"), i))
    weekly = "assistant-state-%s00000-old.tar.gz" % week_ago
    expired = "assistant-state-%s00000-expired.tar.gz" % expired_day
    _fake_backup(weekly)
    _fake_backup(expired)
    backup.prune()
    names = [p.name for p in config.BACKUPS_DIR.glob("*.tar.gz")]
    assert weekly in names
    assert expired not in names
    assert len(names) >= 2  # 1 краткосрочный + 1 долгосрочный


def test_backup_prune_total_size_cap(prep, monkeypatch):
    """T619: потолок суммарного размера каталога — старые копии вне ярусов
    удаляются, пока объём не уложится в BACKUP_MAX_TOTAL_GB; свежая — остаётся."""
    # BACKUP_KEEP=3 сам по себе держит 3 КиБ > потолка: проверяем, что
    # потолок режет даже ярусные копии (раньше ветка была мертвой и тест
    # проходил вакуумно — потолок 2 МиБ против 4 КиБ файлов)
    monkeypatch.setattr(config, "BACKUP_KEEP", 3)
    monkeypatch.setattr(config, "BACKUP_KEEP_DAILY", 0)
    monkeypatch.setattr(config, "BACKUP_MAX_TOTAL_GB", 2.0 / (1 << 30))  # 2 КиБ
    for i in range(4):
        _fake_backup("assistant-state-2026110600000-%d.tar.gz" % i, b"x" * 1024)
    backup.prune()
    names = [p.name for p in sorted(config.BACKUPS_DIR.glob("*.tar.gz"))]
    # 4 КиБ > 2 КиБ: потолок срезал старые копии (свежая сохранена всегда)
    assert len(names) <= 2
    assert "assistant-state-2026110600000-3.tar.gz" in names


def test_backup_prune_removes_unfinished_copies(prep):
    """T687: архив без .sha256-манифеста = процесс бэкапа убит на полпути
    (рестарт 11.11 19:50 оставил усечённый 24-МБ tar.gz). Prune удаляет
    такие копии: битая копия не должна занимать ярусы и вытеснять валидные."""
    _fake_backup("assistant-state-20261111T165042-auto.tar.gz")
    orphan = config.BACKUPS_DIR / "assistant-state-20261111T165021-auto.tar.gz"
    orphan.write_bytes(b"truncated")  # без .sha256
    backup.prune()
    assert not orphan.exists()
    assert (config.BACKUPS_DIR /
            "assistant-state-20261111T165042-auto.tar.gz").exists()


def test_backup_restore_rejects_copy_without_manifest(prep):
    """T687: усечённая копия (манифест не записан — процесс убит) не может
    быть «восстановлена»: раньше отсутствие манифеста молча пропускало
    проверку целостности."""
    _task()
    orphan = config.BACKUPS_DIR / "assistant-state-20261111T165021-auto.tar.gz"
    orphan.write_bytes(b"truncated")
    with pytest.raises(ValueError, match="повреждена"):
        backup.restore(orphan.name, confirm=True)


def test_backup_size_guard_rejects_empty_archive(prep, monkeypatch):
    """T619: «пустой» архив (61-Б tar.gz без членов) не попадает в хранилище:
    файл удаляется, guard падает с внятной причиной."""
    import io as _io
    import tarfile as _tarfile
    monkeypatch.setattr(config, "BACKUP_MIN_BYTES", 128)
    name = "assistant-state-20261108T000000-auto.tar.gz"
    path = config.BACKUPS_DIR / name
    # ровно такой архив, как писали зомби-процессы: tar.gz без членов
    with _tarfile.open(path, "w:gz"):
        pass
    with pytest.raises(RuntimeError, match="пустой"):
        backup._reject_empty_archive(path, name)
    assert not path.exists()
    assert list(config.BACKUPS_DIR.glob("assistant-state-*.tar.gz")) == []

    # маленький, но НЕ пустой архив (1 член) guard пропускает
    with _tarfile.open(path, "w:gz") as t:
        data = b"x"
        info = _tarfile.TarInfo("f.txt")
        info.size = len(data)
        t.addfile(info, _io.BytesIO(data))
    backup._reject_empty_archive(path, name)  # не падает
    assert path.exists()


def test_backup_excludes_sqlite_sidecars(prep):
    """T1273: транзиентные sidecar-файлы SQLite (.db-shm/.db-wal/.db-journal)
    не попадают в архив — 19.11 tasks.index.db-shm исчез посреди архивации
    и снёс весь бэкап; sidecar и без того бессмыслен без основного .db."""
    (config.ASSISTANT_DB_DIR / "tasks.index.db").write_bytes(b"db")
    (config.ASSISTANT_DB_DIR / "tasks.index.db-shm").write_bytes(b"shm")
    (config.ASSISTANT_DB_DIR / "tasks.index.db-wal").write_bytes(b"wal")
    created = backup.create_backup("test")
    with tarfile.open(config.BACKUPS_DIR / created["file"], "r:gz") as t:
        names = t.getnames()
    assert "state/databases/assistant/tasks.index.db" in names
    assert "state/databases/assistant/tasks.index.db-shm" not in names
    assert "state/databases/assistant/tasks.index.db-wal" not in names


def test_backup_failure_removes_partial_archive(prep, monkeypatch):
    """T1273: упавший посреди архивации бэкап не оставляет осиротевший
    tar.gz без манифеста (19.11: 922 МБ провисели до следующего prune)."""
    _task()
    monkeypatch.setattr(backup, "_write_manifest",
                        lambda archive: (_ for _ in ()).throw(
                            OSError("[Errno 2] имитация сбоя")))
    with pytest.raises(OSError):
        backup.create_backup("test")
    assert list(config.BACKUPS_DIR.glob("assistant-state-*.tar.gz")) == []


def test_backup_contains_research_models_but_not_rebuildable_index(prep):
    models = config.STATE / "models/research"
    models.mkdir(parents=True)
    (models / "routing.json").write_text('{"schema":1}')
    index = config.STATE / "databases/experiments"
    index.mkdir(parents=True)
    (index / "experiments.sqlite3").write_bytes(b"derived")
    (config.ASSISTANT_DB_DIR / "chief-of-staff.sqlite3-wal").write_bytes(b"transient")
    created = backup.create_backup("test")
    with tarfile.open(created["path"]) as tar:
        assert "state/models/research/routing.json" in tar.getnames()
        assert not any("experiments.sqlite3" in n or n.endswith("-wal") for n in tar.getnames())
    (models / "routing.json").unlink()
    backup.restore(created["file"], confirm=True)
    assert (models / "routing.json").read_text() == '{"schema":1}'


def test_backup_and_restore_physical_data_dirs(prep):
    names = ["databases/confluence/docindex.db", "databases/jira-oms/registry.db",
             "databases/duty/qa-fts.db", "indexes/graph/edges.json", "logs/audit/traces.jsonl",
             "indexes/documents/full.jsonl", "models/learning.json"]
    for name in names:
        path = config.STATE / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(name)
    created = backup.create_backup("test")
    for name in names:
        (config.STATE / name).unlink()
    backup.restore(created["file"], confirm=True)
    for name in names:
        assert (config.STATE / name).read_text() == name


def test_old_backup_restores_db_and_corpus_to_current_paths(prep):
    old = config.KNOWLEDGE / "docindex"
    old.mkdir(parents=True)
    (old / "docindex.db").write_bytes(b"docs")
    (old / "raw.jsonl").write_bytes(b"corpus")
    (config.META / "cache.db").write_bytes(b"cache")
    created = backup.create_backup("previous")
    (old / "docindex.db").unlink()
    (old / "raw.jsonl").unlink()
    old.rmdir()
    (config.META / "cache.db").unlink()
    backup.restore(created["file"], confirm=True)
    assert (config.STATE / "databases/confluence/docindex.db").read_bytes() == b"docs"
    assert (config.STATE / "indexes/documents/raw.jsonl").read_bytes() == b"corpus"
    assert (config.STATE / "databases/assistant/cache.db").read_bytes() == b"cache"
    assert not old.exists() and not (config.META / "cache.db").exists()
