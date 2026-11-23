"""«Распараллелить» (T479): промт -> план -> флоу этапов -> задачи.

Советник строит граф этапов (последовательные/параллельные блоки через deps);
невалидный ответ LLM и недоступность советника — фолбэк на текстовое
разбиение plan.decompose_text; короткий текст без LLM — задача возвращается
в очередь одиночной."""

import json

import pytest
from fastapi.testclient import TestClient

from server import config, flow, store


@pytest.fixture()
def _prep(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "TASKS", tmp_path / "tasks")
    monkeypatch.setattr(config, "META", tmp_path / "meta")
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    for d in (config.TASKS, config.META, config.RUNTIME):
        d.mkdir(parents=True)
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "_role_idx", {})
    from server import main
    return main


def _llm_json(payload: dict):
    class R:
        text = json.dumps(payload, ensure_ascii=False)
    def fake(model, messages, **kw):
        return R()
    return fake


GOOD_NODES = [
    {"name": "сбор-данных", "text": "Собрать данные A и вернуть списком",
     "deps": []},
    {"name": "сбор-данных-2", "text": "Собрать данные B и вернуть списком",
     "deps": []},
    {"name": "сводка", "text": "Объединить списки A и B в таблицу",
     "deps": ["сбор-данных", "сбор-данных-2"]},
]


# --- analyze_prompt -----------------------------------------------------------

def test_analyze_prompt_valid_flow(_prep, monkeypatch):
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(
        exec=[], adviser=[dict(provider="ollama", model="q3")]))
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"summary": "два сбора и сводка",
                                   "nodes": GOOD_NODES}))
    defn = flow.analyze_prompt("большой запрос")
    assert defn is not None
    # T618: playbook — штурм/стратегия в начале, QA в конце
    names = [n["name"] for n in defn["nodes"]]
    assert names[:2] == [flow.STORM_STAGE, flow.VERIFY_STAGE]
    assert names[-1] == flow.QA_STAGE
    assert names[2:5] == ["сбор-данных", "сбор-данных-2", "сводка"]
    # параллельные блоки: рабочие этапы зависят от стратегии, сводка —
    # после обоих сборов
    assert defn["nodes"][2]["deps"] == [flow.VERIFY_STAGE]
    assert set(defn["nodes"][4]["deps"]) == {"сбор-данных", "сбор-данных-2",
                                             flow.VERIFY_STAGE}
    assert defn["nodes"][5]["deps"] == names[2:5]
    # LLM не создаёт служебные типы этапов
    assert all(n.get("type") == "agent" for n in defn["nodes"])
    # мера 5: «Готово, когда» есть в каждом этапе
    assert all("Готово, когда" in n["text"] for n in defn["nodes"])


def test_analyze_prompt_rejects_cycle(_prep, monkeypatch):
    nodes = [
        {"name": "a", "text": "A", "deps": ["b"]},
        {"name": "b", "text": "B", "deps": ["a"]},
    ]
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"summary": "цикл", "nodes": nodes}))
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_rejects_bad_deps(_prep, monkeypatch):
    nodes = [
        {"name": "a", "text": "A", "deps": ["несуществующий"]},
        {"name": "b", "text": "B", "deps": []},
    ]
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"nodes": nodes}))
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_rejects_too_few(_prep, monkeypatch):
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"nodes": [{"name": "a", "text": "A",
                                              "deps": []}]}))
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_llm_down_returns_none(_prep, monkeypatch):
    def boom(model, messages, **kw):
        raise ValueError("нет доступных LLM")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    assert flow.analyze_prompt("запрос") is None


def test_analyze_prompt_garbage_answer(_prep, monkeypatch):
    class R:
        text = "не JSON вообще"
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        lambda m, ms, **kw: R())
    assert flow.analyze_prompt("запрос") is None


# --- parallelize_task ----------------------------------------------------------

