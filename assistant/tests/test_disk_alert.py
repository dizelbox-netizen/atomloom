"""Разовый алерт о дисковом давлении (system.disk_pressure_alert):
забитый том роняет sqlite и ручки 500-м (21.11, 18.12) — алерт должен
приходить один на эпизод давления, а не спамить на каждый тик супервизора."""
import time

from server import config, system


def test_disk_alert_fires_once_per_pressure(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    config.RUNTIME.mkdir(parents=True)
    monkeypatch.setattr(system, "disk_free_gb", lambda: 5.0)
    now = time.time()
    text = system.disk_pressure_alert(now=now)
    assert "5.0" in text
    # повторные тики в кулдаун — тишина (не спамить)
    assert system.disk_pressure_alert(now=now + 60) == ""
    assert system.disk_pressure_alert(now=now + config.DISK_ALERT_COOLDOWN_S - 1) == ""
    # после кулдауна давление продолжается — снова один алерт
    text2 = system.disk_pressure_alert(now=now + config.DISK_ALERT_COOLDOWN_S + 1)
    assert "5.0" in text2


def test_disk_alert_silent_on_healthy_disk(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    config.RUNTIME.mkdir(parents=True)
    monkeypatch.setattr(system, "disk_free_gb", lambda: 61.4)
    assert system.disk_pressure_alert() == ""
    assert not (config.RUNTIME / "disk-alert.last").exists()


def test_disk_alert_silent_when_usage_unknown(tmp_path, monkeypatch):
    """Не-macOS / ошибка statvfs: не знаем объём — не алертим и не пишем
    маркер (иначе один сбой замолозит следующий настоящий эпизод)."""
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    config.RUNTIME.mkdir(parents=True)
    monkeypatch.setattr(system, "disk_free_gb", lambda: None)
    assert system.disk_pressure_alert() == ""
    assert not (config.RUNTIME / "disk-alert.last").exists()


def test_disk_pressure_fact_not_cooldown(tmp_path, monkeypatch):
    """disk_pressure — факт давления без кулдауна (F001 T4155): ответ
    watchdog-гигиены зависит от давления, а не от молчания уведомления."""
    monkeypatch.setattr(system, "disk_free_gb", lambda: 5.0)
    assert system.disk_pressure() is True
    monkeypatch.setattr(system, "disk_free_gb", lambda: 61.4)
    assert system.disk_pressure() is False
    monkeypatch.setattr(system, "disk_free_gb", lambda: None)
    assert system.disk_pressure() is False
    monkeypatch.setattr(config, "DISK_ALERT_FREE_GB", 0)
    assert system.disk_pressure() is False


def test_hygiene_runs_once_per_cooldown(tmp_path, monkeypatch):
    """run_disk_hygiene: собственный маркер state/runtime/disk-hygiene.last
    гасит повторные запуски в кулдаун, независимо от алерта (F001 T4155)."""
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    config.RUNTIME.mkdir(parents=True)
    calls = []

    class FakeProc:
        returncode = 0
        stdout = "гигиена: free было 8GB, стало 9GB\n".encode()

    def fake_run(*args, **kwargs):
        calls.append(args)
        return FakeProc()

    monkeypatch.setattr(system.subprocess, "run", fake_run)
    first = system.run_disk_hygiene()
    assert first and "9GB" in first
    assert len(calls) == 1
    # повторный тик супервизора (раз в 5 мин) — скрипт не запускается
    assert system.run_disk_hygiene() is None
    assert len(calls) == 1
    assert (config.RUNTIME / "disk-hygiene.last").exists()


def test_disk_alert_disabled_by_threshold(tmp_path, monkeypatch):
    monkeypatch.setattr(config, "RUNTIME", tmp_path / "runtime")
    config.RUNTIME.mkdir(parents=True)
    monkeypatch.setattr(system, "disk_free_gb", lambda: 1.0)
    monkeypatch.setattr(config, "DISK_ALERT_FREE_GB", 0)
    assert system.disk_pressure_alert() == ""
    assert not (config.RUNTIME / "disk-alert.last").exists()
