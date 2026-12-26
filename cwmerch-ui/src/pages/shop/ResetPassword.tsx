import { type FormEvent, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "react-toastify";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { useSeo } from "../../lib/seo";
import AuthLogo from "../../components/AuthLogo";
import { ErrorBox, TextField } from "../../components/ui";
import { NEW_PASSWORD } from "../../lib/password";
import { FiSave } from "react-icons/fi";

const ResetPassword = () => {
  const { t, errMsg } = useI18n();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const token = params.get("token") || "";
  const [password, setPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  useSeo({ title: t("auth.resetTitle"), noindex: true });

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (password !== confirmPassword) {
      setError(t("errors.passwordsMismatch"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      await api.post("/v1/users/reset-password", { token, password, confirmPassword });
      toast.success(t("auth.resetDone"));
      navigate("/my-account", { replace: true });
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="container narrow">
      <AuthLogo />
      <h1>{t("auth.resetTitle")}</h1>
      {!token ? (
        <p className="notice notice-error">
          {t("auth.resetMissingToken")} <Link to="/forgot-password">{t("auth.forgotTitle")}</Link>
        </p>
      ) : (
        <form className="card stack" onSubmit={submit}>
          <TextField label={t("auth.newPassword")} hint={t("auth.passwordRules")} type="password" value={password} onChange={setPassword} required {...NEW_PASSWORD} autoFocus />
          <TextField label={t("auth.confirmPassword")} type="password" value={confirmPassword} onChange={setConfirmPassword} required {...NEW_PASSWORD} />
          <ErrorBox error={error} />
          <button type="submit" className="btn btn-primary" disabled={busy}>
            <FiSave aria-hidden="true" /> {t("auth.savePassword")}
          </button>
        </form>
      )}
    </div>
  );
};

export default ResetPassword;
