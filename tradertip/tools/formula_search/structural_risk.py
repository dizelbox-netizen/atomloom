"""Risk sizing for a private replay of Laboratory pivot strategies, with no broker access."""
from decimal import Decimal as D
from pathlib import Path
import math

HERE = Path(__file__).resolve().parent


def lot_cap(equity, fraction, price, stop, lot):
    """Exact independent bound. Loss per share excludes fees and exit slippage."""
    equity, fraction, price, stop = (D(str(x)) for x in (equity, fraction, price, stop))
    if (not all(v.is_finite() for v in (equity, fraction, price, stop)) or
            not (equity > 0 and 0 < fraction <= 1 and price > stop > 0) or
            type(lot) is not int or lot < 1):
        raise ValueError('Invalid stop risk inputs')
    return int(equity * fraction // ((price - stop) * lot))


def apply_replay_cap(src, fraction):
    """The frozen account may only be replayed with its own risk fraction."""
    if not (type(fraction) in (int, float) and math.isfinite(fraction) and 0 < fraction <= 1):
        raise ValueError('Missing replay risk fraction')
    src = Path(src).resolve()
    if src.is_relative_to(HERE.parents[1]) or not (src/'tools/formula_search/build.sh').is_file():
        raise ValueError('Expected an isolated replay build')
    code = src/'internal/formulamarket/minute_screen.go'
    data = code.read_text()

    def insert(marker, changed):
        nonlocal data
        if data.count(marker) != 1:
            raise ValueError('Unexpected simulator source: ' + marker)
        data = data.replace(marker, changed)

    insert('type minuteAccount struct {', 'type minuteAccount struct {\n    structuralLotCeiling decimal.Decimal')
    insert('var structureOrder *structurebreak.Order', '''var structureOrder *structurebreak.Order
        var decisionCeilings map[*minuteInstrument]decimal.Decimal''')
    marker = 'if evaluation.intradayRule != nil {\n\t\t\t\t\t'
    insert(marker, '''if !control && !candidateShort && evaluation.structure != nil {
                    stop := decimal.NewFromFloat(evaluation.structure.Stop)
                    candidateLots := account.entryLots(execution, price, instrument.lot, fraction)
                    lots := account.boundStructureLots(execution, price, stop, instrument.lot, candidateLots)
                    if !lots.IsPositive() {continue}
                    if decisionCeilings==nil {decisionCeilings=make(map[*minuteInstrument]decimal.Decimal)}
                    decisionCeilings[instrument]=lots
                }
                '''+marker)
    insert('account.structureOrder = structureOrder', '''account.structureOrder = structureOrder
                account.structuralLotCeiling = decisionCeilings[chosen]''')
    marker = 'requested := a.entryLots(x, price, i.lot, a.entryFraction)'
    insert(marker, marker+'''
            if structureEntry && !a.short {
                if !a.structuralLotCeiling.IsPositive() {return fmt.Errorf("missing entry risk ceiling")}
                requested = a.boundStructureLots(x, price, decimal.NewFromFloat(a.structureOrder.Stop), i.lot, decimal.Min(requested, a.structuralLotCeiling))
            }''')
    data += (HERE/'structural_risk.go.txt').read_text().replace('__FRACTION__', repr(fraction))
    code.write_text(data)
    test = code.with_name('structure_sizing_test.go')
    with test.open('x') as f:
        f.write((HERE/'structural_risk_test.go.txt').read_text())

