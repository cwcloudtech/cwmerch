import { useState } from "react";
import { Link } from "react-router-dom";
import { useI18n } from "../i18n/I18nContext";

// CookieBanner: the cookie notice of cwcloud-website (a discreet card at the
// bottom, an icon, the text): a "Terms of service" button when that page is
// enabled, and "OK", which hides it for good on this browser.
const KEY = "cwmerch.cookiesAccepted";

const accepted = () => {
  try {
    return localStorage.getItem(KEY) === "1";
  } catch {
    return false;
  }
};

const CookieBanner = ({ hasTerms }) => {
  const { t } = useI18n();
  const [shown, setShown] = useState(() => !accepted());
  if (!shown) return null;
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
      <p className="cookie-banner-text">{t("cookies.text")}</p>
      <div className="cookie-banner-actions">
        {hasTerms && (
          <Link to="/terms" className="btn btn-secondary btn-sm">
            {t("cookies.terms")}
          </Link>
        )}
        <button type="button" className="btn btn-primary btn-sm" onClick={accept}>
          {t("cookies.ok")}
        </button>
      </div>
    </div>
  );
};

export default CookieBanner;
