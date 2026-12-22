"""Independent local Git producer and exact stock parser/summary oracle."""
from base64 import b64encode
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
OLD = "старый -> файл\r\n.txt"
NEW = "новый файл\t\n.txt"
ADD = "-stage\t.txt"
BOTH = "both file.txt"
DELETED = "removed.txt"
RECREATED = "recreated.txt"
UNTRACKED = "new -> file.txt"


def row(x, y, kind, path, origin=None):
    return {"index": x, "worktree": y, "kind": kind, "path": path, "original_path": origin,
            "staged": x != " " and kind in ("tracked", "rename"),
            "unstaged": y != " " and kind in ("tracked", "rename")}


# Fixed expectations are authored from the changes we make, not from the
# parser or by interpreting the Git status bytes.
EXPECTED_ROWS = [row("A", " ", "tracked", ADD), row("M", "M", "tracked", BOTH),
                 row("D", " ", "tracked", RECREATED), row("R", " ", "rename", NEW, OLD),
                 row(" ", "D", "tracked", DELETED), row("?", "?", "untracked", UNTRACKED),
                 row("?", "?", "untracked", RECREATED)]


def capture(root):
    git, repo = Path("/usr/bin/git"), root / "repo"
    home, templates, hooks = (root / x for x in ("home", "templates", "hooks"))
    for path in (repo, home, templates, hooks):
        path.mkdir(mode=0o700)
    env = {"PATH": "/usr/bin:/bin", "HOME": str(home), "XDG_CONFIG_HOME": str(home),
           "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": "/dev/null",
           "GIT_TERMINAL_PROMPT": "0", "GIT_AUTHOR_DATE": "2001-01-01T00:00:00Z",
           "GIT_COMMITTER_DATE": "2001-01-01T00:00:00Z", "LANG": "C", "LC_ALL": "C"}

    def run(*args):
        p = subprocess.run([git, "--no-optional-locks", "-c", f"core.hooksPath={hooks}",
                            "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false",
                            "-c", "commit.gpgsign=false", "-c", "user.name=Synthetic Fixture",
                            "-c", "user.email=fixture@example.invalid", *args],
                           cwd=repo, env=env, capture_output=True, stdin=subprocess.DEVNULL, timeout=10)
        assert p.returncode == 0, p.stderr
        return p.stdout

    run("init", "--quiet", "--template", templates)
    assert run("remote") == b""
    for path, value in [(OLD,"unique rename seed"),(BOTH,"initial twice"),(DELETED,"to disappear"),
                        (RECREATED,"initial recreated")]:
        (repo / path).write_text(value, encoding="utf-8")
    run("add", "--", OLD, BOTH, DELETED, RECREATED)
    run("commit", "--no-verify", "--quiet", "--message", "owned synthetic base")
    run("mv", "--", OLD, NEW)
    (repo / ADD).write_text("stage only", encoding="utf-8")
    (repo / BOTH).write_text("staged modification", encoding="utf-8")
    run("add", "--", ADD, BOTH)
    (repo / BOTH).write_text("unstaged after staging", encoding="utf-8")
    (repo / DELETED).unlink()
    run("rm", "--cached", "--quiet", "--", RECREATED)
    (repo / RECREATED).write_text("now untracked", encoding="utf-8")
    (repo / UNTRACKED).write_text("not added", encoding="utf-8")
    idx = repo / ".git/index"
    before = (idx.stat().st_mtime_ns, idx.read_bytes())
    raw = run("status", "--porcelain=v1", "-z", "--untracked-files=all",
              "--ignore-submodules=all", "--find-renames=50%")
    assert (idx.stat().st_mtime_ns, idx.read_bytes()) == before
    assert not (repo / ".git/index.lock").exists()

    # Upstream does not promise a global ordering by type. Confirm the live
    # order by exhaustion of independently constructed whole-record byte
    # strings (including the destination-first rename).
    remain = [(f"{r['index']}{r['worktree']} {r['path']}\0".encode("utf-8") +
               ((r["original_path"] + "\0").encode("utf-8") if r["original_path"] else b""), r)
              for r in EXPECTED_ROWS]
    ordered = []
    pending = raw
    while pending:
        match = [i for i, (expected, _) in enumerate(remain) if pending.startswith(expected)]
        assert len(match) == 1, pending
        wire, data = remain.pop(match[0])
        ordered.append(data)
        pending = pending[len(wire):]
    assert not remain
    return raw, ordered


def values(raw):
    return {"data": b64encode(raw).decode("ascii")}


def verify(cli):
    with TemporaryDirectory(prefix="atomloom-git-review-") as work:
        root = Path(work)
        raw, rows = capture(root)
        expected = {"rows": rows, "staged_count": 4, "unstaged_count": 2, "untracked_count": 2, "unresolved_count": 0}
        # The checked sample comes from a previous independent Git fixture,
        # while actual fresh order is verified in its own detached output.
        sample = json.loads((HERE / "input.json").read_bytes())
        sample_expected = json.loads((HERE / "expected.json").read_bytes())
        assert all(sample_expected[k] == expected[k] for k in expected if k != "rows")
        assert sorted(sample_expected["rows"], key=lambda r:(r["index"],r["path"])) == sorted(rows,key=lambda r:(r["index"],r["path"]))
        path = root / "input.json"; source, portable = HERE / "flow.loom", HERE / "flow.loom.json"
        def run(*args):
            return subprocess.run([cli,*args],cwd=root,capture_output=True,timeout=10)
        check = run("compile-text", source)
        assert check.returncode == 0 and check.stdout == portable.read_bytes(), check.stderr
        def assert_both(data, want):
            path.write_text(json.dumps(data), encoding="utf-8")
            a=run("run-text",source,"--input",path)
            b=run("run",portable,"--input",path)
            if want is None:
                assert a.returncode == b.returncode == 1 and not a.stdout and not b.stdout
            else:
                assert a.returncode == b.returncode == 0 and a.stdout == b.stdout, (a.stderr,b.stderr)
                assert json.loads(a.stdout) == want
        assert_both(sample,sample_expected)
        assert_both(values(raw),expected)
        assert_both(values(b""),{"rows":[],"staged_count":0,"unstaged_count":0,"untracked_count":0,"unresolved_count":0})
        for bad in (raw+b"?? late no delimiter", b"R  new\0", b"?? \xff\0", b"## main\0", b"?? ../outside\0",
                    b"RR a\0b\0"):
            assert_both(values(bad),None)
        assert_both({"data":values(raw)["data"]+"\n"},None)
    print("Real isolated Git v1 -z: exact status, UTF-8 paths, rename direction, staged/unstaged counts, no index mutation.")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
