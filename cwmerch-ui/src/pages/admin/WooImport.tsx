import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiCheckCircle, FiDatabase, FiPlay, FiRotateCcw, FiTrash2 } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, SelectField, TextField } from "../../components/ui";
import { type ImportOptions, Options, Progress } from "./ShopifyImport";
import type { ShopifyJob, WooImportConfig, WooImportTest } from "../../api/types";

const DEFAULT_OPTIONS: ImportOptions = { categories: true, products: true, customers: true, images: true, updateExisting: true, pages: true, orders: true };
// a cwmerch shop's own data, offered for the tables found (info.cwmerchData)
// a shop's other data, offered for what is found (info.cwmerchData): WooCommerce's
// own (options, coupons, taxes, shipping, reviews) and a cwmerch shop's
const DATA_PARTS = ["settings", "coupons", "taxes", "shipping", "reviews", "accounts", "ai", "invoices", "media", "announcements", "testimonials", "audit"];
// STEP_OPTION: the option a job step belongs to (to run again only what is missing)
const STEP_OPTION: Record<string, string> = {
  categories: "categories", products: "products", customers: "customers", pages: "pages", orders: "orders",
  settings: "settings", options: "settings", taxes: "taxes", shippingClasses: "shipping", shippingZones: "shipping",
  coupons: "coupons", reviews: "reviews", accounts: "accounts", users: "accounts", api_keys: "accounts",
  webauthn_credentials: "accounts", aiProviders: "ai", aiSubscriptions: "ai", ai_conversations: "ai", ai_prompts: "ai",
  invoices: "invoices", media: "media", links: "media", mediaSources: "media", productImages: "media", announcements: "announcements", testimonials: "testimonials",
  audit_log: "audit", sessions: "audit", ip_users: "audit", ip_bans: "audit", ip_geo: "audit",
};

// missingParts: the options of a finished job's steps that didn't complete (a
// failure, or fewer done than found), to run again without touching the rest.
const missingParts = (job: null | ShopifyJob) => {
  if (!job || job.status === "running") return [];
  const parts = new Set<string>();
  for (const s of job.steps || []) {
    if (!s) continue;
    const opt = STEP_OPTION[s.kind];
    if (opt && (s.failed > 0 || (s.total && s.done < s.total))) parts.add(opt);
  }
  return [...parts];
};

const PORTS: Record<string, number> = { mysql: 3306, postgresql: 5432 };
const EMPTY = { type: "mysql", host: "", port: 3306, database: "", user: "", password: "", prefix: "wp_", sslMode: "", apiUrl: "" };

