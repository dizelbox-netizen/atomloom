"""Read provisional records from a caller-owned AtomLoom run-jsonl stream."""
from __future__ import annotations

from typing import Any, BinaryIO, Iterator, TypedDict

from . import EngineError, _decode_strict_json

MAX_JSONL_FRAME_BYTES = 1 << 20
MAX_JSONL_RECORDS = 1_000_000


class JSONLRecord(TypedDict):
    index: int
    outputs: dict[str, Any]


class JSONLFrameReader(Iterator[JSONLRecord]):
    """Single-pass bounded reader. It never owns or closes the byte stream."""

    def __init__(self, stream: BinaryIO, *, max_records: int):
        if (type(max_records) is not int or not 1 <= max_records <= MAX_JSONL_RECORDS
                or not callable(getattr(stream, "readline", None))
                or not callable(getattr(stream, "read", None))):
            raise EngineError("invalid_input")
        self._stream = stream
        self._maximum = max_records
        self._count = 0
        self._complete = False
        self._failure: str | None = None

    @property
    def complete(self) -> bool:
        """A validated terminal frame and EOF, not producer exit status."""
        return self._complete

    def _reject(self, code="invalid_engine_response"):
        self._failure = code
        raise EngineError(code) from None

    def __next__(self) -> JSONLRecord:
        if self._failure is not None:
            self._reject(self._failure)
        if self._complete:
            raise StopIteration
        try:
            line = self._stream.readline(MAX_JSONL_FRAME_BYTES + 1)
        except (OSError, ValueError):
            self._reject("transport_failed")
        if not isinstance(line, bytes) or not line:
            self._reject()
        if len(line) > MAX_JSONL_FRAME_BYTES:
            self._reject("output_limit")
        if not line.endswith(b"\n") or b"\r" in line:
            self._reject()
        try:
            frame = _decode_strict_json(line)
        except (ValueError, UnicodeError, RecursionError):
            self._reject()
        if not isinstance(frame, dict):
            self._reject()
        if frame.get("type") == "record":
            if (frame.keys() != {"type", "index", "outputs"}
                    or type(frame["index"]) is not int or frame["index"] != self._count
                    or not isinstance(frame["outputs"], dict)):
                self._reject()
            if self._count == self._maximum:
                self._reject("output_limit")
            self._count += 1
            return {"index": frame["index"], "outputs": frame["outputs"]}
        if (frame.get("type") != "complete" or frame.keys() != {"type", "records"}
                or type(frame["records"]) is not int or frame["records"] != self._count):
            self._reject()
        try:
            tail = self._stream.read(1)
        except (OSError, ValueError):
            self._reject("transport_failed")
        if not isinstance(tail, bytes) or tail:
            self._reject()
        self._complete = True
        raise StopIteration


def read_jsonl_frames(stream: BinaryIO, *, max_records: int) -> JSONLFrameReader:
    """Yield provisional records; the caller must still check process exit."""
    return JSONLFrameReader(stream, max_records=max_records)
