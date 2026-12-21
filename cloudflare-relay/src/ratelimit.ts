import type { Env } from "./types";
import { nowSeconds } from "./util";

// checkRateLimit implements a fixed-window counter in D1. It is used for the
// security-sensitive pairing endpoints; general API traffic can additionally
// be bounded by Cloudflare edge rate limiting rules.
export async function checkRateLimit(
  env: Env,
  bucket: string,
  limit: number,
  windowSeconds: number,
): Promise<boolean> {
  const now = nowSeconds();
  const windowStart = Math.floor(now / windowSeconds) * windowSeconds;
  await env.DB.prepare(
    `INSERT INTO rate_limit(bucket, window_start, count) VALUES(?1, ?2, 1)
     ON CONFLICT(bucket) DO UPDATE SET
       count = CASE WHEN rate_limit.window_start = excluded.window_start
                    THEN rate_limit.count + 1 ELSE 1 END,
       window_start = excluded.window_start`,
  )
    .bind(bucket, windowStart)
    .run();
  const row = await env.DB.prepare("SELECT count FROM rate_limit WHERE bucket = ?")
    .bind(bucket)
    .first<{ count: number }>();
  return (row?.count ?? 0) <= limit;
}

export const PAIR_CLAIM_IP_LIMIT = { limit: 30, window: 60 };
export const PAIR_CLAIM_CODE_LIMIT = { limit: 5, window: 60 };
export const PAIR_COMPLETE_IP_LIMIT = { limit: 60, window: 60 };
