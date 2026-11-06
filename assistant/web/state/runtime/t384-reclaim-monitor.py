import json, time, urllib.request, urllib.error

BASE = 'http://127.0.0.1:8700'

def api(path, method='GET', body=None):
    h = dict()
    h['Content-Type'] = 'application/json'
    data = None
    if body is not None:
        data = json.dumps(body).encode()
    req = urllib.request.Request(BASE + path, data=data, headers=h, method=method)
    try:
        with urllib.request.urlopen(req, timeout=10) as r:
            return json.loads(r.read())
    except urllib.error.HTTPError as e:
        return dict(detail=str(e))

deadline = time.time() + 2400
while time.time() < deadline:
    t = api('/api/tasks/2026-11-03-T384')
    st = t.get('status')
    if st == 'open':
        r = api('/api/tasks/2026-11-03-T384/claim', 'POST', dict(agent='claude', lease_s=1800))
        print('claim after open:', r.get('status'), r.get('lease_until'), r.get('detail', ''), flush=True)
        break
    time.sleep(20)
else:
    print('timeout waiting for sweep', flush=True)
