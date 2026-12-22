"""Add per-scenario carry counts and explain the cutoff in a verified private build."""
from pathlib import Path
import sys,subprocess
sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_queue_space import stage as queue,identity,verify,change
BASE='e7053a24e9710bccb9fb2ee986cf67ae5b15613b1e56b840dea55056a951712d'
ASSETS=Path(__file__).resolve().parent/'window_review'

def stage(work):
    verify(queue(work)==BASE,'Queue build differs')
    adapter=work/'web_research_instruments.go'
    go=change(adapter.read_text(),'\tMarkedSessions          int', '''\tCarryPositions bool `json:"carryPositions,omitempty"`
    BaseMarkedSessions int `json:"baseMarkedSessions,omitempty"`
    MarkedSessions          int''')
    go=change(go,"  'markedSessions',COALESCE", """  'baseMarkedSessions',COALESCE(json_extract(s.totals,'$.base.formula.markedSessions'),0),
  'markedSessions',COALESCE""")
    go=change(go,'if execution.CarryPositions {','if execution.CarryPositions {\n result.CarryPositions=true')
    adapter.write_text(go)
    subprocess.run(['gofmt','-w',str(adapter)],check=True)
    ui=work/'webui';js=ui/'assets/research_overview.js'
    anchor='  function minuteTrialTiming(window) {'
    s=change(js.read_text(),anchor,(ASSETS/'timing.js.in').read_text()+'\n'+anchor)
    s=change(s,"    const runCoverage = document.createElement('p');","""    const carry = document.createElement('div');
    carry.className = 'lab-window-review';
    carry.setAttribute('role','status');
    const runCoverage = document.createElement('p');""")
    s=change(s,'      timing.textContent = minuteTrialTiming(sample.window);',
              '      timing.textContent = minuteTrialTiming(sample.window);\n      carryReview(carry, stocks);')
    s=change(s,'feedback, sizing, timing, runCoverage','feedback, sizing, timing, carry, runCoverage')
    s=change(s,'        if (result?.dividendCalendarChanged) {',"""        if (result?.carryPositions && (result.baseMarkedSessions || result.markedSessions)) {
          const held = document.createElement('small');
          held.textContent = 'Сессии с оценкой открытой позиции · база ' + (result.baseMarkedSessions || 0) +
            ' · двойные издержки ' + (result.markedSessions || 0);
          coverage.append(held);
        }
        if (result?.dividendCalendarChanged) {""")
    s=change(s,'r.completeSessions, r.markedSessions || 0, r.unresolvedExits','r.completeSessions, r.markedSessions || 0, r.baseMarkedSessions || 0, r.unresolvedExits')
    s=change(s,'w?.sessionFrom, w?.sessionUntil, w?.entryFrom','row.carryPositions || false, w?.sessionFrom, w?.sessionUntil, w?.entryFrom')
    s=change(s,"        'Открытый остаток оценён по последней цене с двойными издержками.'",
      """        [...stocks.values()].some(row => row.withMarksNetRub != null) &&
          'В столбце «С оценкой остатка» открытая позиция учтена по последней цене с двойными издержками.'""")
    js.write_text(s)
    css=ui/'assets/research.css'
    css.write_text(css.read_text()+'\n'+(ASSETS/'review.css.in').read_text())
    page=ui/'research.html'
    html=change(page.read_text(),'research_overview.js?v=71','research_overview.js?v=72')
    page.write_text(change(html,'research.css?v=52','research.css?v=53'))
    subprocess.run(['node','--check',str(js)],check=True)
    return identity(work)
if __name__=='__main__':print(stage(Path(sys.argv[1]).resolve()))
