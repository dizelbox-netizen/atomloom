"""Exercise duty sync, watcher selection and draft publication without external services."""
import json
import os
import shutil
import subprocess
from datetime import datetime, timedelta, timezone
from pathlib import Path

import pytest


ROOT = Path(__file__).resolve().parents[1]
DUTY = ROOT / "state" / "skills" / "дежурство-oms-duty" / "scripts" / "duty.mjs"


@pytest.mark.parametrize("missing_timestamp", [False, True])
def test_duty_requeues_stalled_preparation_and_shows_reviewed_draft(tmp_path, missing_timestamp):
    node = shutil.which("node")
    if not node or not DUTY.is_file():
        pytest.skip("the installed duty skill and node are required")

    scripts = tmp_path / "scripts"
    scripts.mkdir()
    script = scripts / DUTY.name
    shutil.copyfile(DUTY, script)
    (scripts / "gw.mjs").write_text(
        """import {readFileSync} from 'node:fs';
export function call(server, tool) {
  const thread = JSON.parse(readFileSync('chatzone.json', 'utf8'));
  if (server !== 'chatzone') throw new Error('Unexpected service: ' + server);
  if (tool === 'list_threads') return {threads: [thread]};
  if (tool === 'get_thread') return thread;
  if (tool === 'get_channel_posts') return {posts: []};
  throw new Error('Unexpected tool: ' + tool);
}
"""
    )
    preloader = tmp_path / "assistant-api.mjs"
    preloader.write_text(
        r"""import {appendFileSync} from 'node:fs';
globalThis.fetch = async (url, options) => {
  const base = 'http://127.0.0.1:8700/api/tasks';
  if (url === base && options.method === 'GET') {
    return Response.json([{id: 'test-task', skill: 'дежурство-oms-duty', status: 'done'}]);
  }
  if (url === base + '/test-task' && options.method === 'PATCH') {
    appendFileSync('assistant-writes.jsonl', options.body + '\n');
    return Response.json({ok: true});
  }
  throw new Error('Unexpected HTTP call: ' + url);
};
"""
    )
    # The watcher normally writes candidate lists to its runtime directory.
    # Execute that same selection block with temporary output paths.
    watcher = (ROOT / "scripts" / "duty-watch.sh").read_text()
    selection = next(
        block for block in watcher.split("const skill = process.argv[2];")[1:]
        if "duty-watch-active.txt" in block.split("\nEOF\n", 1)[0]
    ).split("\nEOF\n", 1)[0]
    selection = "const fs = require('fs');\nconst skill = process.argv[2];" + selection
    registry = tmp_path / "threads.json"

    def run(argv, stdin=None):
        result = subprocess.run(
            [node, *argv], input=stdin, cwd=tmp_path, text=True, capture_output=True, timeout=15,
            env=dict(os.environ, DUTY_RUNTIME=str(tmp_path)),
        )
        assert result.returncode == 0, result.stderr
        return result.stdout

    def cli(*args, stdin=None):
        return run(["--import", str(preloader), str(script), *args], stdin)

    def current():
        return json.loads(registry.read_text())["threads"][0]

    def candidates():
        run(["-", str(tmp_path)], selection)
        output = tmp_path / "duty-watch-active.txt"
        return output.read_text().splitlines() if output.exists() else []

    now = datetime.now(timezone.utc)
    created = (now - timedelta(hours=2)).isoformat()
    recent = now.isoformat()
    past = (now - timedelta(hours=1)).isoformat()
    (tmp_path / "chatzone.json").write_text(json.dumps({
        "thread_id": "t1",
        "root_post": {
            "id": "t1", "author_id": "u1", "channel_id": "channel",
            "message": "@oms_duty Можно уточнить статус?", "create_at": created,
        },
        "participants": [{"id": "u1", "username": "author"}],
        "posts": [],
    }))

    cli("sync", "light")
    assert current()["status"] == "active"
    assert candidates() == ["t1"]
    cli("prepare", "t1")
    assert current()["status"] == "preparing"
    assert json.loads(cli("pending"))["pending"] == ["t1"]

    snapshot = json.loads(registry.read_text())
    thread = snapshot["threads"][0]
    thread["answer_requested_at"] = None if missing_timestamp else past
    thread["facts_at"] = past if missing_timestamp else recent
    registry.write_text(json.dumps(snapshot))

    cli("sync", "light")
    assert current()["status"] == "active"
    assert candidates() == ["t1"]  # Even with researched facts newer than the message.
    cli("prepare", "t1")
    assert (tmp_path / "assistant-writes.jsonl").read_text().splitlines() == [
        '{"status":"open"}', '{"status":"open"}',
    ]

    draft = "Проверка завершена. Заявка в обработке."
    cli("draft", "t1", stdin=draft)
    assert current()["status"] == "review"
    assert current()["draft"] == draft
    assert candidates() == []
    cli("review", "t1", "ok")
    cli("sync", "light")
    assert current()["review_verdict"] == "ok"
    assert current()["draft"] == draft
    assert json.loads(cli("pending"))["pending"] == []
    assert candidates() == []

    # A follow-up can quote "не понял" from an earlier post. Neither the
    # acknowledgment heuristic nor sent_at of the first answer may close it.
    source = tmp_path / "chatzone.json"
    data = json.loads(source.read_text())
    sent = (now - timedelta(minutes=75)).isoformat()
    data["posts"] = [{
        "id": "reply", "author_id": "u1", "create_at": past,
        "message": "> Я не понял, откуда берётся время\n\nПоддерживаю",
    }]
    snapshot = json.loads(registry.read_text())
    snapshot["threads"][0].update(sent_at=sent, sent_text="Предыдущий ответ", status="sent")
    registry.write_text(json.dumps(snapshot))
    source.write_text(json.dumps(data))
    cli("sync", "light")
    assert current()["status"] == "active" and current()["needs_reply"]
    assert current()["draft"] == draft and current()["review_verdict"] == "ok"
    assert candidates() == []

    data["posts"][0]["message"] = "Не понял"
    source.write_text(json.dumps(data))
    cli("sync", "light")
    assert current()["needs_reply"]
    data["posts"][0]["message"] = "Понял, спасибо"
    source.write_text(json.dumps(data))
    cli("sync", "light")
    assert not current()["needs_reply"]
    assert current()["status"] == "active"  # The draft still awaits the owner.
    snapshot = json.loads(registry.read_text())
    snapshot["threads"][0].update(sent_at=datetime.now(timezone.utc).isoformat(), sent_text=draft)
    registry.write_text(json.dumps(snapshot))
    cli("sync", "light")
    # Уточнение владельца 22.12 (T4272, строго): реестр максимально пустой —
    # закрытые треды (sent/answered/resolved) выбрасываются при каждом sync.
    assert json.loads(registry.read_text())["threads"] == []
    assert "Готовы к отправке (ревью ok)" not in cli("report", "--md")


