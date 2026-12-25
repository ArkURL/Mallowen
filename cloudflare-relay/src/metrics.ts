export const metrics = {
  startedAt: Date.now(),
  requests: 0,
  errors: 0,
  inFlight: 0,
  opsPushed: 0,
  opsPulled: 0,
  blobsUploaded: 0,
  blobsDownloaded: 0,
  emailsSent: 0,
  emailsFailed: 0,
  wxpusherSent: 0,
  wxpusherFailed: 0,
};

export function metricsText(): string {
  const lines: string[] = [];
  const add = (name: string, help: string, kind: string, value: number) => {
    lines.push(`# HELP ${name} ${help}`);
    lines.push(`# TYPE ${name} ${kind}`);
    lines.push(`${name} ${value}`);
  };
  add("mallowen_relay_requests_total", "Total HTTP requests (isolate-local).", "counter", metrics.requests);
  add("mallowen_relay_request_errors_total", "HTTP responses with status 5xx (isolate-local).", "counter", metrics.errors);
  add("mallowen_relay_requests_in_flight", "HTTP requests being handled.", "gauge", metrics.inFlight);
  add("mallowen_relay_ops_pushed_total", "Operations accepted from clients (isolate-local).", "counter", metrics.opsPushed);
  add("mallowen_relay_ops_pulled_total", "Operations served to clients (isolate-local).", "counter", metrics.opsPulled);
  add("mallowen_relay_blobs_uploaded_total", "New blobs stored (isolate-local).", "counter", metrics.blobsUploaded);
  add("mallowen_relay_blobs_downloaded_total", "Blob downloads served (isolate-local).", "counter", metrics.blobsDownloaded);
  add("mallowen_relay_email_sent_total", "Email reminders sent (isolate-local).", "counter", metrics.emailsSent);
  add("mallowen_relay_email_failed_total", "Email delivery attempts that failed (isolate-local).", "counter", metrics.emailsFailed);
  add("mallowen_relay_wxpusher_sent_total", "WxPusher reminders sent (isolate-local).", "counter", metrics.wxpusherSent);
  add("mallowen_relay_wxpusher_failed_total", "WxPusher delivery attempts that failed (isolate-local).", "counter", metrics.wxpusherFailed);
  add("mallowen_relay_up_seconds", "Seconds since this isolate started.", "gauge", Math.floor((Date.now() - metrics.startedAt) / 1000));
  return lines.join("\n") + "\n";
}
