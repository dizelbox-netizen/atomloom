"""Opt-in, owned, bounded private-pipe session for one or two pure app routes."""
from __future__ import annotations

from dataclasses import dataclass
import hashlib
import json
import math
import os
import re
import selectors
import stat
import subprocess
import threading
import time
from typing import Any, Sequence

from . import EngineError, _SHA256, _app_contract_report, _contract_exact, _decode_strict_json, _strict_cli_error, _CONTRACT_KINDS
from ._bounded_cli import _NATIVE_ERRORS, require_owned_service_host
from ._pinned_app_lock import app_lock_artifact

_FRAME = 256 << 10
_MAX_CALLS = 252  # Three handshake frames + 252 calls < native 256-frame limit.
_MAX_STDERR = 8 << 10
_VERSION = "2025-11-25"
_NAME = re.compile(r"[A-Za-z0-9_.-]{1,128}")
_ROUTE = re.compile(r"/(?:[A-Za-z0-9_-]+(?:/[A-Za-z0-9_-]+)*)?")
_Path = str | os.PathLike[str]


@dataclass(frozen=True)
class PureAppMethod:
    """Caller-pinned JSON POST route, published inside a private session only."""
    name: str
    path: str
    plan_sha256: str
    output_kind: str  # Independently reviewed contract output kind; lock omits it.


def _pin(v):
    return type(v) is str and _SHA256.fullmatch(v) is not None


def _path(v):
    try:
        p = os.fspath(v)
        if type(p) is not str or not os.path.isabs(p) or len(os.fsencode(p)) > 4096 or "\x00" in p:
            raise ValueError
        return p
    except (TypeError, ValueError, OSError):
        raise EngineError("invalid_input") from None


def _check_cancel(cancel: threading.Event | None) -> None:
    if cancel is not None and cancel.is_set():
        raise EngineError("canceled")


def _read_pinned(p: str, expected: str, limit: int, *, retain: bool, cancel: threading.Event | None = None) -> bytes:
    """Only explicit regular local files. Paths must remain caller-controlled."""
    _check_cancel(cancel)
    try:
        fd = os.open(p, os.O_RDONLY | os.O_NONBLOCK)
        with os.fdopen(fd, "rb") as f:
            before = os.fstat(f.fileno())
            if not stat.S_ISREG(before.st_mode) or before.st_size > limit:
                raise EngineError("limit")
            h = hashlib.sha256()
            total = 0
            chunks = []
            while chunk := f.read(min(65536, limit-total+1)):
                _check_cancel(cancel)
                total += len(chunk)
                if total > limit:
                    raise EngineError("limit")
                h.update(chunk)
                if retain:
                    chunks.append(chunk)
            _check_cancel(cancel)
            after = os.fstat(f.fileno())
            if (before.st_size != total or before.st_size != after.st_size or
                    before.st_mtime_ns != after.st_mtime_ns or h.hexdigest() != expected):
                raise EngineError("conflict")
            return b"".join(chunks)
    except OSError:
        raise EngineError("source_unavailable") from None


def _shape(v: Any) -> None:
    """Bound depth/entries before serialization, reject lone Unicode surrogates."""
    work = [(v, 0)]
    count = 0
    size = 0
    while work:
        x, depth = work.pop()
        count += 1
        if count > 65536 or depth > 48:
            raise ValueError
        if type(x) is dict:
            if len(x) > 65536 or len(work)+len(x)*2 > 65536:
                raise ValueError
            for k, y in x.items():
                if type(k) is not str:
                    raise ValueError
                work.extend(((k, depth+1), (y, depth+1)))
        elif type(x) is list:
            if len(x) > 65536 or len(work)+len(x) > 65536:
                raise ValueError
            work.extend((y, depth+1) for y in x)
        elif type(x) is str:
            if len(x) > _FRAME:
                raise ValueError
            size += len(x.encode("utf-8"))
        elif type(x) is int:
            if not -(1 << 63) <= x < (1 << 63):
                raise ValueError
        elif x is not None and type(x) is not bool:
            raise ValueError
        if size > _FRAME:
            raise ValueError


