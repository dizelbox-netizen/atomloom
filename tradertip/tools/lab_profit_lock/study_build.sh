#!/bin/bash
set -euo pipefail
out=$(cd "$1" && pwd)
[[ "$out" = /private/tmp/* ]]
src="$out/src"
dst="$src/tools/formula_search"
mkdir -p "$dst" "$src/research/2026-12-14-r758-entry-budget" "$src/internal/proactive/profitlock"
cp tools/formula_search/{batch.go.txt,build.sh,extra.go.txt,protocol.go.txt,protocol_test.go.txt,protocol_overlay.py,order_overlay.py,order.go.txt,order_test.go.txt} "$dst/"
cp tools/lab_profit_lock/{reset_overlay.py,replay_overlay.py,peak_overlay.py} "$dst/"
cp internal/proactive/profitlock/*.go "$src/internal/proactive/profitlock/"
cp research/2026-12-14-r758-entry-budget/{overlay.py,budget.go.txt,budget_test.go.txt,candidates.go.txt} "$src/research/2026-12-14-r758-entry-budget/"
cd "$src"
python3 -B - <<'PY'
from pathlib import Path
p=Path("tools/formula_search/build.sh")
s=p.read_text()
marker='python3 -B tools/formula_search/order_overlay.py "$work"'
assert s.count(marker)==1
s=s.replace(marker,marker+'\n        python3 -B tools/formula_search/replay_overlay.py "$work"')
if __import__('os').environ.get("PEAK_EXIT")=="yes":
    step='python3 -B tools/formula_search/replay_overlay.py "$work"'
    s=s.replace(step,step+'\n        python3 -B tools/formula_search/peak_overlay.py "$work"')
if __import__('os').environ.get("RESET_AFTER_EXIT")=="yes":
    step='python3 -B tools/formula_search/replay_overlay.py "$work"'
    s=s.replace(step,step+'\n        python3 -B tools/formula_search/reset_overlay.py "$work"')
s=s.split('if [ "$mode" = "--protocol" ]; then')[0]
assert s.rstrip().endswith('replay.go')
p.write_text(s)
PY
export GOPROXY=off GOMAXPROCS=2 GOFLAGS='-p=1 -mod=readonly'
nice -n 15 bash tools/formula_search/build.sh "$out/bin" --engine-order
shasum -a256 "$out/bin/replay"
