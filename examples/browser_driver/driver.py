"""Opt-in reference for the one owned /item DOM fixture; not a general driver."""
from contextlib import ExitStack
import http.client
import json
import os
import re
import sys

MAX_LINE = 4096
MAX_BODY = 64 * 1024
FIXTURE_URL = re.compile(r"http://127\.0\.0\.1:([1-9][0-9]{0,4})/item", re.ASCII)
TARGETS = {"button": ("#finish", "Finish"), "click": ("#finish", "Finish"),
           "matches": ("#state", "Done 1")}
BROWSERS = (
    "/usr/bin/chromium", "/usr/bin/chromium-browser",
    "/opt/google/chrome/chrome",
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
)
CSP = ("default-src 'none'; script-src 'unsafe-inline'; connect-src 'none'; "
       "base-uri 'none'; form-action 'none'; frame-src 'none'; object-src 'none'")


class Refusal(Exception):
    pass


def unique_fields(pairs):
    obj = {}
    for key, value in pairs:
        if key in obj:
            raise Refusal()
        obj[key] = value
    return obj


def parse_command(raw):
    if not raw.endswith(b"\n") or len(raw) > MAX_LINE:
        raise Refusal()
    m = json.loads(raw.decode("utf-8"), object_pairs_hook=unique_fields)
    if not isinstance(m, dict) or not isinstance(m.get("op"), str):
        raise Refusal()
    op, url = m["op"], m.get("url")
    hit = FIXTURE_URL.fullmatch(url) if isinstance(url, str) else None
    if not hit or int(hit[1]) > 65535:
        raise Refusal()
    if op == "open" and set(m) == {"op", "url"}:
        return op, url, int(hit[1])
    if op in TARGETS and set(m) == {"op", "url", "selector", "text"}:
        if (m["selector"], m["text"]) == TARGETS[op]:
            return op, url, int(hit[1])
    raise Refusal()


def fetch_fixture(port, connect=http.client.HTTPConnection):
    # No proxy, cookies, auth, redirect handling, content negotiation or retries.
    conn = connect("127.0.0.1", port=port, timeout=2)
    try:
        conn.request("GET", "/item", headers={"Accept": "text/html", "Connection": "close"})
        res = conn.getresponse()
        headers = res.headers
        types = headers.get_all("Content-Type", [])
        sizes = headers.get_all("Content-Length", [])
        if (res.status != 200 or len(types) != 1 or
                types[0].strip().lower() not in ("text/html", "text/html; charset=utf-8") or
                len(sizes) != 1 or not re.fullmatch(r"[1-9][0-9]{0,4}", sizes[0]) or
                headers.get_all("Transfer-Encoding") or headers.get_all("Content-Encoding") or
                headers.get_all("Location") or headers.get_all("Set-Cookie")):
            raise Refusal()
        size = int(sizes[0])
        if size > MAX_BODY:
            raise Refusal()
        data = res.read(size)
        if len(data) != size:
            raise Refusal()
        data.decode("utf-8")
        return data
    finally:
        conn.close()


