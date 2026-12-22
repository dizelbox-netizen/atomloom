"""Prepare an offline candidate on a verified r807 tree. No installed service files are changed."""
import os
from pathlib import Path
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parents[3]))
from tools.lab_terminal.storage.stage import ROOT, stage, digest

def build(work, baseline=False):
    work = work.resolve()
    if work.is_relative_to(ROOT) or work.stat().st_mode & 0o077:
        raise ValueError("Private temporary directory required")
    tag = "original" if baseline else "candidate"
    tree = stage(work/tag)
    pkg = tree/"internal/formulamarket"
    if not baseline:
        targets = []
        for filename,day in [("minute_screen.go","d.Day"),("minute_portfolio.go","day.Day")]:
            path = pkg/filename
            text = path.read_text()
            anchor = f'if gap := dividendGaps[{day}]; gap != "" {{'
            if text.count(anchor)!=1:
                raise ValueError("Wrong dividend guard")
            condition = f'if gap := dividendGaps[{day}]; gap != "" && (issue != "" || !flatIndexGap(ctx, q.ArchiveRoot, q.Policy, out.Days, {day}, carry)) {{'
            path.write_text(text.replace(anchor,condition))
            targets.append(path)
        for name in ("flat","flat_test"):
            path = pkg/("minute_index_"+name+".go")
            path.write_bytes((HERE/(name+".go.in")).read_bytes())
            targets.append(path)
        subprocess.run(["gofmt","-w",*targets],check=True)
    env = dict(os.environ,GOENV="off",GOWORK="off",GOPROXY="off",GOAUTH="off",
               GOMAXPROCS="2",GOTOOLCHAIN="local",TT_OFFLINE="1")
    for filename in ("runner","serial"):
        (tree/(filename+".go")).write_bytes((HERE.parents[1]/"portfolio_family"/(filename+".go.in")).read_bytes())
    binary = work/tag/"replay"
    subprocess.run(["nice","-n","17","go","build","-p","2","-trimpath","-mod=readonly","-buildvcs=false",
                    "-o",str(binary),"runner.go","serial.go"],cwd=tree,check=True,env=env)
    print(tag,digest(binary.read_bytes()))

if __name__=="__main__":
    build(Path(sys.argv[1]),"--original" in sys.argv[2:])
