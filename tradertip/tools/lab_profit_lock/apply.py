"""Apply to an isolated, staged TraderTip source tree, after tools/lab_warmup/apply.py."""
import sys,shutil,subprocess
from pathlib import Path
src=Path(sys.argv[1]).resolve()
tools=Path(__file__).resolve().parent
root=tools.parents[1]
if not src.is_relative_to(Path('/private/tmp')) or src==root:raise ValueError('isolated build only')
def modify(name,anchor,after):
    p=src/name
    text=p.read_text()
    if text.count(anchor)!=1:raise ValueError((name,anchor))
    p.write_text(text.replace(anchor,after))
modify('engine.go','type EngineConfig struct {','type EngineConfig struct {\n SandboxLabProfitLock bool')
modify('main.go','proactiveOn := flag.Bool(','''sandboxLabProfitLock := flag.Bool("sandbox-lab-profit-lock",false,"Sandbox · лимитный выход из лонга Лаборатории при откате от максимума в стакане или на M1. По умолчанию только наблюдение. Требует включённой проактивной торговли и автоматического исполнения.")
    proactiveOn := flag.Bool(''')
modify('main.go','engCfg := EngineConfig{','engCfg := EngineConfig{\n SandboxLabProfitLock:*sandboxLabProfitLock,')
modify('engine_lab_formulas.go','type labFormulaScan struct {','type labFormulaScan struct {\n ProfitLock *labProfitScan `json:"profitLock,omitempty"`')
anchor='acts = e.labAgeExits(clock(), labCycle, quotes, pos, positionMarks, acts)\n\t}'
modify('engine_cycle.go',anchor,anchor+'\n if closedSandboxCandles {acts=e.labProfitExits(ctx,src,clock,quotes,pos,positionMarks,acts)}')
modify('engine_ledger.go','type ledgerPos struct {','type ledgerPos struct {\n profitPeaks labProfitPeaks\n profitScan *labProfitScan')
modify('engine_ledger.go','func (lp *ledgerPos) resetPos() {','func (lp *ledgerPos) resetPos() {\n lp.profitPeaks,lp.profitScan=labProfitPeaks{},nil')
modify('persist.go','type ledgerPosJSON struct {','type ledgerPosJSON struct {\n ProfitPeaks labProfitPeaks `json:"profitPeaks,omitzero"`')
modify('engine_state.go','lp := &ledgerPos{','lp := &ledgerPos{\n profitPeaks:j.ProfitPeaks,')
modify('engine_state.go','row := ledgerPosJSON{','row := ledgerPosJSON{\n ProfitPeaks:lp.profitPeaks,')
modify('engine_position_protection.go','if e.accountingIssues[ticker] != "" || e.accountingIssues["*"] != "" || e.submissionHoldLocked(ticker) {','if !e.labProfitAccountingReadyLocked(ticker,p) {')
modify('engine_position_protection.go','type positionProtectionView struct {','type positionProtectionView struct {\n ProfitLock *labProfitScan `json:"profitLock,omitempty"`')
modify('engine_position_protection.go','&positionProtectionView{State: "formula"}','&positionProtectionView{State: "formula", ProfitLock:p.profitScan}')
modify('webui/assets/position_protection.js',"""      return '<span class="text-secondary" title="Выход задаёт формула стратегии">По формуле</span>';""",(tools/'position.js').read_text().rstrip())
anchor='resp.Live.Note = "Вход и выход задают стратегии Лаборатории. Проактивный модуль проверяет дневной бюджет перед открытием позиции."'
modify("web_proactive.go",anchor,anchor+"""
 if d.eng.sandboxFormulaMode() {
 resp.Live.Note="Стратегии Лаборатории задают вход и выход. Проактивный модуль проверяет дневной бюджет."
 if d.eng.cfg.SandboxLabProfitLock {resp.Live.Note+=" В Sandbox включена фиксация прибыли для лонгов без отдельных уровней выхода. В автоматическом режиме после роста от 1% и отката на шаг цены движок предлагает лимитную продажу. Проверяем лучшие цены покупки в стакане и закрытые свечи M1 отдельно. По лимиту после расходов должно остаться от 0,10%. Исполнение не гарантировано."} else {resp.Live.Note+=" Контроль прибыли ведётся без заявок."}
 }
 """)
subprocess.run(['gofmt','-w','persist.go','engine_state.go','engine_ledger.go','engine_position_protection.go','web_proactive.go'],cwd=src,check=True)
asset='webui/assets/cycle_decision.js'
modify(asset,'  function exitCheckDetail(stats) {',(tools/'display.js').read_text()+'\n  function exitCheckDetail(stats) {')
modify(asset,'inputIssue(row.inputsIssue), exitCheckDetail(stats)]','inputIssue(row.inputsIssue), exitCheckDetail(stats), profitLockDetail(stats.profitLock)]')
modify(asset,'state:exitStates[stats.exitState] || "Состояние выхода неизвестно",','''state:stats.profitLock?.state==="triggered" && stats.profitLock.shadow===false ?
          "Проактивный выход предложен" : exitStates[stats.exitState] || "Состояние выхода неизвестно",''')
for file in ['engine_lab_profit_lock.go','engine_lab_profit_lock_test.go']:
    shutil.copyfile(tools/(file+'.txt'),src/file)
shutil.copytree(root/'internal/proactive/profitlock',src/'internal/proactive/profitlock')
subprocess.run(['gofmt','-w','engine.go','main.go','engine_lab_formulas.go','engine_cycle.go','engine_lab_profit_lock.go','engine_lab_profit_lock_test.go'],cwd=src,check=True)
