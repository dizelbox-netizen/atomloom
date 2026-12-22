"""Independent stdlib email and URL-codec oracle for saved HTTP labels."""
from email import policy
from email.parser import Parser
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from urllib.parse import quote,unquote_to_bytes

HERE=Path(__file__).resolve().parent
NAME="Склад + №7.csv"
EXT=quote(NAME,safe="+")
SAMPLE="attachment; filename=stock-07.csv; filename*=UTF-8''"+EXT
GOOD=[
    (["INLINE"],dict(disposition="inline",filename=None,filename_source=None)),
    (['Attachment; filename="saved; q=\\"x\\".csv"'],
     dict(disposition="attachment",filename='saved; q="x".csv',filename_source="filename")),
    (["attachment; filename=report%20literal.csv"],
     dict(disposition="attachment",filename="report%20literal.csv",filename_source="filename")),
    ([SAMPLE],dict(disposition="attachment",filename=NAME,filename_source="filename*")),
    (["inline; filename*=utf-8''%C3%A9.csv; filename=plain.csv"],
     dict(disposition="inline",filename="é.csv",filename_source="filename*")),
    (["attachment; filename="+"x"*255],
     dict(disposition="attachment",filename="x"*255,filename_source="filename")),
]
BAD=[[],[False],["attachment","inline"],["attachment, inline"],["form-data; filename=x"],
     ["attachment;"],["attachment; filename="],["attachment; unknown=x"],
     ["attachment; filename=x; FILENAME=y"],["attachment; filename*=UTF-8''x; FILENAME*=UTF-8''y"],
     ["attachment; filename=ok; filename*=UTF-8''%ZZ"],["attachment; filename=..; filename*=UTF-8''ok"],
     ["attachment; filename*=UTF-8'en'x"],["attachment; filename*=ISO-8859-1''x"],
     ["attachment; filename*=UTF-8''%FF"],["attachment; filename*=UTF-8''%2FX"],
     ["attachment; filename*=UTF-8''%00"],["attachment; filename*=UTF-8''%E2%80%AE"],
     ['attachment; filename="a/b"'],['attachment; filename="a\\p"'],
     ["attachment; filename=x\r\n"],["attachment; filename="+"x"*256],[" "*2049]]


def mime(value):
    return Parser(policy=policy.default).parsestr("Content-Disposition: "+value+"\n\n")


def validate_oracle():
    assert unquote_to_bytes(EXT).decode("utf-8")==NAME
    for (values,expected) in GOOD:
        msg=mime(values[0])
        assert msg.get_content_disposition()==expected["disposition"]
        name=expected["filename"]
        if expected["filename_source"]=="filename*":
            # The email API has its own duplicate/parameter policy. Compare
            # just the extended fragment as one independent decoding oracle.
            chosen=next(p.strip() for p in values[0].split(";") if p.strip().lower().startswith("filename*="))
            msg=mime(expected["disposition"]+"; "+chosen)
            assert unquote_to_bytes(chosen.split("''",1)[1]).decode("utf8")==name
        assert msg.get_filename()==name


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inp=scratch/"portable.json",scratch/"input.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal emitted output"
        else:
            assert p.returncode==0 and not p.stderr,"native command failed"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))
    text=(HERE/"input.json").read_bytes().decode()
    assert json.loads(text)=={"values":[SAMPLE]}
    assert json.loads((HERE/"expected.json").read_bytes())==dict(report=GOOD[3][1])
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(format="atomloom.studio.workspace",
        version=1,formula=flow.read_bytes().decode(),inputs=text)

    def run(values,expected=None,denied=False):
        inp.write_text(json.dumps(dict(values=values)),encoding="utf8")
        a=cli("run-text",flow,"--input",inp,denied=denied)
        b=cli("run",portable,"--input",inp,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==dict(report=expected)

    for values,expected in GOOD:
        run(values,expected)
    for values in BAD:
        run(values,denied=True)


if __name__=="__main__":
    validate_oracle()
    if sys.argv[1:]==["--oracle-only"]:
        print("Independent email/URL decoding matches all six expected saved labels.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-content-disposition-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print(f"Content-Disposition: {len(GOOD)} exact text/portable cases, {len(BAD)} dual no-output refusals.")
