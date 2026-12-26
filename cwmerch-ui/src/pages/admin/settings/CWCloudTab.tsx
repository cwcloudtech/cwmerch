import { type FormEvent, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiActivity, FiCheckCircle, FiExternalLink, FiSave, FiSend, FiTrash2 } from "react-icons/fi";
import { api, cwcloudConsoleFor } from "../../../api/client";
import { useShop } from "../../../context/ShopContext";
import { useI18n } from "../../../i18n/I18nContext";
import { ErrorBox, SelectField, Spinner, TextField } from "../../../components/ui";
import ErrorConsole, { aiErrorText } from "../../../components/ErrorConsole";
import type { CWCloudSettings, SMTPView } from "../../../api/types";

// CWCloudTab: the CWCloud email API key and the contact form
// (GET/PUT /v1/admin/cwcloud-settings). Everything lives in WordPress' own
// tables: the key in the CWCloud plugin's cwcloud-api-secret option, the
// contact recipient in Contact Form 7's form (or the admin email). Without a
// CWCloud key, the emails go out with the first one set of Brevo, SendGrid
// and an SMTP server (cwcloud > brevo > sendgrid > smtp).
const toForm = (d: CWCloudSettings) => ({
  apiUrl: d.apiUrl || "",
  apiKey: "",
  contactFormId: d.contactFormId || "",
  contactRecipient: d.contactRecipient || "",
  contactSubject: d.contactSubject || "",
  emailFrom: d.emailFrom || "",
  smtp: {
    host: d.smtp?.source === "settings" ? d.smtp.host || "" : "",
    port: d.smtp?.source === "settings" && d.smtp.port ? String(d.smtp.port) : "",
    username: d.smtp?.source === "settings" ? d.smtp.username || "" : "",
    password: "",
    security: d.smtp?.source === "settings" ? d.smtp.security || "starttls" : "starttls",
    from: d.smtp?.from || "",
    brevoApiKey: "",
    sendgridApiKey: "",
  },
});

