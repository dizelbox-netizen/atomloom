/**
 * Optional interoperability check using a separately installed, trusted
 * official MCP SDK. No package installation or network requests.
 */
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { accessSync, constants, mkdtempSync, readFileSync, realpathSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { isAbsolute, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const sdkVersion = "1.32.2";
const protocol = "2025-11-25";
const manifestPin = "c819978e4a170adcaa06d99050f1de288ad459837d0a670da3b1c6c042dad294";
const lockPin = "8e99704acf2c12d8447015d440978ea88e648bbf88c06e42d4118838779916b5";
const planPin = "11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15";
const tool = "capacity_violations";

function absolute(value) {
  assert.ok(isAbsolute(value), "Use an explicit absolute path for each trusted local dependency");
  return realpathSync(value);
}

async function check(binary, sdk, cwd) {
  const metadata = JSON.parse(readFileSync(join(sdk, "package.json"), "utf8"));
  assert.equal(metadata.name, "@modelcontextprotocol/sdk");
  assert.equal(metadata.version, sdkVersion);
  assert.equal(typeof JSON.rawJSON, "function", "Node must support JSON.rawJSON");
  let reviverSource;
  JSON.parse("1", (_, value, context) => {
    reviverSource = context?.source;
    return value;
  });
  assert.equal(reviverSource, "1", "Node must support JSON.parse reviver context.source");

  const load = (relative) => import(pathToFileURL(join(sdk, "dist", "esm", relative)).href);
  const { Client } = await load("client/index.js");
  const { StdioClientTransport } = await load("client/stdio.js");
  const { LATEST_PROTOCOL_VERSION } = await load("types.js");
  assert.equal(LATEST_PROTOCOL_VERSION, protocol);

  const app = fileURLToPath(new URL("../workbench-capacity-app/app.json", import.meta.url));
  const lock = fileURLToPath(new URL("../workbench-capacity-app/app.lock.json", import.meta.url));
  const sha = (path) => createHash("sha256").update(readFileSync(path)).digest("hex");
  assert.equal(sha(app), manifestPin);
  assert.equal(sha(lock), lockPin);

  // Observe the actual initialize result while still using the official
  // transport and Client for every JSON-RPC exchange.
  class ObservedTransport extends StdioClientTransport {
    observedProtocol;
    async start() {
      const forward = this.onmessage;
      this.onmessage = (message) => {
        if (message.result?.protocolVersion) this.observedProtocol = message.result.protocolVersion;
        forward?.(message);
      };
      await super.start();
    }
  }
  const transport = new ObservedTransport({
    command: binary,
    args: ["mcp-stdio-app", app, "--lock", lock, "--lock-sha256", lockPin,
           "--tool", tool, "POST", "/api/violations", planPin],
    cwd, stderr: "pipe",
    env: { PATH: "/usr/bin:/bin", HOME: cwd, TMPDIR: cwd },
  });
  const client = new Client({ name: "official-local-fixture", version: "1.0.0" }, { capabilities: {} });
  const timeout = { timeout: 3000 };
  let stderrBytes = 0;
  transport.stderr.on("data", (chunk) => { stderrBytes += chunk.length; });
  let ownedChild;
  try {
    await client.connect(transport, timeout);
    // This observation is version-specific, not a general SDK API. It
    // lets the fixture distinguish normal exit from timeout termination.
    ownedChild = transport._process;
    assert.ok(ownedChild && Number.isSafeInteger(transport.pid) && ownedChild.pid === transport.pid);
    assert.equal(transport.observedProtocol, protocol);
    assert.deepEqual(Object.keys(client.getServerCapabilities()), ["tools"]);
    const server = client.getServerVersion();
    assert.ok(typeof server.name === "string" && server.name && typeof server.version === "string" && server.version);

    const listed = await client.listTools(undefined, timeout);
    assert.deepEqual(listed.tools.map((entry) => entry.name), [tool]);
    assert.deepEqual([...listed.tools[0].inputSchema.required].sort(), ["capacity", "demands", "window"]);
    const invalid = () => client.callTool({ name: tool, arguments: { capacity: "fixture-invalid" } }, undefined, timeout);
    const expectedRefusal = { content: [{ type: "text", text: "invalid_input" }], isError: true };
    assert.deepEqual(await invalid(), expectedRefusal);
    await assert.rejects(
      client.callTool({ name: "not_reviewed", arguments: {} }, undefined, timeout),
      (error) => error.code === -32602,
    );

    const max = 9223372036854775807n;
    const args = {
      window: { start: 0, end: 8 },
      capacity: JSON.rawJSON(String(max - 1n)),
      demands: [{ start: 0, end: 4, units: JSON.rawJSON(String(max)) },
                { start: 4, end: 8, units: JSON.rawJSON(String(max)) }],
    };
    const result = await client.callTool({ name: tool, arguments: args }, undefined, timeout);
    assert.equal(result.isError ?? false, false);
    assert.equal(result.content.length, 1);
    assert.equal(result.content[0].type, "text");
    const exact = JSON.parse(result.content[0].text, (key, value, context) =>
      key === "demand" || key === "capacity" ? BigInt(context.source) : value
    );
    assert.deepEqual(exact, { rows: [{ start: 0, end: 8, demand: max, capacity: max - 1n, excess: 1 }] });

    const numericallyParsed = result.structuredContent.rows[0];
    assert.ok(typeof numericallyParsed.demand === "number" && !Number.isSafeInteger(numericallyParsed.demand));
    assert.notEqual(BigInt(numericallyParsed.demand), max);
    assert.equal(numericallyParsed.excess, 1);
    assert.deepEqual(await invalid(), expectedRefusal);
  } finally {
    await client.close();
  }
  assert.equal(transport.pid, null);
  assert.equal(ownedChild.exitCode, 0);
  assert.equal(ownedChild.signalCode, null);
  assert.equal(stderrBytes, 0);
  console.log(`Official MCP SDK ${sdkVersion} / ${protocol}: one reviewed stdio tool, exact int64 in text, lossy structured JS Number, deterministic refusals and clean exit.`);
}

if (process.argv.length !== 4) {
  console.error("usage: node check.mjs /absolute/trusted/atomloom /absolute/node_modules/@modelcontextprotocol/sdk");
  process.exitCode = 2;
} else {
  const binary = absolute(process.argv[2]);
  const sdk = absolute(process.argv[3]);
  accessSync(binary, constants.X_OK);
  const cwd = mkdtempSync(join(tmpdir(), "atomloom-official-mcp-"));
  try {
    await check(binary, sdk, cwd);
  } finally {
    rmSync(cwd, { recursive: true, force: true });
  }
}
