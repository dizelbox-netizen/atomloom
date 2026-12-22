"""One host-approved committed local event selects one reviewed pure skill."""
import asyncio
from copy import deepcopy
from datetime import datetime, timedelta, timezone
import json
import os
from pathlib import Path
import subprocess
import sys
import sysconfig
from tempfile import NamedTemporaryFile, TemporaryDirectory

import atomloom
from atomloom import AsyncEngine, EngineError

TRIGGER = "observation-audit"
RUN = "local-audit-001"
EVENT_ID = "local-observation-001"
SOURCE = "urn:synthetic:observation-worker-bridge"
KIND = "observation.audit.v1"
JOB = f"{RUN}-{EVENT_ID}-summary"
EVENT_PLAN = "e106cd068535ca192be72377660a24684aa148ac2849c2d2e132208798e93195"
SKILL_PLAN = "8ef32f8fa43721ad0ecb6cfe5a4f67b2829ad2695a2feb8288517a3cd9e9d8b0"
WRONG = "0" * 64


class TriggerSkill:
    """Only the host constructs this fixed, sequential fixture adapter."""

    def __init__(self, engine, private, reviewed_skill, allowed_plan):
        self.engine = engine
        self.private = private
        self.skill = reviewed_skill
        self.allowed_plan = allowed_plan
        self.submissions = 0

    async def accept(self, trigger):
        if type(trigger) is not str or trigger != TRIGGER:
            raise EngineError("policy_denied")
        status = await self.engine.event_status(self.private / "events", RUN)
        if status["plan_sha256"] != EVENT_PLAN:
            raise EngineError("conflict")
        if status["status"] != "succeeded":
            return None
        inputs = await self.engine.event_result(self.private / "events", RUN)
        job = self.private / "job.json"
        proposed = json.dumps({"schema": 1, "id": JOB, "max_attempts": 1,
                               "formula": self.skill, "inputs": inputs},
                              separators=(",", ":")).encode()
        transient = None
        try:
            with NamedTemporaryFile(dir=self.private, prefix=".candidate-", delete=False) as handle:
                transient = Path(handle.name)
                handle.write(proposed)
            identity = await self.engine.queue_check_job(transient)
            if identity.plan_sha256 != self.allowed_plan:
                raise EngineError("conflict")
            try:
                os.link(transient, job)
            except FileExistsError:
                if job.is_symlink() or not job.is_file() or job.read_bytes() != proposed:
                    raise EngineError("conflict") from None
        finally:
            if transient is not None:
                transient.unlink()
        queue = self.private / "queue"
        try:
            await self.engine.queue_match_job(queue, JOB, expect_plan=identity.plan_sha256,
                                              expect_task=identity.task_sha256)
        except EngineError as exc:
            if exc.code != "source_unavailable":
                raise
            # One explicit invocation, no automatic retry/fallback. A racing
            # submission conflicts in the native store; this adapter assumes
            # one host writer and does not promise a two-store transaction.
            self.submissions += 1
            admitted = await self.engine.queue_submit_with_identity(queue, job)
            if (admitted.plan_sha256, admitted.task_sha256) != (identity.plan_sha256, identity.task_sha256):
                raise EngineError("conflict")
        return identity


def load(path):
    return json.loads(path.read_bytes())


def stamp(t):
    return t.isoformat(timespec="microseconds").replace("+00:00", "Z")


async def rejected(awaitable, code):
    try:
        await awaitable
    except EngineError as exc:
        assert exc.code == code, (exc.code, code)
    else:
        raise AssertionError("request unexpectedly accepted")


