"""Exercise the ASGI protocol in-process with the installed SDK and stock CLI."""
import asyncio
from dataclasses import replace
from hashlib import sha256
import json
from pathlib import Path
import runpy
import sys

HERE = Path(__file__).resolve().parent
FIXTURES = HERE.parent / "queued-pure-flow"
bridge = runpy.run_path(str(HERE / "bridge.py"))
ApprovedJob, create_app = bridge["ApprovedJob"], bridge["create_app"]
PINS = {
    "max-boundary": ("c94389759000cdef4d24aaa6b790ebdc19834702757c127d9581a29b93f55ffc",
                     "651d26a884c033f50eb4331788674c23c6b3a234d22b9a8d616c47b9f1ad9545"),
    "min-boundary": ("82444ba508441ddbfad27c962ca98c2e42adb4c73f54f1db62d21e52cd2f35f4",
                     "9d3b48a24aa08f61653bd9f22c87ac022d0907475fd66dc3b2bcd37c85943544"),
}


async def request(app, key, *, method="POST", body=b"", query=b"", more=False):
    events = []
    read = False

    async def receive():
        nonlocal read
        assert not read, "body should not be buffered"
        read = True
        return {"type": "http.request", "body": body, "more_body": more}

    async def send(event):
        events.append(event)

    path = "/jobs/" + key
    await asyncio.wait_for(app({"type": "http", "method": method, "path": path,
                                "raw_path": path.encode(), "root_path": "", "query_string": query,
                                "scheme": "http", "http_version": "1.1", "headers": [],
                                "asgi": {"version": "3.0"}}, receive, send), 10)
    assert [event["type"] for event in events] == ["http.response.start", "http.response.body"]
    assert (b"cache-control", b"no-store") in events[0]["headers"]
    return events[0]["status"], json.loads(events[1]["body"])


async def verify(binary):
    trusted = {}
    for key, pins in PINS.items():
        with (FIXTURES / f"{key}.json").open("rb") as stream:
            raw = stream.read(4097)
        assert len(raw) <= 4096 and sha256(raw).hexdigest() == pins[0]
        trusted[key] = ApprovedJob(raw, *pins)
    app = create_app(binary, trusted)
    max_job, min_job = trusted["max-boundary"], trusted["min-boundary"]
    # Mutation of the host input mapping after application construction has no effect.
    trusted["max-boundary"] = min_job
    receipts = await asyncio.gather(request(app, "max-boundary"), request(app, "min-boundary"),
                                    request(app, "unknown"), request(app, "max-boundary", method="GET"))
    assert receipts == [
        (200, {"job": "max-boundary", "sha256": max_job.job_sha256,
               "plan_sha256": max_job.plan_sha256, "outputs": {"result": (1 << 63)-1}}),
        (200, {"job": "min-boundary", "sha256": min_job.job_sha256,
               "plan_sha256": min_job.plan_sha256, "outputs": {"result": -(1 << 63)}}),
        (404, {"code": "not_found"}), (405, {"code": "method_not_allowed"}),
    ]
    for options in ({"body": b'{"plan":"untrusted"}'}, {"query": b"plan=untrusted"}, {"more": True}):
        assert await request(app, "min-boundary", **options) == (400, {"code": "invalid_input"})
    # Byte drift is rejected even with a nonexistent executable. Plan drift with
    # the exact original bytes is rejected by the real stock CLI.
    changed = create_app(binary.with_name("not-a-fixture-binary"), {
        "max-boundary": replace(max_job, source=max_job.source + b" "),
    })
    assert await request(changed, "max-boundary") == (409, {"code": "conflict"})
    stale = create_app(binary, {"max-boundary": replace(max_job, plan_sha256="0" * 64)})
    assert await request(stale, "max-boundary") == (409, {"code": "conflict"})


if __name__ == "__main__":
    asyncio.run(verify(Path(sys.argv[1]).resolve(strict=True)))
    print("ASGI pinned jobs: exact receipts for concurrent signed boundaries; byte/plan drift rejected.")