const CWCloudTab = () => {
  const { t, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const [data, setData] = useState<null | CWCloudSettings>(null);
  const [form, setForm] = useState<null | { apiUrl: string; apiKey: string; contactFormId: string; contactRecipient: string; contactSubject: string; emailFrom: string; smtp: { host: string; port: string; username: string; password: string; security: string; from: string; brevoApiKey: string; sendgridApiKey: string } }>(null);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [testTo, setTestTo] = useState("");
  const [testing, setTesting] = useState(false);
  const [conn, setConn] = useState<null | { ok: boolean; email: string; username: string }>(null);
  const [connError, setConnError] = useState<any>(null);

  useEffect(() => {
    api
      .get<CWCloudSettings>("/v1/admin/cwcloud-settings")
      .then(({ data: d }) => {
        setData(d);
        setForm(toForm(d));
      })
      .catch(setError);
  }, []);

  if (!form || !data) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (k: string) => (v: any) => setForm((f) => f && { ...f, [k]: v });
  const setSmtp = (k: string) => (v: any) => setForm((f) => f && { ...f, smtp: { ...f.smtp, [k]: v } });
  // the console button: the public CWCloud APIs only (not a tenant's API)
  const consoleUrl = cwcloudConsoleFor(form.apiUrl || data.apiUrl || "https://api.cwcloud.tech");

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const body: Record<string, any> = { ...form };
      if (!body.apiKey) delete body.apiKey; // blank keeps the stored key
      const port = parseInt(form.smtp.port, 10);
      body.smtp = { ...form.smtp, port: Number.isFinite(port) ? port : 0 };
      for (const k of ["password", "brevoApiKey", "sendgridApiKey"]) if (!body.smtp[k]) delete body.smtp[k]; // blank keeps the stored one
      const { data: d } = await api.put<CWCloudSettings>("/v1/admin/cwcloud-settings", body);
      setData(d);
      setForm(toForm(d));
      toast.success(t("admin.saved"));
      reloadShop();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const clearSecret = (flag: string) => async () => {
    setBusy(true);
    try {
      const { data: d } = await api.put<CWCloudSettings>("/v1/admin/cwcloud-settings", { smtp: { [flag]: true } });
      setData(d);
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const clearKey = async () => {
    setBusy(true);
    try {
      const { data: d } = await api.put<CWCloudSettings>("/v1/admin/cwcloud-settings", { clearApiKey: true });
      setData(d);
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  // GET /v1/user with the key (the form's values, else the saved ones)
  const testConnection = async () => {
    setTesting(true);
    setConn(null);
    setConnError(null);
    try {
      const { data: d } = await api.post<{ ok: boolean; email: string; username: string }>("/v1/admin/cwcloud-settings/test-connection", { apiUrl: form.apiUrl, apiKey: form.apiKey });
      setConn(d);
    } catch (err) {
      setConnError(err);
    } finally {
      setTesting(false);
    }
  };

  const test = async () => {
    try {
      const { data: d } = await api.post<{ sent: boolean; error?: string }>("/v1/admin/cwcloud-settings/test-email", { to: testTo });
      if (d?.sent) toast.success(t("cwcloud.testSent", { to: testTo }));
      else toast.error(d?.error ? `${t("cwcloud.testFailed")} ${d.error}` : t("cwcloud.testFailed"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <form className="stack-lg" onSubmit={save}>
      <section className="card stack settings-section">
        <h2>{t("cwcloud.title")}</h2>
        <p className="muted small">{t("cwcloud.intro")}</p>
        {consoleUrl && (
          <div>
            <a className="btn btn-secondary btn-sm" href={consoleUrl} target="_blank" rel="noreferrer">
              <FiExternalLink aria-hidden="true" /> {t("cwcloud.openConsole")}
            </a>
          </div>
        )}
        <TextField label={t("cwcloud.apiUrl")} dir="ltr" type="url" value={form.apiUrl} onChange={set("apiUrl")} placeholder="https://api.cwcloud.tech" />
        <TextField
          label={t("cwcloud.apiKey")}
          dir="ltr"
          type="password"
          autoComplete="new-password"
          value={form.apiKey}
          onChange={set("apiKey")}
          placeholder={data.apiKeySet ? t("cwcloud.apiKeyStored") : ""}
          hint={data.apiKeySet ? t(`cwcloud.apiKeySource.${data.apiKeySource || "wordpress"}`) : t("cwcloud.apiKeyMissing")}
        />
        {data.apiKeySet && data.apiKeySource === "wordpress" && (
          <div>
            <button type="button" className="btn btn-secondary btn-sm" onClick={clearKey} disabled={busy}>
              <FiTrash2 aria-hidden="true" /> {t("cwcloud.clearKey")}
            </button>
          </div>
        )}
        <p className="muted small">{t(`cwcloud.transport.${data.transport || "none"}`)}</p>
        <TextField label={t("cwcloud.emailFrom")} dir="ltr" type="email" value={form.emailFrom} onChange={set("emailFrom")} hint={t("cwcloud.emailFromHint")} />
        <div className="inline-form">
          <TextField label={t("cwcloud.testTo")} dir="ltr" type="email" value={testTo} onChange={setTestTo} />
          <button type="button" className="btn btn-secondary" onClick={test} disabled={!testTo.includes("@")}>
            <FiSend aria-hidden="true" /> {t("cwcloud.sendTest")}
          </button>
        </div>
      </section>
      <section className="card stack settings-section">
        <h2>{t("smtp.providersTitle")}</h2>
        <p className="muted small">{t("smtp.providersIntro")}</p>
        {[
          ["brevoApiKey", "brevoKey", "clearBrevoApiKey", "Brevo"],
          ["sendgridApiKey", "sendgridKey", "clearSendgridApiKey", "SendGrid"],
        ].map(([field, source, clear, name]) => (
          <div key={field} className="stack-sm">
            <TextField
              label={t("smtp.apiKey", { name })}
              dir="ltr"
              type="password"
              autoComplete="new-password"
              value={form.smtp[field as keyof typeof form.smtp]}
              onChange={setSmtp(field)}
              placeholder={data.smtp?.[source as keyof SMTPView] ? t("cwcloud.apiKeyStored") : ""}
              hint={data.smtp?.[source as keyof SMTPView] === "env" ? t("smtp.keyFromEnv") : data.smtp?.canStorePassword ? undefined : t("smtp.noSecretKey")}
              disabled={!data.smtp?.canStorePassword}
            />
            {data.smtp?.[source as keyof SMTPView] === "settings" && (
              <div>
                <button type="button" className="btn btn-secondary btn-sm" onClick={clearSecret(clear)} disabled={busy}>
                  <FiTrash2 aria-hidden="true" /> {t("smtp.clearKey", { name })}
                </button>
              </div>
            )}
          </div>
        ))}
        <TextField label={t("smtp.from")} dir="ltr" type="email" value={form.smtp.from} onChange={setSmtp("from")} hint={t("smtp.fromHint")} />
      </section>
      <section className="card stack settings-section">
        <h2>{t("smtp.title")}</h2>
        <p className="muted small">{t("smtp.intro")}</p>
        {data.smtp?.source === "env" && <p className="muted small">{t("smtp.fromEnv", { host: data.smtp.host })}</p>}
        <div className="form-grid">
          <TextField label={t("smtp.host")} dir="ltr" value={form.smtp.host} onChange={setSmtp("host")} placeholder="smtp.example.com" />
          <TextField label={t("smtp.port")} dir="ltr" type="number" min={1} max={65535} value={form.smtp.port} onChange={setSmtp("port")}
            placeholder={form.smtp.security === "tls" ? "465" : "587"} />
          <SelectField
            label={t("smtp.security")}
            value={form.smtp.security}
            onChange={setSmtp("security")}
            options={["starttls", "tls", "none"].map((v) => ({ value: v, label: t(`smtp.securities.${v}`) }))}
          />
          <TextField label={t("smtp.username")} dir="ltr" autoComplete="off" value={form.smtp.username} onChange={setSmtp("username")} />
          <TextField
            label={t("smtp.password")}
            dir="ltr"
            type="password"
            autoComplete="new-password"
            value={form.smtp.password}
            onChange={setSmtp("password")}
            placeholder={data.smtp?.source === "settings" && data.smtp.passwordSet ? t("cwcloud.apiKeyStored") : ""}
            hint={data.smtp?.canStorePassword ? undefined : t("smtp.noSecretKey")}
            disabled={!data.smtp?.canStorePassword}
          />
        </div>
        {data.smtp?.source === "settings" && data.smtp.passwordSet && (
          <div>
            <button type="button" className="btn btn-secondary btn-sm" onClick={clearSecret("clearPassword")} disabled={busy}>
              <FiTrash2 aria-hidden="true" /> {t("smtp.clearPassword")}
            </button>
          </div>
        )}
      </section>
      <section className="card stack settings-section">
        <h2>{t("cwcloud.contactTitle")}</h2>
        <p className="muted small">{t(`cwcloud.contactMode.${data.contactMode}`)}</p>
        <TextField label={t("cwcloud.contactFormId")} dir="ltr" value={form.contactFormId} onChange={set("contactFormId")} hint={t("cwcloud.contactFormIdHint")} />
        <TextField
          label={t("cwcloud.contactRecipient")}
          dir="ltr"
          type="email"
          value={form.contactRecipient}
          onChange={set("contactRecipient")}
          hint={t(`cwcloud.recipientSource.${data.recipientSource || "admin_email"}`, { form: data.contactForm7 || "" })}
        />
        <TextField label={t("cwcloud.contactSubject")} value={form.contactSubject} onChange={set("contactSubject")} />
      </section>
      {(conn || connError) && (
        <section className="card stack" aria-live="polite">
          {conn && (
            <p className="text-success-line">
              <FiCheckCircle aria-hidden="true" /> {t("cwcloud.connectionOk", { who: conn.email || conn.username || "" })}
            </p>
          )}
          {connError && (
            <>
              <p className="text-danger">{errMsg(connError)}</p>
              <ErrorConsole text={aiErrorText(connError)} />
            </>
          )}
        </section>
      )}
      <div className="sticky-save">
        <button type="submit" className="btn btn-primary" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
        <button type="button" className="btn btn-secondary" onClick={testConnection} disabled={testing}>
          <FiActivity aria-hidden="true" /> {testing ? t("common.loading") : t("cwcloud.testConnection")}
        </button>
      </div>
    </form>
  );
};

export default CWCloudTab;
