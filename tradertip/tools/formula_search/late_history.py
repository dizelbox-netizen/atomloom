"""Independent 17:45 model. Earlier leaders are ranked within eligible instruments."""
from decimal import Decimal as D
from tools.formula_search.leader_history import Account

MODES = ('delay', 'confirm', 'fresh')


class LateAccount(Account):
    decision_minute = 1065

    def __init__(self, period, mode, lag, cost):
        if mode not in MODES:
            raise ValueError('unknown mode')
        super().__init__(period, 'carry', lag, cost, True)
        self.key['method'] = mode


def score(tape, mode):
    bars = [tape.bars.get(i) for i in range(615, 1066, 15)]
    if not all(b and b[4] for b in bars):
        return None
    if mode == 'delay':
        return tape.leader()
    if mode == 'confirm':
        return tape.leader() if bars[-1][3] >= bars[17][3] * D('1.0025') else None
    if mode != 'fresh':
        raise ValueError('unknown mode')
    start = bars[0][0]
    last = bars[-1][3]
    low, high = min(b[2] for b in bars), max(b[1] for b in bars)
    if last > bars[-1][0] and last >= start * D('1.005') and 4*last >= low+3*high:
        return last/start-1
    return None


def choose(panel, mode, cost):
    best, selected = D(0), None
    for tape in panel.values():
        value = score(tape, mode)
        if value is None or value <= best:
            continue
        if tape.size(tape.price(tape.bars[1065][3], cost, True), D('.0005') * cost):
            best, selected = value, tape
    return selected
