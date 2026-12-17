"""Compare strategy tie-breaks with the running engine, only in a separate offline build."""
import json
from pathlib import Path
import sys

from protocol_overlay import replace


def install(work):
    path=work/"minute_intraday_selection.go"
    src=path.read_text()
    src=replace(src, "type MinuteIntradayStrategy struct {", '''type MinuteIntradayStrategy struct {
    ReplayRevision string `json:"replayRevision,omitempty"`''')
    src=replace(src, "type minuteIntradayRule struct {", """type minuteIntradayRule struct {
    revision string""")
    src=replace(src,"for _, item := range selection.Strategies {","""if err := verifyReplayRevisions(selection.Strategies); err != nil {
        return nil,nil,nil,err
    }
    for _, item := range selection.Strategies {""")
    src=replace(src,"rule := &minuteIntradayRule{formula: formula,", "rule := &minuteIntradayRule{revision:item.ReplayRevision, formula: formula,")
    src=replace(src, "e.intradayRule.number < current.intradayRule.number",
                "earlierReplayRule(e.intradayRule,current.intradayRule)")
    path.write_text(src+(Path(__file__).parent/"order.go.txt").read_text())
    overlay=work/"overlay.json"
    obj=json.loads(overlay.read_bytes())
    root=Path.cwd()/"internal/formulamarket"
    obj["Replace"][str(root/"research_order_test.go")]=str(Path(__file__).resolve().parent/"order_test.go.txt")
    overlay.write_text(json.dumps(obj))


if __name__=="__main__":
    install(Path(sys.argv[1]).resolve())
