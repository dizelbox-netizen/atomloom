"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const raw = fs.readFileSync(0, "utf8");
const parsed = JSON.parse(raw);
assert.equal(parsed[1], 5);
assert.equal(parsed[2], 3);
const rows = parsed[0].comparison;
assert.equal(rows.length, 8);
assert.equal(rows[0].left.sku, "0007");
assert.equal(rows[0].right, null);
assert.equal(rows[0].left.quantity, 0);
assert.ok(rows.slice(1).every(row => row.right === null));
// Restricted lexeme witness, not a general JSON parser. Only compare the
// number tokens of this closed synthetic fixture, whose rows are checked
// independently and whose string literals never contain a forged key.
const lexemes = [...raw.matchAll(/"quantity"\s*:\s*(-?(?:0|[1-9][0-9]*))(?=\s*[,}])/g)].map(match => match[1]);
const expected = [0n, 42n, 9007199254740992n, 9007199254740993n,
  9223372036854775806n, 9223372036854775807n, -9223372036854775808n, -9223372036854775807n];
assert.deepEqual(lexemes, expected.map(String));
assert.deepEqual(lexemes.map(v => BigInt(v)), expected);
assert.equal(rows[1].left.quantity, 42);
for (const index of [2, 4, 6]) {
  assert.equal(rows[index].left.quantity, rows[index + 1].left.quantity);
  assert.notEqual(BigInt(lexemes[index]), BigInt(lexemes[index + 1]));
}
console.log("JS: exact raw lexemes and BigInt; JSON.parse rounds all three adjacent pairs");
