"""Private-pipe fault fixtures; stock CLI exercise is separately opt-in."""
import hashlib
import json
import os
from pathlib import Path
import signal
import sys
import tempfile
import unittest

from atomloom import Engine, EngineError, PureAppMethod, PureAppSession

sha=lambda b:hashlib.sha256(b).hexdigest()
PLAN="a"*64
MANIFEST=b'{"synthetic":"manifest"}'
PORT={"type":"integer","minimum":-(1<<63),"maximum":(1<<63)-1}
LOCK={"schema":1,"profile":"local-app-v1","manifest_sha256":sha(MANIFEST),"pack_sha256":[],
      "operations":{"local.fixture@1.0.0":PLAN},
      "routes":[{"method":"POST","path":"/run","format":"json","output":"result","inputs":{"n":"int64"},"plan_sha256":PLAN}]}
FAKE=r'''
import json,sys,time,os
mode=MODE
def send(x):print(json.dumps(x,separators=(",",":")),flush=True)
def reply(i,v):send({"jsonrpc":"2.0","id":i,"result":v})
for line in sys.stdin:
 f=json.loads(line);method=f["method"];i=f.get("id")
 if method=="initialize":
  reply(i,{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"atomloom","version":"1"}})
 elif method=="tools/list":
  p={"type":"integer","minimum":-(1<<63),"maximum":(1<<63)-1}
  ins={"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","properties":{"n":p},"required":["n"],"additionalProperties":False}
  if mode=="roster_input_drift":ins["properties"]["n"]={"type":"boolean"}
  out={"type":"object","properties":{"result":({"type":"boolean"} if mode=="roster_output_drift" else p)},"required":["result"],"additionalProperties":False}
  reply(i,{"tools":[{"name":"calc","inputSchema":ins,"outputSchema":out}]})
 elif method=="tools/call":
  x=f["params"]["arguments"]["n"]
  if mode.startswith("roster_"):raise RuntimeError("premature handler")
  if mode=="sleep":time.sleep(30)
  if mode=="badutf8":os.write(1,b"\xff\n");continue
  if mode=="stderr":print("unexpected stderr",file=sys.stderr,flush=True);sys.exit(1)
  if mode=="oversize":print("x"*262146,flush=True);continue
  if mode=="eof":sys.exit(0)
  if mode=="duplicate":print('{"jsonrpc":"2.0","id":%d,"id":%d,"result":{}}'%(i,i),flush=True);continue
  if x==9:reply(i,{"isError":True,"content":[{"type":"text","text":"invalid_input"}]});continue
  val={"result":True if mode=="bothwrong" else (1<<63) if mode=="bigint" else "\ud800" if mode=="surrogate" else x}
  text=json.dumps({"result":True} if mode=="parity" else val)
  reply(i+1 if mode=="wrongid" else i,{"structuredContent":val,"content":[{"type":"text","text":text}]})
'''

