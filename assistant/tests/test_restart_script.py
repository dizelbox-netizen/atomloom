import os
import shutil
import subprocess
from pathlib import Path

import pytest


@pytest.fixture()
def restart(tmp_path):
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    for name in ("fix-net.sh", "server-process.sh", "stop.sh"):
        shutil.copy2(Path(__file__).parents[1] / "scripts" / name, scripts / name)
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    trace = tmp_path / "trace"

    def executable(path, source):
        path.write_text("#!/bin/bash\n" + source + "\n", encoding="utf-8")
        path.chmod(0o755)

    executable(bin_dir / "launchctl", '''
echo "launchctl $*" >> "$RESTART_TEST_TRACE"
if [ "$1" = print ]; then [ "$RESTART_TEST_LAUNCHD" = 1 ]; exit $?; fi
if [ "$1" = kickstart ]; then exit "$RESTART_TEST_KICKSTART_EXIT"; fi
exit 1
''')
    executable(bin_dir / "lsof", 'echo "lsof $*" >> "$RESTART_TEST_TRACE"')
    executable(bin_dir / "curl", '''
echo "curl $*" >> "$RESTART_TEST_TRACE"
if [ "$RESTART_TEST_HEALTH" = 1 ]; then echo '{"ok":true}'; else exit 22; fi
''')
    executable(bin_dir / "sleep", "exit 0")
    executable(scripts / "start.sh", 'echo start.sh >> "$RESTART_TEST_TRACE"')

    def run(*, launchd=True, health=True, kickstart_exit=0):
        env = {**os.environ, "PATH": str(bin_dir) + os.pathsep + os.environ["PATH"],
               "RESTART_TEST_TRACE": str(trace), "RESTART_TEST_LAUNCHD": str(int(launchd)),
               "RESTART_TEST_HEALTH": str(int(health)),
               "RESTART_TEST_KICKSTART_EXIT": str(kickstart_exit)}
        result = subprocess.run(["bash", str(scripts / "fix-net.sh")], env=env,
                                capture_output=True, text=True, timeout=10)
        return result, trace.read_text()

    return run


def test_registered_service_restarts_through_launchd(restart):
    result, trace = restart()
    assert result.returncode == 0, result.stderr
    assert "launchctl kickstart -k gui/" in trace
    assert "start.sh" not in trace
    assert "-sTCP:LISTEN" in trace
    assert "health:" in result.stdout


def test_legacy_service_keeps_script_start(restart):
    result, trace = restart(launchd=False)
    assert result.returncode == 0, result.stderr
    assert "start.sh" in trace
    assert "kickstart" not in trace


def test_failed_launchd_restart_does_not_spawn_another_server(restart):
    result, trace = restart(kickstart_exit=1)
    assert result.returncode != 0
    assert "start.sh" not in trace
    assert "curl" not in trace


def test_missing_health_is_a_failed_restart(restart):
    result, trace = restart(health=False)
    assert result.returncode != 0
    assert "curl -sf" in trace
    assert "health не отвечает" in result.stdout


def test_server_only_install_preserves_other_background_jobs(tmp_path):
    source = Path(__file__).parents[1] / "scripts"
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    for name in ("install-loops.sh", "assistant.server.plist",
                 "assistant.agent-loop.claude.plist", "assistant.duty-watch.plist"):
        shutil.copy2(source / name, scripts / name)
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    trace = tmp_path / "trace"
    launchctl = bin_dir / "launchctl"
    launchctl.write_text('#!/bin/bash\necho "$*" >> "$RESTART_TEST_TRACE"\n')
    launchctl.chmod(0o755)
    agents_dir = tmp_path / "agents"
    agents_dir.mkdir()
    existing = agents_dir / "assistant.agent-loop.claude.plist"
    existing.write_text("existing job")
    env = {**os.environ, "PATH": str(bin_dir) + os.pathsep + os.environ["PATH"],
           "ASSISTANT_LAUNCH_DIR": str(agents_dir), "RESTART_TEST_TRACE": str(trace)}
    result = subprocess.run(["bash", str(scripts / "install-loops.sh"), "--server-only"],
                            env=env, capture_output=True, text=True, timeout=10)
    assert result.returncode == 0, result.stderr
    assert (agents_dir / "o3.assistant.server.plist").is_file()
    assert existing.read_text() == "existing job"
    assert not (agents_dir / "o3.assistant.duty-watch.plist").exists()
    commands = trace.read_text().splitlines()
    assert len(commands) == 2
    assert all("o3.assistant.server.plist" in line for line in commands)


@pytest.mark.parametrize("busy", ["lease", "running", "progress", "offline", "invalid"])
def test_idle_restart_does_not_stop_active_or_unconfirmed_server(tmp_path, busy):
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    for name in ("restart-once.sh", "stop.sh", "server-process.sh"):
        shutil.copy2(Path(__file__).parents[1] / "scripts" / name, scripts / name)
    fake = tmp_path / "bin"
    fake.mkdir()
    states = {
        "lease": '{"ok":true,"leases":{"task":{}},"running":0,"in_progress":0}',
        "running": '{"ok":true,"leases":{},"running":1,"in_progress":0}',
        "progress": '{"ok":true,"leases":{},"running":0,"in_progress":1}',
        "offline": "",
        "invalid": '{"ok":true}',
    }
    for name, code in {
        "curl": "echo '" + states[busy] + "'",
        "lsof": "touch unexpected-stop",
        "launchctl": "exit 1",
    }.items():
        path = fake / name
        path.write_text("#!/bin/bash\n" + code + "\n")
        path.chmod(0o755)
    result = subprocess.run(["bash", str(scripts / "restart-once.sh")], cwd=tmp_path,
                            env={**os.environ, "PATH": str(fake) + os.pathsep + os.environ["PATH"]},
                            capture_output=True, text=True, timeout=5)
    assert result.returncode == 75
    assert not (tmp_path / "unexpected-stop").exists()
    assert not (tmp_path / "state/runtime/service.lock").exists()


