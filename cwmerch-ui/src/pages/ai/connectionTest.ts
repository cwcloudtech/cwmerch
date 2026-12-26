import type { AiTestResponse, ProbeRequest, ReproRequest } from "../../api/types";
// Text of the consoles of the AI subscription form (global/ai-instruct-3): the
// troubleshooting console of a failed test or save, and the request a test
// sent, to reproduce it (curl, then raw for Postman).

const pretty = (body: string) => {
  if (body === undefined || body === null || body === "") return "";
  if (typeof body !== "string") return JSON.stringify(body, null, 2);
  try {
    return JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    return body;
  }
};

// failureText is a failed test: {http_code, endpoint, step, cid, body}.
export const failureText = (d: AiTestResponse) =>
  [
    `HTTP ${d.http_code ?? "— (no answer)"}`,
    d.endpoint || "",
    d.step ? `step: ${d.step}` : "",
    d.cid ? `cid: ${d.cid}` : "",
    d.body ? `\n${pretty(d.body)}` : "",
  ]
    .filter(Boolean)
    .join("\n");

// saveFailureText is a refused or failed call to the API itself (save, or a
// test the API refused): its status, endpoint, cid and body.
export const saveFailureText = (err: any, endpoint: string) => {
  const res = err?.response;
  return [
    `HTTP ${res?.status ?? "— (no answer)"}`,
    endpoint,
    res?.headers?.["x-cid"] ? `cid: ${res.headers["x-cid"]}` : "",
    res?.data ? `\n${pretty(res.data)}` : err?.message ? `\n${err.message}` : "",
  ]
    .filter(Boolean)
    .join("\n");
};

const shellQuote = (s: string) => `'${String(s).replace(/'/g, `'\\''`)}'`;

const requestBlock = (req: ReproRequest & Pick<ProbeRequest, "bearer_expires_at">) => {
  const all = req.headers || {};
  // header_order (a failed chat's request): the API's order; else by name
  const headers = Array.isArray(req.header_order) && req.header_order.length
    ? req.header_order.filter((n) => n in all).map((n) => [n, all[n]] as [string, string])
    : Object.entries(all).sort(([a], [b]) => a.localeCompare(b));
  const curl = [`curl -X ${req.method} ${shellQuote(req.url)}`, ...headers.map(([n, v]) => `  -H ${shellQuote(`${n}: ${v}`)}`)];
  if (req.body) curl.push(`  --data-raw ${shellQuote(req.body)}`);
  const raw = [`${req.method} ${req.url}`, ...headers.map(([n, v]) => `${n}: ${v}`)];
  const lines = ["# curl", curl.join(" \\\n"), "", "# Postman (raw)", raw.join("\n")];
  if (req.body) lines.push("", pretty(req.body));
  if (req.bearer_expires_at) lines.splice(0, 0, `# Bearer valid until ${req.bearer_expires_at}`, "");
  return lines.join("\n");
};

// reproduceText is the request a test (or a failed chat prompt, its secrets
// masked as *******) sent to the model; when the OIDC token request failed (no
// model request), that token request.
export const reproduceText = (d: { request?: ProbeRequest | ReproRequest | null; token_request?: ProbeRequest | ReproRequest | null } | null | undefined) => {
  if (d?.request) return requestBlock(d.request);
  if (d?.token_request) return `# OIDC token request\n${requestBlock(d.token_request)}`;
  return "";
};
