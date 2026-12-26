import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiCheck, FiCopy } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";
import { reproduceText } from "../pages/ai/connectionTest";

// ErrorConsole is the troubleshooting console shown under a failed AI call
// (after ~/shadai's): what the provider actually answered - its HTTP status,
// the endpoint and the body - with a copy button, so it can be pasted into a
// support ticket as is. Open by default: it shows up when something failed.

// aiErrorText formats the API's error detail ({provider, model, endpoint,
// status, body, error, cid}) as plain text; "" when there is none.
export const aiErrorText = (err: any) => {
  const d = err?.response?.data?.detail;
  if (!d) return "";
  let body = d.body || "";
  try {
    body = JSON.stringify(JSON.parse(body), null, 2);
  } catch {
    /* not JSON: shown as is */
  }
  return [
    `provider: ${d.provider || "?"}${d.model ? ` · model: ${d.model}` : ""}`,
    d.status ? `HTTP ${d.status}` : `HTTP ${err?.response?.status || "?"} (the provider could not be reached)`,
    d.endpoint || "",
    d.cid ? `cid: ${d.cid}` : "",
    d.error ? `error: ${d.error}` : "",
    body ? `\n${body}` : "",
  ]
    .filter(Boolean)
    .join("\n");
};

// aiReproduceText is the request to reproduce a failed chat prompt
// (global/ai-instruct-5): the call that failed as sent, every secret masked as
// ******* by the API (curl, then raw for Postman); "" when there is none.
export const aiReproduceText = (err: any) => reproduceText(err?.response?.data);

const ErrorConsole = ({ text, title, defaultOpen = true }: { text?: string | null; title?: string; defaultOpen?: boolean }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(defaultOpen);
  const [copied, setCopied] = useState(false);
  useEffect(() => setOpen(defaultOpen), [defaultOpen, text]);
  if (!text) return null;
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error(t("errorConsole.copyFailed"));
    }
  };
  return (
    <details className="error-console" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>{title || t("errorConsole.title")}</summary>
      <div className="error-console-bar">
        <button type="button" className="btn btn-secondary btn-sm" onClick={copy}>
          {copied ? <FiCheck aria-hidden="true" /> : <FiCopy aria-hidden="true" />} {copied ? t("errorConsole.copied") : t("errorConsole.copy")}
        </button>
      </div>
      <pre className="error-console-body" dir="ltr">
        {text}
      </pre>
    </details>
  );
};

export default ErrorConsole;
