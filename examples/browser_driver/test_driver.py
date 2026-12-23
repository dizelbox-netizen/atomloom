"""Protocol/fixture admission tests: no real socket or browser is opened."""
from contextlib import ExitStack
from email.message import Message
import importlib.util
from io import BytesIO
import json
from pathlib import Path
import unittest

spec = importlib.util.spec_from_file_location("fixture_driver", Path(__file__).with_name("driver.py"))
driver = importlib.util.module_from_spec(spec)
spec.loader.exec_module(driver)
URL = "http://127.0.0.1:32100/item"


def command(op, url=URL):
    row = {"op": op, "url": url}
    if op in driver.TARGETS:
        row["selector"], row["text"] = driver.TARGETS[op]
    return (json.dumps(row) + "\n").encode()


class StubPage:
    def __init__(self, calls, opening):
        self.calls = calls
        self.calls.append(opening)

    def button(self):
        self.calls.append("button")
        return True

    def click(self):
        self.calls.append("click")
        return True

    def matches(self):
        self.calls.append("matches")
        return False


class RefusingClickPage(StubPage):
    def click(self):
        self.calls.append("click")
        raise RuntimeError("CANARY-private-diagnostic")


class BrowserDriverTest(unittest.TestCase):
    def session(self, stack, calls, backend=StubPage):
        def read(port):
            calls.append(("get", port))
            return b"fixture"

        def page(_stack, url, html):
            return backend(calls, ("open", url, html))

        return driver.Session(stack, read, page)

    def serve(self, raw, backend=StubPage):
        out = BytesIO()
        calls = []
        with ExitStack() as stack:
            code = driver.serve(BytesIO(raw), out, self.session(stack, calls, backend))
        return code, out.getvalue(), calls

    def test_fixture_workflow_and_exact_proof(self):
        code, out, calls = self.serve(b"".join(command(op) for op in ("open", "button", "click", "matches")))
        self.assertEqual(code, 0)
        self.assertEqual(out, b'{"ok":true,"value":true}\n'*3 + b'{"ok":true,"value":false}\n')
        self.assertEqual(calls, [("get", 32100), ("open", URL, b"fixture"), "button", "click", "matches"])
        code, out, calls = self.serve(command("open") + command("matches"))
        self.assertEqual(code, 0)
        self.assertEqual(calls, [("get", 32100), ("open", URL, b"fixture"), "matches"])

    def test_first_refusal_never_reads_or_launches(self):
        for raw in (
            command("open", "http://127.0.0.1:0123/item"),
            command("open", "http://127.0.0.1:65536/item"),
            command("open", "http://localhost:123/item"),
            command("open", "http://127.0.0.1:123/item?"),
            command("open", "http://127.0.0.1:123/item#local"),
            command("open", "http://127.0.0.1:123/item/"),
            command("open", "http://127.0.0.1:123/%69tem"),
            command("open", "http://127.0.0.1:123@localhost/item"),
            command("open", "https://127.0.0.1:123/item"),
            command("open", "http://[::1]:123/item"),
            command("open", "http://127.0.0.1:123/item\n"),
            command("open")[:-1], command("matches"), command("click"),
            b'{"op":"open","op":"open","url":"' + URL.encode() + b'"}\n',
            command("open").replace(b"}", b',"extra":"private"}'),
            b"\xff\n", b" " * driver.MAX_LINE + b"\n",
        ):
            with self.subTest(raw=raw[:128]):
                self.assertEqual(self.serve(raw), (1, b'{"ok":false}\n', []))

    def test_session_and_click_are_single_use(self):
        prefix = command("open") + command("button")
        for tail in (command("open"), command("click", "http://127.0.0.1:32200/item"),
                     command("click").replace(b"#finish", b"#else"),
                     command("click").replace(b"Finish", b"Other")):
            code, out, calls = self.serve(prefix + tail)
            self.assertEqual(code, 1)
            self.assertTrue(out.endswith(b'{"ok":false}\n'))
            self.assertNotIn("click", calls)
            self.assertEqual(calls.count(("get", 32100)), 1)
        code, _, calls = self.serve(prefix + command("click") + command("click"))
        self.assertEqual((code, calls.count("click")), (1, 1))
        code, out, calls = self.serve(prefix + command("click") + command("matches"), RefusingClickPage)
        self.assertEqual(code, 1)
        self.assertTrue(out.endswith(b'{"ok":false}\n'))
        self.assertNotIn(b"CANARY", out)
        self.assertNotIn("matches", calls)
        self.assertEqual(calls.count("click"), 1)

    def test_transport_never_retries_or_redirects(self):
        class Response:
            def __init__(self, status, items, raw):
                self.status, self.raw = status, raw
                self.headers = Message()
                for key, value in items:
                    self.headers[key] = value

            def read(self, n):
                return self.raw[:n]

        normal = [("Content-Type", "text/html"), ("Content-Length", "2")]
        samples = [
            (200, normal, b"ok", True), (302, normal + [("Location", "/else")], b"ok", False),
            (200, normal + [("Location", "/else")], b"ok", False),
            (200, normal + [("Set-Cookie", "test=1")], b"ok", False),
            (200, normal + [("Transfer-Encoding", "chunked")], b"ok", False),
            (200, normal + [("Content-Encoding", "gzip")], b"ok", False),
            (200, normal + [("Content-Length", "2")], b"ok", False),
            (200, normal + [("Content-Type", "text/html")], b"ok", False),
            (200, [("Content-Type","text/html"),("Content-Length","65537")], b"ok", False),
            (200, normal, b"o", False), (200, normal, b"\xff\xfe", False),
        ]
        for status, headers, raw, ok in samples:
            calls = []

            class Connection:
                def __init__(self, host, **kwargs):
                    calls.append((host, kwargs))

                def request(self, method, target, *, headers):
                    calls.append((method, target, headers))

                def getresponse(self):
                    return Response(status, headers, raw)

                def close(self):
                    calls.append("closed")

            if ok:
                self.assertEqual(driver.fetch_fixture(32100, Connection), b"ok")
            else:
                with self.assertRaises((driver.Refusal, UnicodeError)):
                    driver.fetch_fixture(32100, Connection)
            self.assertEqual(calls, [("127.0.0.1", {"port": 32100, "timeout": 2}),
                                     ("GET", "/item", {"Accept": "text/html", "Connection": "close"}),
                                     "closed"])


if __name__ == "__main__":
    unittest.main()
