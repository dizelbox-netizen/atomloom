// Verify the exact private Safari operation in a VM with no browser or network.
const {test} = require("node:test");
const assert = require("node:assert/strict");
const vm = require("node:vm");
const {readFileSync} = require("node:fs");
const {join} = require("node:path");
const source = readFileSync(join(__dirname, "../server/skills/oms-mr-approve/browser.js"), "utf8");

async function check({approved, changed, account, sha = "head", action = "verify_approval"}) {
  const origin = "https://gitlab.ozon.ru";
  const url = origin + "/example/app/-/merge_requests/7";
  const win = {gon: {current_username: "owner"}};
  const requests = [];
  const fields = {action, url, project: "example/app", iid: "7",
    slot: "answer", owner: "owner", sha};
  let reads = 0, selectors = 0;
  const fetch = async (path, options) => {
    requests.push([path, options.method]);
    let value;
    if (path === "/api/v4/user") value = {id: 42, username: account || "owner"};
    else if (path.endsWith("/approvals")) value = {approved_by: [{user: {id: approved ? 42 : 99}}]};
    else value = {web_url: url, iid: 7, state: "opened", sha: ++reads === 2 && changed ? "later" : "head"};
    return {ok: true, json: async () => value};
  };
  vm.runInNewContext("(" + source + ")(fields)", {
    fields, window: win, fetch, AbortSignal, location: {origin, href: url},
    document: {querySelectorAll: () => {selectors++; return [];}}
  });
  for (let i = 0; i < 20 && win.answer.status === "waiting"; i++)
    await new Promise(resolve => setImmediate(resolve));
  assert.ok(requests.length && requests.every(([, method]) => method === undefined));
  assert.equal(selectors, 0, "confirmation must never look for a button or click it");
  return action === "read_mr" ? JSON.parse(JSON.stringify(win.answer)) : win.answer.status;
}

test("approval verification is read-only and bound to the owner and commit", async () => {
  assert.equal(await check({approved: true}), "approved");
  assert.equal(await check({approved: false}), "unknown_outcome");
  assert.equal(await check({approved: true, changed: true}), "review_changed");
  assert.equal(await check({approved: true, sha: ""}), "review_changed");
  assert.equal(await check({approved: true, account: "another"}), "wrong_account");
});

test("the formula can compare a fresh read-only MR snapshot even without an approval", async () => {
  for (const approved of [true, false]) {
    assert.deepEqual(await check({action: "read_mr", approved}), {
      status: "snapshot", snapshot: {state: "opened", draft: false, sha: "head",
        viewer: "42", approvers: approved ? ["42"] : ["99"]}
    });
  }
  assert.deepEqual(await check({action: "read_mr", changed: true}), {status: "review_changed"});
  assert.deepEqual(await check({action: "read_mr", account: "other"}), {status: "wrong_account"});
});
