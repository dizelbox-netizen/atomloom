"""Async ownership facade; private MCP framing remains in the sync session."""
from __future__ import annotations

import asyncio
from concurrent.futures import ThreadPoolExecutor
import threading
from typing import Any, Sequence

from . import EngineError
from ._pure_app_session import PureAppMethod, PureAppSession, _Path, _MAX_CALLS


class AsyncPureAppSession:
    """One owning event loop, one outstanding operation, explicit async context."""

    def __init__(self, binary: _Path, manifest: _Path, lock: _Path, *,
                 expect_binary: str, expect_manifest: str, expect_lock: str,
                 methods: Sequence[PureAppMethod], timeout: float = 10,
                 max_calls: int = _MAX_CALLS) -> None:
        # No worker, file I/O or process before the explicit enter. Only the
        # admitted worker constructs PureAppSession and owns the subprocess.
        if type(methods) not in (tuple, list) or not 1 <= len(methods) <= 2:
            raise EngineError("invalid_input")
        self._args=(binary,manifest,lock)
        self._kwargs=dict(expect_binary=expect_binary,expect_manifest=expect_manifest,
                          expect_lock=expect_lock,methods=tuple(methods),timeout=timeout,max_calls=max_calls)
        self._cancel=threading.Event()
        self._executor: ThreadPoolExecutor | None=None
        self._native: PureAppSession | None=None
        self._loop: asyncio.AbstractEventLoop | None=None
        self._busy=False
        self._used=False
        self._closed=False

    def _own(self):
        if self._loop is not asyncio.get_running_loop() or self._busy:
            raise EngineError("policy_denied")

    def _open_native(self):
        native=PureAppSession(*self._args,**self._kwargs)
        native._cancel_event=self._cancel
        self._native=native
        native.__enter__()

    def _call_native(self,name,inputs):
        assert self._native is not None
        return self._native.call(name,inputs)

    def _close_native(self):
        if self._native is not None:
            self._native.close()
            self._native=None

    def _submit(self,f,*args):
        assert self._loop is not None and self._executor is not None
        return self._loop.run_in_executor(self._executor,f,*args)

    @staticmethod
    async def _wait_terminal(future):
        """Wait despite repeated cancellation; report cancellation afterwards."""
        canceled=False
        while True:
            try:
                return await asyncio.shield(future),canceled
            except asyncio.CancelledError:
                canceled=True
                if future.done():
                    return future.result(),canceled

    async def _retire(self, *, cancel: bool):
        if self._closed:
            return False
        self._closed=True
        if cancel:
            self._cancel.set()
        ex=self._executor
        if ex is None:
            return False
        try:
            # Same single owner queues close only behind the in-flight
            # operation. No concurrent pipe action or process signal.
            _,interrupted=await self._wait_terminal(self._submit(self._close_native))
            return interrupted
        finally:
            # The terminal worker command has completed/reaped its child.
            # Never block the loop on the executor thread's final exit.
            ex.shutdown(wait=False,cancel_futures=True)
            self._executor=None

    async def __aenter__(self):
        if self._used or self._closed:
            raise EngineError("policy_denied")
        self._loop=asyncio.get_running_loop()
        self._used=self._busy=True
        future=None
        try:
            self._executor=ThreadPoolExecutor(max_workers=1,thread_name_prefix="atomloom-pure-app")
            future=self._submit(self._open_native)
            await asyncio.shield(future)
            return self
        except asyncio.CancelledError:
            self._cancel.set()
            # Consume the eventual exception; close is queued after this
            # ownership command, and a late success is still retired.
            if future is not None:
                try:
                    await self._wait_terminal(future)
                except BaseException:
                    pass
            await self._retire(cancel=True)
            raise
        except BaseException:
            if future is None and self._executor is not None:
                self._executor.shutdown(wait=False,cancel_futures=True)
                self._executor=None
            await self._retire(cancel=True)
            raise
        finally:
            self._busy=False

    async def call(self,name: str,inputs: dict[str,Any]) -> dict[str,Any]:
        self._own()
        if not self._used or self._closed:
            raise EngineError("policy_denied")
        self._busy=True
        future=None
        try:
            future=self._submit(self._call_native,name,inputs)
            return await asyncio.shield(future)
        except asyncio.CancelledError:
            self._cancel.set()
            if future is not None:
                try:
                    await self._wait_terminal(future)
                except BaseException:
                    pass
            await self._retire(cancel=True)
            raise
        finally:
            self._busy=False

    async def aclose(self):
        if self._loop is None:
            self._closed=True
            return
        self._own()
        if self._closed:
            return
        self._busy=True
        try:
            if await self._retire(cancel=False):
                raise asyncio.CancelledError
        finally:
            self._busy=False

    async def __aexit__(self,exc_type,exc,tb):
        await self.aclose()