async def proof(binary, fixture, root):
    def cli(*args):
        output = subprocess.run(
            [binary, *args], cwd=root, stdin=subprocess.DEVNULL,
            capture_output=True, timeout=12, check=False,
        )
        assert output.returncode == 0 and not output.stderr, args[0]
        return json.loads(output.stdout)

    source = fixture / "event.loom"
    assert cli("contract-text", source)["plan_hash"] == EVENT_PLAN
    skill = cli("compile-text", fixture / "worker.loom")
    engine = AsyncEngine(binary, timeout=10)
    adapter = TriggerSkill(engine, root, skill, SKILL_PLAN)
    events, queue = root / "events", root / "queue"
    events.mkdir(mode=0o700)
    now = datetime.now(timezone.utc)
    event = root / "event.json"
    envelope = {"specversion": "1.0", "id": EVENT_ID, "source": SOURCE,
                "type": KIND, "time": stamp(now), "data": load(fixture / "input.json")}
    event.write_text(json.dumps(envelope), encoding="utf-8")
    altered = root / "altered.json"
    changed = deepcopy(envelope)
    changed["data"]["reports"][0]["complete"] = False
    altered.write_text(json.dumps(changed), encoding="utf-8")

    # Unknown trigger must not touch even the native status reader.
    class NoEngine:
        async def event_status(self, *_):
            raise AssertionError("unrecognized trigger reached native SDK")

    await rejected(TriggerSkill(NoEngine(), root, skill, SKILL_PLAN).accept("other"), "policy_denied")
    armed = await engine.event_arm(
        events, RUN, source, source=SOURCE, kind=KIND,
        not_before=stamp(now - timedelta(minutes=1)),
        deadline=stamp(now + timedelta(minutes=5)), expect_plan=EVENT_PLAN,
    )
    assert armed["status"] == "waiting" and await adapter.accept(TRIGGER) is None
    accepted = await engine.event_signal(events, RUN, source, event,
                                         revision=armed["revision"], expect_plan=EVENT_PLAN)
    assert accepted["status"] == "queued" and accepted["accepted"]
    assert await adapter.accept(TRIGGER) is None
    assert adapter.submissions == 0 and not queue.exists() and not (root / "job.json").exists()
    terminal = await engine.event_tick(events, RUN, source,
                                      revision=accepted["revision"], expect_plan=EVENT_PLAN)
    assert terminal["status"] == "succeeded"
    assert await engine.event_result(events, RUN) == load(fixture / "expected-event.json")
    class WrongEventPlan:
        async def event_status(self, *_):
            return {"plan_sha256": WRONG, "status": "succeeded"}

        async def event_result(self, *_):
            raise AssertionError("wrong event plan reached native result")

    await rejected(TriggerSkill(WrongEventPlan(), root, skill, SKILL_PLAN).accept(TRIGGER), "conflict")

    # A real compiled alternative with the same ports, but an altered
    # dependency: unknown_count counts review rows instead of unknown rows.
    alternate = root / "different-skill.loom"
    authored = (fixture / "worker.loom").read_text(encoding="utf-8")
    assert authored.count("rows = $inputs.unknown") == 1
    alternate.write_text(authored.replace("rows = $inputs.unknown", "rows = $inputs.review"),
                         encoding="utf-8")
    changed_skill = cli("compile-text", alternate)
    original_contract = cli("contract-text", fixture / "worker.loom")
    changed_contract = cli("contract-text", alternate)
    assert changed_contract["input_schema"] == original_contract["input_schema"]
    assert changed_contract["output_schema"] == original_contract["output_schema"]
    assert changed_contract["plan_hash"] == (
        "5cf090b4801a75f688f7eb6adf25c04576e09eac4f2f61514a83fa0df5ba201b"
    )
    stale = TriggerSkill(engine, root, changed_skill, SKILL_PLAN)
    await rejected(stale.accept(TRIGGER), "conflict")
    assert stale.submissions == 0 and not queue.exists() and not (root / "job.json").exists()
    assert not list(root.glob(".candidate-*"))

    job_path = root / "job.json"
    with job_path.open("xb") as handle:
        handle.write(b"existing unrelated fixture")
    await rejected(adapter.accept(TRIGGER), "conflict")
    assert job_path.read_bytes() == b"existing unrelated fixture"
    assert not queue.exists() and not list(root.glob(".candidate-*"))
    job_path.unlink()

    identity = await adapter.accept(TRIGGER)
    assert identity.plan_sha256 == SKILL_PLAN and adapter.submissions == 1

    def snapshot():
        return {p: (p.read_bytes(), p.stat().st_mtime_ns)
                for folder in (events, queue) for p in folder.iterdir() if p.is_file()}

    before = snapshot()
    redelivery = await engine.event_signal(events, RUN, source, event,
                                          revision=terminal["revision"], expect_plan=EVENT_PLAN)
    assert not redelivery["accepted"] and redelivery["revision"] == terminal["revision"]
    await rejected(engine.event_signal(events, RUN, source, altered,
                                       revision=terminal["revision"], expect_plan=EVENT_PLAN), "conflict")
    assert await adapter.accept(TRIGGER) == identity and adapter.submissions == 1
    assert not list(root.glob(".candidate-*"))
    assert snapshot() == before
    run = cli("queue-run", "--dir", queue, "--node", "local-a", "--limit", "1")
    assert run["processed"] == 1 and run["receipts"][0]["status"] == "succeeded"
    result = await engine.queue_result_pinned(queue, JOB, expect_plan=identity.plan_sha256,
                                              expect_task=identity.task_sha256)
    assert result.result == load(fixture / "expected-worker.json")
    assert cli("queue-run", "--dir", queue, "--node", "local-a", "--limit", "1")["processed"] == 0


def main():
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM EVENT_TO_WORKER_EXAMPLE")
    if not Path(atomloom.__file__).resolve().is_relative_to(Path(sysconfig.get_path("purelib")).resolve()):
        raise SystemExit("Use an installed AtomLoom SDK.")
    binary, fixture = (Path(value).resolve(strict=True) for value in sys.argv[1:])
    with TemporaryDirectory(prefix="atomloom-python-trigger-skill-") as tmp:
        asyncio.run(proof(binary, fixture, Path(tmp)))
    print("Eligible local trigger selects one reviewed skill; one committed result, redelivery unchanged.")


if __name__ == "__main__":
    main()
