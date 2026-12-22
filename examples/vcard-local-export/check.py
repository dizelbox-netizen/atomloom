"""Check output bytes and exact readback without opening an address book."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"
uid = "demo;contact"
name = "Пример 🎨 " * 21 + "\nне настоящий контакт"
entry = {
    "uid": uid, "formatted_name": name, "name": None,
    "emails": [{"value": "Case-Sensitive@fixture.invalid", "types": ["work", "home"]}],
    "phones": [{"value": " 00 0042 ", "types": ["voice", "home"], "kind": "text"}],
}

with TemporaryDirectory(prefix="atomloom-vcard-export-") as work:
    root = Path(work)
    port, inp = root / "portable.json", root / "input.json"
    port.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
    cmds = ([binary, "run-text", source, "--input", inp], [binary, "run", port, "--input", inp])

    def check(contacts, rejects=False):
        inp.write_text(json.dumps({"contacts": contacts}, ensure_ascii=False), encoding="utf-8")
        out = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in cmds]
        if rejects:
            assert all(x.returncode == 1 and not x.stdout for x in out), out
            assert all(b"fixture.invalid" not in x.stderr for x in out), out
            return None
        assert all(x.returncode == 0 and not x.stderr for x in out), out
        assert out[0].stdout == out[1].stdout
        result = json.loads(out[0].stdout)
        assert result["contacts"] == contacts, result
        return result["text"].encode()

    encoded = check([entry])
    assert encoded.endswith(b"\r\n") and b"\n" not in encoded.replace(b"\r\n", b"")
    assert b"\r" not in encoded.replace(b"\r\n", b"")
    physical = encoded[:-2].split(b"\r\n")
    assert all(1 <= len(line) <= 75 for line in physical)
    assert sum(line.startswith(b" ") for line in physical) >= 2
    unfolded = []
    for raw in physical:
        s = raw.decode("utf-8")
        if s.startswith(" "):
            unfolded[-1] += s[1:]
        else:
            unfolded.append(s)
    expected = [
        "BEGIN:VCARD", "VERSION:4.0", r"UID;VALUE=text:demo\;contact",
        "FN:" + "Пример 🎨 " * 21 + r"\nне настоящий контакт",
        "EMAIL;TYPE=work,home:Case-Sensitive@fixture.invalid",
        "TEL;VALUE=text;TYPE=voice,home: 00 0042 ", "END:VCARD",
    ]
    assert unfolded == expected, unfolded
    assert check([entry]) == encoded and check([]) == b""
    check([entry, entry], rejects=True)
    check([dict(entry, public_url="https://fixture.invalid")], rejects=True)
print("Local vCard text: exact independently unfolded fields, source order, UTF-8 limits, portable readback.")