class Browser:
    """One ephemeral Chromium context; renderer gets only a synthetic response."""

    def __init__(self, stack, url, html):
        executable = next((p for p in BROWSERS if os.path.isfile(p) and os.access(p, os.X_OK)), None)
        if executable is None:
            raise Refusal()
        from playwright.sync_api import TimeoutError as BrowserTimeout, expect, sync_playwright

        self.timeout, self.expect = BrowserTimeout, expect
        self.unexpected = False
        self.fulfilled = False
        playwright = stack.enter_context(sync_playwright())
        browser = playwright.chromium.launch(executable_path=executable, headless=True,
                                             chromium_sandbox=True, timeout=5000)
        stack.callback(browser.close)
        context = browser.new_context(service_workers="block", accept_downloads=False)
        stack.callback(context.close)
        context.route_web_socket("**/*", lambda socket: socket.close())
        page = context.new_page()
        page.set_default_timeout(1000)
        self.page, self.url = page, url

        def reject_popup(other):
            self.unexpected = True
            other.close()

        def route_page(route):
            req = route.request
            if (not self.fulfilled and req.url == url and req.method == "GET" and
                    req.is_navigation_request() and req.frame == page.main_frame):
                self.fulfilled = True
                route.fulfill(status=200, headers={
                    "Content-Type": "text/html; charset=utf-8",
                    "Content-Security-Policy": CSP,
                    "Cache-Control": "no-store",
                    "X-Content-Type-Options": "nosniff",
                }, body=html)
            else:
                self.unexpected = True
                route.abort()

        context.on("page", reject_popup)
        context.route("**/*", route_page)
        response = page.goto(url, wait_until="domcontentloaded", timeout=3000)
        if not self.fulfilled or response is None or response.status != 200:
            raise Refusal()
        self.check_page()

    def check_page(self):
        if self.unexpected or self.page.url != self.url or self.page.is_closed():
            raise Refusal()

    def ready_button(self):
        self.check_page()
        loc = self.page.locator("#finish")
        if loc.count() != 1:
            return None
        handle = loc.element_handle()
        if (handle is None or handle.evaluate("(e) => e.tagName") != "BUTTON" or
                not handle.is_visible() or not handle.is_enabled() or handle.inner_text() != "Finish"):
            return None
        return handle

    def button(self):
        return self.ready_button() is not None

    def click(self):
        handle = self.ready_button()
        if handle is None:
            return False
        # Exactly one click API call. A timeout/uncertain result is a refusal,
        # never a reason to resend. ElementHandle preserves the selected node.
        handle.click(timeout=1000, no_wait_after=True)
        self.check_page()
        return True

    def matches(self):
        self.check_page()
        loc = self.page.locator("#state")
        if loc.count() != 1:
            return False
        try:
            self.expect(loc).to_have_text(re.compile(r"^Done 1$"), timeout=1200)
        except (AssertionError, self.timeout):
            self.check_page()
            return False
        self.check_page()
        return loc.count() == 1 and loc.is_visible() and loc.inner_text() == "Done 1"


class Session:
    def __init__(self, stack, read=fetch_fixture, browser=Browser):
        self.stack, self.read, self.browser = stack, read, browser
        self.backend = None
        self.url = None
        self.button_seen = self.ready = self.clicked = self.finished = False

    def apply(self, cmd):
        op, url, port = cmd
        if self.finished:
            raise Refusal()
        if op == "open":
            if self.url is not None:
                raise Refusal()
            self.url = url
            self.backend = self.browser(self.stack, url, self.read(port))
            return True
        if self.backend is None or url != self.url:
            raise Refusal()
        if op == "button" and not self.button_seen and not self.clicked:
            self.button_seen = True
            self.ready = self.backend.button()
            return self.ready
        if op == "click" and self.button_seen and self.ready and not self.clicked:
            self.clicked = True
            return self.backend.click()
        if op == "matches":
            self.finished = True
            return self.backend.matches()
        raise Refusal()


def serve(stdin, stdout, session):
    while True:
        raw = stdin.readline(MAX_LINE + 1)
        if not raw:
            return 0
        try:
            value = session.apply(parse_command(raw))
            if type(value) is not bool:
                raise Refusal()
            reply = {"ok": True, "value": value}
        except Exception:
            # Never expose commands, URL, HTML, transport, or runtime details.
            stdout.write(b'{"ok":false}\n')
            stdout.flush()
            return 1
        stdout.write(json.dumps(reply, separators=(",", ":")).encode("ascii") + b"\n")
        stdout.flush()


if __name__ == "__main__":
    if len(sys.argv) != 1:
        raise SystemExit(1)
    with ExitStack() as private:
        raise SystemExit(serve(sys.stdin.buffer, sys.stdout.buffer, Session(private)))
