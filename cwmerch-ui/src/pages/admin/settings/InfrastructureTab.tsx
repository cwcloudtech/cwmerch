import { type FormEvent, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiActivity, FiSave, FiTrash2 } from "react-icons/fi";
import { api } from "../../../api/client";
import { useI18n } from "../../../i18n/I18nContext";
import { ErrorBox, SelectField, Spinner, TextField } from "../../../components/ui";
import type { View } from "../../../api/types";

// InfrastructureTab: what lets several instances of the API run side by side
// (GET/PUT /v1/admin/infrastructure, administrators only): the S3 bucket, where
// the media files and the AI assistant's downloads go. Each field left empty
// falls back to the API's environment variable; a stored value wins. The
// locks and limits the instances share are in the database: nothing to set.
const toForm = (d: View) => {
  const s = d.settings || {};
  return {
    mediaStorage: s.mediaStorage || "",
    aiDownloadStorage: s.aiDownloadStorage || "",
    s3: {
      endpoint: s.s3?.endpoint || "",
      region: s.s3?.region || "",
      bucket: s.s3?.bucket || "",
      accessKey: s.s3?.accessKey || "",
      secretKey: "",
      prefix: s.s3?.prefix || "",
      aiDownloadPrefix: s.s3?.aiDownloadPrefix || "",
      pathStyle: s.s3?.pathStyle === true ? "true" : s.s3?.pathStyle === false ? "false" : "",
    },
  };
};

