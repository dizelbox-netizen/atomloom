"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const asset = fs.readFileSync(path.join(__dirname, "../studio/assets/studio.js"), "utf8");
const from = asset.indexOf("function isSampleInt64(");
const to = asset.indexOf('sampleForm.addEventListener("submit"', from);
assert(from >= 0 && to > from);
const {sampleMoneyJSON} = vm.runInNewContext(asset.slice(from, to) + "\n({sampleMoneyJSON})");
assert.equal(sampleMoneyJSON("RUB", "9223372036854775807"), '{"currency":"RUB","minor":9223372036854775807}');
assert.equal(sampleMoneyJSON("USD", "-9223372036854775808"), '{"currency":"USD","minor":-9223372036854775808}');
assert.equal(sampleMoneyJSON("EUR", "0"), '{"currency":"EUR","minor":0}');
for (const wrong of ["", "USD ", "USD\n", "usd", "123", "АБВ"]) assert.equal(sampleMoneyJSON(wrong, "1"), null);
for (const wrong of ["+1", "00", "-0", "5.31", "1e4", " 2", "9223372036854775808", "-9223372036854775809"]) {
  assert.equal(sampleMoneyJSON("RUB", wrong), null);
}
console.log("Studio money inputs: exact signed int64 and strict currency syntax.");
