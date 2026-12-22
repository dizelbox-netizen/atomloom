"""Account analytics for historical decision times. No broker writes or trading changes."""
from pathlib import Path
import sys,subprocess
sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from tools.lab_queue.stage_binary_counts import stage as prior,change,verify,identity
BASE='64d8d85d6c7b2dd8b732055f2125f5bb76fa19fcee5497c29005f2a2b48d5dc7'
ASSETS=Path(__file__).resolve().parent/'entry_scope'
def stage(work):
    verify(prior(work)==BASE,'Unexpected replay version')
    web=work/'webui'
    js=web/'assets/performance.js'
    anchor='  function renderGroups(){'
    code=change(js.read_text(),anchor,(ASSETS/'review.js.in').read_text()+anchor)
    code=change(code,'+exitDetails(g,expanded)+','+exitDetails(g,expanded)+entryButton(g)+')
    code=change(code,'pair:focus.closest(".pair-exits")?.dataset.pair,',
        'scope:focus.dataset.scope,pair:focus.closest(".pair-exits")?.dataset.pair,')
    code=change(code,'    focus?.focus({preventScroll:true});',
        '''    if(saved.scope)focus=[...el("groupsBox").querySelectorAll("[data-scope]")].find(n=>n.dataset.scope===saved.scope);
    focus?.focus({preventScroll:true});''')
    code=change(code,'    const expanded=new Set([...box.querySelectorAll(".pair-exits[open]")]',
        '''    const scopes=new Map([...box.querySelectorAll('[data-scope][aria-expanded="true"],[data-scope][aria-busy="true"]')]
      .map(b=>[b.dataset.scope,b.nextElementSibling.querySelector("ul")?.scrollTop||0]));
    const expanded=new Set([...box.querySelectorAll(".pair-exits[open]")]''')
    code=change(code,'  }\n  function strategyInfo(t){',
        '''    for(const button of box.querySelectorAll("[data-scope]")){
      if(!scopes.has(button.dataset.scope))continue;
      button.click();
      const list=button.nextElementSibling.querySelector("ul");
      if(list)list.scrollTop=scopes.get(button.dataset.scope);
    }
  }
  function strategyInfo(t){''')
    js.write_text(code)
    css=web/'assets/performance_pairs.css'
    css.write_text(css.read_text()+'\n'+(ASSETS/'review.css.in').read_text())
    page=web/'analytics.html'
    html=change(page.read_text(),'performance_pairs.css?v=2','performance_pairs.css?v=3')
    page.write_text(change(html,'performance.js?v=5','performance.js?v=6'))
    subprocess.run(['node','--check',str(js)],check=True)
    return identity(work)
if __name__=='__main__':print(stage(Path(sys.argv[1]).resolve()))
