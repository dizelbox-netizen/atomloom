import json
import os
import re

import pytest
from server import config, leases, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME):
        d.mkdir(parents=True)


@pytest.mark.parametrize("raw, tail, expected", [
    ("первый\nвторой\nтретий", 2, "второй\nтретий"),
    ("первый\r\nвторой\r\n", 1, "второй"),
    ("первый\nвторой\n\n", 2, "второй"),
    ("\nвторой\n", 2, "\nвторой"),
    ("первый\n" + "ш" * 40000 + "\nконец\n", 2, "ш" * 40000 + "\nконец"),
    ("", 10, ""),
])
def test_log_tail(tmp_path, monkeypatch, raw, tail, expected):
    monkeypatch.setattr(config, "LOGS", tmp_path)
    (tmp_path / "test.log").write_bytes(raw.encode())
    assert store.read_log("test", tail=tail) == expected


def test_create_and_read_task(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Ответить Оле в чатзоне", source="voice",
                          importance="high", tags=["чатзон"])
    assert t["status"] == "open"
    r = store.read_task(t["id"])
    assert r["body"] == "Ответить Оле в чатзоне"
    assert r["importance"] == "high"
    assert store._task_path(t["id"]).exists()


def test_create_scheduled_task_sets_scheduled_status(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="сделай отчёт", schedule="0 9 * * *")
    assert t["status"] == "scheduled"
    assert t["schedule"] == "0 9 * * *"
    assert "schedule_next" in t
    # статус scheduled не попадает в обычные «открытые»
    assert store.list_tasks(status="open") == []

    f = store.create_task(text="фоновый опрос", interval_s=3600)
    assert f["status"] == "scheduled"
    assert f["interval_s"] == 3600


