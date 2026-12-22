"""Independently check pinned single-plan replay through the stock CLI."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

PLAN = "5e00cbe5e1cd5b5a389fbf7adc60a487d5c633b1bf49a74e73870a99cf2d0cf4"
SUITE = "6c7b2816ae3a75c536c96a9613a3d28f38ed04aeedef4751dc3988d716df33dc"
EXPECT = {
    "schema":1,"plan_hash":PLAN,"cases_sha256":SUITE,"correct":1,"wrong":1,"rejected":1,
    "cases":[{"case_index":0,"outcome":"correct"},
             {"case_index":1,"outcome":"wrong","wrong_outputs":["next"]},
             {"case_index":2,"outcome":"rejected","error_code":"invalid_input"}],
}


def require(ok,message):
    if not ok:
        raise SystemExit(message)


def main():
    require(len(sys.argv)==2,"usage: check.py /path/to/atomloom")
    binary=Path(sys.argv[1]).resolve(strict=True)
    root=Path(__file__).resolve().parent
    suite=root/"cases.json"
    with tempfile.TemporaryDirectory(prefix="atomloom-replay-formula-") as scratch:
        def run(doc,cases=suite,plan=PLAN,pin=SUITE):
            return subprocess.run([binary,"replay-formula",root/"contract.json",doc,cases,
                                   "--expect-plan",plan,"--expect-cases",pin],
                                   stdin=subprocess.DEVNULL,cwd=scratch,capture_output=True,
                                   check=False,timeout=15)
        for doc in (root/"flow.loom",root/"flow.loom.json"):
            r=run(doc)
            require(r.returncode==0 and not r.stderr and json.loads(r.stdout)==EXPECT,
                    "Reviewed replay outcome mismatch")
        modified=Path(scratch,"cases.json")
        modified.write_bytes(suite.read_bytes()+b"\n")
        for refused in (run(root/"flow.loom",plan="0"*64),run(root/"flow.loom",cases=modified)):
            require(refused.returncode and not refused.stdout and json.loads(refused.stderr)["code"]=="conflict",
                    "Wrong pin did not block report")
    print("Pinned single-plan replay: one correct, one mismatch and one controlled rejection; stale pins refused.")


if __name__=="__main__":
    main()
