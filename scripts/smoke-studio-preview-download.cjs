"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const asset = fs.readFileSync(path.join(__dirname, "../studio/assets/studio.js"), "utf8");
const start = asset.indexOf('downloadPreview.addEventListener("click",');
const end = asset.indexOf('selectPreview.addEventListener("click",', start);
assert(start >= 0 && end > start, "download handler must be present");
const status = {textContent: ""};
const result = {hidden: true, textContent: '{"end":9223372036854775807,"start":-9223372036854775808,"label":"тест 🧪"}'};
const links = [];
const blobs = [];
const revoked = [];
let handler;
const context = {
  Blob, result, previewCopyStatus: status,
  downloadPreview: {addEventListener(event, callback) { assert.equal(event, "click"); handler = callback; }},
  URL: {
    createObjectURL(blob) { blobs.push(blob); return "blob:preview-test"; },
    revokeObjectURL(value) { revoked.push(value); },
  },
  document: {
    body: {append(link) { links.push(link); }},
    createElement(type) {
      assert.equal(type, "a");
      return {click() { this.clicked = true; }, remove() { this.removed = true; }};
    },
  },
  window: {setTimeout(callback) { callback(); }},
};
vm.runInNewContext(asset.slice(start, end), context);

const textStart = asset.indexOf("function plainTextPreviewBytes(");
const textEnd = asset.indexOf("function render(", textStart);
assert(textStart >= 0 && textEnd > textStart, "bounded string selector");
const plainBytes = vm.runInNewContext(asset.slice(textStart, textEnd) + "\nplainTextPreviewBytes;", {
  STARTER_ID: /^[A-Za-z][A-Za-z0-9_-]{0,63}$/, TextEncoder,
});
function checkPlainText() {
  const fields = {text: "string", count: "int64"};
  const raw = (text) => JSON.stringify({text, count: 3});
  const literal = "Киров 🚦\r\nline\n";
  assert.deepEqual(Buffer.from(plainBytes(raw(literal),fields,"text")),Buffer.from(literal));
  assert.equal(plainBytes(raw(""),fields,"text").length,0);
  assert.equal(plainBytes(raw("\0"),fields,"text"),null);
  assert.equal(plainBytes(raw("\ud800"),fields,"text"),null);
  assert.equal(plainBytes(raw("\udc00"),fields,"text"),null);
  assert.equal(plainBytes(raw("ж".repeat(131072)),fields,"text").length,262144);
  assert.equal(plainBytes(raw("ж".repeat(131073)),fields,"text"),null);
  assert.equal(plainBytes(raw("text"),{...fields, other:"string"},"text"),null);
  assert.equal(plainBytes(raw("text"),fields,"count"),null);
  assert.equal(plainBytes('{"text":"ok","extra":0}',fields,"text"),null);
}
async function main() {
  checkPlainText();
  handler();
  assert.equal(blobs.length, 0, "a hidden old result must not download");
  result.hidden = false;
  const expected = result.textContent;
  handler();
  assert.equal(blobs.length, 1);
  const saved = blobs[0];
  assert.equal(saved.type, "application/json;charset=utf-8");
  assert.deepEqual(Buffer.from(await saved.arrayBuffer()), Buffer.from(expected, "utf8"));
  assert.equal(links[0].download, "atomloom-preview-result.json");
  assert.equal(links[0].clicked, true);
  assert.equal(links[0].removed, true);
  assert.deepEqual(revoked, ["blob:preview-test"]);
  assert.match(status.textContent, /передан браузеру/);
  result.textContent = "";
  handler();
  assert.equal(blobs.length, 1, "a cleared result must not download");
  console.log("Studio preview export: exact UTF-8 and int64 bytes, stale/empty guard, no network.");
}

main().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
