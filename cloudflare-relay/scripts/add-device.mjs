#!/usr/bin/env node
// Create the single workspace (if missing) and add a device token to the D1
// database. The plaintext token is printed once and never stored.

import { execFileSync } from "node:child_process";
import { createHash, randomBytes, randomUUID } from "node:crypto";

function usage() {
  console.error(
    `Usage: node scripts/add-device.mjs [--db NAME] [--remote] [--persist-to DIR] [--name NAME] [--platform PLATFORM] [--token TOKEN] [--sql-only]

Creates the workspace if needed and inserts a device whose token is hashed in D1.
Without --sql-only it runs: wrangler d1 execute <db> [--remote] [--persist-to DIR] --command <sql>`,
  );
}

const args = process.argv.slice(2);
let db = "mallowen-sync";
let remote = false;
let persistTo = "";
let name = "device";
let platform = "unknown";
let token = "";
let sqlOnly = false;
for (let i = 0; i < args.length; i++) {
  const arg = args[i];
  switch (arg) {
    case "--db":
      db = args[++i] ?? db;
      break;
    case "--remote":
      remote = true;
      break;
    case "--persist-to":
      persistTo = args[++i] ?? "";
      break;
    case "--name":
      name = args[++i] ?? name;
      break;
    case "--platform":
      platform = args[++i] ?? platform;
      break;
    case "--token":
      token = args[++i] ?? "";
      break;
    case "--sql-only":
      sqlOnly = true;
      break;
    case "-h":
    case "--help":
      usage();
      process.exit(0);
      break;
    default:
      console.error(`Unknown argument: ${arg}`);
      usage();
      process.exit(1);
  }
}

if (!token) {
  token = randomBytes(32).toString("base64url");
}
const hash = createHash("sha256").update(token).digest("hex");
const id = `dev-${randomUUID()}`;
const now = Date.now() * 1000;
const quote = (value) => `'${String(value).replace(/'/g, "''")}'`;

const sql = [
  `INSERT INTO workspace(id, created_at, key_version)
   SELECT lower(hex(randomblob(16))), ${now}, 1
   WHERE NOT EXISTS (SELECT 1 FROM workspace);`,
  `INSERT INTO device(id, workspace_id, name, platform, token_hash, created_at, last_seen_at, revoked_at)
   SELECT ${quote(id)}, id, ${quote(name)}, ${quote(platform)}, ${quote(hash)}, ${now}, ${now}, 0
   FROM workspace LIMIT 1;`,
].join(" ");

if (sqlOnly) {
  console.log(sql);
} else {
  const wranglerArgs = ["wrangler", "d1", "execute", db];
  if (remote) {
    wranglerArgs.push("--remote");
  }
  if (persistTo) {
    wranglerArgs.push("--local", "--persist-to", persistTo);
  }
  wranglerArgs.push("--command", sql);
  execFileSync("npx", wranglerArgs, { stdio: "inherit" });
}

console.log(`\nDevice token (save it now; it is not shown again):\n${token}`);
