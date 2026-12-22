"""Local release checks use a fake HTTP reader and never stop an actual server."""
import json
import subprocess
import sys
from pathlib import Path

import pytest

from scripts import update_assistant as update


@pytest.fixture
def release(tmp_path, monkeypatch):
    live, build = tmp_path / "web/dist", tmp_path / "build"
    for root in live, build:
        (root / "assets").mkdir(parents=True)
    (live / "index.html").write_text("old")
    (live / "assets/old.js").write_text("old tab")
    (build / "index.html").write_text('<meta name="assistant-build" content="rev"><script src="/assets/new.js"></script>')
    (build / "assets/new.js").write_text("new tab")
    monkeypatch.setattr(update, "DIST", live)
    monkeypatch.setattr(update, "RUNTIME", tmp_path / "runtime")
    monkeypatch.setattr(update, "web_revision", lambda root: "rev")
    return live, build


@pytest.mark.parametrize("failure", ["", "html", "js", "connection", "collision"])
def test_web_switch_preserves_open_tabs_and_old_index_on_error(release, monkeypatch, failure):
    live, build = release
    if failure == "collision":
        (live / "assets/new.js").write_text("different")

    def read(path):
        assert (live / "assets/new.js").is_file()
        if failure == "connection":
            raise OSError("connection lost")
        if path == "/":
            return b"stale" if failure == "html" else (live / "index.html").read_bytes()
        return b"stale" if failure == "js" else (live / path[1:]).read_bytes()

    monkeypatch.setattr(update, "read", read)
    if failure:
        with pytest.raises((OSError, RuntimeError)), update.service_lock():
            update.publish(build)
        assert (live / "index.html").read_text() == "old"
    else:
        with update.service_lock():
            update.publish(build)
        assert (live / "index.html").read_bytes() == (build / "index.html").read_bytes()
    assert (live / "assets/old.js").read_text() == "old tab"
    assert not (update.RUNTIME / "service.lock").exists()
    assert not list(live.parent.glob(".publish-*"))


def test_cannot_replace_another_builds_lock(release):
    with update.service_lock():
        owner = update.RUNTIME / "service.lock/owner"
        current = owner.read_bytes()
        with pytest.raises(FileExistsError), update.service_lock():
            pytest.fail("concurrent publisher")
        assert owner.read_bytes() == current


def test_publish_reuses_its_build_after_a_concurrent_idle_check(release, monkeypatch):
    live, build = release
    lock = update.RUNTIME / "service.lock"
    lock.mkdir(parents=True)
    owner = lock / "owner"
    owner.write_text("idle-check")
    builds = []

    def finish_check(delay):
        assert 0 < delay <= 0.2 and owner.read_text() == "idle-check" and len(builds) == 1
        owner.unlink()
        lock.rmdir()

    monkeypatch.setattr(update.time, "sleep", finish_check)
    monkeypatch.setattr(update, "read", lambda path: (live / ("index.html" if path == "/" else path[1:])).read_bytes())
    monkeypatch.setattr(update, "build_ui", lambda path: builds.append(path) or build)
    update.refresh_web()
    assert len(builds) == 1 and not lock.exists()
    assert (live / "index.html").read_bytes() == (build / "index.html").read_bytes()


def test_repeat_update_skips_current_web_build(release, monkeypatch):
    live, build = release
    monkeypatch.setattr(update, "read", lambda path: (live / ("index.html" if path == "/" else path[1:])).read_bytes())
    builds = []

    def build_once(path):
        assert not (update.RUNTIME / "service.lock").exists()
        builds.append(path)
        return build

    monkeypatch.setattr(update, "build_ui", build_once)
    update.refresh_web()
    update.refresh_web()
    assert len(builds) == 1 and not builds[0].parent.exists()
    assert not (update.RUNTIME / "service.lock").exists()


def test_update_refreshes_ui_edited_while_waiting_for_an_idle_server(release, monkeypatch):
    live, build = release
    monkeypatch.delenv("ATOMLOOM_DEV", raising=False)
    monkeypatch.setattr(sys, "argv", ["update_assistant.py", "--wait", "5"])
    monkeypatch.setattr(update, "read", lambda path: (live / ("index.html" if path == "/" else path[1:])).read_bytes())
    monkeypatch.setattr(update, "build_ui", lambda path: build)
    monkeypatch.setattr(update, "check_server", lambda: None)
    monkeypatch.setattr(update, "refresh_speech", lambda: None)
    restarts = []

    def wait_for_idle(wait):
        restarts.append(wait)
        assert 'content="rev"' in (live / "index.html").read_text()
        monkeypatch.setattr(update, "web_revision", lambda root: "edited")
        (build / "index.html").write_text('<meta content="edited"><script src="/assets/latest.js"></script>')
        (build / "assets/latest.js").write_text("after idle")

    monkeypatch.setattr(update, "refresh_server", wait_for_idle)
    update.main()
    assert restarts == [5]
    assert 'content="edited"' in (live / "index.html").read_text()
    assert (live / "assets/new.js").read_text() == "new tab"
    assert (live / "assets/latest.js").read_text() == "after idle"


