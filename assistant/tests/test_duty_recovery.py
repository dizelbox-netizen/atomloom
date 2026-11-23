"""Exercise duty sync, watcher selection and draft publication without external services."""
import json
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
    selection = watcher.split("const skill = process.argv[2];", 1)[1].split("\nEOF\n", 1)[0]
    selection = "const fs = require('fs');\nconst skill = process.argv[2];" + selection
    selection = selection.replace("/tmp/claude/", str(tmp_path) + "/")
    registry = tmp_path / "threads.json"

    def run(argv, stdin=None):
        result = subprocess.run(
            [node, *argv], input=stdin, cwd=tmp_path, text=True, capture_output=True, timeout=15,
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
