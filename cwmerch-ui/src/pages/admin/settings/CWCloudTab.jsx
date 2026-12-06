import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiActivity, FiCheckCircle, FiExternalLink, FiSave, FiSend, FiTrash2 } from "react-icons/fi";
import { api, cwcloudConsoleFor } from "../../../api/client";
import { useShop } from "../../../context/ShopContext";
import { useI18n } from "../../../i18n/I18nContext";
import { ErrorBox, Spinner, TextField } from "../../../components/ui";
import ErrorConsole, { aiErrorText } from "../../../components/ErrorConsole";

// CWCloudTab: the CWCloud email API key and the contact form
// (GET/PUT /v1/admin/cwcloud-settings). Everything lives in WordPress' own
// tables: the key in the CWCloud plugin's cwcloud-api-secret option, the
// contact recipient in Contact Form 7's form (or the admin email).
const toForm = (d) => ({
  apiUrl: d.apiUrl || "",
  apiKey: "",
  contactFormId: d.contactFormId || "",
  contactRecipient: d.contactRecipient || "",
  contactSubject: d.contactSubject || "",
  emailFrom: d.emailFrom || "",
});

const CWCloudTab = () => {
  const { t, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const [data, setData] = useState(null);
  const [form, setForm] = useState(null);
  const [error, setError] = useState(null);
  const [busy, setBusy] = useState(false);
  const [testTo, setTestTo] = useState("");
  const [testing, setTesting] = useState(false);
  const [conn, setConn] = useState(null);
  const [connError, setConnError] = useState(null);

  useEffect(() => {
    api
      .get("/v1/admin/cwcloud-settings")
      .then(({ data: d }) => {
        setData(d);
        setForm(toForm(d));
      })
      .catch(setError);
  }, []);

  if (!form) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (k) => (v) => setForm((f) => ({ ...f, [k]: v }));
  // the console button: the public CWCloud APIs only (not a tenant's API)
  const consoleUrl = cwcloudConsoleFor(form.apiUrl || data.apiUrl || "https://api.cwcloud.tech");

  const save = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      const body = { ...form };
      if (!body.apiKey) delete body.apiKey; // blank keeps the stored key
      const { data: d } = await api.put("/v1/admin/cwcloud-settings", body);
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

  const clearKey = async () => {
    setBusy(true);
    try {
      const { data: d } = await api.put("/v1/admin/cwcloud-settings", { clearApiKey: true });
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
      const { data: d } = await api.post("/v1/admin/cwcloud-settings/test-connection", { apiUrl: form.apiUrl, apiKey: form.apiKey });
      setConn(d);
    } catch (err) {
      setConnError(err);
    } finally {
      setTesting(false);
    }
  };

  const test = async () => {
    try {
      const { data: d } = await api.post("/v1/admin/cwcloud-settings/test-email", { to: testTo });
      if (d?.sent) toast.success(t("cwcloud.testSent", { to: testTo }));
      else toast.error(t("cwcloud.testFailed"));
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
        <TextField label={t("cwcloud.emailFrom")} dir="ltr" type="email" value={form.emailFrom} onChange={set("emailFrom")} hint={t("cwcloud.emailFromHint")} />
        <div className="inline-form">
          <TextField label={t("cwcloud.testTo")} dir="ltr" type="email" value={testTo} onChange={setTestTo} />
          <button type="button" className="btn btn-secondary" onClick={test} disabled={!testTo.includes("@")}>
            <FiSend aria-hidden="true" /> {t("cwcloud.sendTest")}
          </button>
        </div>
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
