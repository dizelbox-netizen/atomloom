"""Independent check of the AtomLoom locked local MCP stdio subset."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile


VERSION = "2025-11-25"
APP = Path(__file__).resolve().parent.parent / "workbench-capacity-app"
MANIFEST_SHA = "c819978e4a170adcaa06d99050f1de288ad459837d0a670da3b1c6c042dad294"
LOCK_SHA = "8e99704acf2c12d8447015d440978ea88e648bbf88c06e42d4118838779916b5"
PLAN_SHA = "11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15"
MAX = (1 << 63) - 1
INPUT = {
    "window": {"start": 0, "end": 8},
    "capacity": MAX - 1,
    "demands": [{"start": 0, "end": 4, "units": MAX},
                {"start": 4, "end": 8, "units": MAX}],
}
RESULT_ROWS = [{"start": 0, "end": 8, "demand": MAX, "capacity": MAX - 1, "excess": 1}]
FRAME_BYTES = 1 << 20


def require(ok, diagnosis):
    if not ok:
        raise SystemExit(diagnosis)


def pin(raw):
    return hashlib.sha256(raw).hexdigest()


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError("duplicate object key")
        result[key] = value
    return result


def read_int(value):
    if len(value) > 20:
        raise ValueError("oversize integer")
    number = int(value)
    if not -(1 << 63) <= number <= MAX:
        raise ValueError("outside int64")
    return number


def reject_number(_):
    raise ValueError("noninteger JSON number")


def decode(raw):
    require(len(raw) <= FRAME_BYTES, "Oversize reply")
    try:
        return json.loads(raw, object_pairs_hook=unique_object, parse_int=read_int,
                          parse_float=reject_number, parse_constant=reject_number)
    except (ValueError, RecursionError):
        raise SystemExit("Bad JSON reply") from None


def frame(message):
    return json.dumps(message, ensure_ascii=False, separators=(",", ":")).encode("utf-8") + b"\n"


def request(identifier, method, params=None):
    value = {"jsonrpc": "2.0", "id": identifier, "method": method}
    if params is not None:
        value["params"] = params
    return frame(value)


def init(version=VERSION):
    return request("init", "initialize", {"protocolVersion": version,
                    "capabilities": {}, "clientInfo": {"name": "independent-fixture", "version": "1.0"}})


INITIALIZED = frame({"jsonrpc": "2.0", "method": "notifications/initialized"})


def session(argv, directory, *requests):
    # Fixed synthetic transcripts and a trusted executable. Child stdin reaches
    # EOF after the final frame. No listener or client dependency.
    return subprocess.run(argv, input=b"".join(requests), capture_output=True, cwd=directory,
                          timeout=15, check=False)


def replies(process, expected_ids):
    require(process.returncode == 0, "Native stdio session did not close cleanly")
    raw = process.stdout
    require(len(raw) <= FRAME_BYTES and (not raw or raw.endswith(b"\n")), "Bad reply framing")
    messages = [decode(line.decode("utf-8")) for line in raw.split(b"\n")[:-1]]
    require(len(messages) == len(expected_ids), "Unexpected extra or missing JSON-RPC reply")
    for msg, identifier in zip(messages, expected_ids, strict=True):
        require(type(msg) is dict and msg.get("jsonrpc") == "2.0"
                and type(msg.get("id")) is type(identifier) and msg["id"] == identifier
                and (msg.keys() == {"jsonrpc", "id", "result"}
                     or msg.keys() == {"jsonrpc", "id", "error"}),
                "Unexpected detached JSON-RPC envelope")
    return messages


def error(message, code):
    got = message.get("error")
    require(type(got) is dict and got.keys() == {"code", "message"}
            and type(got["code"]) is int and got["code"] == code
            and type(got["message"]) is str, "Wrong JSON-RPC refusal")


TOOL = "capacity_violations"
METHOD, PATH = "POST", "/api/violations"
OUTPUT = {"rows": RESULT_ROWS}


def argv(binary, manifest, lock, lock_pin=LOCK_SHA, plan_pin=PLAN_SHA):
    return [binary, "mcp-stdio-app", manifest, "--lock", lock, "--lock-sha256", lock_pin,
            "--tool", TOOL, METHOD, PATH, plan_pin]


def call(identifier, name=TOOL, arguments=INPUT):
    return request(identifier, "tools/call", {"name": name, "arguments": arguments})


def check_init(message):
    value = message.get("result")
    require(type(value) is dict and value.get("protocolVersion") == VERSION
            and type(value.get("capabilities")) is dict
            and set(value["capabilities"]) == {"tools"}
            and type(value["capabilities"]["tools"]) is dict
            and type(value.get("serverInfo")) is dict
            and all(type(value["serverInfo"].get(k)) is str and value["serverInfo"][k]
                    for k in ("name", "version")), "Missing pinned MCP version/tools capability")


def check_list(message):
    value = message.get("result")
    require(type(value) is dict and value.keys() == {"tools"}
            and type(value["tools"]) is list and len(value["tools"]) == 1
            and type(value["tools"][0]) is dict, "Expected a single configured tool")
    tool = value["tools"][0]
    req, out = tool.get("inputSchema"), tool.get("outputSchema")
    require(tool.get("name") == TOOL and type(req) is dict and type(out) is dict
            and req.get("type") == out.get("type") == "object"
            and req.get("additionalProperties") is False and out.get("additionalProperties") is False
            and sorted(req.get("required", ())) == ["capacity", "demands", "window"]
            and out.get("required") == ["rows"], "Wrong typed tool contract")
    parts = req.get("properties")
    rows = out.get("properties")
    require(type(parts) is dict and parts.keys() == {"capacity", "demands", "window"}
            and type(rows) is dict and rows.keys() == {"rows"}
            and parts["capacity"].get("type") == "integer"
            and parts["capacity"].get("maximum") == MAX
            and parts["demands"].get("type") == rows["rows"].get("type") == "array"
            and parts["window"].get("type") == "object", "Wrong parsed typed schema")


def check_success(message):
    result = message.get("result")
    require(type(result) is dict and set(result) in ({"content", "structuredContent"},
            {"content", "structuredContent", "isError"})
            and result.get("isError", False) is False, "Unexpected tool result shape")
    structured = result["structuredContent"]
    blocks = result["content"]
    require(type(blocks) is list and len(blocks) == 1 and type(blocks[0]) is dict
            and blocks[0].keys() == {"type", "text"} and blocks[0]["type"] == "text"
            and type(blocks[0]["text"]) is str, "Wrong fallback text content")
    require(structured == OUTPUT and decode(blocks[0]["text"]) == OUTPUT
            and all(type(v) is int for v in structured["rows"][0].values()),
            "Exact structured/text capacity result disagrees with oracle")


def check_tool_invalid(message):
    require(message.get("result") == {"content": [{"type": "text", "text": "invalid_input"}],
                                       "isError": True}, "Typed rejection revealed unexpected content")


def verify(binary, scratch):
    manifest, lock = APP / "app.json", APP / "app.lock.json"
    require(pin(manifest.read_bytes()) == MANIFEST_SHA and pin(lock.read_bytes()) == LOCK_SHA,
            "Fixture bytes differ from independently reviewed app")
    command = argv(binary, manifest, lock)
    response = replies(session(command, scratch,
                               request(0, "tools/list", {}),
                               init(), call("too-early"), INITIALIZED,
                               request("list", "tools/list", {}),
                               call("other", "capacity_profile"),
                               request("method", "resources/list", {}),
                               call("bad-schema", arguments={**INPUT, "capacity": "not-an-integer"}),
                               call(42)),
                       (0, "init", "too-early", "list", "other", "method", "bad-schema", 42))
    error(response[0], -32002)
    check_init(response[1])
    error(response[2], -32002)
    check_list(response[3])
    error(response[4], -32602)
    error(response[5], -32601)
    check_tool_invalid(response[6])
    check_success(response[7])

    duplicate = b'{"jsonrpc":"2.0","id":"dup","method":"tools/list","method":"tools/call"}\n'
    response = replies(session(command, scratch, init(), INITIALIZED, b'{invalid}\n', duplicate,
                               call("after-errors").replace(b"\n", b"\r\n")),
                       ("init", None, None, "after-errors"))
    check_init(response[0])
    error(response[1], -32700)
    error(response[2], -32600)
    check_success(response[3])

    # No initialize reply if startup rejects any separately reviewed identity.
    edited = scratch / "changed-app.json"
    edited.write_bytes(manifest.read_bytes() + b"\n")
    for stale in (argv(binary, edited, lock), argv(binary, manifest, lock, lock_pin="0" * 64),
                  argv(binary, manifest, lock, plan_pin="0" * 64)):
        process = session(stale, scratch, init())
        require(process.returncode != 0 and not process.stdout, "Stale reviewed identity started MCP")

    # Refuse oversized or incomplete framing, never dispatch a trailing call.
    for bad in (b" " * ((256 << 10) + 1) + b"\n", init().rstrip(b"\n")):
        process = session(command, scratch, bad)
        require(process.returncode != 0 and not process.stdout, "Bad physical framing was accepted")


if __name__ == "__main__":
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/trusted/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="atomloom-locked-mcp-") as tmp:
        verify(binary, Path(tmp))
    print("Locked MCP stdio: one reviewed tool, exact int64 in structured/text output, lifecycle and fail-closed boundaries verified.")
