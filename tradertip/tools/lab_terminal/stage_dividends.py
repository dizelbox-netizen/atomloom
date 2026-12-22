"""Layer the verified dividend review over the existing r805 UI staging directory."""
import csv,subprocess,sys
from pathlib import Path
sys.path.insert(0,str(Path(__file__).resolve().parents[2]))
from tools.lab_terminal.stage_readiness import ROOT,identity,digest,verify
from tools.lab_terminal.stage_equity import stage as equity

BUNDLE=Path(__file__).resolve().parent/'dividend_review'
AUDIT=ROOT/'docs/ui-audit/evidence/leader-decade-2026-12-18'
BASE='303137056f73a83ca39758baefad00b7a6d53b380acd20c0af48d2b1a9c09af5'

def change(text,old,new):
    verify(text.count(old)==1,'Unexpected r805 equity implementation')
    return text.replace(old,new)

def apply(work):
    verify(work.is_absolute() and work.resolve()==work and not work.is_relative_to(ROOT)
           and not work.stat().st_mode&0o077 and identity(work)==BASE,'Unverified staging directory')
    audit=AUDIT/'distributions.csv'
    verify(digest(audit.read_bytes())=='1fe65ce1fadff6dc7e4eb2bfb367e202858e267deabac7d3ff3fe588d1ff6674',
           'Dividend review does not match the verified dataset')
    with audit.open() as f:
        gaps=sorted((x['ticker'],x['lastPurchase']) for x in csv.DictReader(f) if not x['listedExDate'])
    verify(len(set(gaps))==len(gaps)==29,'Ambiguous dividend dates')
    rows='\n'.join(' {Ticker:"%s",LastPurchase:"%s"}:true,'%k for k in gaps)
    note=work/'web_research_dividend_review.go'
    note.write_text(change((BUNDLE/'calendar.go.in').read_text(),' // ENTRIES',rows))
    adapter=work/'web_research_portfolio_equity.go'
    src=change(adapter.read_text(),'type labPortfolioEquityArm struct {','''type labPortfolioEquityArm struct {
 BeforeDividendsRub *decimal.Decimal `json:"beforeDividendsRub,omitempty"`
 DividendChecks []labDividendReview `json:"dividendChecks,omitempty"`''')
    src=change(src,'arms[arm] = labPortfolioEquityArm{Equity: &equity, DividendNetRub: total.DividendNetRub}', '''result:=labPortfolioEquityArm{Equity: &equity, DividendNetRub: total.DividendNetRub}
                if total.DividendNetRub!=nil{
                    before:=equity.TotalNetRub.Sub(*total.DividendNetRub)
                    result.BeforeDividendsRub=&before
                }
                result.DividendChecks=reviewCarriedDividends(receipt.Days,scenario,arm,dividendPin,spec.Policy.Execution.CarryPositions)
                arms[arm]=result''')
    adapter.write_text(src)
    script=work/'webui/assets/research_overview.js'
    js=change(script.read_text(),'reason, dividendNetRub} = arms[key]','reason, dividendNetRub, beforeDividendsRub, dividendChecks} = arms[key]')
    js=change(js,"if (dividendNetRub != null) values.push(['Начисления по дивидендам', money(dividendNetRub)]);",
        """if (dividendNetRub != null) {
            const breakdown = [['Дивиденды и компенсации', money(dividendNetRub)]];
            if (beforeDividendsRub != null) breakdown.unshift(['Без дивидендов и компенсаций', money(beforeDividendsRub)]);
            values.splice(1, 0, ...breakdown);
          }""")
    js=change(js,'          card.append(metrics);\n          for (const month of equity.Months)', '          card.append(metrics);\n'+(BUNDLE/'note.js.in').read_text()+'          for (const month of equity.Months)')
    script.write_text(js)
    style=work/'webui/assets/research.css'
    style.write_text(style.read_text()+(BUNDLE/'note.css.in').read_text())
    subprocess.run(['gofmt','-w',str(adapter),str(note)],check=True)
    subprocess.run(['node','--check',str(script)],check=True)
    return identity(work)

def stage(work):
    verify(equity(work)==BASE,'Unverified dashboard base')
    return apply(work)

if __name__=='__main__':print(stage(Path(sys.argv[1]).resolve()))
