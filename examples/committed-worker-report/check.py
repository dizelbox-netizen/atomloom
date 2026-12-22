"""Check a single exact Worker projection through real owned loopback HTTP."""
from contextlib import contextmanager
import http.client
import json
from pathlib import Path
import select
import subprocess
import sys
import tempfile

REPORT="498ed9c46e65d703b982cc7a4855923d1144bbc27ecc4de18305e33a66209d36"
WORKER="eead9ea8d2d54a83f1eba652d7d792d37b71c065b071dc27334367843e83784a"
TASK="724d989a565326817ec9c5c277ab2fcbb9c507cbc61dad34417e89fcec45c4d3"
JOB="report-fixture"
MAX=9223372036854775807
SENTINEL="unrelated-private-sentinel"


def require(ok,message):
    if not ok:
        raise SystemExit(message)


def main():
    require(len(sys.argv)==3,"usage: check.py /path/to/atomloom /path/to/worker-api")
    atomloom,api=(Path(a).resolve(strict=True) for a in sys.argv[1:])
    example=Path(__file__).resolve().parent
    with tempfile.TemporaryDirectory(prefix="atomloom-worker-report-proof-") as scratch:
        d=Path(scratch).resolve()
        queue=d/"queue"
        queue.mkdir(mode=0o700)
        job=d/"job.json"
        def stock(*args):
            child=subprocess.run([atomloom,*args],cwd=d,stdin=subprocess.DEVNULL,
                                 capture_output=True,check=False,timeout=15)
            require(child.returncode==0 and not child.stderr,"Stock CLI action refused")
            return json.loads(child.stdout)
        reviewed=stock("compile-text",example/"worker.loom")
        job.write_text(json.dumps({"schema":1,"id":JOB,"formula":reviewed,
                       "inputs":{"amount":MAX,"note":SENTINEL},"max_attempts":1}),encoding="utf-8")
        require(stock("queue-check-job","--job",job)=={"plan_sha256":WORKER,"task_sha256":TASK},
                "Worker no longer matches fixture review")
        require(stock("contract-text",example/"report.loom")["plan_hash"]==REPORT,
                "Report no longer matches fixture review")
        stock("queue-submit","--dir",queue,"--job",job)
        store=queue/"state.json"
        def argv(worker=WORKER,task=TASK,report=REPORT):
            return [api,queue,JOB,worker,task,report]

        refused=subprocess.run(argv(report="0"*64),cwd=d,capture_output=True,
                               stdin=subprocess.DEVNULL,timeout=10,check=False)
        require(refused.returncode and not refused.stdout and refused.stderr==b"conflict\n",
                "Wrong report plan bound or published a server")

        @contextmanager
        def opened(*args,**kw):
            p=subprocess.Popen(argv(*args,**kw),cwd=d,stdin=subprocess.DEVNULL,
                               stdout=subprocess.PIPE,stderr=subprocess.PIPE)
            try:
                ready,_,_=select.select([p.stdout],[],[],5)
                require(ready,"Loopback listener was not announced")
                line=p.stdout.readline(512)
                metadata=json.loads(line)
                host,port=metadata["addr"].rsplit(":",1)
                require(set(metadata)=={"addr"} and host=="127.0.0.1" and port.isascii() and port.isdigit()
                        and 0<int(port)<65536,"Report bound outside the fixture loopback")
                yield int(port)
            finally:
                if p.poll() is None:
                    p.terminate()
                try:
                    p.communicate(timeout=6)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.communicate(timeout=6)

        def get(port,status,expected,path="/api/report",method="GET",headers=None,body=None):
            before=store.read_bytes()
            conn=http.client.HTTPConnection("127.0.0.1",port,timeout=5)
            try:
                conn.request(method,path,headers=headers or {},body=body)
                r=conn.getresponse()
                raw=r.read(4097)
                require(r.status==status and (status==403 or r.getheader("Cache-Control")=="no-store")
                        and r.getheader("Content-Type").startswith("application/json"),
                        "Wrong local report status or cache policy")
                require(len(raw)<4097 and SENTINEL.encode() not in raw and b"internal_note" not in raw
                        and json.loads(raw)==expected,"Nonpublic data or wrong independent oracle")
            finally:
                conn.close()
            require(store.read_bytes()==before,"HTTP view mutated the Worker store")

        with opened() as port:
            get(port,202,{"state":"awaiting"})
            get(port,404,{"state":"not_found"},path="/api/report?job=other")
            get(port,404,{"state":"not_found"},path="/api/report?")
            get(port,404,{"state":"not_found"},path="/project")
            get(port,405,{"state":"method_not_allowed"},method="POST",body=b"{}")
            get(port,400,{"state":"invalid_request"},body=b"{}")
            get(port,403,{"error":"authority_denied"},headers={"Origin":"http://example.invalid"})
            r=stock("queue-run","--dir",queue,"--node","local-a","--limit","1")
            require(r=={"processed":1,"receipts":[{"job":JOB,"attempt":1,"status":"succeeded"}]},
                    "Synthetic Worker did not settle once")
            # The stored Worker output really contains the unrelated field.
            committed=stock("queue-result","--dir",queue,"--job",JOB)
            require(committed["result"]=={"count":MAX,"internal_note":SENTINEL},
                    "Synthetic stored result changed")
            get(port,200,{"state":"ready","report":{"count":MAX}})
            get(port,200,{"state":"ready","report":{"count":MAX}})
        for wrong in ({"task":"0"*64},{"worker":"0"*64}):
            with opened(**wrong) as port:
                get(port,409,{"state":"identity_mismatch"})
        require(stock("queue-run","--dir",queue,"--node","local-b","--limit","1")=={"processed":0,"receipts":[]},
                "Read-only HTTP generated new Worker work")
    print("Committed Worker report: exact loopback projection, awaiting/identity fences, and read-only state verified.")


if __name__=="__main__":
    main()
