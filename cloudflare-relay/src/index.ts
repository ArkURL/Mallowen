import { requestDeviceID } from "./auth";
import { handleBlob } from "./blobs";
import { handleDevices } from "./devices";
import { handleEmail } from "./email";
import { RelayError, errorResponse, methodNotAllowed } from "./errors";
import { handleKey } from "./key";
import { metrics, metricsText } from "./metrics";
import { handleOps } from "./ops";
import { handlePairings } from "./pairings";
import { ServerVersionHeader } from "./protocol";
import { processReminderQueue } from "./reminder_worker";
import { runScheduled } from "./scheduled";
import { handleSnapshot } from "./snapshot";
import type { Env } from "./types";
import { cleanRequestID, newRequestID, redactLogPath } from "./util";
import { handleWxPusher } from "./wxpusher";

function stripBasePath(pathname: string, basePath: string | undefined): string | null {
  const base = (basePath ?? "").trim().replace(/\/+$/, "");
  if (base === "" || base === "/") {
    return pathname;
  }
  if (pathname === base) {
    return "/";
  }
  if (pathname.startsWith(base + "/")) {
    return pathname.slice(base.length);
  }
  return null;
}

async function dispatch(request: Request, env: Env, path: string): Promise<Response> {
  if (path === "/healthz") {
    if (request.method !== "GET") {
      methodNotAllowed("GET");
    }
    return new Response("ok\n", {
      status: 200,
      headers: { "Content-Type": "text/plain; charset=utf-8" },
    });
  }
  if (path === "/metrics") {
    if (request.method !== "GET") {
      methodNotAllowed("GET");
    }
    return new Response(metricsText(), {
      status: 200,
      headers: { "Content-Type": "text/plain; version=0.0.4; charset=utf-8" },
    });
  }
  if (path === "/v1/ops") {
    return handleOps(request, env);
  }
  if (path === "/v1/snapshot") {
    return handleSnapshot(request, env);
  }
  if (path === "/v1/blobs" || path.startsWith("/v1/blobs/")) {
    const rest = path === "/v1/blobs" ? "" : path.slice("/v1/blobs/".length);
    return handleBlob(request, env, rest);
  }
  if (path === "/v1/pairings" || path.startsWith("/v1/pairings/")) {
    const rest = path === "/v1/pairings" ? "" : path.slice("/v1/pairings/".length);
    return handlePairings(request, env, rest);
  }
  if (path === "/v1/devices" || path.startsWith("/v1/devices/")) {
    const rest = path === "/v1/devices" ? "" : path.slice("/v1/devices/".length);
    return handleDevices(request, env, rest);
  }
  if (path === "/v1/key") {
    return handleKey(request, env);
  }
  if (path === "/v1/email" || path.startsWith("/v1/email/")) {
    const rest = path === "/v1/email" ? "" : path.slice("/v1/email".length);
    return handleEmail(request, env, rest);
  }
  if (path === "/v1/wxpusher" || path.startsWith("/v1/wxpusher/")) {
    const rest = path === "/v1/wxpusher" ? "" : path.slice("/v1/wxpusher".length);
    return handleWxPusher(request, env, rest);
  }
  throw new RelayError(404, "not_found", "unknown endpoint");
}

export async function handleFetch(request: Request, env: Env): Promise<Response> {
  const started = Date.now();
  const url = new URL(request.url);
  const incomingID = cleanRequestID(request.headers.get("X-Request-Id") ?? "");
  const requestID = incomingID || newRequestID();
  metrics.requests++;
  metrics.inFlight++;

  let response: Response;
  try {
    const path = stripBasePath(url.pathname, env.BASE_PATH);
    if (path === null) {
      response = errorResponse(404, "not_found", "unknown endpoint");
    } else {
      response = await dispatch(request, env, path);
    }
  } catch (err) {
    if (err instanceof RelayError) {
      response = errorResponse(err.status, err.code, err.message, err.headers, err.details);
    } else {
      console.error(
        JSON.stringify({
          level: "error",
          request_id: requestID,
          method: request.method,
          path: redactLogPath(url.pathname),
          error: err instanceof Error ? err.message : String(err),
        }),
      );
      response = errorResponse(500, "internal", "internal server error");
    }
  } finally {
    metrics.inFlight--;
  }

  if (response.status >= 500) {
    metrics.errors++;
  }
  const headers = new Headers(response.headers);
  headers.set("X-Request-Id", requestID);
  headers.set(ServerVersionHeader, "1");
  const wrapped = new Response(response.body, {
    status: response.status,
    statusText: response.statusText,
    headers,
  });
  const durationMS = (Date.now() - started) / 1000;
  const deviceID = requestDeviceID(request);
  console.log(
    JSON.stringify({
      level: "info",
      request_id: requestID,
      method: request.method,
      path: redactLogPath(url.pathname),
      status: response.status,
      duration_ms: durationMS,
      device_id: deviceID,
    }),
  );
  return wrapped;
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    return handleFetch(request, env);
  },
  async scheduled(controller: ScheduledController, env: Env, ctx: ExecutionContext): Promise<void> {
    if (controller.cron === "* * * * *") {
      ctx.waitUntil(processReminderQueue(env));
      return;
    }
    ctx.waitUntil(
      (async () => {
        await runScheduled(env);
        await processReminderQueue(env);
      })(),
    );
  },
};
