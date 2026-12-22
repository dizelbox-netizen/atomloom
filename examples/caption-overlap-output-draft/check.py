"""Derive one compile-only output, then explicitly run the new draft as a test."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

SOURCE = "2c3449cd332bf3c72ead238392f30fe44a3462d111234c67db5cbf9ec31c8534"
PLAN = "025540c591b386f4354dc1423f8b735b5ee705d69d148137f090be2a2c3aff1d"
OUTPUT = "overlap_count"
NAME = "caption_overlap_only"


def main(tool, source, sample):
    original = source.read_bytes()
    assert sha256(original).hexdigest() == SOURCE
    explicit = json.loads(sample.read_bytes())
    with TemporaryDirectory(prefix="atomloom-caption-draft-") as tmp:
        work = Path(tmp)

        def call(*args):
            return subprocess.run([tool, *args], cwd=work, stdin=subprocess.DEVNULL, capture_output=True, timeout=15)

        def success(*args):
            p = call(*args)
            assert p.returncode == 0 and not p.stderr, args[0]
            return p.stdout

        args = ["output-draft","--profile","v1","--source",source,SOURCE,"--plan",PLAN,"--output",OUTPUT,"--name",NAME]
        received = success(*args)
        assert received == success(*args) and received.count(b"\n") == 1 and not list(work.iterdir())
        receipt = json.loads(received)
        assert set(receipt) == {"schema","status","formula","source_sha256","source_plan_sha256","draft_plan_sha256",
                                "output","retained_steps","removed_steps","retained_inputs","removed_inputs"}
        assert (receipt["schema"],receipt["status"],receipt["source_sha256"],receipt["source_plan_sha256"],receipt["output"]) == (1,"draft",SOURCE,PLAN,OUTPUT)
        assert [receipt[k] for k in ("retained_steps","removed_steps","retained_inputs","removed_inputs")] == [3,6,2,1]

        draft = work/"draft.loom"
        draft.write_text(receipt["formula"], encoding="utf-8")
        portable = work/"draft.json"
        portable.write_bytes(success("compile-text",draft))
        a, b = success("contract-text",draft), success("contract",portable)
        assert a == b
        contract = json.loads(a)
        assert contract["plan_hash"] == receipt["draft_plan_sha256"] != PLAN
        assert contract["input_schema"]["required"] == ["srt","witness_limit"] and contract["output_schema"]["required"] == [OUTPUT]

        request = work/"request.json"
        dense = "".join(f"{i}\n00:00:00,000 --> 00:00:01,000\nSynthetic cue\n\n" for i in range(1,513))
        for cues,count in ((explicit["srt"],4),(dense,130816)):
            request.write_text(json.dumps({"srt":cues,"witness_limit":2}), encoding="utf-8")
            result = success("run-text",draft,"--input",request)
            assert result == success("run",portable,"--input",request)
            assert json.loads(result) == {OUTPUT:count}

        changed = work/"private-sentinel.loom"
        changed.write_bytes(original + b"\n# private-sentinel\n")
        for position, bad in ((4,changed),(5,"0"*64),(7,"0"*64),(9,"private-sentinel")):
            altered = args[:]
            altered[position] = bad
            denied = call(*altered)
            assert denied.returncode == 1 and not denied.stdout and b"private-sentinel" not in denied.stderr
            assert json.loads(denied.stderr)["code"] == ("invalid_input" if position == 9 else "conflict")
    assert source.read_bytes() == original
    print("Caption draft: 9→3 steps, 3→2 typed inputs; pinned compile-only receipt and two independent explicit exact Loom/JSON runs.")


if __name__ == "__main__":
    if len(sys.argv) != 4:
        raise SystemExit("usage: check.py BUILT_ATOMLOOM CAPTION_LOOM CAPTION_INPUT")
    main(*(Path(p).resolve(strict=True) for p in sys.argv[1:]))