def test_notification_tracks_review_without_new_chat_message(tmp_path):
    node = shutil.which("node")
    if not node:
        pytest.skip("node is required")
    script = (ROOT / "scripts" / "duty-watch.sh").read_text().split(
        "notify_attention() {", 1)[1].split("\nEOF\n", 1)[0].split("\n", 2)[2]
    # Keep the real watcher logic, but replace all network and process calls.
    harness = r"""
const assert = require("node:assert/strict");
const realRequire = require;
const { changes } = realRequire(process.argv[2]);
const start = "2026-12-15T09:00:00";
const t = { id: "t1", title: "Статус", status: "review", draft: "Ответ",
  last_at: "2026-12-15T08:00:00Z", notified_at: "2026-12-15T08:00:00Z",
  review_requested_at: "2026-12-15T10:00:00Z", drafted_at: "2026-12-15T10:00:00Z" };
assert.equal(changes([t], start).length, 1);
t.notified_at = t.review_requested_at;
assert.equal(changes([t], start).length, 0);
Object.assign(t, { status: "active", reviewed_at: "2026-12-15T11:00:00Z", review_verdict: "ok" });
assert.equal(changes([t], start).length, 1);
assert.equal(changes([{ ...t, notified_at: "2026-12-15T14:00:00+03:00" }], start).length, 0);
assert.equal(changes([{ ...t, status: "sent" }], start).length, 0);
assert.equal(changes([{ ...t, sent_at: "2026-12-15T11:01:00Z" }], start).length, 0);
assert.equal(changes([{ ...t, sent_at: "2026-12-15T09:01:00Z" }], start).length, 1);
assert.equal(changes([{ ...t, notified_at: null }], "2026-12-15T12:00:00").length, 0);
const writes = [], marked = [];
const mockRequire = name => {
  if (name === "./scripts/duty-notifications.cjs") return realRequire(process.argv[2]);
  if (name === "fs") return { readFileSync: () => JSON.stringify({threads: [t]}), writeFileSync: () => {} };
  if (name === "child_process") return {execFileSync: (_, args) => {
    if (args[1] === "report") return "";
    assert.equal(args[1], "notified");
    return marked.push(args);
  }};
  if (name === "http") return {
    get(_, callback) {
      callback({ statusCode: 200, on(event, fn) { if (event === "data") fn(JSON.stringify([
        {id: "test", skill: "дежурство-oms-duty", status: "done", created: start}
      ])); else fn(); } });
      return {on(){}};
    },
    request(_, options, callback) {
      return {on(){}, end(body) {
        writes.push(JSON.parse(body));
        callback({statusCode: Number(process.argv[3]), on(event,fn){ if (event === "end") fn(); }});
      }};
    },
  };
  throw new Error(name);
};
new Function("require", realRequire("fs").readFileSync(0, "utf8"))(mockRequire);
setImmediate(() => {
  assert.equal(writes.length, 1);
  assert.equal(writes[0].resume, false);
  assert.equal(writes[0].actor, "agent");
  assert.equal(marked.length, process.argv[3] === "200" ? 1 : 0);
  if (marked.length) assert.equal(marked[0].at(-1), "t1@2026-12-15T11:00:00.000Z");
});
"""
    test_file = tmp_path / "watcher.cjs"
    test_file.write_text(harness)
    for code in ("200", "503"):
        result = subprocess.run(
            [node, str(test_file), str(ROOT / "scripts" / "duty-notifications.cjs"), code],
            input=script, cwd=tmp_path, capture_output=True, text=True, timeout=5,
        )
        assert result.returncode == 0, result.stderr


