"""Generate and read a synthetic INI through Python's independent stdlib parser."""
import configparser
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile

EXPECTED = {"Display": {"Code": "00042", "Empty": "", "Label": "Дом # 100% = literal"},
            "Report": {"marker": "%(kept)s; literal", "mode": "review"}}
CANONICAL = "[Display]\nCode=00042\nEmpty=\nLabel=Дом # 100% = literal\n[Report]\nmarker=%(kept)s; literal\nmode=review\n"


def require(condition, diagnosis):
    if not condition:
        raise SystemExit(diagnosis)


def config():
    p = configparser.ConfigParser(interpolation=None, strict=True, delimiters=("=",))
    p.optionxform = str
    return p


def main():
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    formula = Path(__file__).resolve().with_name("flow.loom")
    source = config()
    source.read_dict(EXPECTED)
    original = io.StringIO()
    source.write(original, space_around_delimiters=True)
    # Portable JSON is separately retained and can be checked without updating it.
    portable = formula.with_suffix(".loom.json")
    with tempfile.TemporaryDirectory(prefix="atomloom-ini-proof-") as d:
        inputs = Path(d, "inputs.json")
        inputs.write_text(json.dumps({"ini_text": original.getvalue()}, ensure_ascii=False), encoding="utf-8")

        def native(*args):
            return subprocess.run([binary, *args], cwd=d, stdin=subprocess.DEVNULL,
                                  capture_output=True, check=False, timeout=15)

        compiled = native("compile-text", formula)
        require(compiled.returncode == 0 and json.loads(compiled.stdout) ==
                json.loads(portable.read_bytes()), "Portable plan differs")
        results = []
        for argv in (("run-text", formula), ("run", portable)):
            r = native(*argv, "--input", inputs)
            require(r.returncode == 0 and not r.stderr, "Native INI execution failed")
            results.append(json.loads(r.stdout))
        expected_rows = [{"section": section, "key": key, "value": value}
                         for section, values in EXPECTED.items() for key, value in values.items()]
        require(results[0] == results[1] == {"entries": expected_rows, "canonical": CANONICAL},
                "Independent exact INI oracle mismatch")
        reread = config()
        reread.read_file(io.StringIO(results[0]["canonical"]))
        require({s: dict(reread.items(s)) for s in reread.sections()} == EXPECTED,
                "Python could not independently read stock output")
        inputs.write_text(json.dumps({"ini_text": "[Only]\nkey=abc\nkey=duplicate"}),
                          encoding="utf-8")
        rejection = native("run-text", formula, "--input", inputs)
        require(rejection.returncode and not rejection.stdout and b"duplicate" not in rejection.stderr,
                "Invalid duplicate was not refused without data")
    print("INI literal interoperability: exact records and deterministic output verified with Python stdlib")


if __name__ == "__main__":
    main()
