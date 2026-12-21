import { describe, expect, it } from "vitest";
import { fetchJSON, fetchRaw, seedDevice } from "./helpers";

describe("health and meta", () => {
  it("GET /healthz returns ok", async () => {
    await seedDevice();
    const res = await fetchRaw(new Request("http://relay.test/healthz"));
    expect(res.status).toBe(200);
    expect(await res.text()).toContain("ok");
  });

  it("GET /metrics returns prometheus text", async () => {
    await seedDevice();
    const res = await fetchRaw(new Request("http://relay.test/metrics"));
    expect(res.status).toBe(200);
    expect(res.headers.get("Content-Type")).toContain("text/plain");
    const text = await res.text();
    expect(text).toContain("mallowen_relay_requests_total");
  });

  it("unknown path returns 404 JSON", async () => {
    await seedDevice();
    const { status, body, headers } = await fetchJSON(new Request("http://relay.test/nope"));
    expect(status).toBe(404);
    expect(body.error).toBe("not_found");
    expect(headers.get("Content-Type")).toContain("application/json");
  });

  it("echoes and generates request ids and sets server version", async () => {
    await seedDevice();
    const res = await fetchRaw(new Request("http://relay.test/healthz", { headers: { "X-Request-Id": "req-abc" } }));
    expect(res.headers.get("X-Request-Id")).toBe("req-abc");
    expect(res.headers.get("X-Mallowen-Server-Version")).toBe("1");

    const generated = await fetchRaw(new Request("http://relay.test/healthz"));
    expect(generated.headers.get("X-Request-Id")).toBeTruthy();
    expect(generated.headers.get("X-Request-Id")).not.toBe("req-abc");
  });

  it("rejects wrong method on healthz", async () => {
    await seedDevice();
    const { status } = await fetchJSON(new Request("http://relay.test/healthz", { method: "POST" }));
    expect(status).toBe(405);
  });
});
