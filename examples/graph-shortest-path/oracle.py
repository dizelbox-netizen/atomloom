"""Independent exhaustive small-graph simple-path oracle."""
import itertools
import json


def oracle(nodes, edges, start, target):
    ids = {n["id"] for n in nodes}
    assert len(ids) == len(nodes) and {start,target} <= ids
    links = {(e["from"],e["to"]) for e in edges}
    assert len(links) == len(edges) and all(set(edge) <= ids for edge in links)
    if start == target:
        return dict(found=True,path=[start],hops=0)
    for k in range(len(ids)-1):
        candidates = [(start,*middle,target) for middle in itertools.permutations(ids-{start,target},k)]
        possible = [p for p in candidates if all(e in links for e in zip(p,p[1:]))]
        if possible:
            path = list(min(possible))
            return dict(found=True,path=path,hops=len(path)-1)
    return dict(found=False,path=[],hops=0)


if __name__ == "__main__":
    nodes=[dict(id=k,duration=0) for k in ("s","b","a","z","alone")]
    edges=[dict(zip(("from","to"),e)) for e in (("s","b"),("b","z"),("s","a"),("a","z"),("z","s"),("s","s"))]
    for n,e,t in [(nodes,edges,"z"),(nodes[::-1],edges[::-1],"z"),(nodes,edges,"alone"),
                  (nodes,edges,"s"),(nodes,edges+[{"from":"s","to":"z"}],"z")]:
        inputs=dict(nodes=n,edges=e,start="s",target=t)
        print(json.dumps(dict(input=inputs,expected=oracle(**inputs))))
    tnodes=[dict(id=k,duration=0) for k in ("s","A","B","a","z","t")]
    tedges=[dict(zip(("from","to"),e)) for e in (("s","B"),("B","a"),("a","t"),("s","A"),("A","z"),("z","t"),("B","z"))]
    inputs=dict(nodes=tnodes,edges=tedges,start="s",target="t")
    path=oracle(**inputs)
    assert path==dict(found=True,path=["s","A","z","t"],hops=3)
    print(json.dumps(dict(input=inputs,expected=path)))
