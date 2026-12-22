"""Optimize inverse event counts for historical replay only, in a private build."""
from pathlib import Path
import sys,subprocess
ROOT=Path(__file__).resolve().parents[2]
sys.path.insert(0,str(ROOT))
from tools.lab_queue.stage_session_clock import stage as prior,change,verify,identity

BASE='c1e553e48689ca0308403e8fdbcb37560e3fde85aba731e380aef57946d86cd0'
def apply(work):
    work=work.resolve()
    verify(not work.is_relative_to(ROOT) and not work.stat().st_mode & 0o077 and identity(work)==BASE,
           'Expected the private session clock candidate')
    path=work/'internal/strategyformula/closed_bar_replay.go'
    old='''return n.op == "call" && n.name == "when" &&
		n.args[1].op == "number" && n.args[1].number == 1 &&
		n.args[2].op == "number" && n.args[2].number == 0'''
    new='''if n.op != "call" || n.name != "when" || len(n.args) != 3 {
        return false
    }
    yes, no := n.args[1], n.args[2]
    // Both encodings count events exactly. Child traversal still propagates
    // any alignment-sensitive window in the condition. Keep fractional
    // weights, negative zero, and computed branches on the ordinary path.
    if yes.op != "number" || no.op != "number" {
        return false
    }
    return yes.number == 1 && math.Float64bits(no.number) == 0 ||
        no.number == 1 && math.Float64bits(yes.number) == 0'''
    path.write_text(change(path.read_text(),old,new))
    subprocess.run(['gofmt','-w',str(path)],check=True)
    return identity(work)

def stage(work):
    verify(prior(work)==BASE,'Session clock build differs')
    return apply(work)
if __name__=='__main__':print(stage(Path(sys.argv[1])))
