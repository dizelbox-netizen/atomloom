# Loopback fixture browser reference

This driver implements the existing JSON-lines Boolean protocol for **one disposable test page**, not general browsing. Use it only with the checked-in `examples/browser-action` fixture and an isolated runner that blocks all non-fixture network traffic. Browser routing and page policy are additional guardrails, not an OS/network sandbox. Do not use it with untrusted HTML, a signed-in or personal browser, a real service, or an unreviewed local port.

The trusted operator selects the driver and Python installation and reviews `browser-plan` including the exact numeric `http://127.0.0.1:<port>/item` target before using `--allow-scope`. The first valid `open` fixes that exact URL for the session. The driver makes one direct fixture GET, requiring a bounded UTF-8 HTML 200 with explicit length; it never follows redirects or passes cookies, auth or raw origin headers. A new Chromium context fulfills just the one reviewed navigation from those bytes; redirects, other requests, new pages, WebSockets, service workers and downloads are not allowed by the reference. No external or cross-origin browsing is supported. Use an owned process container/namespace to guarantee network and cleanup isolation, including browser children if the host is killed.

The only controls are `#finish` with exact text `Finish`, and `#state` with exact text `Done 1`. A click requires a prior affirmative button observation, rechecks the exact unique visible enabled BUTTON immediately, and makes at most one click API call. Timeouts/uncertain action errors are never retried. The final Boolean is DOM observation only, not a server commit or proof of an external action.

Run the no-browser protocol/admission tests:
```sh
python3 -IB examples/browser_driver/test_driver.py -v
```

The separate real-browser smoke requires preinstalled Playwright Python (including WebSocket routing) and system Chromium/Chrome at one of the driver's listed standard paths, a usable Chromium sandbox, a freshly built AtomLoom, and independently established runner egress/process isolation. There is no download, credential use, existing-browser attachment or sandbox-disabling fallback. Run only after those prerequisites are true:
```sh
python3 -IB examples/browser-action/smoke.py /absolute/path/to/atomloom --isolated-runner
```
The flag acknowledges the runner prerequisite; it does not establish isolation itself. The smoke separately checks replay and wrong scope send no request, one real action shows `Done 1`, and the same operation on a fresh page rechecks without clicking again. The Go lost-acknowledgment test covers the recheck contract under injected ambiguous delivery; this smoke does not simulate a crash.
