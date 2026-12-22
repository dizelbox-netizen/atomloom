"""Use standard-library email serialization and parsing as an independent wire oracle."""
from email import policy
from email.message import EmailMessage
from email.parser import BytesParser
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def fixture():
    doc = EmailMessage(policy=policy.SMTP)
    doc["Subject"] = "Private-synthetic-subject"
    doc["From"] = "synthetic-sender@example.invalid"
    doc.set_content("literal-private-sentinel\n", cte="quoted-printable")
    doc.add_attachment(bytes((0, 255, 17, 10)), maintype="application", subtype="octet-stream",
                       filename="secret-synthetic-filename.dat", cte="base64")
    doc.set_boundary("batch-inventory-synthetic")
    return doc.as_bytes()


def main():
    require(len(sys.argv) == 2, "usage: check.py /path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    root = Path(__file__).resolve().parent
    literal = fixture()
    def oracle(wire):
        parsed = BytesParser(policy=policy.default).parsebytes(wire)
        return [{"media_type":part.get_content_type(), "disposition":part.get_content_disposition(),
                 "raw_body_bytes":len(part.get_payload(decode=False).encode("ascii"))}
                for part in parsed.iter_parts()]

    expected = oracle(literal)
    gallery_input = root/"input.json"
    gallery_sample = json.loads(gallery_input.read_bytes())
    gallery_expected = json.loads((root/"expected.json").read_bytes())
    require(set(gallery_sample) == {"message"} and
            gallery_expected == {"parts":oracle(gallery_sample["message"].encode("utf-8"))},
            "The embedded Studio sample disagrees with the independent wire oracle")
    require(len(expected) == 2 and expected[1]["raw_body_bytes"] > 4,
            "Independent oracle must measure transfer representation, not decoded bytes")
    clip = literal.decode("utf-8")
    with tempfile.TemporaryDirectory(prefix="atomloom-multipart-proof-") as d:
        path = Path(d, "input.json")

        def native(*argv):
            return subprocess.run([binary,*argv],cwd=d,stdin=subprocess.DEVNULL,
                                  capture_output=True,timeout=15,check=False)

        formula,portable = root/"flow.loom",root/"flow.loom.json"
        compiled = native("compile-text",formula)
        require(compiled.returncode == 0 and json.loads(compiled.stdout) ==
                json.loads(portable.read_bytes()), "Portable formula mismatch")
        path.write_text(json.dumps({"message":clip}),encoding="utf-8")
        for args in (("run-text",formula),("run",portable)):
            r = native(*args,"--input",path)
            require(r.returncode == 0 and not r.stderr and json.loads(r.stdout) == {"parts":expected},
                    "Stock multipart result differs from independent Python wire oracle")
            for s in (b"secret-synthetic",b"Private-synthetic",b"literal-private",b"example.invalid"):
                require(s not in r.stdout, "Unexpected data in metadata-only output")
        gallery_run = native("run-text",formula,"--input",gallery_input)
        require(gallery_run.returncode == 0 and not gallery_run.stderr
                and json.loads(gallery_run.stdout) == gallery_expected,
                "Stock result for the embedded Studio sample differs")
        truncated = clip.rsplit("--batch-inventory-synthetic--",1)[0]
        path.write_text(json.dumps({"message":truncated}),encoding="utf-8")
        r = native("run",portable,"--input",path)
        require(r.returncode and not r.stdout and b"literal-private" not in r.stderr,
                "Truncation returned partial metadata or echoed source text")
    print("Passive multipart inventory: Python-generated CRLF MIME and exact raw wire sizes verified.")


if __name__ == "__main__":
    main()
