"""Independent exact ordered matching via a bounded scan of residual supply."""
import json

MAX = (1 << 63) - 1


def oracle(supply, demand):
    for rows in supply, demand:
        assert len(rows) <= 128
        seen = set()
        for r in rows:
            assert set(r) == {"id", "key", "quantity"}
            assert all(isinstance(r[n], str) and 0 < len(r[n].encode()) <= 128 for n in ("id", "key"))
            assert r["id"] not in seen and type(r["quantity"]) is int and 0 < r["quantity"] <= MAX
            seen.add(r["id"])
    stock, needs = ([dict(r) for r in side] for side in (supply, demand))
    out = []
    for d in needs:
        for s in stock:
            if s["key"] != d["key"] or not s["quantity"] or not d["quantity"]:
                continue
            n = min(s["quantity"], d["quantity"])
            out.append(dict(key=d["key"], supply_id=s["id"], demand_id=d["id"], quantity=n))
            s["quantity"] -= n
            d["quantity"] -= n
    return dict(matches=out, supply_remaining=[r for r in stock if r["quantity"]],
                demand_remaining=[r for r in needs if r["quantity"]])


if __name__ == "__main__":
    def row(id, key, n):
        return dict(id=id,key=key,quantity=n)
    cases = [
        ([row("s1","A",3),row("s2","B",7),row("s3","A",5),row("s4","C",2)],
         [row("d1","A",4),row("d2","B",3),row("d3","A",2),row("d4","D",1),row("d5","A",4)]),
        ([row("same","A",MAX),row("s2","A",MAX)],[row("same","A",MAX-1),row("d2","A",MAX)]),
        ([],[]),([], [row("x","A",1)]),
    ]
    for s,d in cases:
        result=oracle(s,d)
        for name,rows,matches in (("supply",s,"supply_id"),("demand",d,"demand_id")):
            rest={x["id"]:x["quantity"] for x in result[name+"_remaining"]}
            for v in rows:
                assert v["quantity"] == rest.get(v["id"],0)+sum(x["quantity"] for x in result["matches"] if x[matches]==v["id"])
        print(json.dumps(dict(input=dict(supply=s,demand=d),expected=result)))
