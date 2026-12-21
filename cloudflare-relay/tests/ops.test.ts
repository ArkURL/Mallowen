import { describe, expect, it } from "vitest";
import { TEST_DEVICE_ID, authHeaders, fetchJSON, jsonRequest, makeOp, seedDevice } from "./helpers";

const OPS_URL = "http://relay.test/v1/ops";

describe("ops", () => {
  it("pushes ops and assigns monotonic seq", async () => {
    await seedDevice();
    const ops = [makeOp("a"), makeOp("b")];
    const { status, body } = await fetchJSON(
      jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }),
    );
    expect(status).toBe(200);
    expect(body.accepted).toHaveLength(2);
    expect(body.accepted[0]).toEqual({ id: "a", seq: 1 });
    expect(body.accepted[1]).toEqual({ id: "b", seq: 2 });
    expect(body.rejected).toHaveLength(0);
  });

  it("is idempotent for duplicate op ids", async () => {
    await seedDevice();
    const ops = [makeOp("a"), makeOp("b")];
    await fetchJSON(jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }));
    const again = await fetchJSON(jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }));
    expect(again.status).toBe(200);
    expect(again.body.accepted).toEqual([
      { id: "a", seq: 1 },
      { id: "b", seq: 2 },
    ]);
  });

  it("rejects invalid ops without blocking valid ones", async () => {
    await seedDevice();
    const ops = [
      makeOp("good"),
      makeOp("bad-hlc", { hlc: "not-a-hlc" }),
      makeOp("bad-entity", { entity: "bogus" }),
      makeOp("", {}),
      makeOp("bad-value", { value: "not json" }),
    ];
    const { status, body } = await fetchJSON(
      jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }),
    );
    expect(status).toBe(200);
    expect(body.accepted).toEqual([{ id: "good", seq: 1 }]);
    expect(body.rejected).toHaveLength(4);
    for (const r of body.rejected) {
      expect(r.reason).toBe("invalid_op");
    }
  });

  it("pulls all ops and paginates with has_more", async () => {
    await seedDevice();
    const ops = ["a", "b", "c", "d", "e"].map((id, i) => makeOp(id, { hlc: `2000.${i}.mac` }));
    await fetchJSON(jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }));

    const all = await fetchJSON(new Request(`${OPS_URL}?since=0`, { headers: authHeaders() }));
    expect(all.status).toBe(200);
    expect(all.body.ops).toHaveLength(5);
    expect(all.body.next).toBe(5);
    expect(all.body.has_more).toBe(false);
    expect(all.body.ops[0].id).toBe("a");
    expect(all.body.ops[0].server_seq).toBe(1);
    expect(all.body.ops[0].device_id).toBe(TEST_DEVICE_ID);

    const first = await fetchJSON(new Request(`${OPS_URL}?since=0&limit=2`, { headers: authHeaders() }));
    expect(first.body.ops.map((o: any) => o.id)).toEqual(["a", "b"]);
    expect(first.body.has_more).toBe(true);
    expect(first.body.next).toBe(2);

    const second = await fetchJSON(new Request(`${OPS_URL}?since=${first.body.next}&limit=2`, { headers: authHeaders() }));
    expect(second.body.ops.map((o: any) => o.id)).toEqual(["c", "d"]);
    expect(second.body.has_more).toBe(true);
    expect(second.body.next).toBe(4);

    const last = await fetchJSON(new Request(`${OPS_URL}?since=${second.body.next}&limit=2`, { headers: authHeaders() }));
    expect(last.body.ops.map((o: any) => o.id)).toEqual(["e"]);
    expect(last.body.has_more).toBe(false);
    expect(last.body.next).toBe(5);
  });

  it("returns empty when since is past the latest seq", async () => {
    await seedDevice();
    const ops = [makeOp("a")];
    await fetchJSON(jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }));
    const { status, body } = await fetchJSON(new Request(`${OPS_URL}?since=99`, { headers: authHeaders() }));
    expect(status).toBe(200);
    expect(body.ops).toHaveLength(0);
    expect(body.next).toBe(99);
    expect(body.has_more).toBe(false);
  });

  it("validates since and limit query params", async () => {
    await seedDevice();
    const badSince = await fetchJSON(new Request(`${OPS_URL}?since=-1`, { headers: authHeaders() }));
    expect(badSince.status).toBe(400);
    expect(badSince.body.error).toBe("invalid_request");

    const badLimit = await fetchJSON(new Request(`${OPS_URL}?limit=0`, { headers: authHeaders() }));
    expect(badLimit.status).toBe(400);

    const cappedLimit = await fetchJSON(new Request(`${OPS_URL}?limit=9999`, { headers: authHeaders() }));
    expect(cappedLimit.status).toBe(200);
  });

  it("rejects more than 500 ops in one push", async () => {
    await seedDevice();
    const ops = Array.from({ length: 501 }, (_, i) => makeOp(`op-${i}`, { hlc: `4000.${i % 10}.mac` }));
    const { status, body } = await fetchJSON(
      jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: { ops } }),
    );
    expect(status).toBe(400);
    expect(body.error).toBe("invalid_request");
  });

  it("rejects non-object push bodies", async () => {
    await seedDevice();
    const { status, body } = await fetchJSON(
      jsonRequest(OPS_URL, { method: "POST", headers: authHeaders(), body: [] }),
    );
    expect(status).toBe(400);
    expect(body.error).toBe("invalid_request");
  });
});