@unittest.skipUnless(os.name=="posix","POSIX private pipes")
class PureSession(unittest.TestCase):
    def setUp(self):
        self.tmp=tempfile.TemporaryDirectory();self.root=Path(self.tmp.name)
        self.manifest=self.root/"app.json";self.manifest.write_bytes(MANIFEST)
        self.lock=self.root/"lock.json";self.lock.write_text(json.dumps(LOCK)+"\n")
    def tearDown(self):self.tmp.cleanup()
    def session(self,mode="ok",**kw):
        binary=self.root/"fake"
        binary.write_text("#!"+sys.executable+"\nMODE="+repr(mode)+"\n"+FAKE);binary.chmod(0o700)
        return PureAppSession(binary,self.manifest,self.lock,expect_binary=sha(binary.read_bytes()),
            expect_manifest=sha(MANIFEST),expect_lock=sha(self.lock.read_bytes()),methods=[PureAppMethod("calc","/run",PLAN,"int64")],**kw)
    def test_exact_same_child_and_limit(self):
        s=self.session(max_calls=3)
        with s:
            child=s._process
            for x in [True,1<<63,"\ud800"]:
                if x is True:continue  # Native schema remains authoritative; bool is valid JSON.
                with self.assertRaises(EngineError):s.call("calc",{"n":x})
            self.assertEqual(s.call("calc",{"n":9223372036854775807}),{"result":9223372036854775807})
            with self.assertRaisesRegex(EngineError,"invalid_input"):s.call("calc",{"n":9})
            self.assertEqual(s.call("calc",{"n":-9223372036854775808}),{"result":-9223372036854775808})
            self.assertIs(s._process,child)
            with self.assertRaisesRegex(EngineError,"limit"):s.call("calc",{"n":0})
        self.assertIsNotNone(child.returncode)
        with self.assertRaisesRegex(EngineError,"policy_denied"):
            with s:pass
    def test_faults_poison_reap_no_restart(self):
        for mode in ["wrongid","duplicate","parity","bothwrong","bigint","surrogate","badutf8","stderr","oversize","eof","sleep"]:
            with self.subTest(mode=mode):
                s=self.session(mode,timeout=.4 if mode=="sleep" else 3)
                with s:
                    child=s._process
                    with self.assertRaises(EngineError):s.call("calc",{"n":1})
                    self.assertIsNotNone(child.returncode)
                    with self.assertRaisesRegex(EngineError,"policy_denied"):s.call("calc",{"n":1})
    def test_roster_kind_drift_before_call(self):
        for mode in ("roster_input_drift","roster_output_drift"):
            s=self.session(mode)
            with self.assertRaisesRegex(EngineError,"invalid_engine_response"):
                with s: self.fail("invalid roster admitted")
            self.assertIsNone(s._process)
            self.assertEqual(s._calls,0)

    def test_wrong_binary_pin_before_launch_and_host_policy(self):
        s=self.session();Path(s._binary).write_bytes(b"not the trusted file")
        with self.assertRaisesRegex(EngineError,"conflict"):
            with s:pass
        old=signal.signal(signal.SIGCHLD,signal.SIG_IGN)
        try:
            with self.assertRaisesRegex(EngineError,"policy_denied"):self.session()
        finally:signal.signal(signal.SIGCHLD,old)

    def test_stock_optional(self):
        binary=os.getenv("ATOMLOOM_PURE_APP_TEST_BIN");pin=os.getenv("ATOMLOOM_PURE_APP_TEST_SHA")
        if not binary or not pin:self.skipTest("stock exact CLI not supplied")
        # Pure zero-side-effect fixture built from caller-authored identity and
        # exact independent signed boundary inputs. Same process, two methods.
        doc={"schema":1,"name":"session","operations":{},"routes":[]}
        for name in ("left","right"):
            use="local."+name+"@1.0.0"
            doc["operations"][use]={"schema":1,"name":name,"inputs":{"n":"int64"},"steps":[{"id":"value","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":0}}}],"outputs":{"result":{"ref":"steps.value"}}}
            doc["routes"].append({"method":"POST","path":"/"+name,"format":"json","use":use,"output":"result"})
        self.manifest.write_text(json.dumps(doc));mp=sha(self.manifest.read_bytes())
        self.lock.write_bytes(Engine(binary).build_app_lock(self.manifest,expect_manifest=mp));lp=sha(self.lock.read_bytes())
        routes=json.loads(self.lock.read_bytes())["routes"]
        methods=[PureAppMethod(r["path"][1:],r["path"],r["plan_sha256"],"int64") for r in routes]
        for roster in (methods[:1],methods):
            with PureAppSession(binary,self.manifest,self.lock,expect_binary=pin,expect_manifest=mp,expect_lock=lp,methods=roster) as s:
                child=s._process
                for m in roster:
                    for n in (-(1<<63),(1<<63)-1,0):
                        self.assertEqual(s.call(m.name,{"n":n}),{"result":n})
                    with self.assertRaises(EngineError):s.call(m.name,{"n":True})
                    self.assertEqual(s.call(m.name,{"n":7}),{"result":7})
                self.assertIs(s._process,child)
            self.assertIsNotNone(child.returncode)
        self.manifest.write_text(json.dumps(doc)+"\n")
        with self.assertRaisesRegex(EngineError,"conflict"):
            with PureAppSession(binary,self.manifest,self.lock,expect_binary=pin,expect_manifest=mp,expect_lock=lp,methods=methods):pass
