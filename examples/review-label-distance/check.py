"""Independent exhaustive shortest-path oracle on small synthetic strings."""
from collections import deque
import json
from pathlib import Path
import subprocess
import sys
import tempfile

here = Path(__file__).resolve().parent
cli = Path(sys.argv[1]).resolve(strict=True)

def shortest(source, target):
    if source == target:
        return 0
    queue, seen = deque([(source, 0)]), {source}
    alphabet = set(target)
    for_limit = max(len(source), len(target))
    while queue:
        value, distance = queue.popleft()
        next_values = {value[:i]+value[i+1:] for i in range(len(value))}
        next_values |= {value[:i]+c+value[i+1:] for i in range(len(value)) for c in alphabet}
        if len(value) < for_limit:
            next_values |= {value[:i]+c+value[i:] for i in range(len(value)+1) for c in alphabet}
        if target in next_values:
            return distance + 1
        for unseen in next_values - seen:
            seen.add(unseen)
            queue.append((unseen, distance+1))
    raise AssertionError("unreachable oracle")

with tempfile.TemporaryDirectory() as tmp:
    root = Path(tmp); data = root/"input.json"; portable = root/"portable.json"
    formula = here/"flow.loom"
    portable.write_bytes(subprocess.check_output([cli,"compile-text",formula],timeout=10))
    cases = [tuple(json.loads((here/"input.json").read_text()).values()),
             ("   GL A    ","gl a"), ("ab","ba"), ("ё","е\u0308"),
             ("👩‍💻","👩💻"), ("Аa","aa"), ("😀",""), ("","")]
    for a,b in cases:
        for left,right in [(a,b),(b,a)]:
            data.write_text(json.dumps({"supplied":left,"candidate":right}))
            x,y = " ".join(left.split()).lower()," ".join(right.split()).lower()
            expected = {"supplied_normalized":x,"candidate_normalized":y,"distance":shortest(x,y)}
            for command,doc in [("run-text",formula),("run",portable)]:
                answer=subprocess.check_output([cli,command,doc,"--input",data],timeout=10)
                assert json.loads(answer)==expected, (left,right,answer,expected)
    for a,b in [("😀"*2048,""), ("A"*1024,"b"*1024)]:
        data.write_text(json.dumps({"supplied":a,"candidate":b}))
        assert json.loads(subprocess.check_output([cli,"run-text",formula,"--input",data],timeout=10))["distance"]==len(a)
    for a,b in [("😀"*2048+"x",""), ("a"*1025,"b"*1024)]:
        data.write_text(json.dumps({"supplied":a,"candidate":b}))
        fail=subprocess.run([cli,"run-text",formula,"--input",data],capture_output=True,timeout=10)
        assert fail.returncode and not fail.stdout and json.loads(fail.stderr)["code"]=="limit"
print("Edit distance agrees with independent shortest-path oracle for both operand orders, text and portable")
