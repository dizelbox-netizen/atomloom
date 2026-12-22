"""Standalone ASGI demo for host-approved, pinned local jobs; not a public service."""
from dataclasses import dataclass
import json
from types import MappingProxyType

from atomloom import AsyncEngine, EngineError


@dataclass(frozen=True)
class ApprovedJob:
    source: bytes
    job_sha256: str
    plan_sha256: str


def create_app(binary, approved):
    # The embedding host owns this fixed in-memory allowlist and the trusted CLI.
    jobs = MappingProxyType(dict(approved))
    engine = AsyncEngine(binary, parallelism=2)

    async def app(scope, receive, send):
        if scope.get("type") != "http":
            raise ValueError("in-process HTTP demo only")

        async def reply(status, body):
            data = json.dumps(body, separators=(",", ":")).encode("utf-8")
            await send({"type": "http.response.start", "status": status,
                        "headers": [(b"content-type", b"application/json"), (b"cache-control", b"no-store")]})
            await send({"type": "http.response.body", "body": data})

        path = scope.get("path", "")
        key = path.removeprefix("/jobs/")
        job = jobs.get(key) if path.startswith("/jobs/") else None
        if job is None:
            await reply(404, {"code": "not_found"})
            return
        if scope.get("method") != "POST":
            await reply(405, {"code": "method_not_allowed"})
            return
        event = await receive()
        if event.get("type") == "http.disconnect":
            return
        if (event.get("type") != "http.request" or event.get("body", b"")
                or event.get("more_body", False) or scope.get("query_string", b"")):
            await reply(400, {"code": "invalid_input"})
            return
        try:
            receipt = await engine.run_pinned_worker_job(
                job.source, expected_job=key, expected_sha256=job.job_sha256,
                expect_plan=job.plan_sha256,
            )
        except EngineError as exc:
            if exc.code == "conflict":
                await reply(409, {"code": "conflict"})
            else:
                await reply(503, {"code": "job_unavailable"})
            return
        await reply(200, receipt)

    return app
