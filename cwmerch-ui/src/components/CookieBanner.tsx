import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { readConsent, saveConsent } from "../lib/analytics";
import { useI18n } from "../i18n/I18nContext";
import { FiCheck, FiFileText, FiX } from "react-icons/fi";

// CookieBanner: the cookie notice of cwcloud-website (a discreet card at the
// bottom, an icon, the text): a "Terms of service" button when that page is
// enabled, and "OK", which hides it for good on this browser. With Google
// Analytics (consent), it asks: "Accept" or "Refuse", and can be opened again
// from the footer (COOKIES_EVENT).
const KEY = "cwmerch.cookiesAccepted";
export const COOKIES_EVENT = "cwmerch:cookies";

const accepted = () => {
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return false;
  }
};

const CookieBanner = ({ hasTerms, consent }: { hasTerms: boolean; consent: boolean }) => {
  const { t } = useI18n();
  const [open, setShown] = useState(() => !accepted());
  const [choice, setChoice] = useState(readConsent);
  useEffect(() => {
    const reopen = () => {
      setChoice("");
      setShown(true);
    };
    window.addEventListener(COOKIES_EVENT, reopen);
    return () => window.removeEventListener(COOKIES_EVENT, reopen);
  }, []);
  if (consent ? choice : !open) return null;
  const decide = (value: string) => {
    saveConsent(value);
    setChoice(value);
    accept();
  };
  const accept = () => {
    try {
      localStorage.setItem(KEY, "1");
    } catch {
      /* storage unavailable: hidden until the page is reloaded */
    }
    setShown(false);
  };
  return (
    <div className="cookie-banner" role="region" aria-label={t("cookies.label")}>
      <span className="cookie-banner-icon" aria-hidden="true">
        <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
          <path d="M12 2a10 10 0 1 0 10 10 4 4 0 0 1-5-5 4 4 0 0 1-5-5" />
          <path d="M8.5 8.5v.01M16 15.5v.01M12 12v.01M11 17v.01M7 14v.01" />
        </svg>
      </span>
      <p className="cookie-banner-text">{t(consent ? "cookies.textAnalytics" : "cookies.text")}</p>
      <div className="cookie-banner-actions">
        {hasTerms && (
          <Link to="/terms" className="btn btn-secondary btn-sm">
            <FiFileText aria-hidden="true" /> {t("cookies.terms")}
          </Link>
        )}
        {consent ? (
          <>
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => decide("denied")}>
              <FiX aria-hidden="true" /> {t("cookies.refuse")}
            </button>
            <button type="button" className="btn btn-primary btn-sm" onClick={() => decide("granted")}>
              <FiCheck aria-hidden="true" /> {t("cookies.accept")}
            </button>
          </>
        ) : (
          <button type="button" className="btn btn-primary btn-sm" onClick={accept}>
            <FiCheck aria-hidden="true" /> {t("cookies.ok")}
          </button>
        )}
      </div>
    </div>
  );
};

export default CookieBanner;
