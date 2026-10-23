#!/usr/bin/env python3
import urllib.request, sys
UA = {"User-Agent": "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) oms-assistant/1.0"}
URLS = [
"https://thumb.wikimedia.org/wikipedia/commons/thumb/4/43/20250803_Pushkinskaya_square._Tverskaya_street._Moscow.jpg/SIZEPX-20250803_Pushkinskaya_square._Tverskaya_street._Moscow.jpg",
"https://thumb.wikimedia.org/wikipedia/commons/thumb/c/c4/Pushkinskaya_2024_1.jpg/SIZEPX-Pushkinskaya_2024_1.jpg",
"https://thumb.wikimedia.org/wikipedia/commons/thumb/0/07/Tram_on_Pushkinskaya_Square_1935.jpg/SIZEPX-Tram_on_Pushkinskaya_Square_1935.jpg",
"https://upload.wikimedia.org/wikipedia/commons/4/43/20250803_Pushkinskaya_square._Tverskaya_street._Moscow.jpg",
]
for u in URLS:
    try:
        r = urllib.request.Request(u, headers=UA)
        req = urllib.request.urlopen(r, timeout=30)
        data = req.read(64)
        import imghdr
        kind = imghdr.what(None, h=data)
        print(req.status, kind, "OK", u[:90])
    except Exception as e:
        print("ERR", type(e).__name__, str(e)[:90], u[:90])
