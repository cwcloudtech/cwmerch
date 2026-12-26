import { type FormEvent, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "react-toastify";
import { api } from "../../api/client";
import { type LoginResult, type SessionUser, useAuth } from "../../context/AuthContext";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { useSeo } from "../../lib/seo";
import OidcButtons from "../../components/OidcButtons";
import { ErrorBox, TextField } from "../../components/ui";
import MfaChallenge from "./MfaChallenge";
import { NEW_PASSWORD } from "../../lib/password";
import { FiLogIn, FiUserPlus } from "react-icons/fi";
import type { MFAChallengeResponse } from "../../api/types";

// inline: shown in place of a storefront page (preprod mode): signed in, the
// page reloads with the shop's data instead of going to the account.
const Login = ({ inline = false }: { inline?: boolean }) => {
  const { login, setSession, isAdmin } = useAuth();
  const { shopName, registrationEnabled } = useShop();
  const { t, errMsg } = useI18n();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const redirect = params.get("redirect") || "";
  const [loginForm, setLoginForm] = useState({ email: "", password: "" });
  const [reg, setReg] = useState({ name: "", surname: "", email: "", password: "" });
  const [challenge, setChallenge] = useState<null | Partial<SessionUser> & Partial<MFAChallengeResponse>>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  const [regError, setRegError] = useState<null | string>(null);
  useSeo({ title: `${t("auth.signIn")} – ${shopName}`, noindex: true });

  const afterLogin = (u: Partial<SessionUser> & Partial<MFAChallengeResponse>) => {
    toast.success(t("auth.welcome", { name: u?.displayName || u?.name || "" }));
    if (inline) {
      window.location.reload();
      return;
    }
    if (redirect.startsWith("/")) navigate(redirect, { replace: true });
    else if (u && (u.role === "superuser" || u.role === "manager") && !isAdmin) navigate("/my-account", { replace: true });
  };

  const submitLogin = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    setBusy(true);
    try {
      const data = await login(loginForm.email.trim(), loginForm.password);
      if (data?.mfaRequired) setChallenge(data);
      else afterLogin(data);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const submitRegister = async (e: FormEvent) => {
    e.preventDefault();
    setRegError(null);
    setBusy(true);
    try {
      const { data } = await api.post<LoginResult>("/v1/users/", { ...reg, email: reg.email.trim() });
      if (data?.token) {
        setSession(data);
        afterLogin(data);
      } else {
        toast.success(t("auth.registered"));
      }
    } catch (err) {
      setRegError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  if (challenge) {
    return (
      <div className="narrow">
        <MfaChallenge challenge={challenge} onDone={afterLogin} onCancel={() => setChallenge(null)} />
      </div>
    );
  }

  return (
    <div className={registrationEnabled ? "auth-grid" : "auth-grid auth-grid-single"}>
      <section className="card stack auth-card">
        <h2>{t("auth.signIn")}</h2>
        <form className="stack" onSubmit={submitLogin}>
          <TextField label={t("auth.emailOrUsername")} value={loginForm.email} onChange={(email) => setLoginForm({ ...loginForm, email })} required autoComplete="username" />
          <TextField label={t("auth.password")} type="password" value={loginForm.password} onChange={(password) => setLoginForm({ ...loginForm, password })} required autoComplete="current-password" />
          <ErrorBox error={error} />
          <button type="submit" className="btn btn-primary btn-block" disabled={busy}>
            <FiLogIn aria-hidden="true" /> {t("auth.signIn")}
          </button>
        </form>
        <Link to="/forgot-password" className="small">
          {t("auth.lostPassword")}
        </Link>
        <OidcButtons redirectAfter={redirect} />
      </section>
      {registrationEnabled && (
      <section className="card stack auth-card">
        <h2>{t("auth.register")}</h2>
        <form className="stack" onSubmit={submitRegister}>
          <div className="form-grid">
            <TextField label={t("auth.firstName")} value={reg.name} onChange={(name) => setReg({ ...reg, name })} required autoComplete="given-name" />
            <TextField label={t("auth.lastName")} value={reg.surname} onChange={(surname) => setReg({ ...reg, surname })} required autoComplete="family-name" />
          </div>
          <TextField label={t("auth.email")} type="email" value={reg.email} onChange={(email) => setReg({ ...reg, email })} required autoComplete="email" />
          <TextField label={t("auth.password")} hint={t("auth.passwordRules")} type="password" value={reg.password} onChange={(password) => setReg({ ...reg, password })} required {...NEW_PASSWORD} />
          <p className="small muted">{t("auth.privacyNotice")}</p>
          <ErrorBox error={regError} />
          <button type="submit" className="btn btn-secondary btn-block" disabled={busy}>
            <FiUserPlus aria-hidden="true" /> {t("auth.register")}
          </button>
        </form>
        <OidcButtons redirectAfter={redirect} signUp />
      </section>
      )}
    </div>
  );
};

export default Login;
