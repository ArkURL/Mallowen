import { describe, expect, it } from "vitest";
import { SnapshotSeqHeader } from "../src/protocol";
import { authHeaders, fetchJSON, fetchRaw, getEnv, jsonRequest, makeOp, seedDevice } from "./helpers";

const OPS_URL = "http://relay.test/v1/ops";
const SNAP_URL = "http://relay.test/v1/snapshot";

async function pushOps(count: number) {
  const ops = Array.from({ length: count }, (_, i) => makeOp(`op-${i}`, { hlc: `1000.${i}.mac` }));
  return fetchJSON(jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }));
}

function putSnapshot(seq: number | string, body: Uint8Array | string = "snapshot-bytes") {
  const headers = new Headers(authHeaders());
  headers.set(SnapshotSeqHeader, String(seq));
  return fetchRaw(new Request(SNAP_URL, { method: "PUT", headers, body }));
}

describe("snapshot", () => {
  it("GET returns 404 when no snapshot exists", async () => {
    await seedDevice();
    const { status, body } = await fetchJSON(new Request(SNAP_URL, { headers: authHeaders() }));
    expect(status).toBe(404);
    expect(body.error).toBe("not_found");
  });

  it("PUT rejects non-positive seq", async () => {
    await seedDevice();
    await pushOps(2);
    expect((await putSnapshot(0)).status).toBe(400);
    expect((await putSnapshot(-1)).status).toBe(400);
    expect((await putSnapshot("abc")).status).toBe(400);
  });

  it("PUT rejects empty body", async () => {
    await seedDevice();
    await pushOps(1);
    const res = await putSnapshot(1, new Uint8Array(0));
    expect(res.status).toBe(400);
  });

  it("PUT rejects seq ahead of relay ops", async () => {
    await seedDevice();
    await pushOps(2);
    const res = await putSnapshot(3);
    expect(res.status).toBe(409);
    const body = (await res.json()) as any;
    expect(body.error).toBe("snapshot_ahead");
  });

  it("PUT stores snapshot, GET/HEAD return bytes and seq header, and compacts ops", async () => {
    const env = getEnv();
    await seedDevice();
    await pushOps(3);

    const payload = new TextEncoder().encode("snapshot-payload");
    const put = await putSnapshot(2, payload);
    expect(put.status).toBe(204);

    // ops <= 2 are deleted, only seq 3 remains
    const remaining = await env.DB.prepare("SELECT seq FROM op ORDER BY seq").all<{ seq: number }>();
    expect(remaining.results.map((r) => r.seq)).toEqual([3]);

    const get = await fetchRaw(new Request(SNAP_URL, { headers: authHeaders() }));
    expect(get.status).toBe(200);
    expect(get.headers.get(SnapshotSeqHeader)).toBe("2");
    expect(new TextDecoder().decode(new Uint8Array(await get.arrayBuffer()))).toBe("snapshot-payload");

    const head = await fetchRaw(new Request(SNAP_URL, { method: "HEAD", headers: authHeaders() }));
    expect(head.status).toBe(200);
    expect(head.headers.get(SnapshotSeqHeader)).toBe("2");
    expect(head.headers.get("Content-Length")).toBe(String(payload.byteLength));
  });

  it("PUT rejects a snapshot older than the existing one", async () => {
    await seedDevice();
    await pushOps(4);
    expect((await putSnapshot(3)).status).toBe(204);
    const stale = await putSnapshot(2);
    expect(stale.status).toBe(409);
    const body = (await stale.json()) as any;
    expect(body.error).toBe("snapshot_stale");
  });

  it("PUT allows rebuilding the same seq", async () => {
    await seedDevice();
    await pushOps(3);
    expect((await putSnapshot(2, "first")).status).toBe(204);
    const rebuild = await putSnapshot(2, "second");
    expect(rebuild.status).toBe(204);
    const get = await fetchRaw(new Request(SNAP_URL, { headers: authHeaders() }));
    expect(new TextDecoder().decode(new Uint8Array(await get.arrayBuffer()))).toBe("second");
  });

  it("pull since before snapshot seq returns 410 snapshot_required", async () => {
    await seedDevice();
    await pushOps(3);
    await putSnapshot(2);
    const { status, body } = await fetchJSON(new Request(`${OPS_URL}?since=0`, { headers: authHeaders() }));
    expect(status).toBe(410);
    expect(body.error).toBe("snapshot_required");

    const ok = await fetchJSON(new Request(`${OPS_URL}?since=2`, { headers: authHeaders() }));
    expect(ok.status).toBe(200);
    expect(ok.body.ops.map((o: any) => o.id)).toEqual(["op-2"]);
  });

  it("rejects oversized snapshot with 413", async () => {
    const env = getEnv();
    await seedDevice();
    await pushOps(1);
    const small = { ...env, MAX_SNAPSHOT: "4" } as typeof env;
    const headers = new Headers(authHeaders());
    headers.set(SnapshotSeqHeader, "1");
    const res = await fetchRaw(
      new Request(SNAP_URL, { method: "PUT", headers, body: "too-large" }),
      small,
    );
    expect(res.status).toBe(413);
  });
});
