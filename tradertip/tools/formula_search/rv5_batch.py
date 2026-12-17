"""Offline diagnostic for closed-bar formulas. Never submits a decision or skips a trial.

Only the arithmetic subset used by the pinned RV5 cards is accepted. A node
is shared by operation and resolved input IDs, never by local variable name.
Floating sums may differ from the reference interpreter; use its receipts
as the authority for order-level results.
"""
import ast
from collections import Counter
import math
import numpy as np
from numpy.lib.stride_tricks import sliding_window_view

OPS = {ast.Add:'+',ast.Sub:'-',ast.Mult:'*',ast.Div:'/',ast.Gt:'>',ast.GtE:'>=',
       ast.Lt:'<',ast.LtE:'<=',ast.Eq:'==',ast.And:'and',ast.Or:'or'}
BINARY = {'+':np.add,'-':np.subtract,'*':np.multiply,'/':np.divide,'>':np.greater,
          '>=':np.greater_equal,'<':np.less,'<=':np.less_equal,'==':np.equal,
          'and':np.logical_and,'or':np.logical_or,'max':np.maximum,'min':np.minimum}
ARITY = {'lag':2, 'sumw':2, 'std':2, 'sma':2, 'median':2, 'low':2, 'high':2,
         'quantile':3,'abs':1,'sqrt':1,'log':1,'when':3,'bounded':3,'max':2,'min':2}
INPUTS = {'bars.'+x for x in ('open','high','low','close','volume')} | {'clock.hour_msk','clock.minute_msk'}


def series(op, *args):
    if op in BINARY:
        return BINARY[op](*args)
    if op=='neg':
        return -args[0]
    if op=='when':
        return np.where(args[0]>0,args[1],args[2])
    if op=='bounded':
        return np.clip(*args)
    if op in ('abs','sqrt','log'):
        return {'abs':np.abs,'sqrt':np.sqrt,'log':np.log}[op](args[0])
    x,n=args[:2]
    if not isinstance(n,float) or not n.is_integer() or not 1<=n<=4096:
        raise ValueError('Expected a fixed positive window')
    n=int(n)
    if not isinstance(x,np.ndarray) or x.ndim!=1:
        raise ValueError('Expected a bar series')
    out=np.full(len(x),np.nan)
    if len(x)<n:
        return out
    if op=='lag':
        out[n:]=x[:-n]
        return out
    if op=='sumw':
        # A gap contaminates only windows that actually contain it.
        valid=np.isfinite(x)
        prefix=np.empty(len(x)+1)
        prefix[0]=0
        np.cumsum(np.where(valid,x,0.),out=prefix[1:])
        gaps=np.concatenate(([0],np.cumsum(~valid)))
        out[n-1:]=np.where(gaps[n:]==gaps[:-n],prefix[n:]-prefix[:-n],np.nan)
        return out
    # Bound scratch memory even for temporarily long indicator windows.
    if n>128:
        raise ValueError('Unsupported indicator window')
    v=sliding_window_view(x,n)
    if op in ('median','quantile'):
        q=.5 if op=='median' else args[2]
        if not isinstance(q,float) or not 0<=q<=1:
            raise ValueError('Expected fixed quantile')
        pos=q*(n-1)
        lower,upper=int(pos),math.ceil(pos)
        ranks=np.partition(v,(lower,upper),axis=1)
        out[n-1:]=np.where(np.isfinite(v).all(axis=1),ranks[:,lower]+
                           (ranks[:,upper]-ranks[:,lower])*(pos-lower),np.nan)
    elif op in ('sma','std'):
        mean=np.zeros(len(v))
        for j in range(n):
            mean+=v[:,j]
        mean/=n
        if op=='std':
            deviation=np.zeros_like(mean)
            for j in range(n):
                delta=v[:,j]-mean
                deviation+=delta*delta
            mean=np.sqrt(deviation/n)
        out[n-1:]=mean
    elif op in ('high','low'):
        out[n-1:]=(np.max if op=='high' else np.min)(v,axis=1)
    else:
        raise ValueError('Unsupported operator')
    return out