@pytest.mark.parametrize("race", ["published", "edited"])
def test_web_compile_leaves_service_free_and_rechecks_before_publish(release, monkeypatch, race):
    live, build = release
    monkeypatch.setattr(update, "read", lambda path: (live / ("index.html" if path == "/" else path[1:])).read_bytes())

    def concurrent_change(path):
        with update.service_lock():
            if race == "published":
                update.publish(build)
            else:
                monkeypatch.setattr(update, "web_revision", lambda root: "newer")
        monkeypatch.setattr(update, "publish", lambda _: pytest.fail("attempt to publish an obsolete build"))
        return build

    monkeypatch.setattr(update, "build_ui", concurrent_change)
    if race == "edited":
        with pytest.raises(RuntimeError, match="изменились"):
            update.refresh_web()
        assert (live / "index.html").read_text() == "old"
        assert not (live / "assets/new.js").exists()
    else:
        update.refresh_web()
        assert (live / "index.html").read_bytes() == (build / "index.html").read_bytes()
    assert not (update.RUNTIME / "service.lock").exists()


@pytest.mark.parametrize("server_old,binary_old,source_old", [
    (False, False, False), (True, False, False), (False, True, False), (False, False, True),
])
def test_only_restart_outdated_processes(tmp_path, monkeypatch, server_old, binary_old, source_old):
    binary = tmp_path / "binary"
    binary.write_text("new")
    monkeypatch.setattr(update, "BINARY", binary)
    monkeypatch.setattr(update, "managed", lambda: True)
    info = {"state": "ready", "host_sha256": "old" if binary_old else update.digest(binary)}
    health = {"code": {"restart_needed": server_old}}
    monkeypatch.setattr(update, "read", lambda p: json.dumps(health if p == "/api/health" else info))
    commands = []

    def run(args, **kwargs):
        if args[-1] == "--check":
            return subprocess.CompletedProcess(args, int(source_old))
        commands.append((args, Path(kwargs["env"]["GOTMPDIR"])))
        return subprocess.CompletedProcess(args, 0)

    monkeypatch.setattr(subprocess, "run", run)
    update.refresh_server(42)
    if server_old or binary_old or source_old:
        assert len(commands) == 1
        assert commands[0][0] == ["bash", "scripts/restart-once.sh", "--wait", "42"]
        assert not commands[0][1].exists()
    else:
        assert not commands


@pytest.fixture
def speech(release, monkeypatch):
    """Use the real installer with a local uv stand-in. Never run curl or a real voice."""
    monkeypatch.delenv("ATOMLOOM_DEV", raising=False)
    root = update.RUNTIME.parent
    model = root / "models/speech/ru_RU-denis-medium.onnx"
    model.parent.mkdir(parents=True)
    model.write_bytes(b"model")
    Path(str(model) + ".json").write_text("{}")
    bin_dir = root / "bin"
    bin_dir.mkdir()
    uv = bin_dir / "uv"
    uv.write_text("""#!/bin/bash
set -eu
echo "$*" >> "$PROFILE/calls"
[[ -d "$PROFILE/runtime/service.lock" && "$UV_OFFLINE" == 1 && "$UV_PYTHON_DOWNLOADS" == never ]]
[[ "$1" == --no-config && "$2" == --offline && " $* " == *" --no-python-downloads "* ]]
target="$ASSISTANT_STATE_DIR/runtime/tts-venv"
[[ "$target" == "$PROFILE/runtime/.speech-repair-"* ]]
if [[ "$3" == venv ]]; then
    [[ " $* " == *" --relocatable "* ]]
    mkdir -p "$target/bin"
    touch "$target/pyvenv.cfg"
    exit
fi
[[ "$3" == pip && "$4" == install && " $* " == *" --no-build "* && "$*" == *piper-tts* ]]
if [[ -e "$PROFILE/no-piper" ]]; then exit 1; fi
if [[ "$*" == *edge-tts* ]]; then
    if [[ -e "$PROFILE/no-edge" ]]; then exit 1; fi
    touch "$target/bin/edge-tts"
    chmod +x "$target/bin/edge-tts"
fi
cat > "$target/bin/python" <<'END'
#!/bin/bash
set -eu
[[ "$1" == -IB && "$2" == -c && "$3" == *onnxruntime* && "$3" == *piper_tts* ]] || exit 4
if [[ -e "$PROFILE/broken" ]]; then exit 1; fi
if [[ -e "$PROFILE/broken-after-move" && "$0" == "$PROFILE/runtime/tts-venv/bin/python" ]]; then exit 1; fi
END
chmod +x "$target/bin/python"
""")
    curl = bin_dir / "curl"
    curl.write_text('#!/bin/bash\ntouch "$PROFILE/network"\nexit 2\n')
    for command in (uv, curl):
        command.chmod(0o755)
    monkeypatch.setenv("PATH", str(bin_dir) + ":/usr/bin:/bin")
    monkeypatch.setenv("PROFILE", str(root))
    monkeypatch.setenv("ASSISTANT_STATE_DIR", str(root))
    monkeypatch.setenv("ASSISTANT_NO_DOTENV", "1")
    monkeypatch.setattr(update, "refresh_web", lambda: None)
    monkeypatch.setattr(update, "refresh_server", lambda wait: None)
    monkeypatch.setattr(update, "check_web", lambda dist: None)
    monkeypatch.setattr(update, "check_server", lambda: None)
    yield root
    assert not (root / "network").exists()
    assert not (update.RUNTIME / "service.lock").exists()
    assert not list(update.RUNTIME.glob(".speech-repair-*"))
    assert model.read_bytes() == b"model"