def test_parallelize_creates_stages_and_plan(_prep, monkeypatch):
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(
        exec=[], adviser=[dict(provider="ollama", model="q3")]))
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        _llm_json({"summary": "план", "nodes": GOOD_NODES}))
    t = store.create_task(text="большой запрос", allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    # T618: 3 рабочих + 3 playbook-этапа (штурм, стратегия, QA)
    assert out["ok"] is True and len(out["stages"]) == 6
    parent = store.read_task(t["id"])
    assert len(parent["children"]) == 6
    assert "workflow" in parent["tags"] and "parent" in parent["tags"]
    # T618 (мера 4): бета-гейт установлен
    assert parent.get("beta_gate") is True
    # план записан: этапы видны владельцу в UI над историей
    assert parent["plan"], "план флоу должен быть записан"
    assert any("сводка" in str(i.get("text")) for i in parent["plan"])
    # родитель открыт (у него дети — очередь его не выдаёт)
    assert parent["status"] == "open" and not parent["assignee"]
    # этапы — задачи с deps; очередь не выдаёт зависимый этап раньше срока
    # (stages[0]=штурм, [1]=стратегия, [2..4]=рабочие, [5]=QA)
    stage2 = store.read_task(out["stages"][2])
    assert stage2["stage_deps"] == [flow.VERIFY_STAGE]
    qa = store.read_task(out["stages"][5])
    assert qa["stage_deps"] == ["сбор-данных", "сбор-данных-2", "сводка"]
    from server import queue_service
    open_ids = {x["id"] for x in queue_service.open_tasks()}
    assert out["stages"][0] in open_ids        # штурм — стартует сразу
    assert out["stages"][1] not in open_ids    # стратегия ждёт штурм
    assert out["stages"][2] not in open_ids    # рабочие ждут стратегию
    assert out["stages"][5] not in open_ids    # QA ждёт рабочих этапов


def test_parallelize_no_paragraph_split_without_llm(_prep, monkeypatch):
    # T496/T499: большой документ без перечислений не нарезается на фейковые
    # подзадачи; без советников планирование уходит живому агенту —
    # создаётся подзадача-планирование, а не механические этапы.
    def boom(model, messages, **kw):
        raise ValueError("нет LLM")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    text = "\n\n".join("Раздел %d: " % i + "текст " * 40 for i in range(30))
    t = store.create_task(text=text, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    assert out["ok"] is True and out.get("planning")
    parent = store.read_task(t["id"])
    assert parent["children"] == [out["planning"]]
    assert parent["status"] == "open" and not parent["assignee"]
    kid = store.read_task(out["planning"])
    assert "planning" in kid["tags"] and kid["parent"] == t["id"]
    # в тексте подзадачи — адрес родителя и способ создания этапов
    assert t["id"] in kid["text"] and "/stages" in kid["text"]
    log = (config.RUNTIME / (t["id"] + ".log")).read_text(encoding="utf-8")
    assert "план составит ИИ-агент" in log


def test_parallelize_short_text_spawns_planner(_prep, monkeypatch):
    # T499: без советников решение «разбивать ли короткий текст» принимает
    # живой агент, а не лимиты сплиттеров — создаётся подзадача-планирование.
    def boom(model, messages, **kw):
        raise ValueError("нет LLM")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    t = store.create_task(text="короткий запрос", allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    assert out["ok"] is True and out.get("planning")
    parent = store.read_task(t["id"])
    assert parent["children"] == [out["planning"]]
    # родитель снова в очереди статусов: у него дети, очередь его не выдаёт
    assert parent["status"] == "open" and not parent["assignee"]


# --- API: галка «Распараллелить» ------------------------------------------------

def test_api_parallelize_flag_plans_in_background(_prep, monkeypatch):
    calls = []
    monkeypatch.setattr(flow, "run_in_background",
                        lambda tid: calls.append(tid))
    import server.main as main
    with TestClient(main.app) as c:
        r = c.post("/api/tasks", json={"text": "большая задача",
                                       "parallelize": True})
        assert r.status_code == 200
        tid = r.json()["id"]
        assert calls == [tid]
        # родитель синхронно изъят из очереди до окончания планирования
        t = store.read_task(tid)
        assert t["status"] == "in_progress"
        assert t["assignee"] == flow.PLANNER


def test_api_no_parallelize_by_default(_prep, monkeypatch):
    calls = []
    monkeypatch.setattr(flow, "run_in_background", lambda tid: calls.append(tid))
    import server.main as main
    with TestClient(main.app) as c:
        r = c.post("/api/tasks", json={"text": "обычная задача"})
        assert r.status_code == 200
        assert calls == []
        assert r.json()["status"] == "open"


def test_api_parallelize_skips_scheduled(_prep, monkeypatch):
    calls = []
    monkeypatch.setattr(flow, "run_in_background", lambda tid: calls.append(tid))
    import server.main as main
    with TestClient(main.app) as c:
        r = c.post("/api/tasks", json={"text": "по расписанию",
                                       "schedule": "0 10 * * *",
                                       "parallelize": True})
        assert r.status_code == 200
        assert calls == []
        assert r.json()["status"] == "scheduled"

# --- фолбэк без LLM: явное перечисление/список (уточнение T479, кейс T480) ----

T480_TEXT = ("Нужно составить почасовую погоду в табличном виде на завтра "
             "в городах: Москва, Киров, Адлер. Составить общую "
             "сравнительную таблицу.")


def test_fallback_enumeration_builds_flow():
    """Текст T480: этапы-города параллельно + итог-таблица со deps."""
    defn = flow._split_enumeration(T480_TEXT)
    assert defn is not None
    names = [n["name"] for n in defn["nodes"]]
    assert names[:3] == ["Москва", "Киров", "Адлер"]
    # города — параллельные этапы
    assert all(n["deps"] == [] for n in defn["nodes"][:3])
    # каждый этап самодостаточен
    assert "в городах: Москва" in defn["nodes"][0]["text"]
    assert "Т480" not in defn["nodes"][0]["text"]
    # предложение-обобщение не попало в этапы-элементы
    assert all("сравнительную" not in n["text"] for n in defn["nodes"][:3])
    # итоговый этап зависит от всех
    tail = defn["nodes"][3]
    assert tail["name"] == "итог-обобщение"
    assert set(tail["deps"]) == set(names[:3])


def test_fallback_bullets_build_flow():
    text = ("Проверить сервисы:\n- gitlab api\n- confluence поиск\n"
            "- jira задачи\nСвести общий статус в таблицу.")
    defn = flow._split_bullets(text)
    assert defn is not None
    names = [n["name"] for n in defn["nodes"]]
    assert names[:3] == ["gitlab-api", "confluence-поиск", "jira-задачи"]
    assert defn["nodes"][3]["deps"] == names[:3]


def test_fallback_bullets_up_to_max_one_stage_per_item():
    """T508 (уточнение владельца): большое ТЗ из ~12 пунктов — этап на
    КАЖДЫЙ пункт (потолок поднят до 16), без группировки."""
    items = ["переработать модуль %02d: обновить код и тесты" % i
             for i in range(12)]
    text = "Реструктуризация системы:\n" + "\n".join("- " + i for i in items)
    defn = flow._split_bullets(text)
    assert defn is not None
    agent_nodes = [n for n in defn["nodes"] if n["name"] != "итог-обобщение"]
    assert len(agent_nodes) == 12  # по этапу на пункт, не «X и ещё N»
    assert all("и ещё" not in n["name"] for n in agent_nodes)


def test_fallback_no_false_positive():
    # «например:» — не перечисление; короткий текст без списков — не режется
    assert flow._split_enumeration(
        "Сделай отчёт, например: красиво и быстро") is None
    assert flow._split_enumeration("Проверить в городах: Одинцово.") is None
    assert flow._fallback_flow({"text": "просто короткий текст"}) is None
    assert flow._fallback_flow({"text": T480_TEXT}) is not None


def test_fallback_bullets_many_items_grouped():
    """T499: список из >MAX_STAGES пунктов не валит фолбэк —
    соседние пункты группируются в этапы (не больше MAX_STAGES)."""
    items = ["пункт %02d: сделать проверку подсистемы" % i for i in range(20)]
    text = "Задача со множеством шагов:\n" + "\n".join("- " + i for i in items)
    defn = flow._split_bullets(text)
    assert defn is not None
    agent_nodes = [n for n in defn["nodes"] if n["name"] != "итог-обобщение"]
    assert flow.MIN_STAGES <= len(agent_nodes) <= flow.MAX_STAGES
    # все 20 пунктов сохранены в текстах этапов, порядок соблюдён
    joined = "\n".join(n["text"] for n in agent_nodes)
    for it in items:
        assert it in joined
    # первый пункт — в первом этапе, последний — в последнем
    assert items[0] in agent_nodes[0]["text"]
    assert items[-1] in agent_nodes[-1]["text"]
    # имена этапов уникальны (validate_workflow отклоняет повторы)
    names = [n["name"] for n in defn["nodes"]]
    assert len(names) == len(set(names))


def test_fallback_headings_build_flow():
    """T498: структурированный документ с markdown-заголовками —
    этап на секцию (или группу секций)."""
    secs = ["## Раздел %d\n%s" % (i, "содержание раздела %d. " % i * 15)
            for i in range(1, 7)]
    text = "Вводная часть.\n\n" + "\n\n".join(secs)
    defn = flow._split_headings(text)
    assert defn is not None
    names = [n["name"] for n in defn["nodes"]]
    assert len(names) == 6
    assert "Раздел-1" in names
    # каждая секция самодостаточна: заголовок + её тело
    assert "содержание раздела 3" in defn["nodes"][2]["text"]


def test_fallback_headings_grouped_when_many():
    """Секций >MAX_STAGES — группировка; шумовой разметки >_HEAD_MAX_SECTIONS — отказ."""
    secs = ["## Раздел %d\nтело %d" % (i, i) for i in range(1, 21)]
    defn = flow._split_headings("Вводная.\n" + "\n".join(secs))
    assert defn is not None
    assert flow.MIN_STAGES <= len(defn["nodes"]) <= flow.MAX_STAGES
    # слишком много секций — не документ, а шумовая разметка
    many = "\n".join("## Секция %d" % i for i in range(250))
    assert flow._split_headings(many) is None


def test_fallback_prefers_headings_for_scattered_lists():
    """T498: списки рассыпаны по секциям документа — заголовки дают
    осмысленные этапы, а не «все 338 пунктов подряд»."""
    secs = []
    for i in range(6):
        body = "\n".join("- пункт %d.%d про подсистему" % (i, j)
                         for j in range(5))
        secs.append("### Раздел %d\nтекст раздела %d.\n\n%s" % (i, i, body))
    text = "Большой документ:\n\n" + "\n\n".join(secs)
    assert flow._scattered_bullets(text) is True
    defn = flow._fallback_flow(dict(text=text))
    assert defn is not None
    # разбиение по заголовкам (6 секций -> 6 этапов), а не по пунктам
    assert defn["summary"].startswith("Разбивка по 6 секциям")


HEADINGS_TEXT = ("Улучшить систему по плану:\n\n" + "\n\n".join(
    "### Шаг %d\n%s" % (i, "описание шага %d. " % i * 10)
    for i in range(1, 6)))


def test_parallelize_headings_go_to_agent_without_adviser(_prep, monkeypatch):
    """T499: без советников механическая нарезка по заголовкам заменена
    подзадачей-планированием: осмысленные этапы из секций документа
    составляет живой агент, а не сплиттер."""
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        lambda *a, **kw: (_ for _ in ()).throw(
                            RuntimeError("adviser down")))
    t = store.create_task(text=HEADINGS_TEXT, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    res = flow.parallelize_task(t["id"])
    assert res["ok"] is True and res.get("planning")
    parent = store.read_task(t["id"])
    assert parent["children"] == [res["planning"]]


def test_parallelize_uses_headings_flow_when_adviser_down(_prep, monkeypatch):
    """Советник НАСТРОЕН, но недоступен: фолбэк по заголовкам остаётся
    (механическое разбиение лучше простоя)."""
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(
        exec=[], adviser=[dict(provider="ollama", model="q3")]))
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        lambda *a, **kw: (_ for _ in ()).throw(
                            RuntimeError("adviser down")))
    t = store.create_task(text=HEADINGS_TEXT, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    res = flow.parallelize_task(t["id"])
    assert res["ok"] is True
    parent = store.read_task(t["id"])
    # T618: 5 секций + 3 playbook-этапа
    assert len(parent.get("children") or []) == 8


def test_parallelize_uses_enumeration_flow_without_llm(_prep, monkeypatch):
    """Без советника текст с перечислением превращается в флоу с deps."""
    monkeypatch.setattr(flow.llm, "chat_with_fallback",
                        lambda *a, **kw: (_ for _ in ()).throw(
                            RuntimeError("adviser down")))
    t = store.create_task(text=T480_TEXT, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    res = flow.parallelize_task(t["id"])
    assert res["ok"] is True
    parent = store.read_task(t["id"])
    # T618: 3 города + итог + 3 playbook-этапа
    assert len(parent.get("children") or []) == 7
    assert parent["status"] == "open"
    # этапы-города выданы очереди, итоговый ждёт deps (workflow-механика)
    assert parent["plan"] and any("итог-обобщение" in str(i)
                                  for i in parent["plan"])


def test_parallelize_spawns_planner_when_no_adviser(_prep, monkeypatch):
    # T496/T499 (уточнение владельца): доступных советников в настройках нет
    # ни одного — LLM не вызываем вовсе, план и флоу составляет сам
    # ИИ-агент: создаётся подзадача-планирование (тег planning).
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(exec=[], adviser=[]))

    def boom(model, messages, **kw):
        raise AssertionError("LLM не должен вызываться без советников")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    text = "\n\n".join("Раздел %d: " % i + "текст " * 40 for i in range(30))
    t = store.create_task(text=text, allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    assert out["ok"] is True and out.get("planning")
    parent = store.read_task(t["id"])
    assert parent["children"] == [out["planning"]]
    assert parent["status"] == "open" and not parent["assignee"]
    kid = store.read_task(out["planning"])
    assert "planning" in kid["tags"]
    log = (config.RUNTIME / (t["id"] + ".log")).read_text(encoding="utf-8")
    assert "план составит ИИ-агент" in log


def test_parallelize_skips_llm_when_adviser_disabled(_prep, monkeypatch):
    # T499/T496: провайдер настроен, но выключен владельцем (llm.disabled) —
    # это тоже «ни одного доступного советника», LLM не дёргаем.
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(
        exec=[], adviser=[dict(provider="ollama", model="q3")]))
    monkeypatch.setattr(config, "LLM_DISABLED", set(["ollama"]))

    def boom(model, messages, **kw):
        raise AssertionError("LLM не должен вызываться при выключенном советнике")
    monkeypatch.setattr(flow.llm, "chat_with_fallback", boom)
    t = store.create_task(text="большой запрос без списков " * 50,
                          allow_duplicate=True)
    flow.begin_parallelize(t["id"])
    out = flow.parallelize_task(t["id"])
    # T499: выключенный советник = «ни одного советника» — планирование
    # уходит живому агенту
    assert out["ok"] is True and out.get("planning")
    parent = store.read_task(t["id"])
    assert parent["children"] == [out["planning"]]
    assert parent["status"] == "open"

# --- assistant-001 (12.11): длинная постановка по разделам -------------------

def test_analyze_prompt_long_text_sent_in_sections(_prep, monkeypatch):
    """assistant-001: длинная постановка идёт разделами [раздел i/N] —
    хвост с требованиями не теряется, один раздел не длиннее потолка."""
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(
        exec=[], adviser=[dict(provider="ollama", model="q3")]))
    seen = dict()

    class R:
        text = json.dumps(dict(summary="план", nodes=GOOD_NODES),
                          ensure_ascii=False)

    def fake(model, messages, **kw):
        seen["msgs"] = messages
        return R()

    monkeypatch.setattr(flow.llm, "chat_with_fallback", fake)
    units = ["Раздел %d: %s" % (i, "требование " * 650) for i in range(4)]
    tail = "ХВОСТ: не изменять исходники, не коммитить и не пушить"
    text = "\n\n".join(units) + "\n\n" + tail
    assert len(text) > 2 * flow.PROMPT_CHUNK
    assert flow.analyze_prompt(text) is not None
    users = [m for m in seen["msgs"] if m["role"] == "user"]
    assert len(users) >= 2
    joined = "\n".join(m["content"] for m in users)
    assert tail in joined  # хвост постановки не потерян
    assert all(len(m["content"]) <= flow.PROMPT_CHUNK for m in users)
    assert "раздел 1/" in users[0]["content"]
    assert seen["msgs"][0]["role"] == "system"


def test_analyze_prompt_short_text_single_message(_prep, monkeypatch):
    """Короткая постановка — одно сообщение без пометки раздела."""
    monkeypatch.setattr(config, "_ROLE_SET", dict(exec=True, adviser=True))
    monkeypatch.setattr(config, "LLM_DISABLED", set())
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", dict(
        exec=[], adviser=[dict(provider="ollama", model="q3")]))
    seen = dict()

    class R:
        text = json.dumps(dict(summary="план", nodes=GOOD_NODES),
                          ensure_ascii=False)

    def fake(model, messages, **kw):
        seen["msgs"] = messages
        return R()

    monkeypatch.setattr(flow.llm, "chat_with_fallback", fake)
    assert flow.analyze_prompt("разбей вот этот запрос") is not None
    users = [m for m in seen["msgs"] if m["role"] == "user"]
    assert len(users) == 1
    assert users[0]["content"] == "разбей вот этот запрос"

