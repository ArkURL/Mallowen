import { describe, expect, it } from "vitest";
import { checkRateLimit } from "../src/ratelimit";
import { fetchJSON, getEnv, jsonRequest, seedDevice } from "./helpers";

describe("rate limit", () => {
  it("allows requests up to the limit then denies", async () => {
    const env = getEnv();
    await seedDevice();
    const bucket = `test-bucket-${Date.now()}`;
    const limit = 3;
    const window = 60;
    for (let i = 0; i < limit; i++) {
      expect(await checkRateLimit(env, bucket, limit, window)).toBe(true);
    }
    expect(await checkRateLimit(env, bucket, limit, window)).toBe(false);
  });

  it("counts are isolated per bucket", async () => {
    const env = getEnv();
    await seedDevice();
    const bucketA = `a-${Date.now()}`;
    const bucketB = `b-${Date.now()}`;
    expect(await checkRateLimit(env, bucketA, 1, 60)).toBe(true);
    expect(await checkRateLimit(env, bucketA, 1, 60)).toBe(false);
    expect(await checkRateLimit(env, bucketB, 1, 60)).toBe(true);
  });

  it("claim endpoint returns 429 with Retry-After when the code limit is exceeded", async () => {
    await seedDevice();
    // PAIR_CLAIM_CODE_LIMIT is 5 per 60s for the same pairing code.
    const code = "AAAAAAAA";
    let limited = false;
    for (let i = 0; i < 8; i++) {
      const res = await fetchJSON(
        jsonRequest(`http://relay.test/v1/pairings/${code}/claim`, {
          method: "POST",
          headers: { "CF-Connecting-IP": "10.0.0.1" },
          body: { device_name: "joiner", platform: "macOS", public_key: "" },
        }),
      );
      if (res.status === 429) {
        expect(res.body.error).toBe("rate_limited");
        expect(res.headers.get("Retry-After")).toBe("1");
        limited = true;
        break;
      }
    }
    expect(limited).toBe(true);
  });
});
