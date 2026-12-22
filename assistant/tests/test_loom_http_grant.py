"""Offline operator workflow. Every state file and credential here is synthetic."""
from __future__ import annotations

from datetime import datetime, timezone
import hashlib
import json
import os
import socket
import time
from types import SimpleNamespace

import pytest

from scripts import loom_http_grant as cli
from server import config, loom_client, loom_http_skill, loom_repo as repo, loom_runtime, store
from tests.test_loom_http_skill import workspace


def save(path, value):
    path.write_text(json.dumps(value))
    path.chmod(0o600)


@pytest.fixture
def private(tmp_path, monkeypatch):
    root = tmp_path.resolve()
    root.chmod(0o700)
    monkeypatch.setattr(config, "STATE", root)
    monkeypatch.setattr(config, "SKILLS", root / "skills")
    monkeypatch.setattr(config, "EVAL_REPLAY", False)
    (root / "atomloom").mkdir(mode=0o700)
    grants = root / "atomloom" / "http-host"
    work = root / "review"
    work.mkdir(mode=0o700)
    original = socket.socket.connect

    def local_only(sock, address):
        assert sock.family == socket.AF_UNIX
        return original(sock, address)

    monkeypatch.setattr(socket.socket, "connect", local_only)
    return SimpleNamespace(grants=grants, work=work, inputs=work / "inputs.json",
                           manifest=work / "manifest.json", draft=work / "draft.json")


def setup(p, *, write=True):
    if not (loom_client.DEV / "bin" / "atomloom-host").is_file():
        pytest.skip("Build the private AtomLoom host to check offline publication and authorization.")
    assert cli.main(["init"]) == 0
    p.skill = config.SKILLS / "orders" / "skill.md"
    p.skill.parent.mkdir(parents=True, mode=0o700)
    p.skill.write_text(store._dump_frontmatter(dict(inputs=[dict(name="target", type="string", required=True)]))
                       + "\n\nОбработать заказ")
    data = workspace("https://example.invalid", "/update" if write else None)
    with loom_runtime.local_host():
        d = repo.draft(**data, rev=0)
        for action in ("test", "approve", "publish"):
            d = repo.revise(d["id"], 1, d["rev"], action)
    p.binding = repo.bind("orders", d["id"], 1, {"url": "target"},
                          {k: v for k, v in data["sample"].items() if k != "url"}, 0)
    p.version = d["versions"][0]
    # The operator selects a different target from the published example.
    p.actual = dict(data["sample"], url="https://example.invalid/state/25")
    save(p.inputs, {"target": p.actual["url"]})
    manifest = dict(schema=1, gets=[dict(step=r["step"], url=p.actual["url"]) for r in data["http"]["reads"]])
    if write:
        manifest["post"] = data["http"]["post"]
    save(p.manifest, manifest)
    expiry = datetime.fromtimestamp(time.time() + 600, timezone.utc).isoformat()
    p.prepare = ["prepare", "orders", "--inputs", str(p.inputs), "--manifest", str(p.manifest),
                 "--out", str(p.draft), "--expires", expiry]
    if write:
        p.prepare.extend(["--operation", "order-25.ready"])
    p.key = loom_http_skill.grant_key(loom_http_skill.grant_scope(p.binding, p.actual))
    p.installed = p.grants / (p.key + ".json")


def install(p):
    return cli.main(["install", str(p.draft), "--sha256", hashlib.sha256(p.draft.read_bytes()).hexdigest()])


@pytest.mark.parametrize("write", [False, True])
def test_operator_grant_is_recognized_by_real_host_without_dispatch(private, write, capsys, monkeypatch):
    p = private
    setup(p, write=write)
    token = p.grants / "demo.token"
    token.write_text("synthetic-token")
    token.chmod(0o600)
    assert cli.main(["init"]) == 1
    journal = p.grants / "ledger" / "state.json"
    before = journal.read_bytes()
    original = os.open

    def never_open_token(name, *args, **kwargs):
        assert not str(name).endswith(".token")
        return original(name, *args, **kwargs)

    monkeypatch.setattr(os, "open", never_open_token)
    assert cli.main(p.prepare + ["--credential", "demo"]) == 0
    assert not p.installed.exists()
    assert p.draft.stat().st_mode & 0o777 == 0o600
    assert cli.main(p.prepare) == 1
    assert cli.main(["install", str(p.draft), "--sha256", "0" * 64]) == 1
    assert not p.installed.exists()
    assert install(p) == 0
    raw = p.installed.read_bytes()
    assert p.installed.stat().st_mode & 0o777 == 0o600
    grant = json.loads(raw)
    assert grant["scope"]["input"] == p.actual and grant["credential"] == "demo"
    assert grant.get("operation") == ("order-25.ready" if write else None)
    assert grant["scope"]["skill_sha256"] == hashlib.sha256(p.skill.read_bytes()).hexdigest()
    assert install(p) == 1 and p.installed.read_bytes() == raw
    with loom_runtime.local_host():
        assert loom_http_skill.preflight(p.binding, p.version, p.actual)["key"] == p.key
        assert cli.main(["revoke", p.key]) == 0
        with pytest.raises(loom_client.LoomError):
            loom_http_skill.preflight(p.binding, p.version, p.actual)
    assert not p.installed.exists() and token.stat().st_size == len("synthetic-token")
    assert journal.read_bytes() == before
    out, err = capsys.readouterr()
    assert "synthetic-token" not in out + err + raw.decode() + p.draft.read_text()
    assert p.key in out and p.actual["url"] not in out + err


