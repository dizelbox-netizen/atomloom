"""Independent literal oracle for saved header decode and gated JSON."""
import argparse
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("--expected-cli-sha256", required=True)
    a = p.parse_args()
    cli = a.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == a.expected_cli_sha256

    def invoke(*args):
        return subprocess.run([str(cli), *map(str, args)], capture_output=True,
                              timeout=15, check=False)

    for n in ("flow", "decode"):
        c = invoke("compile-text", HERE / (n + ".loom"))
        assert c.returncode == 0 and not c.stderr
        assert json.loads(c.stdout) == json.loads((HERE / (n + ".loom.json")).read_text())
    with tempfile.TemporaryDirectory(prefix="al-saved-content-type-") as d:
        path = Path(d) / "input.json"

        def both(name, inputs, want=None, reject=False):
            path.write_text(json.dumps(inputs, ensure_ascii=False))
            results = [invoke("run-text", HERE / (name + ".loom"), "--input", path),
                       invoke("run", HERE / (name + ".loom.json"), "--input", path)]
            if reject:
                assert all(r.returncode != 0 and not r.stdout and
                           b"private-header-marker" not in r.stderr for r in results)
            else:
                assert all(r.returncode == 0 and not r.stderr for r in results)
                assert results[0].stdout == results[1].stdout
                assert json.loads(results[0].stdout) == want

        def decode(raw, media, parameters):
            both("decode", {"values": [raw]},
                 {"declared": {"media_type": media, "parameters": parameters}})

        decode(" \tTEXT/PLAIN\t ", "text/plain", {})
        decode('Application/vnd.Test+JSON; Charset=UTF-8 ; x="a,b;c"; X2=""',
               "application/vnd.test+json", {"charset": "UTF-8", "x": "a,b;c", "x2": ""})
        decode(r'''text/plain; name*=UTF-8''x%20y; name=Plain; x="a\"b\\c"''',
               "text/plain", {"name*": "UTF-8''x%20y", "name": "Plain", "x": 'a"b\\c'})
        decode('text/plain; v="A B"; token=UPPER', "text/plain",
               {"v": "A B", "token": "UPPER"})
        cap = "a/b; x="
        decode(cap + "X" * (2048 - len(cap)), "a/b", {"x": "X" * (2048 - len(cap))})
        cap2 = "a/b" + "".join(f"; p{i}=X" for i in range(32))
        decode(cap2, "a/b", {f"p{i}": "X" for i in range(32)})
        for values in ([], [True], [None], ["a/b", "a/b"], ["a/b; x=A; X=A"],
                       ["a /b"], ["a/ b"], ["a/*"], ["*/b"], ["a/*+json"],
                       ["a/b; x =a"], ["a/b; x= a"], ["a/b; x="],
                       ["a/b; x=\"unterminated"], ["a/b; x=\"a\"junk"], ["a/b;"],
                       ["a/b,c/d"], ["a/b; x=\"a\tb\""], ["a/b; x=\"å\""],
                       ["a/b\r\nprivate-header-marker"],
                       [cap + "X" * (2049 - len(cap))], [cap2 + "; p32=X"]):
            both("decode", {"values": values}, reject=True)
        sample = json.loads((HERE / "input.json").read_text())
        expected = json.loads((HERE / "expected.json").read_text())
        both("flow", sample, expected)
        alternate = dict(sample, body='{"n":-9223372036854775808,"id":"0000","flag":false}')
        both("flow", alternate, dict(expected, document={"n": -(2**63), "id": "0000", "flag": False}))
        for values in (["text/plain;charset=UTF-8"], ["application/json"],
                       ["application/json;charset=latin1"], ["application/json;charset=UTF-8;charset=UTF-8"],
                       ["application/json;charset*=UTF-8''UTF-8"], ["application/json;charset=\" UTF-8 \""]):
            both("flow", dict(sample, values=values), reject=True)
        for body in ('{"n":9223372036854775808}', '["not an object"]', '{"x":1,"x":2}', "not json"):
            both("flow", dict(sample, body=body), reject=True)
    print("PASS: exact dual native decodes and caller-gated JSON; invalid fields and body rejected without output.")


if __name__ == "__main__":
    main()
