from server import config


def test_ensure_layout_creates_state_dirs(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "ROOT", tmp_path)
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    monkeypatch.setattr(config, "TASKS", tmp_path / "state" / "tasks")
    config.STATE_DIRS = [config.STATE, config.TASKS]
    config.ensure_layout()
    assert (tmp_path / "state" / "tasks").is_dir()


def test_ensure_layout_idempotent(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "STATE", tmp_path / "state")
    config.STATE_DIRS = [config.STATE]
    config.ensure_layout()
    config.ensure_layout()  # не должно падать
    assert (tmp_path / "state").is_dir()


import os


def test_load_dotenv_reads_env_file(monkeypatch, tmp_path):
    import server.config as mod
    env_path = tmp_path / ".env"
    env_path.write_text("LLM_EXEC_PROVIDER=ollama\n# коммент\nLLM_MAX_STEPS=5\n")
    monkeypatch.setattr(mod, "ROOT", tmp_path)
    mod._load_dotenv()
    assert os.environ.get("LLM_EXEC_PROVIDER") == "ollama"
    assert os.environ.get("LLM_MAX_STEPS") == "5"


def test_load_dotenv_does_not_override_existing_env(monkeypatch, tmp_path):
    import server.config as mod
    monkeypatch.setenv("LLM_EXEC_PROVIDER", "anthropic")
    env_path = tmp_path / ".env"
    env_path.write_text("LLM_EXEC_PROVIDER=ollama\n")
    monkeypatch.setattr(mod, "ROOT", tmp_path)
    mod._load_dotenv()
    assert os.environ.get("LLM_EXEC_PROVIDER") == "anthropic"


def test_apply_settings_overrides_config(monkeypatch):
    from server import config as cfg
    old = {k: getattr(cfg, k) for k in (
        "LLM_GROQ_BASE_URL", "LLM_GROQ_API_KEY", "LLM_EXEC_PROVIDER",
        "LLM_EXEC_MODEL", "LLM_ADVISER_PROVIDER", "LLM_ADVISER_MODEL",
        "BRIDGE_EXEC_ENABLED",
        "BRIDGE_EXEC_MAX_TIMEOUT_S", "BRIDGE_EXEC_MAX_BYTES")}
    try:
        cfg.apply_settings({
            "llm": {"groq": {"base_url": "http://x/v1", "api_key": "k1",
                             "model": "m1"}},
            "roles": {"exec": {"provider": "groq", "model": "m1"},
                      "adviser": {"provider": "ollama", "model": "q3"}},
            "exec": {"enabled": False, "max_timeout_s": 30, "max_bytes": 123},
        })
        assert cfg.LLM_GROQ_BASE_URL == "http://x/v1"
        assert cfg.LLM_GROQ_API_KEY == "k1"
        assert cfg.LLM_EXEC_PROVIDER == "groq"
        assert cfg.LLM_EXEC_MODEL == "m1"
        assert cfg.LLM_ADVISER_MODEL == "q3"
        assert cfg.BRIDGE_EXEC_ENABLED is False
        assert cfg.BRIDGE_EXEC_MAX_TIMEOUT_S == 30
    finally:
        for k, v in old.items():
            setattr(cfg, k, v)


def test_load_settings_skips_broken_file(tmp_path, monkeypatch):
    from server import config as cfg
    p = tmp_path / "settings.json"
    monkeypatch.setattr(cfg, "SETTINGS_JSON", p)
    monkeypatch.setattr(cfg, "LLM_OPENAI_API_KEY", "")
    p.write_text("{ не json", encoding="utf-8")
    cfg._load_settings()  # переприменяет из битого файла — молча пропускает
    assert cfg.LLM_OPENAI_API_KEY == ""


# --- Роли: списки пар {provider, model} для множественного выбора -------------

def test_llm_roles_falls_back_to_single_executor(monkeypatch):
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {"exec": [], "adviser": []})
    monkeypatch.setattr(config, "LLM_EXEC_PROVIDER", "anthropic")
    monkeypatch.setattr(config, "LLM_EXEC_MODEL", "m1")
    roles = config.llm_roles("exec")
    assert roles == [{"provider": "anthropic", "model": "m1"}]


def test_llm_roles_returns_configured_list(monkeypatch):
    monkeypatch.setattr(config, "LLM_ADVISER_PROVIDER", "ollama")
    monkeypatch.setattr(config, "_ROLE_SET", {"exec": True, "adviser": False})
    monkeypatch.setattr(config, "_ROLE_PROVIDERS", {
        "exec": [{"provider": "anthropic", "model": "m1"},
                 {"provider": "groq", "model": "m2"}],
        "adviser": []})
    roles = config.llm_roles("exec")
    assert roles[1] == {"provider": "groq", "model": "m2"}
    assert len(roles) == 2
    # глобальные конфиги не «утекают» в список — список — источник правды
    assert config.llm_roles("adviser")  # fallback на одиночную роль советника


def test_set_llm_roles_stores_copy():
    config.set_llm_roles("adviser", [{"provider": "ollama", "model": "q3"},
                                     {"provider": "openai", "model": "gpt-x"}])
    try:
        roles = config.llm_roles("adviser")
        assert roles == [{"provider": "ollama", "model": "q3"},
                         {"provider": "openai", "model": "gpt-x"}]
    finally:
        config._ROLE_PROVIDERS["adviser"] = []


def test_set_llm_roles_empty_list_is_explicit_configuration():
    """Пустой список ролей — это явная настройка «движок не исполняет», а НЕ
    «не задано». После очистки llm_roles должен вернуть пустой список, а не
    fallback на env-дефолт anthropic."""
    config.set_llm_roles("exec", [])
    try:
        assert config.llm_roles("exec") == []
    finally:
        config.set_llm_roles("exec", [
            {"provider": "anthropic", "model": "claude-sonnet-5-5"}])


def test_next_llm_role_round_robins_and_skips_broken():
    config.set_llm_roles("exec", [
        {"provider": "a", "model": "m1"},
        {"provider": "b", "model": "m2"},
        {"provider": "c", "model": "m3"},
    ])
    try:
        config._role_idx = {}
        picks = [config.next_llm_role("exec")["provider"] for _ in range(6)]
        assert picks == ["a", "b", "c", "a", "b", "c"]  # round-robin
        # avoid: падающий провайдер не выбирается, пока жив другой
        pick = config.next_llm_role("exec", avoid="a/m1")
        assert pick["provider"] == "b"
    finally:
        config._role_idx = {}


def test_apply_settings_roles_providers_list(monkeypatch):
    from server import config as cfg
    try:
        cfg.apply_settings({
            "roles": {"exec": {"providers": [
                {"provider": "anthropic", "model": "m1"},
                {"provider": "groq", "model": "m2"}]},
                "adviser": {"provider": "ollama", "model": "q3"}},
        })
        assert len(cfg.llm_roles("exec")) == 2
        assert cfg.llm_roles("exec")[1]["provider"] == "groq"
        # одиночная роль советника по-прежнему работает
        assert cfg.llm_roles("adviser") == [{"provider": "ollama", "model": "q3"}]
    finally:
        cfg._ROLE_PROVIDERS = {"exec": [], "adviser": []}
