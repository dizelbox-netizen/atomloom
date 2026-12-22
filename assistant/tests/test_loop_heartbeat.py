"""Бийт задачи (HB2) не должен продлевать аренду после завершения агента.

22.12: агент CLI завершился, основной поток цикла завис в пост-обработке —
фоновый бийт продолжал продлевать аренду, и задача-зомби держала полку
ревью, пока владелец не вмешался руками. Бийт обязан гаснуть, как только
процесс агента (pid из runtime-файла) завершился: основной цикл закончит
release за секунды, а если завис — аренда истечёт по TTL и sweep вернёт
задачу в очередь. Перезапуск агента по уточнению владельца обновляет
pid-файл — бийт продолжает работать по новому pid.
"""

import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def _hb2_block() -> str:
    """Подпроцесс бита из живого agent-loop.sh (до строки `HB2_PID=$!`)."""
    source = (ROOT / "scripts" / "agent-loop.sh").read_text()
    end = source.index("HB2_PID=$!")
    start = source.rindex("\n  (\n", 0, end) + 1
    block = source[start:end]
    assert block.lstrip().startswith("(") and "heartbeat" in block
    # тестовый темп вместо минутного тика
    return block.replace("sleep 60", "sleep 0.2")


def _run_hb2(tmp_path: Path, pid_value: int, sample_s: float) -> int:
    """Крутит блок бита со стабом curl, возвращает число продлений."""
    script = tmp_path / "hb2.sh"
    script.write_text(f"""set -u
cd "{tmp_path}"
BASE=http://127.0.0.1:9
TASK_ID=2026-12-22-TTEST
AGENT_ID=opencode
RUN_ID=r1
LEASE_S=1800
HBLOG="{tmp_path / 'hb.log'}"
curl() {{
  if [ "${{1:-}}" = "-s" ] && [ "${{2}}" = "-o" ]; then
    echo tick >> "$HBLOG"; echo 200; return
  fi
  echo '{{"status":"in_progress"}}'
}}
mkdir -p state/runtime
printf '%s\\n' {pid_value} > "state/runtime/${{TASK_ID}}.agent-pid"
{_hb2_block()}
HB2_PID=$!
sleep {sample_s}
kill "$HB2_PID" 2>/dev/null || true
exit 0
""", encoding="utf-8")
    proc = subprocess.run(["bash", str(script)], capture_output=True, text=True, timeout=30)
    assert proc.returncode == 0, proc.stderr
    hb = tmp_path / "hb.log"
    return len(hb.read_text().splitlines()) if hb.exists() else 0


def _dead_pid() -> int:
    import os
    for candidate in range(900000, 999999):
        try:
            os.kill(candidate, 0)
        except ProcessLookupError:
            return candidate
    raise AssertionError("не нашли свободный pid для теста")


def test_hb2_stops_renewing_after_agent_exit(tmp_path):
    """Агент завершился — бийт гаснет: продлений нет, зомби-аренда невозможна."""
    assert _run_hb2(tmp_path, _dead_pid(), sample_s=1.5) == 0


def test_hb2_keeps_renewing_while_agent_alive(tmp_path):
    """Живой агент — бийт продолжает продлевать (гвард не перегибает)."""
    live = subprocess.Popen(["sleep", "30"])
    try:
        assert _run_hb2(tmp_path, live.pid, sample_s=1.5) >= 1
    finally:
        live.kill()
        live.wait()