@pytest.mark.parametrize("managed", [False, True])
def test_wait_for_idle_then_resume_claims(tmp_path, managed):
    source = Path(__file__).parents[1] / "scripts"
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    (tmp_path / "state/runtime").mkdir(parents=True)
    for name in ("restart-once.sh", "stop.sh", "server-process.sh"):
        shutil.copy2(source / name, scripts / name)
    guard = (source / "agent-loop.sh").read_text().split("restart_waiting() {", 1)[1].split("\n}", 1)[0]
    (tmp_path / "guard").write_text("restart_waiting() {" + guard + "\n}\nrestart_waiting\n")
    fake = tmp_path / "bin"
    fake.mkdir()
    for path, code in {
        fake / "curl": """
bash guard || exit 5
if [ ! -f first ]; then
  echo busy >> trace
  touch first
  echo '{"ok":true,"leases":{"busy":{}},"running":0,"in_progress":1}'
else
  echo ready >> trace
  echo '{"ok":true,"leases":{},"running":0,"in_progress":0,"code":{"restart_needed":false}}'
fi
""",
        fake / "sleep": "exit 0",
        fake / "launchctl": "exit 0" if managed else "exit 1",
        fake / "lsof": "echo listener >> trace; [ -f stopped ] && exit 1; echo 99999999",
        fake / "ps": "echo 'uvicorn server.main:app --host 127.0.0.1 --port 8700'",
        scripts / "start.sh": "echo start >> trace",
    }.items():
        path.write_text("#!/bin/bash\n" + code + "\n")
        path.chmod(0o755)
    env = {**os.environ, "PATH": str(fake) + os.pathsep + os.environ["PATH"]}
    # Имитируем отправку сигнала. В файле остался PID чужого процесса.
    (tmp_path / "state/runtime/server.pid").write_text("88888888")
    (tmp_path / "signals").write_text(
        'kill() { if [ "$1" = "-0" ]; then builtin kill "$@"; else echo "kill $*" >> trace; touch stopped; fi; }\n')
    env["BASH_ENV"] = str(tmp_path / "signals")
    result = subprocess.run(["bash", "scripts/restart-once.sh", "--wait", "10"], cwd=tmp_path,
                            env=env, capture_output=True, text=True, timeout=5)
    assert result.returncode == 0, result.stderr
    trace = (tmp_path / "trace").read_text().splitlines()
    assert trace[:3] == ["busy", "ready", "listener"]
    assert [s for s in trace if s.startswith("kill ")] == ["kill 99999999"]
    assert ("start" in trace) == (not managed)
    pending = tmp_path / "state/runtime/service-restart.pending"
    assert not pending.exists()
    pending.write_text(f"{os.getpid()} 1\n")
    assert subprocess.run(["bash", "guard"], cwd=tmp_path, env=env).returncode != 0


def test_start_uses_registered_service_while_index_is_built(tmp_path):
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    for name in ("start.sh", "server-process.sh"):
        shutil.copy2(Path(__file__).parents[1] / "scripts" / name, scripts / name)
    for name, body in {
        "launchctl": 'echo "$@" >> trace; exit 0',
        "curl": "exit 7",
    }.items():
        path = scripts / name
        path.write_text("#!/bin/bash\n" + body + "\n")
        path.chmod(0o755)
    env = {**os.environ, "PATH": str(scripts) + os.pathsep + os.environ["PATH"]}
    result = subprocess.run(["bash", "scripts/start.sh"], cwd=tmp_path, env=env,
                            capture_output=True, text=True, timeout=5)
    assert result.returncode == 0, result.stderr
    assert (tmp_path / "trace").read_text().splitlines() == [
        f"print gui/{os.getuid()}/o3.assistant.server",
        f"kickstart gui/{os.getuid()}/o3.assistant.server",
    ]
    assert not (tmp_path / "state/runtime/server.pid").exists()


@pytest.mark.parametrize("listener", ["", "77777777", "77777777\n99999999"])
def test_stop_if_idle_refuses_unknown_or_ambiguous_process(tmp_path, listener):
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    for name in ("stop.sh", "server-process.sh"):
        shutil.copy2(Path(__file__).parents[1] / "scripts" / name, scripts / name)
    for name, body in {
        "curl": "echo '{\"ok\":true,\"leases\":{},\"running\":0,\"in_progress\":0}'",
        "lsof": f"echo '{listener}'",
        "ps": "echo 'other program'",
    }.items():
        path = scripts / name
        path.write_text("#!/bin/bash\n" + body + "\n")
        path.chmod(0o755)
    signals = tmp_path / "signals"
    signals.write_text("kill() { touch called; }\n")
    env = {**os.environ, "PATH": str(scripts) + os.pathsep + os.environ["PATH"],
           "BASH_ENV": str(signals)}
    result = subprocess.run(["bash", "scripts/stop.sh", "--if-idle"], cwd=tmp_path, env=env,
                            capture_output=True, text=True, timeout=5)
    assert result.returncode in (1, 75)
    assert not (tmp_path / "called").exists()
