export class RelayError extends Error {
  status: number;
  code: string;
  headers?: Record<string, string>;
  details?: Record<string, unknown>;

  constructor(
    status: number,
    code: string,
    message: string,
    headers?: Record<string, string>,
    details?: Record<string, unknown>,
  ) {
    super(message);
    this.name = "RelayError";
    this.status = status;
    this.code = code;
    this.headers = headers;
    this.details = details;
  }
}

export function jsonResponse(value: unknown, status = 200, headers?: HeadersInit): Response {
  const h = new Headers(headers);
  h.set("Content-Type", "application/json");
  return new Response(JSON.stringify(value), { status, headers: h });
}

export function errorResponse(
  status: number,
  code: string,
  message: string,
  headers?: Record<string, string>,
  details?: Record<string, unknown>,
): Response {
  const body: Record<string, unknown> = { error: code, message };
  if (details !== undefined) {
    body.details = details;
  }
  return jsonResponse(body, status, headers);
}

export function methodNotAllowed(allow: string): never {
  throw new RelayError(405, "invalid_request", "method not allowed", { Allow: allow });
}

export function rateLimited(): never {
  throw new RelayError(429, "rate_limited", "too many requests", { "Retry-After": "1" });
}
