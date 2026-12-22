"""Use the standard-library MIME writer, then verify exact local native parsing."""
import base64
from email import policy
from email.message import EmailMessage
from email.parser import BytesParser
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve(strict=True)
FORMULA = HERE / "flow.loom"
PORTABLE = HERE / "flow.loom.json"
EXPECTED = json.loads((HERE / "expected.json").read_bytes())
# Every contact and message here is synthetic; raw bytes stay in the test process
# and its private scratch directory and are never printed.
MARKER = "FIXTURE READY"
BODY = "Киров 🚦 " * 12 + "\r\n\r\n" + MARKER + "\r\n"
SENSITIVE_FIXTURE = (b"local-literal-subject-42", b"sender@example.invalid",
                     b"reader@example.invalid", "Киров".encode(), MARKER.encode())


def fail_if_hidden(raw):
    if any(fragment in raw for fragment in SENSITIVE_FIXTURE):
        raise SystemExit("FAIL: synthetic source bytes unexpectedly exposed")


def call(*args):
    return subprocess.run([CLI, *args], capture_output=True, timeout=15)


def checked(result):
    if result.returncode or result.stderr:
        raise SystemExit("FAIL: native command rejected the expected fixture")
    return result.stdout


def validate_error(result):
    fail_if_hidden(result.stdout + result.stderr)
    if result.returncode == 0 or result.stdout:
        raise SystemExit("FAIL: unsupported variant emitted a result")
    try:
        error = json.loads(result.stderr)
    except ValueError:
        raise SystemExit("FAIL: unsupported variant had no structured error") from None
    if error.get("code") != "invalid_input":
        raise SystemExit("FAIL: unsupported variant received an unexpected rejection class")


def write_source(path, wire):
    path.write_bytes(wire)
    path.chmod(0o600)


def load_msg(transfer, subtype="plain"):
    msg = EmailMessage(policy=policy.SMTP)
    msg["From"] = "sender@example.invalid"
    msg["To"] = "reader@example.invalid"
    msg["Subject"] = "local-literal-subject-42"
    msg.set_content(BODY, subtype=subtype, charset="utf-8", cte=transfer)
    return msg.as_bytes(policy=policy.SMTP)


def put_input(path, wire):
    write_source(path, json.dumps({"message": wire.decode("utf-8"), "marker": MARKER},
                                  ensure_ascii=False).encode("utf-8"))


if checked(call("compile-text", FORMULA)) != PORTABLE.read_bytes():
    raise SystemExit("FAIL: native and stored portable plan differ")
with TemporaryDirectory(prefix="atomloom-mail-summary-") as tmp:
    work = Path(tmp)
    audit = work / "test-only-body.loom"
    audit.write_text("""loom 1;
formula test-only-body;
input message: string;
let decoded = mail.decode_plain_text_body@1.0.0(message = $inputs.message);
output body = $steps.decoded;
""", encoding="utf-8")
    for transfer in ("8bit", "base64"):
        eml = work / (transfer + ".eml")
        write_source(eml, load_msg(transfer))
        wire = eml.read_bytes()
        parsed = BytesParser(policy=policy.SMTP).parsebytes(wire)
        if parsed.get_content_type() != "text/plain" or parsed["Content-Transfer-Encoding"] != transfer:
            raise SystemExit("FAIL: independent writer produced an unexpected profile")
        if parsed.get_payload(decode=True) != BODY.encode("utf-8"):
            raise SystemExit("FAIL: independent writer changed the intended body")
        if transfer == "base64":
            encoded = wire.split(b"\r\n\r\n", 1)[1].splitlines()
            if len(encoded) < 2 or any(len(line) != 76 for line in encoded[:-1]):
                raise SystemExit("FAIL: independent base64 wrapping not exercised")
            if base64.b64decode(b"".join(encoded), validate=True) != BODY.encode("utf-8"):
                raise SystemExit("FAIL: independent base64 transport inconsistent")
        source = work / "summary-input.json"
        put_input(source, wire)
        native = checked(call("run-text", FORMULA, "--input", source))
        portable = checked(call("run", PORTABLE, "--input", source))
        fail_if_hidden(native + portable)
        if native != portable or json.loads(native) != EXPECTED:
            raise SystemExit("FAIL: unexpected native/portable declared summary")
        private_input = work / "exact-input.json"
        write_source(private_input, json.dumps({"message":wire.decode("utf-8")}).encode("ascii"))
        private_capture = checked(call("run-text", audit, "--input", private_input))
        if json.loads(private_capture) != {"body":BODY}:
            raise SystemExit("FAIL: exact CRLF/Unicode body check did not match")
    invalid = work / "rejected-input.json"
    put_input(invalid, load_msg("base64", subtype="html"))
    for subcommand, plan in (("run-text", FORMULA), ("run", PORTABLE)):
        validate_error(call(subcommand, plan, "--input", invalid))
print("Independent synthetic mail writer: 8bit/base64, exact UTF-8/CRLF and identical redacted summaries verified.")