const InfrastructureTab = () => {
  const { t, errMsg } = useI18n();
  const [data, setData] = useState<null | View>(null);
  const [form, setForm] = useState<null | { mediaStorage: string; aiDownloadStorage: string; s3: { endpoint: string; region: string; bucket: string; accessKey: string; secretKey: string; prefix: string; aiDownloadPrefix: string; pathStyle: string } }>(null);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [testing, setTesting] = useState("");

  useEffect(() => {
    api
      .get<View>("/v1/admin/infrastructure")
      .then(({ data: d }) => {
        setData(d);
        setForm(toForm(d));
      })
      .catch(setError);
  }, []);

  if (!form || !data) return error ? <ErrorBox error={error} /> : <Spinner />;
  const eff = data.effective || {};
  const src = data.source || {};
  const set = (k: string) => (v: any) => setForm((f) => f && { ...f, [k]: v });
  const setS3 = (k: string) => (v: any) => setForm((f) => f && { ...f, s3: { ...f.s3, [k]: v } });
  // where the effective value comes from, for a field left empty
  const from = (field: string, shown: string) => t(`infra.source.${src[field] || "default"}`, { value: shown ?? "" });

  const send = async (body: Record<string, any>) => {
    setBusy(true);
    try {
      const { data: d } = await api.put<View>("/v1/admin/infrastructure", body);
      setData(d);
      setForm(toForm(d));
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const body = () => ({
    mediaStorage: form.mediaStorage,
    aiDownloadStorage: form.aiDownloadStorage,
    s3: { ...form.s3, pathStyle: form.s3.pathStyle === "" ? null : form.s3.pathStyle === "true" },
  });

  const save = (e: FormEvent) => {
    e.preventDefault();
    send(body());
  };
  // a blank secret keeps the stored one: clearing is explicit
  const clear = (field: string) => send({ ...body(), clear: [field] });

  const test = async (what: string) => {
    setTesting(what);
    try {
      const { data: d } = await api.post<{ ok: boolean; error?: string }>(`/v1/admin/infrastructure/test-${what}`);
      if (d.ok) toast.success(t(`infra.${what}.ok`));
      else toast.error(t(`infra.${what}.failed`, { error: d.error }));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setTesting("");
    }
  };

  const secretHint = (field: string) => {
    const s = data.secrets?.[field];
    if (s === "settings") return t("infra.secretStored");
    if (s === "env") return t("infra.secretEnv");
    return t("infra.secretMissing");
  };

  return (
    <form className="stack-lg" onSubmit={save}>
      <section className="card stack settings-section">
        <h2>{t("infra.title")}</h2>
        <p className="muted small">{t("infra.intro")}</p>
        {!data.canStoreSecrets && <p className="text-danger small">{t("infra.noSecretKey")}</p>}
      </section>

      <section className="card stack settings-section">
        <h2>{t("infra.s3.title")}</h2>
        <p className="muted small">{t("infra.s3.intro")}</p>
        <p className="small">{eff.s3Configured ? t("infra.s3.configured", { bucket: eff.s3Bucket }) : t("infra.s3.notConfigured")}</p>
        <SelectField
          label={t("infra.mediaStorage")}
          value={form.mediaStorage}
          onChange={set("mediaStorage")}
          placeholder={t("infra.fromEnv", { value: eff.mediaStorage })}
          options={[
            { value: "db", label: t("infra.storage.db") },
            { value: "s3", label: t("infra.storage.s3") },
          ]}
          hint={t("infra.mediaStorageHint")}
        />
        <SelectField
          label={t("infra.aiDownloadStorage")}
          value={form.aiDownloadStorage}
          onChange={set("aiDownloadStorage")}
          placeholder={t("infra.fromEnv", { value: eff.aiDownloadStorage })}
          options={[
            { value: "disk", label: t("infra.storage.disk") },
            { value: "s3", label: t("infra.storage.s3") },
          ]}
          hint={t("infra.aiDownloadStorageHint")}
        />
        <TextField label={t("infra.s3.endpoint")} dir="ltr" value={form.s3.endpoint} onChange={setS3("endpoint")} placeholder={eff.s3Endpoint || "https://s3.fr-par.scw.cloud"} hint={from("s3.endpoint", eff.s3Endpoint)} />
        <TextField label={t("infra.s3.region")} dir="ltr" value={form.s3.region} onChange={setS3("region")} placeholder={eff.s3Region} hint={from("s3.region", eff.s3Region)} />
        <TextField label={t("infra.s3.bucket")} dir="ltr" value={form.s3.bucket} onChange={setS3("bucket")} placeholder={eff.s3Bucket} hint={from("s3.bucket", eff.s3Bucket)} />
        <TextField label={t("infra.s3.accessKey")} dir="ltr" value={form.s3.accessKey} onChange={setS3("accessKey")} placeholder={eff.s3AccessKey} hint={from("s3.accessKey", eff.s3AccessKey)} autoComplete="off" />
        <TextField
          label={t("infra.s3.secretKey")}
          dir="ltr"
          type="password"
          autoComplete="new-password"
          value={form.s3.secretKey}
          onChange={setS3("secretKey")}
          placeholder={data.secrets?.["s3.secretKey"] ? "••••••••" : ""}
          hint={secretHint("s3.secretKey")}
        />
        {data.secrets?.["s3.secretKey"] === "settings" && (
          <div>
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => clear("s3.secretKey")} disabled={busy}>
              <FiTrash2 aria-hidden="true" /> {t("infra.clearSecret")}
            </button>
          </div>
        )}
        <TextField label={t("infra.s3.prefix")} dir="ltr" value={form.s3.prefix} onChange={setS3("prefix")} placeholder={eff.s3Prefix} hint={from("s3.prefix", eff.s3Prefix)} />
        <TextField
          label={t("infra.s3.aiDownloadPrefix")}
          dir="ltr"
          value={form.s3.aiDownloadPrefix}
          onChange={setS3("aiDownloadPrefix")}
          placeholder={eff.aiDownloadPrefix}
          hint={from("s3.aiDownloadPrefix", eff.aiDownloadPrefix)}
        />
        <SelectField
          label={t("infra.s3.pathStyle")}
          value={form.s3.pathStyle}
          onChange={setS3("pathStyle")}
          placeholder={t("infra.fromEnv", { value: eff.s3PathStyle ? t("infra.yes") : t("infra.no") })}
          options={[
            { value: "true", label: t("infra.yes") },
            { value: "false", label: t("infra.no") },
          ]}
          hint={t("infra.s3.pathStyleHint")}
        />
      </section>

      <div className="sticky-save">
        <button type="submit" className="btn btn-primary" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
        <button type="button" className="btn btn-secondary" onClick={() => test("s3")} disabled={!!testing}>
          <FiActivity aria-hidden="true" /> {testing === "s3" ? t("common.loading") : t("infra.s3.test")}
        </button>
      </div>
    </form>
  );
};

export default InfrastructureTab;
