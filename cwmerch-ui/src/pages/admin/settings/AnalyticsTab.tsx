import { type FormEvent, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiSave, FiTrash2 } from "react-icons/fi";
import { api } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useShop } from "../../../context/ShopContext";
import { useI18n } from "../../../i18n/I18nContext";
import { ConfirmModal, ErrorBox, Spinner, TextField, Toggle } from "../../../components/ui";
import type { Analytics, AnalyticsInput } from "../../../api/types";

// The trackers saved from here (CWCloud's has nothing to set).
type Part = "google" | "matomo";

const EMPTY = { google: { enabled: false, id: "", ecommerce: true, events: true, advertising: false }, matomo: { enabled: false, url: "", siteId: "" } };

// AnalyticsTab: CWCloud's tracker, Google Analytics and Matomo
// (GET/PUT /v1/admin/analytics; the last two live in the options of their
// WordPress plugins).
const AnalyticsTab = () => {
  const { t, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const { data: a, error, setData } = useAsync(async () => (await api.get<Analytics>("/v1/admin/analytics")).data, []);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState<Part | "">("");
  if (!a) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (part: Part, k: string) => (v: any) => setData({ ...a, [part]: { ...a[part], [k]: v } });
  const put = async (body: Partial<AnalyticsInput>) => {
    setBusy(true);
    try {
      const { data } = await api.put<Analytics>("/v1/admin/analytics", body);
      setData({ ...a, ...Object.fromEntries(Object.keys(body).map((k) => [k, data[k as keyof Analytics]])) });
      toast.success(t("admin.saved"));
      reloadShop();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  // the switch applies at once and keeps what is filled in; nothing filled in
  // yet: it waits for "Save"
  const filled = { google: !!a.google.id.trim(), matomo: !!(a.matomo.url.trim() && a.matomo.siteId.trim()) };
  const toggle = (part: Part) => (enabled: boolean) => (filled[part] ? put({ [part]: { ...a[part], enabled } }) : set(part, "enabled")(enabled));
  const actions = (part: Part, removable: boolean) => (
    <div className="row wrap">
      <button type="submit" className="btn btn-primary" disabled={busy}>
        <FiSave aria-hidden="true" /> {t("common.save")}
      </button>
      {removable && (
        <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => setRemoving(part)}>
          <FiTrash2 aria-hidden="true" /> {t("common.delete")}
        </button>
      )}
    </div>
  );
  const submit = (part: Part) => (e: FormEvent) => {
    e.preventDefault();
    put({ [part]: a[part] });
  };
  return (
    <div className="stack-lg">
      <p className="muted">{t("analytics.intro")}</p>
      <section className="card stack settings-section">
        <h2>{t("analytics.cwcloud")}</h2>
        <Toggle checked={a.cwcloud.enabled} disabled={busy || (!a.cwcloud.image && !a.cwcloud.enabled)} onChange={(enabled) => put({ cwcloud: { enabled } })} label={t("analytics.cwcloudEnabled")} hint={t("analytics.cwcloudHint")} />
        {a.cwcloud.image ? (
          <p className="small muted">
            {t("analytics.cwcloudSite")} <code>{a.cwcloud.site}</code>
            <br />
            <code dir="ltr" className="break-all">
              {a.cwcloud.image}
            </code>
          </p>
        ) : (
          <p className="notice notice-warning small">
            {t("errors.cwcloudApiRequired")} <Link to="/admin/settings/cwcloud">{t("settings.tabs.cwcloud")}</Link>
          </p>
        )}
      </section>
      <form className="card stack settings-section" onSubmit={submit("google")}>
        <h2>Google Analytics</h2>
        <Toggle checked={a.google.enabled} disabled={busy} onChange={toggle("google")} label={t("analytics.enabled")} hint={t("analytics.googleHint")} />
        <TextField
          label={t("analytics.googleId")}
          hint={t(a.google.source === "sitekit" ? "analytics.fromSiteKit" : "analytics.googleIdHint")}
          value={a.google.id}
          onChange={set("google", "id")}
          placeholder="G-XXXXXXXXXX"
          dir="ltr"
          maxLength={30}
        />
        <div>
          <Toggle checked={a.google.ecommerce} onChange={set("google", "ecommerce")} label={t("analytics.ecommerce")} />
        </div>
        <div>
          <Toggle checked={a.google.events} onChange={set("google", "events")} label={t("analytics.events")} />
        </div>
        <div>
          <Toggle checked={a.google.advertising} onChange={set("google", "advertising")} label={t("analytics.advertising")} />
        </div>
        {actions("google", !!a.google.id && a.google.source !== "sitekit")}
      </form>
      <form className="card stack settings-section" onSubmit={submit("matomo")}>
        <h2>Matomo</h2>
        <Toggle checked={a.matomo.enabled} disabled={busy} onChange={toggle("matomo")} label={t("analytics.enabled")} hint={t("analytics.matomoHint")} />
        <div className="form-grid">
          <TextField label={t("analytics.matomoUrl")} type="url" value={a.matomo.url} onChange={set("matomo", "url")} placeholder="https://matomo.example.com" dir="ltr" />
          <TextField label={t("analytics.matomoSite")} value={a.matomo.siteId} onChange={set("matomo", "siteId")} placeholder="1" inputMode="numeric" dir="ltr" maxLength={9} />
        </div>
        {actions("matomo", !!(a.matomo.url || a.matomo.siteId))}
      </form>
      <ConfirmModal
        show={!!removing}
        title={t("common.delete")}
        body={t("analytics.deleteBody", { name: removing === "google" ? "Google Analytics" : "Matomo" })}
        confirmLabel={t("common.delete")}
        onCancel={() => setRemoving("")}
        onConfirm={() => {
          const part = removing;
          setRemoving("");
          if (!part) return;
          put({ [part]: EMPTY[part] });
        }}
      />
    </div>
  );
};

export default AnalyticsTab;
