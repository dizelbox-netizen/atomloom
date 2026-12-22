"""Build off-line. Only new monthly TQBR trial plans can request extra minute history."""
from pathlib import Path
import subprocess,sys
sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_window_review import stage as prior,change,verify,identity
BASE='c48abe61db5cad3ef4e59b36dc8375c6cb3470377d336e190ec5f21873e56620'
ASSETS=Path(__file__).resolve().parent/'session_clock'

def stage(work):
    verify(prior(work)==BASE,'Window review source differs')
    go=work/'web_research_queue_replay.go'
    code=go.read_text()
    first=code.index('// An existing H4 or late-entry protocol')
    last=code.index('\teveningExit := false',first)
    code=change(code,code[first:last],(ASSETS/'plan.go.in').read_text())
    code=change(code,'Для вечернего выхода','Для проверки выхода до конца сессии')
    go.write_text(code)
    subprocess.run(['gofmt','-w',str(go)],check=True)
    js=work/'webui/assets/research_overview.js'
    script=change(js.read_text(),"recheck.title = 'Повторить сохранённый расчёт по закреплённому протоколу';",
                  "recheck.title = 'Повторить исходный расчёт с теми же свечами и часами торгов';")
    script=change(script,"recalculate.title = 'Использовать текущую версию исторических данных';",
                  "recalculate.title = 'Новый расчёт на обновлённой истории. Для внутридневных стратегий TQBR проверяем выход до 18:40 МСК при подтверждённых данных.';")
    js.write_text(script)
    page=work/'webui/research.html'
    page.write_text(change(page.read_text(),'research_overview.js?v=72','research_overview.js?v=73'))
    subprocess.run(['node','--check',str(js)],check=True)
    return identity(work)
if __name__=='__main__':print(stage(Path(sys.argv[1]).resolve()))
