"""Offline, same-day long signals. Outcomes never enter the decision interface."""
from dataclasses import dataclass
from decimal import Decimal as D, ROUND_CEILING, ROUND_FLOOR
import numpy as np

SLOTS = (660, 780, 900, 1020)
STRATEGIES = ('turnover', 'local', 'local_margin', 'market', 'market_margin')
THRESHOLD = .006
RIDGE = .01
LOCAL = ('r5','r15','r30','r60','range','location','volatility','recent_volume','signed_flow',
         'log_turnover','count','absolute','acceleration','turn_x_r','signed_x_r','location_x_range',
         'rise','drop','morning','afternoon','closing')
CONTEXT = ('m5','m15','m30','m60','breadth5','breadth60','dispersion','distance','distance5',
           'lead','extreme','relative_x_market','relative_x_breadth','relative_x_signed',
           'relative_x_location','relative_x_volume','rebound','continued','market_acceleration')


def design(at, rows):
    """Columns are count, turnover, four log returns and five descriptive features."""
    x = np.asarray(rows, dtype=np.float64)
    if at not in SLOTS or x.ndim != 2 or x.shape[1] != 11 or len(x) < 15 or not np.isfinite(x).all():
        raise ValueError('incomplete market cross-section')
    count, flow = x[:,0], x[:,1]
    if np.any((count<45)|(count>60)|(flow<1e7)) or np.any((x[:,9]<0)|(x[:,9]>1)):
        raise ValueError('unusable observation')
    r = np.clip(x[:,2:6], -.06, .06)
    r5, r15, r30, r60 = r.T
    span, loc, vol, recent, signed = x[:,6:].T
    span = np.minimum(span, .10)
    liquid = np.log(flow/1e7)
    n = len(r)
    col = lambda v: np.full(n,v)
    local = np.column_stack((r,span,loc,np.minimum(vol,.08),recent,signed,liquid,count,
        np.abs(r60),r15-.25*r60,recent*r60,signed*r60,loc*span,
        np.maximum(0,r60-.01),np.maximum(0,-r60-.01),
        col(at==660),col(at==900),col(at==1020)))
    center = np.median(r,axis=0)
    b5,b60 = np.mean(r5>0)-.5, np.mean(r60>0)-.5
    delta, short = r60-center[3], r5-center[0]
    dispersion = np.median(np.abs(delta))
    relative = np.column_stack((np.broadcast_to(center,r.shape), col(b5), col(b60), col(dispersion),
        delta,short, np.maximum(delta,0),np.abs(delta),delta*center[3],delta*b60,delta*signed,
        delta*loc,delta*recent,np.maximum(-delta,0)*np.maximum(short,0),
        np.maximum(delta,0)*np.maximum(short,0),col(center[1]-.25*center[3])))
    if local.shape[1] != len(LOCAL) or relative.shape[1] != len(CONTEXT):
        raise ValueError('feature schema')
    return np.column_stack((local,relative))


@dataclass(frozen=True)
class Model:
    through: str
    intercept: float
    weights: np.ndarray

    def predict(self, day, x):
        if day[:4] <= self.through[:4] or not np.isfinite(x).all():
            raise ValueError('future information or invalid data')
        return self.intercept + np.einsum('ij,j->i',x[:,:len(self.weights)],self.weights)


class Training:
    """Per-time normalized moments. One contribution per closing time, regardless of stock count."""
    def __init__(self):
        size = 1 + len(LOCAL) + len(CONTEXT)
        self.gram = np.zeros((size,size))
        self.cross = np.zeros(size)
        self.last = ('',-1)
        self.slots = self.count = 0

    def update(self, day, at, x, outcomes):
        if (day,at) <= self.last or at not in SLOTS or outcomes.shape != (len(x),2):
            raise ValueError('out of order or incomplete labels')
        self.last = day,at
        ok = np.isfinite(outcomes).all(axis=1)
        if not ok.any():
            return
        y = np.clip(outcomes[ok].min(axis=1),-.05,.05)
        mat = np.column_stack((np.ones(len(y)),x[ok]))
        if mat.shape[1] != len(self.cross) or not np.isfinite(mat).all():
            raise ValueError('invalid design')
        self.gram += np.einsum('ki,kj->ij',mat,mat) / len(y)
        self.cross += np.einsum('ki,k->i',mat,y) / len(y)
        self.slots += 1
        self.count += len(y)

    def fit(self, year, market):
        if self.slots < 100 or int(self.last[0][:4]) >= year:
            raise ValueError('not enough prior years')
        end = len(self.cross) if market else 1+len(LOCAL)
        gram = self.gram[:end,:end]/self.slots
        cross = self.cross[:end]/self.slots
        mu = gram[0,1:]
        cov = gram[1:,1:] - np.outer(mu,mu)
        variance = np.maximum(np.diag(cov),1e-18)
        coef = np.linalg.solve(cov + RIDGE*np.diag(variance), cross[1:]-mu*cross[0])
        if not np.isfinite(coef).all():
            raise ValueError('fit failed')
        return Model(self.last[0],float(cross[0]-np.dot(coef,mu)),coef)


def choices(names, flow, local, market):
    if len(set(names)) != len(names) or not len(names) or not all(
            len(v)==len(names) and np.isfinite(v).all() for v in (flow,local,market)):
        raise ValueError('ambiguous choice')
    picks = {}
    for tag, scores in [('turnover',flow), ('local',local), ('market',market)]:
        i = min(range(len(names)), key=lambda j:(-scores[j],names[j]))
        picks[tag] = i
        if tag != 'turnover' and scores[i] > THRESHOLD:
            picks[tag+'_margin'] = i
    return picks


def price(raw, tick, multiple, side):
    if side not in (1,-1) or tick <= 0 or raw <= 0 or multiple not in (1,2):
        raise ValueError('bad quote')
    z = raw * (1 + side*D('.0007')*multiple)/tick
    return tick*z.to_integral_value(rounding=ROUND_CEILING if side==1 else ROUND_FLOOR)


def execute(at, quotes, term, cash, multiple, delay):
    """An unavailable or partially executed sale never disappears from the ledger."""
    if at not in SLOTS or delay not in (2,5) or multiple not in (1,2) or cash <= 0:
        raise ValueError('unexpected execution')
    if not term or term.get('Issue'):
        return {'state':'missing_terms'}
    lot, tick = term['Lot'], D(term['Tick'])
    if not isinstance(lot,int) or lot < 1 or tick <= 0:
        raise ValueError('terms')
    entry = at+delay
    if entry not in quotes:
        return {'state':'missing_entry'}
    rate = D('.0005') * multiple
    opening,volume = quotes[entry]
    buy = price(opening,tick,multiple,1)
    qty = lot*min(int(volume//(20*lot)),int(cash*D('.05')/(lot*buy*(1+rate))))
    if not qty:
        return {'state':'no_size'}
    fills = [(entry,qty,opening,buy,buy*qty*rate)]
    remaining = qty
    for now in range(entry+90,1130):
        if now not in quotes:
            continue
        opening, volume = quotes[now]
        shares = min(remaining,lot*int(volume//(20*lot)))
        if shares <= 0:
            continue
        sale = price(opening,tick,multiple,-1)
        fills.append((now,-shares,opening,sale,sale*shares*rate))
        remaining -= shares
        if not remaining:
            break
    gross = -sum(q*p for t,q,p,px,f in fills)
    net = -sum(q*px+f for t,q,p,px,f in fills)
    return dict(state='open' if remaining else 'closed', shares=qty, remaining=remaining, fills=fills,
                purchases=qty*buy,net=net, gross=gross, fees=sum(row[4] for row in fills))
