"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const asset = fs.readFileSync(path.join(__dirname, "../studio/assets/studio.js"), "utf8");
const from = asset.indexOf("const STUDIO_WORKSPACE_LIMIT");
const to = asset.indexOf('const workspaceFile = el("studio-import-workspace")', from);
assert(from >= 0 && to > from);
const {encodeWorkspace, decodeWorkspace} = vm.runInNewContext(
  asset.slice(from, to) + "\n({encodeWorkspace,decodeWorkspace})",
  {Blob, FORMULA_LIMIT: 256 * 1024, INPUT_LIMIT: 512 * 1024},
);
const input = '{"large":9223372036854775807,"negative":-9223372036854775808,"note":"Киров 🏠"}';
const formula = "loom 1;\nformula exact;\ninput n: int64;\noutput n = $inputs.n;\n";
const saved = encodeWorkspace(formula, input);
const restored = decodeWorkspace(saved);
assert.equal(restored.formula, formula);
assert.equal(restored.inputs, input);
assert.equal(decodeWorkspace(encodeWorkspace(formula, "")).inputs, "");
for (const changed of [
  {...restored, profile: "kirov-live"},
  {...restored, version: 2},
  {...restored, inputs: {n: 1}},
  {...restored, formula: ""},
  {...restored, inputs: "я".repeat(300000)},
]) assert.throws(() => decodeWorkspace(JSON.stringify(changed)));
assert.throws(() => decodeWorkspace("{"));
console.log("Studio workspace: exact text and int64 preserved; rejected live profile, malformed and oversized files.");
