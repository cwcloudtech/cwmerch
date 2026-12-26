import { type FormEvent, useState } from "react";
import { api } from "../../api/client";
import { type LoginResult, type SessionUser, useAuth } from "../../context/AuthContext";
import { useI18n } from "../../i18n/I18nContext";
import { assertionToJSON, preparePublicKeyRequestOptions, webauthnSupported } from "../../lib/webauthn";
import { ErrorBox } from "../../components/ui";
import { FiArrowLeft, FiKey, FiShield } from "react-icons/fi";
import type { MFAChallengeResponse } from "../../api/types";

// MfaChallenge is the second login step once /v1/users/login answered
// {mfaRequired, challengeToken, hasTotp, hasWebAuthn}: an authenticator code
// and/or a security key (WebAuthn / YubiKey). Ported from cwclock.
interface MfaChallengeProps {
  challenge: Partial<SessionUser> & Partial<MFAChallengeResponse> | { challengeToken: string | null; hasTotp: boolean; hasWebAuthn: boolean };
  onDone: (u: Partial<SessionUser> & Partial<MFAChallengeResponse>) => void;
  onCancel: () => void;
}

const MfaChallenge = ({ challenge, onDone, onCancel }: MfaChallengeProps) => {
  const { t, errMsg } = useI18n();
  const { setSession } = useAuth();
  const [code, setCode] = useState("");
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);

  const submitTotp = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const { data } = await api.post<LoginResult>("/v1/users/login/mfa/totp", { challengeToken: challenge.challengeToken, code: code.trim() });
      setSession(data);
      onDone?.(data);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const useKey = async () => {
    setError(null);
    setBusy(true);
    try {
      const { data: begin } = await api.post<{ ceremonyToken: string; options: any }>("/v1/users/login/mfa/webauthn/begin", { challengeToken: challenge.challengeToken });
      const assertion = await navigator.credentials.get(preparePublicKeyRequestOptions(begin.options));
      const { data } = await api.post<LoginResult>("/v1/users/login/mfa/webauthn/finish", { ceremonyToken: begin.ceremonyToken, credential: assertionToJSON(assertion) });
      setSession(data);
      onDone?.(data);
    } catch (err) {
      setError(err?.response ? errMsg(err) : t("auth.securityKeyFailed"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="card stack auth-card">
      <h2>{t("auth.mfaTitle")}</h2>
      <p className="muted">{t("auth.mfaIntro")}</p>
      {challenge.hasTotp && (
        <form className="stack" onSubmit={submitTotp}>
          <label className="field-label" htmlFor="mfa-code">
            {t("auth.mfaCode")}
          </label>
          <input
            id="mfa-code"
            className="input"
            type="text"
            inputMode="numeric"
            autoComplete="one-time-code"
            value={code}
            onChange={(e) => setCode(e.target.value)}
            autoFocus
          />
          <button type="submit" className="btn btn-primary" disabled={busy || !code.trim()}>
            <FiShield aria-hidden="true" /> {t("auth.mfaVerify")}
          </button>
        </form>
      )}
      {challenge.hasWebAuthn && webauthnSupported() && (
        <button type="button" className="btn btn-secondary" disabled={busy} onClick={useKey}>
          <FiKey aria-hidden="true" /> {t("auth.mfaUseKey")}
        </button>
      )}
      <ErrorBox error={error} />
      <button type="button" className="link-btn" onClick={onCancel}>
        <FiArrowLeft aria-hidden="true" /> {t("auth.backToLogin")}
      </button>
    </div>
  );
};

export default MfaChallenge;
