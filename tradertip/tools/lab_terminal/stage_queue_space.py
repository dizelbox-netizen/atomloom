"""Add the read-only capacity panel to an isolated dashboard build."""
from pathlib import Path
import subprocess,sys
sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_readiness import ROOT,identity,verify
from tools.lab_terminal.stage_dividends import change,stage as dividends
BASE="77bc4a05980cc6bc458d6503b100d0b0ac2890039ada93eb900ae7d995afa9ed"
BUNDLE=Path(__file__).resolve().parent/'queue_space'

def apply(work):
    verify(work.is_absolute() and work.resolve()==work and not work.is_relative_to(ROOT)
           and not work.stat().st_mode&0o077 and identity(work)==BASE,'Unverified base')
    for name in ('space','space_unix','space_other'):
        (work/('web_research_queue_'+name+'.go')).write_bytes((BUNDLE/(name+'.go.in')).read_bytes())
    d=work/'web.go'
    d.write_text(change(d.read_text(),'type dashboard struct {','type dashboard struct {\n\tqueueSpace labSpaceMonitor'))
    p=work/'web_research_queue.go'
    go=change(p.read_text(),'\t\tlabqueue.Status\n','\t\tlabqueue.Status\n\t\tSpace *labQueueSpace `json:"space,omitempty"`\n')
    p.write_text(change(go,'}{result, panel, history, backfill, fullOnPage, dailyWarmup})',
        '}{result, d.queueSpace.measure(d.researchRoot, result), panel, history, backfill, fullOnPage, dailyWarmup})'))
    subprocess.run(['gofmt','-w',str(d),str(p)],check=True)
    ui(work)
    return work

def ui(work):
    page=work/'webui/research.html'
    anchor='  <p id="labQueueOutcomes" class="lab-note"></p>'
    html=change(page.read_text(),anchor,anchor+'\n'+(BUNDLE/'panel.html.in').read_text().rstrip())
    html=change(html,'research_queue.js?v=34','research_queue.js?v=35')
    html=change(html,"research_overview.js?v=70","research_overview.js?v=71")
    page.write_text(change(html,'research.css?v=51','research.css?v=52'))
    script=work/'webui/assets/research_queue.js'
    body=change(script.read_text(),'  function render(batch) {',(BUNDLE/'panel.js.in').read_text()+'\n  function render(batch) {')
    body=change(body,'    renderObserved(batch.observedAt);','    renderObserved(batch.observedAt);\n    renderSpace(batch.space);')
    body=change(body,'        renderObserved(current?.observedAt, true);','        renderObserved(current?.observedAt, true);\n        renderSpace(current?.space, true);')
    script.write_text(body)
    css=work/'webui/assets/research.css'
    css.write_text(css.read_text()+'\n'+(BUNDLE/'panel.css.in').read_text())
    subprocess.run(['node','--check',str(script)],check=True)

def stage(work):
    verify(work.is_absolute() and work.resolve()==work and not work.is_relative_to(ROOT)
           and not work.stat().st_mode&0o077 and not any(work.iterdir()),'Private empty directory required')
    verify(dividends(work)==BASE,"Unexpected analytics or dividend assets")
    apply(work)
    return identity(work)

if __name__=='__main__':print(stage(Path(sys.argv[1]).resolve()))
