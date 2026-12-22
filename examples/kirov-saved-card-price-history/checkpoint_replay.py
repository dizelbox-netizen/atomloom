"""Opt-in lost-reply recovery witness for the exact public synthetic Kirov T2.

Requires an installed Python SDK and a stock native CLI. Never use a real
registry or existing checkpoint store. This is not a crash-durability test.
"""
from argparse import ArgumentParser
from hashlib import sha256
import json
from pathlib import Path
import secrets
import subprocess
import sysconfig
from tempfile import TemporaryDirectory
import time

import atomloom
from atomloom import Engine, EngineError


def run_witness(binary: Path, example: Path, root: Path) -> None:
    deadline = time.monotonic() + 45

    def remaining():
        left = deadline - time.monotonic()
        if left <= 0:
            raise TimeoutError("Synthetic witness exceeded 45 seconds")
        return min(left, 6)

    workspace = example / "AtomLoom-Synthetic-Kirov-T2-Ready-Workspace.json"
    raw = workspace.read_bytes()
    assert sha256(raw).hexdigest() == "6ae8d129a12eff8e8b92b6c8480e0019a08952e299dd6899741bb194527e7440"
    document = json.loads(raw)
    flow, input_file, nonce = (root / name for name in ("flow.loom", "input.json", "nonce"))
    flow.write_bytes(document["formula"].encode("utf-8"))
    input_file.write_bytes(document["inputs"].encode("utf-8"))
    nonce.write_text(secrets.token_hex(32), encoding="ascii")

    def call(*args, raw=False, discard=False, failure=None):
        r = subprocess.run([binary, *args], cwd=root, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL if discard else subprocess.PIPE, stderr=subprocess.PIPE, timeout=remaining())
        if failure:
            assert r.returncode == 1 and (not r.stdout) and (json.loads(r.stderr)['code'] == failure)
            return
        if r.returncode or r.stderr:
            try:
                code = json.loads(r.stderr)['code']
            except (ValueError, KeyError):
                code = 'unrecognized'
            raise RuntimeError(f'{args[0]} rejected: {code}')
        return None if discard else r.stdout if raw else json.loads(r.stdout)
    plan = 'adef7594fb90a630010c39d91d1f31115d5b879394b260a4b69ca3d84633408e'
    assert call('contract-text', flow)['plan_hash'] == plan
    common = ['--id', 'kirov-t2-synthetic', '--expect-plan', plan]
    admit = [flow, *common, '--input', input_file, '--nonce-file', nonce, '--steps', '10000', '--bytes', '524288', '--retries', '1', '--timeout-ms', '5000', '--workers', '1']
    store = root / 'owner-store'
    review = call('checkpoint-task-review', *admit)
    assert (review['revision'], review['total']) == (0, 55) and (not store.exists())
    portable = root / 'portable.json'
    portable.write_bytes(call('compile-text', flow, raw=True))
    nodes = call('explain', portable)['nodes']
    boundary = next((i + 1 for i, n in enumerate(nodes) if n['id'] == 'parsed'))
    assert boundary == 37
    # Compare exact terminal values with both the native direct run and the fixture oracle.
    unbroken = call('run-text', flow, '--input', input_file)
    A, B, C = ('m2bomber:999980042', 'mirkvartir:999980042', 'mirkvartir:999980081')
    assert unbroken['coverage'] == 'partial_saved_cards'
    assert [(r['id'], r['price_rub']) for r in unbroken['new']] == [(C, 3690000)]
    assert [(r['id'], r['before_price_rub'], r['after_price_rub']) for r in unbroken['price_changes']] == [(A, 3600001, 3580001)]
    assert [(r['id'], r['price_rub']) for r in unbroken['unobserved']] == [(B, 4200000)]
    assert unbroken['next_history'] == {A: [{'at': 100, 'price_rub': 3600001}, {'at': 200, 'price_rub': 3580001}], B: [{'at': 100, 'price_rub': 4200000}], C: [{'at': 200, 'price_rub': 3690000}]}
    task = review['task_sha256']
    wrong = '0' * 64
    assert call('checkpoint-task-start', *admit, '--store', store, '--expect-task', task)['revision'] == 1

    def advance(rev, pin=task, **options):
        return call('checkpoint-task-advance', flow, '--store', store, *common, '--expect-task', pin, '--revision', str(rev), **options)

    def sdk():
        return Engine(binary, timeout=remaining())

    def status(pin=task):
        return sdk().checkpoint_task_status(store, 'kirov-t2-synthetic', expect_plan=plan, expect_task=pin)

    def result(rev, pin=task):
        return sdk().checkpoint_task_result(store, 'kirov-t2-synthetic', expect_plan=plan, expect_task=pin, expect_revision=rev)

    def refused(action, code):
        try:
            action()
        except EngineError as e:
            assert e.code == code, e.code
        else:
            raise AssertionError(code)

    def snapshot():
        return {p.name: (p.read_bytes(), p.stat().st_mtime_ns) for p in store.iterdir()}
    for rev in range(1, 56):
        if rev == boundary:
            # Commit exactly one native step; lose only the successful reply.
            advance(rev, discard=True)
            frozen = snapshot()
            recovery = status()
            assert (recovery.revision, recovery.completed, recovery.done) == (rev + 1, rev, False)
            advance(rev, failure='conflict')
            advance(rev + 1, wrong, failure='conflict')
            refused(lambda: result(rev + 1), 'source_unavailable')
            assert snapshot() == frozen
        else:
            receipt = advance(rev)
            assert (receipt['revision'], receipt['completed'], receipt['done']) == (rev + 1, rev, rev == 55)
    frozen = snapshot()
    final = result(56)
    assert len(final.result) == 8 and final.result == unbroken
    assert (final.completed, final.total, final.done) == (55, 55, True)
    refused(lambda: result(55), 'conflict')
    refused(lambda: result(56, wrong), 'conflict')
    assert snapshot() == frozen and nonce.read_bytes() not in (store / 'state.json').read_bytes()

    print("Kirov T2: 55 steps; recovered revision 38; final revision 56, 8 exact outputs; new 1, changed 1, retained unobserved 1.")


def main() -> None:
    parser = ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("example", type=Path)
    args = parser.parse_args()
    if not any(Path(atomloom.__file__).resolve().is_relative_to(Path(sysconfig.get_path(kind)).resolve())
               for kind in ("purelib", "platlib")):
        parser.error("Run with an installed AtomLoom SDK")
    with TemporaryDirectory(prefix="atomloom-kirov-t2-") as temporary:
        run_witness(args.cli.resolve(strict=True), args.example.resolve(strict=True), Path(temporary))


if __name__ == "__main__":
    main()