def test_list_sorted_by_score_and_filters(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    # T984: priority убран — порядок очереди по score, вычисленному на лету
    # (срочно+normal ~1.65 > normal ~0.78 > low ~0.4)
    store.create_task(text="низкий", importance="low")
    store.create_task(text="высокий", tags=["срочно"])
    store.create_task(text="средний")
    tasks = store.list_tasks()
    assert [t["text"] for t in tasks] == ["высокий", "средний", "низкий"]
    only_srochno = store.list_tasks(tag="срочно")
    assert [t["text"] for t in only_srochno] == ["высокий"]
    only_srochno = store.list_tasks(tag="срочно")
    assert [t["text"] for t in only_srochno] == ["высокий"]


def test_duplicate_detection(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t1 = store.create_task(text="срочно   написать  ответ", source="voice")
    t2 = store.create_task(text="срочно написать ответ", source="web")
    assert t2["duplicate_of"] == t1["id"]
    assert len(list((tmp_path / "tasks").rglob("*.md"))) == 1


def test_next_task_id_increments(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    first = store.next_task_id()
    second = store.next_task_id()
    assert second != first


def test_update_task_and_merge_log(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    store.append_log(t["id"], "шаг 1")
    store.append_log(t["id"], "шаг 2")
    assert store.read_log(t["id"]) == "шаг 1\nшаг 2"
    store.merge_log(t["id"])
    assert store.read_log(t["id"]) == ""
    merged = store._task_path(t["id"]).read_text(encoding="utf-8")
    assert "шаг 1" in merged


def test_merge_log_stays_inside_journal_section(tmp_path, monkeypatch):
    """T488: архивный лог дописывается в секцию «## Журнал», а не в конец
    файла — иначе при «Уточнения» последней секцией трейс приклеивался к
    уточнению-результату и показывался в чате как часть заметки агента."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    store.append_note(t["id"], "уточнение владельца")
    store.append_log(t["id"], "🔧 Bash: curl -s http://127.0.0.1:8700/api/health")
    store.merge_log(t["id"])
    raw = store._task_path(t["id"]).read_text(encoding="utf-8")
    # лог — внутри секции «## Журнал»; трейс не прирос к уточнению
    assert raw.index("🔧 Bash:") > raw.index("## Журнал")
    notes = store._parse_notes(raw)
    assert len(notes) == 1 and "🔧" not in notes[0]


def test_parse_notes_stops_on_trace_tail(tmp_path, monkeypatch):
    """T488: служебные строки прогона в хвосте файла не станут продолжением
    уточнения (защита от уже склеенных старых файлов)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    store.append_note(t["id"], "отчёт агента: всё готово")
    p = store._task_path(t["id"])
    raw = p.read_text(encoding="utf-8")
    # симулируем старую багу merge_log: трейс приклеен в конец файла
    raw += "\n▶ Задачу взял агент «claude»\n📚 Авто-recall знаний: х\n🔧 Bash: curl -s http://x\n💭 думаю\n"
    p.write_text(raw, encoding="utf-8")
    meta, body = store._parse_frontmatter(raw)
    notes = store._parse_notes(body)
    assert len(notes) == 1
    assert "🔧" not in notes[0] and "▶" not in notes[0]
    assert "отчёт агента: всё готово" in notes[0]


def test_parse_notes_inline_marker_does_not_shadow_section(tmp_path, monkeypatch):
    """T502: инлайн-упоминание маркера в журнале («…после «## Уточнения»…»)
    не затеняет настоящую секцию — иначе хвост журнала становился
    «уточнением» и цикл возвращал решённую задачу в очередь."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    p = store._task_path(t["id"])
    raw = p.read_text(encoding="utf-8")
    raw = raw.replace(
        "## Журнал",
        "## Журнал\n- 2026-11-06T17:35: итог — журнальные строки пишутся "
        "в конец файла, после «## Уточнения» маркер инлайн не считается", 1)
    p.write_text(raw, encoding="utf-8")
    meta, body = store._parse_frontmatter(raw)
    assert store._parse_notes(body) == []


def test_create_task_blank_text(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    with pytest.raises(ValueError):
        store.create_task(text="   ")


def test_save_inbox_attachment(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    rel = store.save_inbox_attachment("отчёт 2026.txt", b"content")
    assert (tmp_path / "inbox" / rel).read_bytes() == b"content"
    dup = store.save_inbox_attachment("отчёт 2026.txt", b"other")
    assert dup != rel
    assert (tmp_path / "inbox" / dup).read_bytes() == b"other"


def test_inbox_file_path_safe(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    rel = store.save_inbox_attachment("отчёт.txt", b"x")
    p = store.inbox_file_path(rel)
    assert p.exists() and p.read_bytes() == b"x"
    # обход каталога запрещён
    try:
        store.inbox_file_path("../../secrets")
        assert False, "wrong path должен бросить ValueError"
    except ValueError:
        pass


def test_harvest_state_roundtrip(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.set_harvest_state({"last_run": "2026-10-16T08:00:00"})
    assert store.harvest_state()["last_run"] == "2026-10-16T08:00:00"


def test_append_note_adds_section_and_keeps_frontmatter(tmp_path, monkeypatch):
    """Уточнение/комментарий дописывается в задачу отдельной секцией
    «## Уточнения», не ломая frontmatter и исходный текст."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="сверстать блок")
    r = store.append_note(t["id"], "Сделай фон темнее")
    assert r["status"] == "open"
    body = store._task_path(t["id"]).read_text(encoding="utf-8")
    assert "## Уточнения" in body
    assert "Сделай фон темнее" in body
    # frontmatter не поехал
    r2 = store.read_task(t["id"])
    assert r2["status"] == "open"
    assert r2["text"] == "сверстать блок"


def test_append_note_multiple_accumulates(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    store.append_note(t["id"], "первое")
    store.append_note(t["id"], "второе уточнение")
    body = store._task_path(t["id"]).read_text(encoding="utf-8")
    assert body.count("## Уточнения") == 1  # секция одна
    assert "первое" in body and "второе уточнение" in body


def test_append_note_with_attachments_merges_into_task(tmp_path, monkeypatch):
    """Уточнение с вложениями: файлы попадают в attachments задачи и
    упоминаются в тексте уточнения (комментирование с файлами)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    r = store.append_note(t["id"], "посмотри файл",
                          attachments=["2026-10-17-a.png", "2026-10-17-b.pdf"])
    assert "2026-10-17-a.png" in r["attachments"]
    assert "2026-10-17-b.pdf" in r["attachments"]
    body = store._task_path(t["id"]).read_text(encoding="utf-8")
    assert "📎 2026-10-17-a.png, 2026-10-17-b.pdf" in body


def test_update_task_multiline_result_does_not_break_frontmatter(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    result = "Готово.\nПодробности: версия 2\nstatus: (ловушка)\n---\nхвост"
    store.update_task(t["id"], status="done", result=result)
    r = store.read_task(t["id"])
    # frontmatter не «поехал»: status и result сохранены корректно
    assert r["status"] == "done"
    assert r["result"] == result


# --- Типизированные задачи (навыки): skill.md + experience.md --------------

def _prep_skills(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    monkeypatch.setattr(config, "SKILLS", tmp_path / "skills")


def test_create_skill_task_sets_kind_and_creates_skill_files(tmp_path, monkeypatch):
    _prep_skills(tmp_path, monkeypatch)
    t = store.create_task(
        text="Дежурство OMS duty: читать чаты, реагировать, готовить ответ",
        kind="skill", skill="oms-duty")
    assert t["kind"] == "skill"
    assert t["skill"] == "oms-duty"
    skill_p = tmp_path / "skills" / "oms-duty" / "skill.md"
    exp_p = tmp_path / "skills" / "oms-duty" / "experience.md"
    assert skill_p.exists(), str(list((tmp_path / "skills").iterdir()) if (tmp_path / "skills").exists() else "no skills dir")
    assert exp_p.exists()
    txt = skill_p.read_text(encoding="utf-8")
    assert "## Что нужно сделать" in txt
    assert "OMS duty" in txt


def test_skill_without_explicit_name_derives_from_text(tmp_path, monkeypatch):
    _prep_skills(tmp_path, monkeypatch)
    t = store.create_task(text="Утренний разбор почты", kind="skill")
    assert t["kind"] == "skill"
    assert t["skill"]
    assert (tmp_path / "skills" / t["skill"]).exists()


def test_append_experience_accumulates_and_tracks_runs(tmp_path, monkeypatch):
    _prep_skills(tmp_path, monkeypatch)
    store.create_task(text="t1", kind="skill", skill="s1")
    store.append_experience("s1", "task-1", "Опыт: читать только pinned")
    store.append_experience("s1", "task-2", "НЕ СРАБОТАЛО: не ходить в общий чат")
    exp = (tmp_path / "skills" / "s1" / "experience.md").read_text(encoding="utf-8")
    assert "Опыт: читать только pinned" in exp
    assert "НЕ СРАБОТАЛО" in exp
    assert "task-1" in exp and "task-2" in exp
    skills = store.list_skills()
    s = next(x for x in skills if x["name"] == "s1")
    assert s["runs"] == 2
    assert s["last"] == "task-2"
    data = store.read_skill("s1")
    assert data["runs"] == 2
    assert data["last"] == "task-2"
    assert "Опыт: читать только pinned" in data["experience"]


def test_list_and_read_skills(tmp_path, monkeypatch):
    _prep_skills(tmp_path, monkeypatch)
    store.create_task(text="a", kind="skill", skill="skill-a")
    store.create_task(text="b", kind="skill", skill="skill-b")
    names = sorted(s["name"] for s in store.list_skills())
    assert names == ["skill-a", "skill-b"]
    data = store.read_skill("skill-a")
    assert data["name"] == "skill-a"
    assert "## Что нужно сделать" in data["skill"]
    assert store.read_skill("no-such") is None


def test_update_skill_human_schedule(tmp_path, monkeypatch):
    """T030: свободное расписание словами канонизируется в cron и считает
    schedule_next (это чинит 422 из-за «каждый день в 10:00»)."""
    from datetime import datetime, timezone
    _prep_skills(tmp_path, monkeypatch)
    # фиксируем время до локальных 10:00: тогда следующий запуск сегодня
    monkeypatch.setattr(store, "now_iso", lambda: "2026-10-18T06:59:00")
    store.create_task(text="Утренний разбор", kind="skill", skill="morning")
    s = store.update_skill("morning", run_mode="schedule",
                           schedule_text="каждый день в 10:00")
    assert s["schedule_text"] == "каждый день в 10:00"
    assert s["schedule"] == "0 10 * * *"
    assert s["schedule_next"]
    # каноническое расписание реально парсится планировщиком
    # human-cron означает локальное время; в Europe/Moscow 10:00 = 07:00 UTC
    nxt = store.due_skills(datetime(2026, 10, 18, 7, 0, tzinfo=timezone.utc))
    assert any(x["name"] == "morning" for x in nxt)


def test_update_skill_human_interval_and_invalid(tmp_path, monkeypatch):
    """Интервал словами -> секунды; неразборчивое расписание отклоняется."""
    _prep_skills(tmp_path, monkeypatch)
    store.create_task(text="Пульс", kind="skill", skill="pulse")
    s = store.update_skill("pulse", run_mode="schedule",
                           schedule_text="каждые 2 часа")
    assert s["schedule"] == "7200"
    with pytest.raises(ValueError):
        store.update_skill("pulse", schedule_text="опять двадцать пять")


def test_update_skill_text_no_duplicated_header(tmp_path, monkeypatch):
    """Если клиент прислал текст уже с заголовком — не дублируем его."""
    _prep_skills(tmp_path, monkeypatch)
    store.create_task(text="Дежурство", kind="skill", skill="duty")
    store.update_skill("duty", text="Дежурство: читать чаты")
    store.update_skill(
        "duty",
        text="## Что нужно сделать\n\nДежурство: читать чаты и реагировать",
    )
    body = (tmp_path / "skills" / "duty" / "skill.md").read_text(encoding="utf-8")
    assert body.count("## Что нужно сделать") == 1


def test_append_note_multiline_becomes_single_note(tmp_path, monkeypatch):
    """Уточнение с переносами строк — одно сообщение (владелец диктует
    многострочный текст, а не N отдельных уточнений)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    store.append_note(t["id"], "первая строка\nвторая строка\nтретья")
    task = store.read_task(t["id"])
    assert len(task["notes"]) == 1
    assert "первая строка" in task["notes"][0]
    assert "третья" in task["notes"][0]


def test_archive_restore_keeps_previous_status(tmp_path, monkeypatch):
    """«В архив» — задача скрыта; «Вернуть из архива» — восстанавливает
    прежний статус (done), а не кидает обратно в очередь как open."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача для архива")
    store.update_task(t["id"], status="done")
    store.update_task(t["id"], status="archived")
    assert store.read_task(t["id"])["status"] == "archived"
    store.update_task(t["id"], status="open")  # клик «↩ Вернуть из архива»
    assert store.read_task(t["id"])["status"] == "done"


def test_archive_open_task_restores_open(tmp_path, monkeypatch):
    """Открытая задача после возврата из архива снова открыта."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="открытая к архиву")
    store.update_task(t["id"], status="archived")
    store.update_task(t["id"], status="open")
    assert store.read_task(t["id"])["status"] == "open"


def test_atomic_write_leaves_no_tmp_and_keeps_content(tmp_path, monkeypatch):
    """Атомарная запись: tmp-файл заменяет целевой через os.replace —
    после записи не остаётся .tmp, а содержимое целостное (фикс 23.10)."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="атомарность записи")
    p = store._task_path(t["id"])
    assert p.exists() and not list(p.parent.glob("*.tmp"))
    store.update_task(t["id"], status="done", result="готово")
    meta, _ = store._parse_frontmatter(p.read_text(encoding="utf-8"))
    assert meta["status"] == "done" and meta["result"] == "готово"
    assert not list(p.parent.glob("*.tmp"))


def test_create_task_refuses_overwrite_existing_id(tmp_path, monkeypatch):
    """Коллизия id не перезаписывает существующую задачу: create_task падает
    с FileExistsError, прежняя задача цела. (T004 24.10: счётчик уходит от
    коллизий сканом максимума, поэтому коллизию имитируем напрямую.)"""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="первая задача")
    import pytest
    # имитируем сбой генерации id: он вернул уже занятый id
    monkeypatch.setattr(store, "next_task_id", lambda: t["id"])
    with pytest.raises(FileExistsError):
        store.create_task(text="задача с коллизией id")
    assert store.read_task(t["id"])["body"] == "первая задача"

def test_atomic_write_text_fsyncs_data_and_dir(tmp_path, monkeypatch):
    """Долговечность записи (T506, P1 родителя T498): atomic_write_text по
    умолчанию fsync-ит данные tmp-файла ДО replace и каталог ПОСЛЕ — после
    отключения питания на диске гарантированно новая версия файла."""
    _prep(tmp_path, monkeypatch)
    calls = []
    real_fsync = os.fsync

    def _spy(fd):
        calls.append(fd)
        return real_fsync(fd)

    monkeypatch.setattr(os, "fsync", _spy)
    p = tmp_path / "sub" / "state.json"
    store.atomic_write_text(p, "данные")
    assert p.read_text(encoding="utf-8") == "данные"
    assert not list(p.parent.glob("*.tmp"))
    # минимум два fsync: данные tmp-файла + каталог после replace
    assert len(calls) >= 2


def test_atomic_write_text_fsync_off(tmp_path, monkeypatch):
    """fsync=False — быстрый путь: содержимое целостно, os.fsync не зовётся."""
    _prep(tmp_path, monkeypatch)
    calls = []
    monkeypatch.setattr(os, "fsync", lambda fd: calls.append(fd))
    p = tmp_path / "fast.json"
    store.atomic_write_text(p, "быстро", fsync=False)
    assert p.read_text(encoding="utf-8") == "быстро"
    assert calls == []


def test_atomic_write_cleans_tmp_on_failure(tmp_path, monkeypatch):
    """Ошибка при замене не оставляет обрывок .tmp (T506): следующий вызов
    не должен найти чужой мусор и подменить им состояние задачи."""
    p = tmp_path / "state.json"

    def _fail_replace(src, dst):
        raise OSError(30, "replace failed")

    monkeypatch.setattr(os, "replace", _fail_replace)
    with pytest.raises(OSError):
        store.atomic_write_text(p, "данные")
    assert not p.exists()
    assert not list(p.parent.glob("*.tmp"))


def _fd_count() -> int:
    try:
        return len(os.listdir("/proc/self/fd"))
    except OSError:
        return len(os.listdir("/dev/fd"))


def test_leases_active_thousand_calls_no_fd_leak(tmp_path, monkeypatch):
    """Регрессия Errno 24 (T498/T506): leases.active() дёргается /api/health
    постоянно; 1000 вызовов подряд не должны наращивать число открытых
    файловых дескрипторов (утечка в health-цепочке валила /api/health и
    email-poll по лимиту дескрипторов)."""
    _prep(tmp_path, monkeypatch)
    config.LEASES.mkdir(parents=True, exist_ok=True)
    for i in range(5):
        ld = config.LEASES / ("2026-11-06-T9%02d" % i)
        ld.mkdir()
        (ld / "owner.json").write_text(
            json.dumps({"agent": "claude", "pid": 0,
                        "started": "2026-11-06T10:00:00",
                        "lease_until": "2099-01-01T00:00:00"}),
            encoding="utf-8")
    before = _fd_count()
    for _ in range(1000):
        assert len(leases.active()) == 5
    # допуск 2 — на транзиентные дескрипторы окружения; утечка дала бы +1000
    assert _fd_count() <= before + 2


def test_claim_writes_owner_json_atomically(tmp_path, monkeypatch):
    """owner.json аренды — горячий файл (claim/heartbeat/release): пишется
    через atomic_write_text — атомарная замена + fsync, без обрывка .tmp,
    который _read_owner прочитала бы как битый JSON (T506)."""
    _prep(tmp_path, monkeypatch)
    config.LEASES.mkdir(parents=True, exist_ok=True)
    t = store.create_task(text="задача под аренду")
    leases.claim(t["id"], "claude", lease_s=600)
    ld = config.LEASES / t["id"]
    owner = json.loads((ld / "owner.json").read_text(encoding="utf-8"))
    assert owner["agent"] == "claude"
    assert not list(ld.glob("*.tmp"))


def test_title_regeneration_on_text_change(tmp_path, monkeypatch):
    # ревью T909 F001: авто-title пересоздаётся при замене текста задачи,
    # своё название владельца (title_custom через PATCH) сохраняется
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="Старое описание задачи")
    tid = t["id"]
    assert t["title"] == "Старое описание задачи"
    store.set_task_text(tid, "Новое описание задачи")
    assert store.read_task(tid)["title"] == "Новое описание задачи"
    store.update_task(tid, title="Своё название")
    r = store.read_task(tid)
    assert r["title"] == "Своё название" and r["title_custom"] is True
    store.set_task_text(tid, "Ещё одно описание задачи")
    assert store.read_task(tid)["title"] == "Своё название"
    # пустой PATCH снимает название и флаг — автогенерация возвращается
    store.update_task(tid, title="")
    r = store.read_task(tid)
    assert "title" not in r and "title_custom" not in r
    store.set_task_text(tid, "Финальное описание задачи")
    assert store.read_task(tid)["title"] == "Финальное описание задачи"


def test_edit_note_replaces_text_keeps_position(tmp_path, monkeypatch):
    """T961: правка уточнения владельца — текст заменён, метка времени и место
    в хронологии сохранены, остальные заметки не тронуты, в конец дописано
    «(изменено …)»; пустой текст и чужой индекс запрещены."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача")
    store.append_note(t["id"], "первое уточнение")
    store.append_note(t["id"], "второе уточнение")
    old_first = store.read_task(t["id"])["notes"][0]
    old_ts = re.match(r"^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}):", old_first).group(1)
    r = store.edit_note(t["id"], 0, "первое уточнение, но точнее")
    notes = r["notes"]
    assert len(notes) == 2
    assert notes[0].startswith(old_ts + ": ")
    assert "первое уточнение, но точнее" in notes[0]
    assert "(изменено " in notes[0]
    assert "второе уточнение" in notes[1]
    # старый текст уходит из секции
    raw = store._task_path(t["id"]).read_text(encoding="utf-8")
    assert "первое уточнение\n" not in raw
    with pytest.raises(ValueError):
        store.edit_note(t["id"], 0, "   ")
    with pytest.raises(IndexError):
        store.edit_note(t["id"], 5, "x")


def test_frontmatter_hex_id_stays_string(tmp_path, monkeypatch):
    """Бага 18.11 (владелец: «перестали показываться списки задач»): hex-id
    из 12 символов (run_id в review_attempt_id) вида 21e491929223 совпадает
    с записью числа в Python — literal_eval даёт float inf, JSON-сериализация
    ответа /api/tasks падает (ValueError: Out of range float values), и весь
    список задач отдаёт 500. Значение-строка обязано читаться обратно
    строкой, если literal_eval не воспроизводит исходную запись."""
    _prep(tmp_path, monkeypatch)
    t = store.create_task(text="задача-ревью", tags=["review"])
    store.update_task(t["id"], review_of="2026-11-18-T1159",
                      review_attempt_id="21e491929223")
    meta, _ = store._parse_frontmatter(
        store._task_path(t["id"]).read_text(encoding="utf-8"))
    assert meta["review_attempt_id"] == "21e491929223"
    assert meta["review_of"] == "2026-11-18-T1159"
    # честные числа парсятся как раньше
    assert meta["rev"] == 2
    assert meta["tags"] == ["review"]


def test_catalog_and_schedule_do_not_read_histories(tmp_path, monkeypatch):
    _prep_skills(tmp_path, monkeypatch)
    store.create_task(text="sample", kind="skill", skill="example")
    monkeypatch.setattr(store, "read_skill", lambda *a: pytest.fail("read a full history"))
    store._invalidate_due_skills_cache()
    assert store.due_skills() == []
    item, = store.skill_catalog()
    assert item["name"] == "example"
    assert set(item) == {"name", "title", "enabled", "run_mode", "settings"}
    store._invalidate_due_skills_cache()
