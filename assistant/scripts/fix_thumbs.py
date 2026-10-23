#!/usr/bin/env python3
import json, subprocess, urllib.parse, sys
UA='Mozilla/5.0'
def api(titles):
    params={"action":"query","titles":"|".join(titles),"prop":"imageinfo","iiprop":"url|size","iiurlwidth":"1280","format":"json"}
    u="https://commons.wikimedia.org/w/api.php?"+urllib.parse.urlencode(params)
    out=subprocess.run(["curl","-s","-A",UA,u],capture_output=True,text=True,timeout=60)
    try: d=json.loads(out.stdout)
    except Exception: return {}
    res={}
    for p in d.get("query",{}).get("pages",{}).values():
        info=p.get("imageinfo") or []
        if info:
            res[p.get("title","")]={"thumb":info[0].get("thumburl") or info[0].get("url"),"full":info[0].get("url")}
    return res
titles=["File:Pushkin's monument April 1952.jpg","File:Moscow, Strastnoy Boulevard and Petrovka 34.jpg","File:Strastnoy Boulevard 9 and 10, October 2011.jpg","File:Страстной бульвар, Москва - Strastnoy Boulevard, Moscow.jpg","File:Страстной бульвар, Москва - Strastnoy Boulevard, Moscow 1.jpg"]
import json as J
print(J.dumps(api(titles),ensure_ascii=False,indent=1))