@pytest.mark.parametrize("change", ["skill", "binding", "paused", "inputs", "expired", "operation",
                                    "missing_journal", "credential_link", "host_field"])
def test_rechecks_reviewed_draft_even_with_matching_digest(private, change):
    p = private
    setup(p)
    assert cli.main(p.prepare) == 0
    draft = json.loads(p.draft.read_bytes())
    if change == "skill":
        p.skill.write_text(p.skill.read_text() + "\nОбновление")
    elif change == "binding":
        repo.save("skills", p.binding)
    elif change == "paused":
        d = repo.get("definitions", p.binding["name"])
        repo.revise(d["id"], 1, d["rev"], "pause")
    elif change == "inputs":
        draft["skill_inputs"]["target"] += "/another"
    elif change == "expired":
        draft["grant"]["expires"] = 1
    elif change == "operation":
        del draft["grant"]["operation"]
    elif change == "missing_journal":
        (p.grants / "ledger" / "state.json").rename(p.work / "missing.json")
    elif change == "credential_link":
        draft["grant"]["credential"] = "demo"
        (p.grants / "demo.token").symlink_to(p.inputs)
    else:
        draft["grant"]["bearer"] = "synthetic-token"
    save(p.draft, draft)
    assert install(p) == 1 and not p.installed.exists()


def test_manifest_must_match_computed_requests_and_have_explicit_operation(private):
    p = private
    setup(p)
    assert cli.main(p.prepare[:-2]) == 1
    original = p.manifest.read_bytes()
    for field in ("url", "post", "operation", "step", "schema"):
        manifest = json.loads(original)
        if field == "url":
            manifest["gets"][0]["url"] += "/another"
        elif field == "post":
            manifest["post"]["body"] = {"next": "canceled"}
        elif field == "step":
            manifest["gets"].reverse()
        elif field == "schema":
            manifest["schema"] = True
        else:
            manifest["operation"] = "supplied-by-document"
        save(p.manifest, manifest)
        assert cli.main(p.prepare) == 1 and not p.draft.exists()
    assert not p.installed.exists()


def test_no_symlinks_public_files_or_drafts_under_grants(private):
    p = private
    p.grants.mkdir(mode=0o700)
    p.grants.chmod(0o755)
    assert cli.main(["revoke", "a" * 64]) == 1
    p.grants.chmod(0o700)
    with pytest.raises(cli.Denied):
        cli.review_path(p.grants / "draft.json", p.grants)
    alias = p.work.parent / "alias"
    alias.symlink_to(p.work, target_is_directory=True)
    with pytest.raises(cli.Denied):
        cli.review_path(alias / "draft.json", p.grants)
    save(p.inputs, {})
    p.inputs.chmod(0o644)
    with pytest.raises(cli.Denied):
        cli.read_json(p.inputs)
    p.inputs.chmod(0o600)
    p.draft.symlink_to(p.inputs)
    with pytest.raises(cli.Denied):
        cli.read_json(p.draft)
    key = "e" * 64
    (p.grants / (key + ".json")).symlink_to(p.inputs)
    assert cli.main(["revoke", key]) == 1 and p.inputs.exists()
    assert cli.main(["revoke", "../review/inputs"]) == 1
    for raw in ('{"x": 1, "x": 2}', '{"n":1.5}', '{"n":9223372036854775808}'):
        p.inputs.write_text(raw)
        with pytest.raises(cli.Denied):
            cli.read_json(p.inputs)


def test_never_echo_accidental_token_or_accept_linked_files(private, capsys):
    with pytest.raises(SystemExit, match="2"):
        cli.main(["init", "--token", "accidental-secret"])
    assert "accidental-secret" not in capsys.readouterr().err
    save(private.inputs, {})
    os.link(private.inputs, private.draft)
    with pytest.raises(cli.Denied):
        cli.read_json(private.inputs)
    with pytest.raises(cli.Denied):
        cli.private_file(SimpleNamespace(st_mode=private.inputs.stat().st_mode, st_uid=os.geteuid() + 1))
