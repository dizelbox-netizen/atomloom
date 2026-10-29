#!/usr/bin/env python3
import urllib.request
UA={"User-Agent":"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) oms-assistant/1.0"}
URLS=[
"https://static-maps.yandex.ru/1.x/?ll=37.6053056,55.7652553&z=15&l=map&size=650,400&pt=37.6053056,55.7652553,pm2rdm",
"https://upload.wikimedia.org/wikipedia/commons/3/3f/Pushkin%27s_monument_April_1952.jpg",
]
for u in URLS:
    try:
        req=urllib.request.urlopen(urllib.request.Request(u,headers=UA),timeout=30)
        data=req.read(64)
        import imghdr
        print(req.status, imghdr.what(None,h=data), "OK", u[:80])
    except Exception as e:
        print("ERR", type(e).__name__, str(e)[:80], u[:80])
