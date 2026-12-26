import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiCopy, FiExternalLink } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { ErrorBox, Spinner } from "../../components/ui";
import type { ExternalPromptResponse } from "../../api/types";

const DOC_URLS: Record<string, string> = {
  en: "https://www.cwcloud.tech/docs/tutorials/cwmerch#external-prompt",
  fr: "https://www.cwcloud.tech/fr/docs/tutorials/cwmerch#prompt-externe",
};

// Each request expires the key of the previous one: they run one after the
// other, so that the prompt shown last is the one whose key works, and a tab
// left before its turn creates no key.
let queue = Promise.resolve();

// ExternalPrompt: the beginning of a prompt to paste in any chat, which can
// then use the shop through the MCP server with plain HTTP requests. The API
// gives it with a new 24-hour key each time the tab is opened.
const ExternalPrompt = () => {
  const { t, formatDateTime, locale } = useI18n();
  const [template, setTemplate] = useState<null | ExternalPromptResponse>(null);
  const [error, setError] = useState<any>(null);

  useEffect(() => {
    let left = false;
    setTemplate(null);
    setError(null);
    queue = queue.then(async () => {
      if (left) return;
      try {
        const { data } = await api.get<ExternalPromptResponse>("/v1/ai/prompt-template", { params: { lng: locale } });
        if (!left) setTemplate(data);
      } catch (err) {
        if (!left) setError(err);
      }
    });
    return () => {
      left = true;
    };
  }, [locale]);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(template?.prompt || "");
      toast.success(t("common.copied"));
    } catch {
      toast.error(t("errorConsole.copyFailed"));
    }
  };

  return (
    <div className="stack-lg">
      <div className="section-head">
        <p className="muted" dir="auto">{t("ai.externalPrompt.intro")}</p>
        <a className="btn btn-secondary btn-sm" href={DOC_URLS[locale] || DOC_URLS.en} target="_blank" rel="noopener noreferrer">
          <FiExternalLink aria-hidden="true" /> {t("ai.externalPrompt.learnMore")}
        </a>
      </div>
      {error ? (
        <ErrorBox error={error} />
      ) : !template ? (
        <Spinner />
      ) : (
        <>
          <p className="notice notice-warning" dir="auto">
            {t("ai.externalPrompt.warning", { name: template.keyName })} {t("ai.externalPrompt.expiration", { date: formatDateTime(template.expiresAt) })}{" "}
            <Link to="/my-account/api-keys">{t("ai.externalPrompt.manageKeys")}</Link>
          </p>
          <div className="external-prompt">
            <div className="external-prompt-bar">
              <span className="muted small">markdown</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={copy}>
                <FiCopy aria-hidden="true" /> {t("common.copy")}
              </button>
            </div>
            <pre dir="ltr">
              <code>{template.prompt}</code>
            </pre>
          </div>
        </>
      )}
    </div>
  );
};

export default ExternalPrompt;