def test_check_detects_missing_runtime_without_changing_profile(speech, monkeypatch):
    monkeypatch.setattr(sys, "argv", ["update_assistant.py", "--check"])
    with pytest.raises(RuntimeError, match="Piper"):
        update.main()
    monkeypatch.setattr(sys, "argv", ["update_assistant.py", "--web-only"])
    update.main()
    assert not update.RUNTIME.exists() and not (speech / "calls").exists()


def test_no_complete_model_pair_skips_runtime_check_and_install(speech):
    (speech / "models/speech/ru_RU-denis-medium.onnx.json").unlink()
    update.check_speech()
    update.refresh_speech()
    assert not update.RUNTIME.exists() and not (speech / "calls").exists()


@pytest.mark.parametrize("edge_cached", [True, False])
def test_normal_update_repairs_just_the_runtime_once(speech, monkeypatch, edge_cached):
    if not edge_cached:
        (speech / "no-edge").touch()
    monkeypatch.setattr(sys, "argv", ["update_assistant.py"])
    update.main()
    update.check_speech()
    calls = (speech / "calls").read_bytes()
    assert len(calls.splitlines()) == (2 if edge_cached else 3)
    assert (update.RUNTIME / "tts-venv/bin/edge-tts").is_file() == edge_cached
    update.main()
    assert (speech / "calls").read_bytes() == calls


@pytest.mark.parametrize("failure", ["no-piper", "no-edge", "broken", "broken-after-move"])
def test_offline_repair_failure_preserves_other_voices_and_release(speech, monkeypatch, capsys, failure):
    old = update.RUNTIME / "tts-venv/bin"
    old.mkdir(parents=True)
    (old.parent / "pyvenv.cfg").touch()
    (old / "edge-tts").write_text("existing voice")
    python = old / "python"
    python.write_text("#!/bin/bash\nexit 1\n")
    python.chmod(0o755)
    (speech / failure).touch()
    monkeypatch.setattr(sys, "argv", ["update_assistant.py"])
    update.main()
    assert "Не удалось восстановить Piper" in capsys.readouterr().err
    assert (speech / "calls").exists()
    assert (old / "edge-tts").read_text() == "existing voice"
    with pytest.raises(RuntimeError, match="Piper"):
        update.check_speech()


def test_speech_does_not_replace_an_unrelated_directory(speech):
    path = update.RUNTIME / "tts-venv"
    path.mkdir(parents=True)
    (path / "keep").write_text("untouched")
    with pytest.raises(RuntimeError, match="путь"):
        update.refresh_speech()
    assert (path / "keep").read_text() == "untouched"
    assert not (speech / "calls").exists()


def test_library_only_update_never_restarts_the_server(tmp_path, monkeypatch):
    binary = tmp_path / "host"
    binary.write_text("new")
    monkeypatch.setattr(update, "managed", lambda: True)
    monkeypatch.setattr(update, "BINARY", binary)
    sha = update.digest(binary)
    responses = iter(["old", sha])

    def read(path):
        if path == "/api/health":
            return json.dumps({"code": {"restart_needed": False}})
        return json.dumps({"state": "ready", "host_reload": True, "host_sha256": next(responses)})

    calls = []
    def run(args, **kwargs):
        calls.append(args)
        if args[-1] == "--if-changed":
            assert Path(kwargs["env"]["GOTMPDIR"]).is_dir()
        return subprocess.CompletedProcess(args, 0)

    monkeypatch.setattr(update, "read", read)
    monkeypatch.setattr(subprocess, "run", run)
    update.refresh_server(5)
    assert calls == [["bash", "scripts/build-atomloom.sh", flag] for flag in ("--if-changed", "--check")]