class Batch:
    def __init__(self, cards, fields):
        self.ids={}
        self.graph=[]
        self.outputs={}
        self.requested=0
        for name,text in cards.items():
            if not (isinstance(text,str) and len(text)<=4096):
                raise ValueError('Bad expression size')
            node=ast.parse(text,mode='eval').body
            if not self.is_call(node,'signal',1):
                raise ValueError('Expected signal')
            scope={}
            node=node.args[0]
            while self.is_call(node,'let',3):
                binding,expr,node=node.args
                if not isinstance(binding,ast.Name) or binding.id in scope:
                    raise ValueError('Invalid local binding')
                scope[binding.id]=self.resolve(expr,scope)
            score=self.resolve(node,scope)
            self.outputs[name]={field:scope[field] for field in fields}
            self.outputs[name]['score']=score
        self.references=Counter(dep for op,inputs,value in self.graph for dep in inputs)
        self.references.update(idx for mapping in self.outputs.values() for idx in mapping.values())

    @staticmethod
    def is_call(node,op,arity):
        return (isinstance(node,ast.Call) and isinstance(node.func,ast.Name) and
                node.func.id==op and len(node.args)==arity and not node.keywords)

    def intern(self, op, args=(), value=None):
        self.requested+=1
        key=(op,tuple(args),value)
        if key not in self.ids:
            self.ids[key]=len(self.graph)
            self.graph.append(key)
        return self.ids[key]

    def resolve(self,node,scope):
        resolve=lambda x:self.resolve(x,scope)
        if isinstance(node,ast.Name) and node.id in scope:
            return scope[node.id]
        if isinstance(node,ast.Constant) and type(node.value) in (int,float) and math.isfinite(node.value):
            return self.intern('number',value=float(node.value))
        if isinstance(node,ast.Attribute) and isinstance(node.value,ast.Name):
            field=node.value.id+'.'+node.attr
            if field in INPUTS:
                return self.intern('source',value=field)
        if isinstance(node,ast.Call) and isinstance(node.func,ast.Name):
            op=node.func.id
            if op in ARITY and self.is_call(node,op,ARITY[op]):
                return self.intern(op,map(resolve,node.args))
        if isinstance(node,ast.UnaryOp) and isinstance(node.op,ast.USub):
            return self.intern('neg',(resolve(node.operand),))
        if isinstance(node,ast.BinOp) and type(node.op) in (ast.Add,ast.Sub,ast.Mult,ast.Div):
            return self.intern(OPS[type(node.op)],(resolve(node.left),resolve(node.right)))
        if isinstance(node,ast.Compare) and len(node.ops)==1 and type(node.ops[0]) in OPS:
            return self.intern(OPS[type(node.ops[0])],(resolve(node.left),resolve(node.comparators[0])))
        if isinstance(node,ast.BoolOp) and type(node.op) in (ast.And,ast.Or):
            index=resolve(node.values[0])
            for x in node.values[1:]:
                index=self.intern(OPS[type(node.op)],(index,resolve(x)))
            return index
        raise ValueError('Unsupported expression')

    def calculate(self, feeds):
        counts=self.references.copy()
        values={}
        if len({len(v) for v in feeds.values()})!=1:
            raise ValueError('Misaligned data')
        for index,(op,args,value) in enumerate(self.graph):
            if op=='source':
                x=np.asarray(feeds[value],dtype=float)
                if x.ndim!=1 or not np.isfinite(x).all():
                    raise ValueError('Bad feed')
            elif op=='number':
                x=value
            else:
                x=series(op,*(values[j] for j in args))
            if counts[index]:
                values[index]=x
            for j in args:
                counts[j]-=1
                if counts[j]==0:
                    del values[j]
        return {name:{key:values[j] for key,j in fields.items()} for name,fields in self.outputs.items()}

