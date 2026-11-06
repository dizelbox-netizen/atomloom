import pytest
from server import config, store


def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "INBOX", tmp_path / "inbox")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.INBOX, config.RUNTIME):
        d.mkdir(parents=True)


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


def test_list_sorted_by_priority_and_filters(tmp_path, monkeypatch):
    _prep(tmp_path, monkeypatch)
    store.create_task(text="низкий", priority=1)
    store.create_task(text="высокий", priority=5, tags=["срочно"])
    store.create_task(text="средний", priority=3)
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