def _wire(v: dict) -> bytes:
    try:
        _shape(v)
        raw = json.dumps(v, ensure_ascii=False, allow_nan=False, separators=(",", ":")).encode("utf-8")
        if len(raw) > _FRAME:
            raise EngineError("limit")
        return raw+b"\n"
    except (TypeError, ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_input") from None


def _decoded(raw: bytes):
    try:
        x = _decode_strict_json(raw)
        _shape(x)
        return x
    except (ValueError, UnicodeError, RecursionError):
        raise EngineError("invalid_engine_response") from None


_KINDS_BY_SCHEMA = dict(zip(("bool","string","null","array","object","int64","records","money"), _CONTRACT_KINDS))


def _schema_kind(schema):
    for kind, shape in _KINDS_BY_SCHEMA.items():
        if _contract_exact(schema, shape):
            return kind
    # The existing full AppContract verifier has already checked these guards.
    if type(schema) is dict and schema.get("type")=="array" and "maxItems" in schema:
        return "records"
    if type(schema) is dict and schema.get("type")=="object" and "properties" in schema:
        return "object"
    _bad()


def _value_matches(value, schema):
    # Schema is a trusted, validated member of the narrow native contract
    # profile, not arbitrary caller JSON Schema.
    kind=schema["type"]
    if type(kind) is list:
        if value is None:
            return kind[1]=="null"
        kind=kind[0]
    if kind=="null":return value is None
    if kind=="boolean":return type(value) is bool
    if kind=="integer":return type(value) is int and -(1<<63)<=value<(1<<63)
    if kind=="string":
        return type(value) is str and ("pattern" not in schema or re.fullmatch(r"[A-Z]{3}",value) is not None)
    if kind=="array":
        return (type(value) is list and len(value)<=schema.get("maxItems",65536) and
                ("items" not in schema or all(_value_matches(x,schema["items"]) for x in value)))
    if kind=="object":
        return (type(value) is dict and ("properties" not in schema or
                value.keys()==schema["properties"].keys() and all(_value_matches(value[k],v) for k,v in schema["properties"].items())))
    return False


def _bad():
    raise EngineError("invalid_engine_response")


class PureAppSession:
    """Single-owner, single-use synchronous session. Open explicitly with 'with'."""

    def __init__(self, binary: _Path, manifest: _Path, lock: _Path, *,
                 expect_binary: str, expect_manifest: str, expect_lock: str,
                 methods: Sequence[PureAppMethod], timeout: float = 10,
                 max_calls: int = _MAX_CALLS) -> None:
        require_owned_service_host()
        if (not all(_pin(x) for x in (expect_binary, expect_manifest, expect_lock)) or
                type(timeout) not in (int, float) or not math.isfinite(timeout) or not 0 < timeout <= 300 or
                type(max_calls) is not int or not 1 <= max_calls <= _MAX_CALLS):
            raise EngineError("invalid_input")
        if type(methods) not in (list, tuple) or not 1 <= len(methods) <= 2:
            raise EngineError("invalid_input")
        methods = tuple(methods)
        for m in methods:
            if (type(m) is not PureAppMethod or type(m.name) is not str or not _NAME.fullmatch(m.name) or
                    type(m.path) is not str or len(m.path)>200 or not _ROUTE.fullmatch(m.path) or not _pin(m.plan_sha256) or
                    type(m.output_kind) is not str or m.output_kind not in _KINDS_BY_SCHEMA):
                raise EngineError("invalid_input")
        if len({m.name for m in methods}) != len(methods) or len({m.path for m in methods}) != len(methods):
            raise EngineError("invalid_input")
        self._binary, self._manifest, self._lock = map(_path, (binary, manifest, lock))
        self._pins = expect_binary, expect_manifest, expect_lock
        self._methods = tuple(sorted(methods, key=lambda m: m.name))
        self._timeout, self._max_calls = float(timeout), max_calls
        self._calls, self._next_id = 0, 0
        self._process: subprocess.Popen | None = None
        self._owner = threading.get_ident()
        self._opened = self._closed = self._busy = False
        self._routes: dict[str, dict] = {}
        self._output_schemas: dict[str, dict] = {}
        self._cancel_event: threading.Event | None = None

    def _own(self):
        if threading.get_ident() != self._owner or self._busy:
            raise EngineError("policy_denied")

    def __enter__(self):
        self._own()
        if self._opened or self._closed:
            raise EngineError("policy_denied")
        self._opened = self._busy = True
        try:
            require_owned_service_host()
            binary_pin, manifest_pin, lock_pin = self._pins
            raw = _read_pinned(self._lock, lock_pin, _FRAME, retain=True, cancel=self._cancel_event)
            app_lock_artifact(raw, manifest_pin, [])
            lock = _decoded(raw)
            for m in self._methods:
                matches = [r for r in lock["routes"] if r["method"]=="POST" and r["path"]==m.path and r["format"]=="json"]
                if len(matches)!=1 or matches[0]["plan_sha256"]!=m.plan_sha256:
                    raise EngineError("conflict")
                self._routes[m.name]=matches[0]
            # Validate caller binary SHA before any execution. Native rebuilds the
            # manifest and checks the exact raw lock again before reading stdio.
            _read_pinned(self._binary, binary_pin, 256 << 20, retain=False, cancel=self._cancel_event)
            _check_cancel(self._cancel_event)
            args = [self._binary, "mcp-stdio-app", self._manifest, "--lock", self._lock, "--lock-sha256", lock_pin]
            for m in self._methods:
                args.extend(("--pure-tool",m.name,"POST",m.path,m.plan_sha256))
            deadline = time.monotonic()+self._timeout
            try:
                self._process=subprocess.Popen(args,stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.PIPE,bufsize=0)
            except OSError:
                raise EngineError("engine_unavailable") from None
            p=self._process
            for f in (p.stdin,p.stdout,p.stderr):
                assert f is not None
                os.set_blocking(f.fileno(),False)
            init=self._request("initialize",{"protocolVersion":_VERSION,"capabilities":{},
                "clientInfo":{"name":"atomloom-python","version":"1"}},deadline)
            if not _contract_exact(init,{"protocolVersion":_VERSION,"capabilities":{"tools":{}},"serverInfo":{"name":"atomloom","version":"1"}}):
                _bad()
            notify=_wire({"jsonrpc":"2.0","method":"notifications/initialized"})
            roster=self._request("tools/list",{},deadline,prefix=notify)
            self._check_roster(roster)
            _check_cancel(self._cancel_event)
            return self
        except BaseException:
            self._close(False)
            raise
        finally:
            self._busy=False

    def _check_roster(self, result):
        if type(result) is not dict or result.keys()!={"tools"} or type(result["tools"]) is not list:
            _bad()
        tools=result["tools"]
        if len(tools)!=len(self._methods):
            _bad()
        routes=[]
        for m,t in zip(self._methods,tools):
            if type(t) is not dict or t.keys()!={"name","inputSchema","outputSchema"} or t["name"]!=m.name:
                _bad()
            route=self._routes[m.name]; out=route["output"]
            schema=t["outputSchema"]; ins=t["inputSchema"]
            if (type(schema) is not dict or schema.keys()!={"type","properties","required","additionalProperties"} or
                    schema["type"]!="object" or schema["required"]!=[out] or schema["additionalProperties"] is not False or
                    type(schema["properties"]) is not dict or schema["properties"].keys()!={out} or
                    type(ins) is not dict or type(ins.get("properties")) is not dict or ins["properties"].keys()!=route["inputs"].keys()):
                _bad()
            routes.append({"method":"POST","path":m.path,"request_encoding":"json_body","response_media_type":"application/json",
                "plan_hash":m.plan_sha256,"input_schema":ins,"output_schema":schema["properties"][out]})
        try:
            _app_contract_report({"contract_version":1,"name":"pinned-pure-session","routes":routes})
        except (KeyError, TypeError, ValueError, RecursionError):
            _bad()
        for m, route in zip(self._methods,routes):
            pinned=self._routes[m.name]
            if any(_schema_kind(shape)!=pinned["inputs"][name]
                   for name,shape in route["input_schema"]["properties"].items()):
                _bad()
            schema=route["output_schema"]
            if _schema_kind(schema)!=m.output_kind:
                _bad()
            self._output_schemas[m.name]=schema

    def _request(self, method, params, deadline, *, prefix=b""):
        _check_cancel(self._cancel_event)
        i=self._next_id
        payload=_wire({"jsonrpc":"2.0","id":i,"method":method,"params":params})
        self._next_id+=1
        try:
            raw=self._exchange(prefix+payload,deadline)
        except OSError:
            raise EngineError("transport_failed") from None
        r=_decoded(raw)
        if (type(r) is not dict or r.keys()!={"jsonrpc","id","result"} or r["jsonrpc"]!="2.0" or
                type(r["id"]) is not int or r["id"]!=i or type(r["result"]) is not dict):
            _bad()
        return r["result"]

    def _exchange(self, payload, deadline):
        p=self._process
        assert p is not None and p.stdin is not None and p.stdout is not None and p.stderr is not None
        body=memoryview(payload)
        out, err=bytearray(),bytearray()
        input_incomplete=False
        with selectors.DefaultSelector() as sel:
            sel.register(p.stdin,selectors.EVENT_WRITE)
            sel.register(p.stdout,selectors.EVENT_READ,"out")
            sel.register(p.stderr,selectors.EVENT_READ,"err")
            while True:
                _check_cancel(self._cancel_event)
                remain=deadline-time.monotonic()
                if remain<=0:
                    raise EngineError("deadline")
                events=sel.select(min(remain,.05) if self._cancel_event is not None else remain)
                _check_cancel(self._cancel_event)
                for key,flag in events:
                    if flag==selectors.EVENT_WRITE:
                        try:
                            n=os.write(key.fd,body[:8192]);body=body[n:]
                        except BlockingIOError:
                            continue
                        except BrokenPipeError:
                            # Native can reject pins before consuming any frame.
                            body=body[len(body):]
                            input_incomplete=True
                        if not body:
                            sel.unregister(p.stdin)
                        continue
                    dest,limit=(out,_FRAME+1) if key.data=="out" else (err,_MAX_STDERR)
                    try:
                        chunk=os.read(key.fd,min(8192,limit-len(dest)+1))
                    except BlockingIOError:
                        continue
                    if not chunk:
                        sel.unregister(key.fileobj)
                        continue
                    dest.extend(chunk)
                    if len(dest)>limit:
                        raise EngineError("output_limit")
                if b"\n" in out:
                    if body or input_incomplete or err or out.count(b"\n")!=1 or not out.endswith(b"\n"):
                        _bad()
                    if time.monotonic()>=deadline:
                        raise EngineError("deadline")
                    return bytes(out[:-1])
                # EOF on both reply/error streams (do not wait for an arbitrary child).
                keys=sel.get_map()
                if p.stdout.fileno() not in keys and p.stderr.fileno() not in keys:
                    if not out and err:
                        raise _strict_cli_error(bytes(err))
                    _bad()

    def call(self, name: str, inputs: dict[str, Any]) -> dict[str, Any]:
        """Explicit one pure call; native tool errors are not retried."""
        self._own()
        if not self._opened or self._closed or self._process is None:
            raise EngineError("policy_denied")
        if type(name) is not str or name not in self._routes or type(inputs) is not dict:
            raise EngineError("invalid_input")
        if self._calls>=self._max_calls:
            raise EngineError("limit")
        # Reject local malformed inputs before any write; do not consume a frame.
        params={"name":name,"arguments":inputs}
        _wire({"jsonrpc":"2.0","id":self._next_id,"method":"tools/call","params":params})
        self._busy=True
        self._calls+=1
        try:
            result=self._request("tools/call",params,time.monotonic()+self._timeout)
            if result.keys()=={"isError","content"} and result["isError"] is True:
                content=result["content"]
                if (type(content) is list and len(content)==1 and type(content[0]) is dict and
                    content[0].keys()=={"type","text"} and content[0]["type"]=="text" and
                    type(content[0]["text"]) is str and content[0]["text"] in _NATIVE_ERRORS):
                    raise _ToolRefused(content[0]["text"])
                _bad()
            if result.keys()!={"structuredContent","content"}:
                _bad()
            val=result["structuredContent"]; content=result["content"]
            if (type(val) is not dict or val.keys()!={self._routes[name]["output"]} or
                    type(content) is not list or len(content)!=1 or type(content[0]) is not dict or
                    content[0].keys()!={"type","text"} or content[0]["type"]!="text" or type(content[0]["text"]) is not str):
                _bad()
            if not _contract_exact(val,_decoded(content[0]["text"].encode("utf-8"))):
                _bad()
            if not _value_matches(val[self._routes[name]["output"]],self._output_schemas[name]):
                _bad()
            _check_cancel(self._cancel_event)
            return val
        except _ToolRefused as e:
            raise EngineError(str(e)) from None
        except BaseException:
            self._close(False)
            raise
        finally:
            self._busy=False

    def _close(self, graceful):
        self._closed=True
        p=self._process
        self._process=None
        if p is None:
            return
        try:
            if p.stdin is not None:
                p.stdin.close()
            if graceful:
                try:
                    p.wait(timeout=.5)
                    return
                except subprocess.TimeoutExpired:
                    pass
            if p.returncode is None:
                p.terminate()
                try:
                    p.wait(timeout=.5)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()
        finally:
            # No child group or arbitrary PID is signaled. Popen owns only
            # the trusted native direct process; pure routes create no helpers.
            if p.returncode is None:
                p.kill()
                p.wait()
            for f in (p.stdout,p.stderr):
                if f is not None:
                    f.close()

    def close(self):
        self._own()
        self._close(True)

    def __exit__(self, exc_type, exc, tb):
        self.close()


class _ToolRefused(Exception):
    pass