// WooImport brings another WooCommerce shop in - a WordPress + WooCommerce
// site or another cwmerch shop - read from its MySQL / MariaDB or PostgreSQL
// database (only SELECT; a read-only user is enough), its images downloaded
// from its address. Unlike the database clone (which copies a database of
// this very shop), the other shop's content is added to this one: a product
// found again (the same source product) is updated, never one another import
// or the admin made; customers keep their WordPress password; the past orders
// come as they were (an option); pages and blog posts too.
const WooImport = () => {
  const { t, errMsg } = useI18n();
  const [conn, setConn] = useState(EMPTY);
  const [config, setConfig] = useState<Partial<WooImportConfig>>({ hasPassword: false, canSave: false });
  const [options, setOptions] = useState(DEFAULT_OPTIONS);
  const [info, setInfo] = useState<null | WooImportTest>(null);
  const [error, setError] = useState("");
  const [testing, setTesting] = useState(false);
  const [starting, setStarting] = useState(false);
  const [forgetting, setForgetting] = useState(false);
  const [job, setJob] = useState<null | ShopifyJob>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const set = (k: string) => (v: any) => {
    setConn((c) => ({ ...c, [k]: v }));
    setInfo(null);
  };

  useEffect(() => {
    api
      .get<WooImportConfig>("/v1/admin/woocommerce/config")
      .then(({ data }) => {
        setConfig(data);
        if (data.host) setConn((c) => ({ ...c, ...data, password: "" }));
      })
      .catch(() => {});
  }, []);
  const poll = useCallback(async () => {
    timer.current = undefined;
    try {
      const { data } = await api.get<ShopifyJob>("/v1/admin/woocommerce/job");
      setJob(data);
      if (data.status === "running") timer.current = setTimeout(poll, 1000);
    } catch {
      /* no import yet */
    }
  }, []);
  useEffect(() => {
    poll();
    return () => clearTimeout(timer.current);
  }, [poll]);
  const running = job?.status === "running";
  const savedPassword =
    config.hasPassword && conn.type === config.type && conn.host === config.host && conn.database === config.database && conn.user === config.user;
  const payload = () => ({ ...conn, port: Number(conn.port) || PORTS[conn.type] });
  const setType = (v: string) => {
    setConn((c) => ({ ...c, type: v, port: !c.port || Number(c.port) === PORTS[c.type] ? PORTS[v] : c.port, sslMode: "" }));
    setInfo(null);
  };
  const ready = conn.host.trim() && conn.database.trim() && conn.user.trim();

  const test = async () => {
    setTesting(true);
    setError("");
    try {
      const { data } = await api.post<WooImportTest>("/v1/admin/woocommerce/test", payload());
      setInfo(data);
      // everything found is preselected
      const found = data?.cwmerchData || {};
      setOptions((o) => ({ ...o, ...Object.fromEntries(DATA_PARTS.map((k) => [k, k in found])) }));
      api.get<WooImportConfig>("/v1/admin/woocommerce/config").then(({ data: c }) => setConfig(c)).catch(() => {});
    } catch (err) {
      setInfo(null);
      setError(errMsg(err));
    } finally {
      setTesting(false);
    }
  };
  const start = async (opts = options) => {
    setStarting(true);
    try {
      const { data } = await api.post<ShopifyJob>("/v1/admin/woocommerce/import", { ...payload(), options: opts });
      setJob(data);
      clearTimeout(timer.current);
      timer.current = setTimeout(poll, 1000);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setStarting(false);
    }
  };
  // run again only the parts that didn't complete: what is already here is
  // kept (no update), only the missing items are added
  const missing = missingParts(job);
  const partLabel = (k: string) => (DATA_PARTS.includes(k) ? t(`wooImport.data.${k}`) : t(`shopify.steps.${k}`));
  const rerunMissing = () => {
    const prev: Partial<ImportOptions> = job?.options || {};
    const opts: Partial<ImportOptions> = { images: prev.images !== false, only: prev.only, updateExisting: false };
    for (const k of missing) opts[k as Exclude<keyof ImportOptions, "only">] = true;
    // products need their categories, orders their products and customers (found again, not updated)
    if (opts.products || opts.orders) opts.categories = true;
    if (opts.orders) Object.assign(opts, { products: true, customers: true });
    start(opts);
  };
  const forget = async () => {
    setForgetting(false);
    try {
      await api.delete("/v1/admin/woocommerce/credentials");
      setConfig((c) => ({ ...c, hasPassword: false, host: "" }));
      setConn(EMPTY);
      setInfo(null);
      toast.success(t("wooImport.forgotten"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <div className="stack">
      <PageHead title={t("wooImport.title")} />
      <p className="muted">{t("wooImport.intro")}</p>
      <section className="card stack">
        <h2>
          <FiDatabase aria-hidden="true" /> {t("wooImport.connection")}
        </h2>
        <p className="small muted">{t("wooImport.connectionHint")}</p>
        <div className="form-grid">
          <SelectField
            label={t("wooImport.type")}
            value={conn.type}
            onChange={setType}
            options={[
              { value: "mysql", label: "MySQL / MariaDB" },
              { value: "postgresql", label: "PostgreSQL" },
            ]}
          />
          <TextField label={t("wooImport.host")} value={conn.host} onChange={set("host")} required autoComplete="off" placeholder="db.my-shop.com" />
          <TextField label={t("wooImport.port")} type="number" min={1} max={65535} value={conn.port} onChange={set("port")} />
          <TextField label={t("wooImport.database")} value={conn.database} onChange={set("database")} required autoComplete="off" />
          <TextField label={t("wooImport.prefix")} hint={t("wooImport.prefixHint")} value={conn.prefix} onChange={set("prefix")} placeholder="wp_" />
          <TextField label={t("wooImport.user")} hint={t("wooImport.userHint")} value={conn.user} onChange={set("user")} required autoComplete="off" />
          <TextField
            label={t("wooImport.password")}
            type="password"
            value={conn.password}
            onChange={set("password")}
            autoComplete="new-password"
            placeholder={savedPassword ? t("wooImport.passwordSaved") : ""}
            hint={config.canSave ? t("wooImport.passwordHint") : t("wooImport.passwordNotSaved")}
          />
          {conn.type === "postgresql" && (
            <SelectField
              label={t("wooImport.sslMode")}
              value={conn.sslMode}
              onChange={set("sslMode")}
              options={["", "disable", "prefer", "require", "verify-ca", "verify-full"].map((v) => ({
                value: v,
                label: v || t("wooImport.sslDefault"),
              }))}
            />
          )}
          <TextField
            label={t("wooImport.apiUrl")}
            hint={t("wooImport.apiUrlHint")}
            type="url"
            value={conn.apiUrl}
            onChange={set("apiUrl")}
            placeholder="https://api.my-shop.com"
          />
        </div>
        <ErrorBox error={error} />
        <div className="row wrap">
          <button type="button" className="btn btn-secondary" onClick={test} disabled={!ready || testing || running}>
            {testing ? t("common.loading") : t("wooImport.test")}
          </button>
          {config.host && (
            <button type="button" className="btn btn-link danger" onClick={() => setForgetting(true)}>
              <FiTrash2 aria-hidden="true" /> {t("wooImport.forget")}
            </button>
          )}
        </div>
      </section>
      {info && (
        <section className="card stack">
          <h2>
            <FiCheckCircle aria-hidden="true" /> {info.name || t("wooImport.title")}{" "}
            <span className="muted small">
              {info.cwmerch
                ? `cwmerch · ${t("wooImport.schemaVersion", { v: info.schemaVersion || "?" })}`
                : `WooCommerce ${info.version}`}{" "}
              · {info.type === "postgresql" ? "PostgreSQL" : "MySQL"}
            </span>
          </h2>
          <ul className="small">
            {info.url && <li>{info.url}</li>}
            <li>{t("wooImport.counts.categories", { n: info.categories })}</li>
            <li>{t("wooImport.counts.products", { n: info.products, variants: info.variants })}</li>
            {info.unsupported > 0 && <li>{t("wooImport.counts.unsupported", { n: info.unsupported })}</li>}
            <li>{t("wooImport.counts.customers", { n: info.customers })}</li>
            <li>{t("wooImport.counts.pages", { n: info.pages || 0 })}</li>
            <li>{t("wooImport.counts.orders", { n: info.orders || 0 })}</li>
            {DATA_PARTS.filter((k) => k in (info.cwmerchData || {})).map((k) => (
              <li key={k}>{t(`wooImport.data.${k}Count`, { n: info.cwmerchData?.[k] ?? 0 })}</li>
            ))}
            {info.imagesUrl && <li>{t("wooImport.counts.images", { url: info.imagesUrl })}</li>}
            {info.currency && info.localCurrency && info.currency !== info.localCurrency && (
              <li>
                <strong>{t("wooImport.currencyDiffers", { theirs: info.currency, ours: info.localCurrency })}</strong>
              </li>
            )}
          </ul>
          <Options
            options={options}
            setOptions={setOptions}
            show={["products", "only", "categories", "images", "updateExisting", "customers", "pages", "orders", ...DATA_PARTS.filter((k) => k in (info.cwmerchData || {}))]}
            hints={{
              categories: "wooImport.hints.categories",
              images: "wooImport.hints.images",
              updateExisting: "wooImport.hints.updateExisting",
              customers: "wooImport.hints.customers",
              pages: "wooImport.hints.pages",
              orders: "wooImport.hints.orders",
            }}
            labels={Object.fromEntries(DATA_PARTS.map((k) => [k, `wooImport.data.${k}`]))}
          />
          <div>
            <button type="button" className="btn btn-primary" onClick={() => start()} disabled={starting || running}>
              <FiPlay aria-hidden="true" /> {t("wooImport.start")}
            </button>
          </div>
        </section>
      )}
      <Progress job={job} passwordsNote="wooImport.passwordsNote" />
      {missing.length > 0 && ready && (
        <section className="card stack-sm">
          <p className="small">{t("wooImport.missing", { parts: missing.map((k) => partLabel(k)).join(", ") })}</p>
          <div>
            <button type="button" className="btn btn-secondary" onClick={rerunMissing} disabled={starting || running}>
              <FiRotateCcw aria-hidden="true" /> {t("wooImport.rerunMissing")}
            </button>
          </div>
        </section>
      )}
      <ConfirmModal
        show={forgetting}
        title={t("wooImport.forget")}
        body={t("wooImport.forgetBody")}
        confirmLabel={t("wooImport.forget")}
        onConfirm={forget}
        onCancel={() => setForgetting(false)}
      />
    </div>
  );
};

export default WooImport;
