import { useEffect, useState } from "react";
import { FaGithub, FaKey } from "react-icons/fa6";
import { FcGoogle } from "react-icons/fc";
import { api, apiUrl } from "../api/client";
import { useI18n } from "../i18n/I18nContext";
import type { OidcProvidersResponse } from "../api/types";

// each provider of the API, in display order
const PROVIDERS = [
  { id: "google", name: "Google", icon: FcGoogle },
  { id: "github", name: "GitHub", icon: FaGithub },
  { id: "keycloak", name: "Keycloak", icon: FaKey },
];

// OidcButtons, after cwclock's: one button per OIDC provider the API has
// configured (GET /v1/oidc); nothing while loading or without any
// CWMERCH_OIDC_* variable. An unknown account is created on the way back when
// registration is open.
const OidcButtons = ({ redirectAfter, signUp = false }: { redirectAfter: string; signUp?: boolean }) => {
  const { t } = useI18n();
  const [enabled, setEnabled] = useState<string[]>([]);
  useEffect(() => {
    let live = true;
    api
      .get<OidcProvidersResponse>("/v1/oidc")
      .then(({ data }) => live && setEnabled(Array.isArray(data?.providers) ? data.providers : []))
      .catch(() => live && setEnabled([]));
    return () => {
      live = false;
    };
  }, []);
  const shown = PROVIDERS.filter((p) => enabled.includes(p.id));
  if (shown.length === 0) return null;
  const start = (id: string) => {
    try {
      if (redirectAfter) sessionStorage.setItem("cwmerch.oidcRedirect", redirectAfter);
    } catch {
      /* ignore */
    }
    window.location.assign(`${apiUrl()}/v1/oidc/${id}/login`);
  };
  return (
    <>
      <div className="divider">
        <span>{t("auth.or")}</span>
      </div>
      {shown.map(({ id, name, icon: Icon }) => (
        <button key={id} type="button" className="btn btn-secondary btn-block oidc-btn" onClick={() => start(id)}>
          <Icon aria-hidden="true" /> {t(signUp ? "auth.signUpWith" : "auth.signInWith", { name })}
        </button>
      ))}
    </>
  );
};

export default OidcButtons;
