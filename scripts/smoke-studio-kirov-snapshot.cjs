"use strict";
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const js = fs.readFileSync(path.join(__dirname, "../studio/assets/studio.js"), "utf8");
const start = js.indexOf("function decodeKirovSnapshot(");
const end = js.indexOf("const kirovSnapshotViewer", start);
assert(start >= 0 && end > start);
const decoder = js.slice(start, end) + "; decodeKirovSnapshot";
const decode = vm.runInNewContext(decoder, {TextEncoder});
const row = String.raw`{"address":"x\u003cy\u003e\u0026\u2028\u2029","id":"m2bomber:123","lat_e6":-90000000,"lon_e6":180000000,"price_rub":9223372036854775807,"source":"m2bomber"}`;
const source = "[" + row + "]";
assert.equal(decode("[]").length, 0);
const older = vm.runInNewContext(decoder, {TextEncoder, JSON: {
  stringify: JSON.stringify,
  parse: (input, reviver) => JSON.parse(input, (key, value) => reviver(key, value))
}});
assert.throws(() => older(source));
let exact;
JSON.parse("1", (_key, value, context) => { exact = context?.source; return value; });
if (exact !== "1" || typeof "".isWellFormed !== "function") {
  assert.throws(() => decode(source));
  console.log("Studio saved snapshot reader safely refuses nonempty input without exact JSON token support.");
  process.exit(0);
}
assert.equal(JSON.stringify(decode(source)), '[{"source":"m2bomber","id":"m2bomber:123","decimal":"9223372036854775807"}]');
assert.equal(decode(source.replace("9223372036854775807", "9007199254740993"))[0].decimal, "9007199254740993");
const tooMany = "[" + Array.from({length:257}, (_,i) => row.replace("m2bomber:123", "m2bomber:" + (i+100))).join(",") + "]";
for (const wrong of [
  source + "\n", " " + source, source.replace("9223372036854775807", "9223372036854775808"),
  source.replace("9223372036854775807", "1e2"), source.replace("9223372036854775807", "0"),
  source.replace("lat_e6", "raw_html"), source.replace("180000000", "180000001"),
  source.replace('"price_rub":', '"price_rub":9,"price_rub":'), source.replace("\\u003c", "<"),
  "[" + row + "," + row + "]", tooMany
]) assert.throws(() => decode(wrong));
console.log("Studio saved snapshot: exact bounded canonical JSON and source/ID/price projection.");
