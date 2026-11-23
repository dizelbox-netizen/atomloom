import os
import shutil
import subprocess
from pathlib import Path

import pytest


@pytest.fixture()
def restart(tmp_path):
    scripts = tmp_path / "scripts"
    scripts.mkdir()
    shutil.copy2(Path(__file__).parents[1] / "scripts" / "fix-net.sh", scripts / "fix-net.sh")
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
