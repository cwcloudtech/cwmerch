import { type FormEvent, useEffect, useState } from "react";
import { FiSend } from "react-icons/fi";
import { api } from "../api/client";
import { useI18n } from "../i18n/I18nContext";

// NewsletterForm: the footer's subscription form, shown when the newsletter
// settings turn it on (GET /v1/shop/newsletter). The hidden "website" field
// is a honeypot: only bots fill it.
const NewsletterForm = () => {
  const { t, errMsg } = useI18n();
  const [enabled, setEnabled] = useState(false);
  const [email, setEmail] = useState("");
  const [website, setWebsite] = useState("");
  const [state, setState] = useState("idle");
  const [error, setError] = useState<any>(null);

  useEffect(() => {
    let live = true;
    api
      .get<{ enabled: boolean }>("/v1/shop/newsletter")
      .then(({ data }) => live && setEnabled(!!data?.enabled))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);

  if (!enabled) return null;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setState("sending");
    setError(null);
    try {
      await api.post("/v1/shop/newsletter/subscribe", { email, website });
      setState("done");
    } catch (err) {
      setError(errMsg(err));
      setState("idle");
    }
  };
  return (
    <div className="footer-newsletter">
      <h2 className="footer-title">{t("newsletter.form.title")}</h2>
      {state === "done" ? (
        <p className="footer-newsletter-done" role="status">
          {t("newsletter.form.done")}
        </p>
      ) : (
        <form className="footer-newsletter-form" onSubmit={submit}>
          <input
            type="email"
            required
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder={t("newsletter.form.placeholder")}
            aria-label={t("newsletter.form.placeholder")}
            autoComplete="email"
          />
          <input type="text" name="website" value={website} onChange={(e) => setWebsite(e.target.value)} className="sr-only" tabIndex={-1} autoComplete="off" aria-hidden="true" />
          <button type="submit" className="btn btn-primary btn-sm" disabled={state === "sending"} aria-label={t("newsletter.form.submit")}>
            <FiSend aria-hidden="true" /> <span className="footer-newsletter-label">{t("newsletter.form.submit")}</span>
          </button>
        </form>
      )}
      {error && <p className="footer-newsletter-error">{error}</p>}
    </div>
  );
};

export default NewsletterForm;
