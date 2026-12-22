"""Decimal oracle for all virtual cash flows. No engine code is used for expected amounts."""
from decimal import Decimal as D

SIGNALS={'peak':D('100.70'),'rebound':D('99.83')}
LOCAL={'clean','late','full','delayed','offline','foreign','reprice','refee','nofee','latefee','feeidentity'}
LIST={'listed','higher','behind','price','fee','missing'}
FEE_DELAY={'nofee','latefee','feeidentity'}
RETRY={'delayed','offline','foreign','missing'}
DISPUTED={'behind','price','fee','reprice','refee'}
CENT=D('.01')
RATE=D('.0005')


def rub(n):
    return format(n,'.8f')


def expected(price,kind,fixed,again):
    qty=2 if kind in ('clean','reprice','refee') else 5 if kind=='full' else 4 if kind=='higher' else 3
    def proceeds(shares):
        return shares*price+max(shares-2,0)*D('.05')+(D('.05') if shares==4 else 0)
    amount=proceeds(qty)
    fee=amount*RATE+(CENT if kind in FEE_DELAY else 0)
    cash=D('10000')-500*(1+RATE)+amount-fee
    awaiting=kind in RETRY or fixed and kind in DISPUTED
    restored=again and awaiting
    pending=awaiting and not again
    partial=pending or not fixed and kind=='behind'
    sold=2 if partial else qty
    local=proceeds(sold)
    commission=local*RATE
    if fixed:
        if kind=='latefee':
            commission+=CENT
        held=(awaiting and not (kind=='missing' and again)) or kind=='feeidentity'
        estimated=kind in ('nofee','feeidentity')
    else:
        if kind=='fee':
            commission+=CENT
        if kind=='price':
            local+=D('.05')*qty
        held=kind in ('delayed','offline','foreign') or pending
        estimated=kind in FEE_DELAY
    buy=held or estimated or kind in ('reprice','refee')
    reads=1+int(restored) if again else int(kind in LIST)
    cancels=int(not again and kind in LOCAL)
    return dict(rejected=held and not again and (fixed or kind!='missing'),uncertain=held,
                saleDenied=held,buyDenied=buy,pending=int(pending),confirmedFee=not estimated,
                sold=sold,deltas=1+int(sold>2),notional=rub(local),fee=rub(commission),
                brokerSold=qty,cash=rub(cash),brokerFee=rub(fee),closes=int(qty==5),
                cancels=cancels,afterCancel=cancels*(1+int(fixed and kind in FEE_DELAY)),
                reads=reads,listed=int(not again and kind in LIST))


def compare(rows):
    required={f'{path}_{mode}_{kind}' for path in SIGNALS for mode in ('manual','auto') for kind in LOCAL|LIST}
    assert set(rows)=={'before','fixed'}
    for variant,records in rows.items():
        assert set(records)==required and len(records)==68
        for key,pair in records.items():
            path,mode,kind=key.split('_')
            assert set(pair)=={'settle','again'}
            for phase,actual in pair.items():
                target=expected(SIGNALS[path],kind,variant=='fixed',phase=='again')
                assert set(actual)==set(target)
                for field,value in target.items():
                    assert actual[field]==value and type(actual[field]) is type(value),(variant,key,phase,field,actual[field],value)
    out={}
    for name,records in rows.items():
        r=[x['again'] for x in records.values()]
        mismatches=[x for x in r if x['sold']!=x['brokerSold'] or x['confirmedFee'] and (
            D(x['fee'])!=D(x['brokerFee']) or D('9499.75')+D(x['notional'])-D(x['fee'])!=D(x['cash']))]
        out[name]=dict(branches=len(records),incorrectConfirmed=len(mismatches),
                       estimated=sum(not x['confirmedFee'] for x in r),
                       confirmed=sum(x['confirmedFee'] for x in r)-len(mismatches),
                       deniedSales=sum(x['saleDenied'] for x in r),
                       deniedEntries=sum(x['buyDenied'] for x in r),
                       full=sum(x['closes'] for x in r),
                       attemptedWhileHeld=sum(x['uncertain'] for pair in records.values() for x in pair.values()))
    return out