def test_watcher_reads_only_brief_list_and_one_duty_detail(tmp_path):
    node = shutil.which("node")
    if not node:
        pytest.skip("node is required")
    watcher = (ROOT / "scripts" / "duty-watch.sh").read_text()
    block = next(block.split("\nEOF\n", 1)[0] for block in watcher.split("<<'EOF' >> \"$LOG\" 2>&1 || true\n")
                 if ".owner-notes-wm.json" in block)
    (tmp_path / "threads.json").write_text('{"threads":[]}')
    harness = """
const assert = require("node:assert/strict");
const urls = [];
globalThis.fetch = async url => {
  urls.push(url);
  if (urls.length === 1) return Response.json([
    {id:"older",skill:"дежурство-oms-duty",updated:"2026-12-10"},
    {id:"latest",skill:"дежурство-oms-duty",updated:"2026-12-15"},
    {id:"unrelated",skill:"other",updated:"2026-12-16"}
  ]);
  return Response.json({notes:[]});
};
process.on("beforeExit", () => assert.deepEqual(urls, [
  "http://127.0.0.1:8700/api/duty/instances",
  "http://127.0.0.1:8700/api/tasks/latest?notes_limit=30"
]));
"""
    result = subprocess.run([node, "-", str(tmp_path)], input=harness + block, cwd=tmp_path,
                            text=True, capture_output=True, timeout=5)
    assert result.returncode == 0, result.stderr
