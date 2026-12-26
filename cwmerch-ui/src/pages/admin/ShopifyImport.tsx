import { type Dispatch, type FormEvent, type ReactNode, type SetStateAction, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiCheckCircle, FiCopy, FiExternalLink, FiFileText, FiKey, FiLink, FiPlay, FiRotateCcw, FiTrash2, FiUploadCloud, FiX, FiXCircle, FiZap } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, Field, Tabs, TextArea, TextField, Toggle } from "../../components/ui";
import ErrorConsole, { aiErrorText } from "../../components/ErrorConsole";
import type { FileReport, ShopifyAnalysis, ShopifyConfig, ShopifyJob, ShopifyOptions, ShopifyTest, ShopRef } from "../../api/types";

export type ImportOptions = Partial<ShopifyOptions>;

const KIND_BADGE: Record<string, string> = { products: "processing", customers: "completed", inventory: "on-hold", orders: "processing", unknown: "failed" };
const DEFAULT_OPTIONS: ImportOptions = { categories: true, products: true, customers: true, orders: true, images: true, updateExisting: true };
const SHOP_KEY = "cwmerch.shopifyShop";
const MULTIPART = { headers: { "Content-Type": "multipart/form-data" } };

// shopInput tidies what is typed or pasted: a myshopify.com address or an
// admin URL ("admin.shopify.com/store/my-shop") becomes the handle ("my-shop"),
// another address its host ("www.my-shop.com"); a name is kept as typed.
export const shopInput = (v: string) => {
  const raw = v || "";
  let s = raw.trim().toLowerCase().replace(/^https?:\/\//, "");
  const store = s.match(/^admin\.shopify\.com\/store\/([^/?#]+)/);
  if (store) return store[1];
  if (!/[./]/.test(s)) return raw; // a handle or a name
  s = s.split(/[/?#]/)[0];
  return s.replace(/\.myshopify\.com$/, "");
};
const isHandle = (v: string) => /^[a-z0-9][a-z0-9-]*$/.test(v || "");
const shopName = shopInput;

const readShop = () => {
  try {
    return shopName(localStorage.getItem(SHOP_KEY) || "");
  } catch {
    return "";
  }
};

// The App URL of an app that isn't embedded in the Shopify admin (Shopify's
// own placeholder page).
const APP_URL = "https://shopify.dev/apps/default-app-home";

// CopyField is a value to paste in the app's configuration, with a copy button.
interface CopyFieldProps {
  label: string;
  hint?: string;
  value: string;
  onCopy: (text: string) => void;
  children?: ReactNode;
}

const CopyField = ({ label, hint, value, onCopy, children }: CopyFieldProps) => {
  const { t } = useI18n();
  return (
    <div className="copy-field">
      <div className="row-between">
        <strong className="small">{label}</strong>
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => onCopy(value)} aria-label={`${t("shopify.copy")} – ${label}`}>
          <FiCopy aria-hidden="true" /> {t("shopify.copy")}
        </button>
      </div>
      <code className="copy-field-value break">{value}</code>
      {children}
      {hint && <p className="small muted">{hint}</p>}
    </div>
  );
};

// the store behind what is typed, or none found
type Resolved = Partial<ShopRef> & { notFound?: boolean };

// ShopResolution shows the store found for what was typed.
const ShopResolution = ({ resolving, resolved }: { resolving: boolean; resolved: null | Resolved }) => {
  const { t } = useI18n();
  if (resolving) return <p className="small muted shop-resolution">{t("shopify.resolving")}</p>;
  if (!resolved) return null;
  if (resolved.notFound) return <p className="small muted shop-resolution">{t("shopify.notFound")}</p>;
  return (
    <p className="small shop-resolution">
      <FiCheckCircle aria-hidden="true" className="text-success" />{" "}
      {resolved.name ? (
        <>
          <strong>{resolved.name}</strong> · <code>{resolved.domain}</code>
          {resolved.currency && <span className="muted"> · {resolved.currency}</span>}
        </>
      ) : (
        <>
          <code>{resolved.domain}</code> <span className="muted">{t("shopify.protected")}</span>
        </>
      )}
    </p>
  );
};

// FileSummary is one uploaded file: its detected kind and what it holds.
const FileSummary = ({ file, onRemove }: { file: FileReport; onRemove: () => void }) => {
  const { t } = useI18n();
  const counts = (["products", "variants", "images", "categories", "customers", "stockLevels", "orders"] as const).filter((k) => file[k]);
  return (
    <li className="shopify-file">
      <FiFileText aria-hidden="true" />
      <div className="grow">
        <div className="row wrap">
          <strong className="break">{file.name}</strong>
          <span className={`badge badge-${KIND_BADGE[file.kind] || "pending"}`}>{t(`shopify.kinds.${file.kind}`)}</span>
        </div>
        {!file.error && (
          <p className="small muted">
            {[t("shopify.rows", { n: file.rows }), ...counts.map((k) => t(`shopify.counts.${k}`, { n: file[k] }))].join(" · ")}
          </p>
        )}
        {file.error && <p className="small text-danger">{file.error}</p>}
        {file.warnings?.map((w) => (
          <p key={w} className="small muted">
            ⚠ {w}
          </p>
        ))}
      </div>
      <button type="button" className="icon-btn" onClick={onRemove} aria-label={t("common.remove")} title={t("common.remove")}>
        <FiX />
      </button>
    </li>
  );
};

// hints: per-option hint keys replacing Shopify's (another source's wording).
// labels: options of a source of its own (a cwmerch shop's settings, AI...):
// label key per option, its hint key being the label's + "Hint".
// texts: another label for the "update existing" option.
interface OptionsProps {
  options: ImportOptions;
  setOptions: Dispatch<SetStateAction<ImportOptions>>;
  show: string[];
  hints?: Record<string, string>;
  labels?: Record<string, string>;
  texts?: Record<string, string>;
}

export const Options = ({ options, setOptions, show, hints = {}, labels = {}, texts = {} }: OptionsProps) => {
  const { t } = useI18n();
  const hint = (k: string) => t(hints[k] || `shopify.options.${k}Hint`);
  const set = (k: string) => (v: any) => setOptions((o) => ({ ...o, [k]: v }));
  return (
    <div className="stack-sm">
      {show.includes("products") && <Toggle checked={options.products} onChange={set("products")} label={t("shopify.options.products")} />}
      {show.includes("categories") && (
        <Toggle checked={options.categories} onChange={set("categories")} label={t("shopify.options.categories")} hint={hint("categories")} />
      )}
      {show.includes("only") && options.products && (
        <TextArea
          label={t("shopify.options.only")}
          hint={t("shopify.options.onlyHint")}
          rows={2}
          value={options.only?.[0] || ""}
          onChange={(v) => setOptions((o) => ({ ...o, only: v.trim() ? [v] : [] }))}
        />
      )}
      {show.includes("images") && <Toggle checked={options.images} onChange={set("images")} label={t("shopify.options.images")} hint={hint("images")} />}
      {show.includes("updateExisting") && (
        <Toggle checked={options.updateExisting} onChange={set("updateExisting")} label={t(texts.updateExisting || "shopify.options.updateExisting")} hint={hint("updateExisting")} />
      )}
      {show.includes("theme") && <Toggle checked={!!options.theme} onChange={set("theme")} label={t("shopify.options.theme")} hint={hint("theme")} />}
      {show.includes("customers") && (
        <Toggle checked={options.customers} onChange={set("customers")} label={t("shopify.options.customers")} hint={hint("customers")} />
      )}
      {show.includes("pages") && <Toggle checked={!!options.pages} onChange={set("pages")} label={t("shopify.options.pages")} hint={hint("pages")} />}
      {show.includes("orders") && <Toggle checked={!!options.orders} onChange={set("orders")} label={t("shopify.options.orders")} hint={hint("orders")} />}
      {Object.keys(labels)
        .filter((k) => show.includes(k))
        .map((k) => (
          <Toggle key={k} checked={!!options[k as keyof ImportOptions]} onChange={set(k)} label={t(labels[k])} hint={t(`${labels[k]}Hint`)} />
        ))}
      {/* every import: the shop in preprod mode before anything comes in */}
      <Toggle checked={!!options.preprod} onChange={set("preprod")} label={t("shopify.options.preprod")} hint={t("shopify.options.preprodHint")} />
    </div>
  );
};

// Progress shows the running or last import.
export const Progress = ({ job, passwordsNote = "shopify.passwordsNote" }: { job: ShopifyJob | null; passwordsNote?: string }) => {
  const { t } = useI18n();
  if (!job) return null;
  return (
    <section className="card stack" aria-live="polite">
      <div className="row-between">
        <h2>{t("shopify.progress")}</h2>
        {job.status === "running" && <span className="badge badge-processing">{t("shopify.running")}</span>}
        {job.status === "done" && (
          <span className="badge badge-completed">
            <FiCheckCircle aria-hidden="true" /> {t("shopify.done")}
          </span>
        )}
        {job.status === "failed" && <span className="badge badge-failed">{job.error}</span>}
      </div>
      {job.steps?.length === 0 && <p className="muted">{t("shopify.starting")}</p>}
      {job.steps?.filter((s) => !!s).map((s) => {
        const pct = s.total ? Math.min(100, Math.round((s.done / s.total) * 100)) : job.status === "running" ? 0 : 100;
        return (
          <div key={s.kind} className="stack-sm">
            <div className="row-between">
              <strong>{t(`shopify.steps.${s.kind}`)}</strong>
              <span className="small muted">{s.total ? `${s.done} / ${s.total}` : s.done}</span>
            </div>
            <div className="progress" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
              <div className="progress-bar" style={{ width: `${pct}%` }} />
            </div>
            <p className="small muted">
              {t("shopify.stepCounts", { created: s.created, updated: s.updated, unchanged: s.unchanged || 0, skipped: s.skipped, failed: s.failed })}
            </p>
          </div>
        );
      })}
      {job.errors?.length > 0 && (
        <details>
          <summary className="small">{t("shopify.problems", { n: job.errors.length })}</summary>
          <ul className="small">
            {job.errors.map((e, i) => (
              <li key={i} className="break">
                {e}
              </li>
            ))}
          </ul>
        </details>
      )}
      {job.status === "done" && job.options?.customers && <p className="small muted">{t(passwordsNote)}</p>}
    </section>
  );
};

// ShopifyImport brings a Shopify shop's products, categories and customers
// in: from its CSV exports (several at once, each recognised automatically)
// or from its Admin API through an app made in Shopify's Dev Dashboard
// (client ID + secret: client credentials grant, else OAuth).
const ShopifyImport = () => {
  const { t, errMsg, locale } = useI18n();
  const [tab, setTab] = useState("files");
  const [files, setFiles] = useState<{ file: File; report: FileReport }[]>([]); // [{file, report}]
  const [duplicates, setDuplicates] = useState<null | { [x: string]: number; }>(null); // {products, customers, stockLevels} between files
  const [analyzing, setAnalyzing] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [options, setOptions] = useState(DEFAULT_OPTIONS);
  const [shop, setShop] = useState(readShop);
  // the store behind what is typed: {domain, name, currency, protected} |
  // {notFound} | null (not looked up yet)
  const [resolved, setResolved] = useState<null | Resolved>(null);
  const [resolving, setResolving] = useState(false);
  const [clientId, setClientId] = useState("");
  const [clientSecret, setClientSecret] = useState("");
  const [legacy, setLegacy] = useState(false); // a legacy custom app's token
  const [token, setToken] = useState("");
  // an OAuth connection made with "Connect with Shopify" (back from Shopify)
  const [connection, setConnection] = useState<null | string>(null);
  const [config, setConfig] = useState<ShopifyConfig>({ scopes: "read_products,read_inventory,read_customers", redirectUri: "", saved: {}, canSave: false });
  const [forgetting, setForgetting] = useState(false);
  const saved = config.saved || {};
  // a secret / token left empty is the saved one (same store and client ID)
  const savedSecret = !legacy && saved.method === "app" && saved.hasSecret && clientId === saved.clientId;
  const savedToken = legacy && saved.method === "legacy" && saved.hasToken;
  const [needsOAuth, setNeedsOAuth] = useState(false);
  const [oauthDetail, setOauthDetail] = useState("");
  const [info, setInfo] = useState<null | ShopifyTest>(null);
  const [testing, setTesting] = useState(false);
  const [apiError, setApiError] = useState<any>(null);
  const [job, setJob] = useState<null | ShopifyJob>(null);
  const [starting, setStarting] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const poll = useCallback(async () => {
    timer.current = undefined;
    try {
      const { data } = await api.get<ShopifyJob>("/v1/admin/shopify/job");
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

  // look the store up as it is typed (debounced): its name and address
  useEffect(() => {
    const v = (shop || "").trim();
    setResolved(null);
    if (v.length < 2) return undefined;
    let live = true;
    const timer = setTimeout(async () => {
      setResolving(true);
      try {
        const { data } = await api.get<ShopRef>("/v1/admin/shopify/resolve", { params: { shop: v } });
        if (live) setResolved(data);
      } catch {
        if (live) setResolved({ notFound: true });
      } finally {
        if (live) setResolving(false);
      }
    }, 600);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [shop]);

  useEffect(() => {
    api
      .get<ShopifyConfig>("/v1/admin/shopify/config")
      .then(({ data }) => {
        setConfig((c) => ({ ...c, ...data }));
        // pre-fill what was saved (the secrets stay on the server)
        const sv = data.saved || {};
        if (sv.shop) {
          setShop((cur) => cur || shopName(sv.shop || ""));
          if (sv.method === "legacy") setLegacy(true);
          else setClientId((cur) => cur || sv.clientId || "");
        }
      })
      .catch(() => {});
  }, []);

  // analyze sends every file (the ones already there too): the duplicates
  // between files are then counted on the whole set
  const analyze = async (all: File[]) => {
    if (!all.length) {
      setFiles([]);
      setDuplicates(null);
      return;
    }
    setAnalyzing(true);
    try {
      const form = new FormData();
      all.forEach((f) => form.append("files", f));
      const { data } = await api.post<ShopifyAnalysis>("/v1/admin/shopify/analyze", form, MULTIPART);
      setFiles(all.map((file, i) => ({ file, report: data.files?.[i] || { name: file.name, kind: "unknown" } })));
      setDuplicates(data.duplicates || null);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setAnalyzing(false);
    }
  };

  const addFiles = (list: File[]) => {
    const csv = list.filter((f) => /\.(csv|txt)$/i.test(f.name) || f.type === "text/csv");
    if (csv.length < list.length) toast.warn(t("shopify.csvOnly"));
    if (!csv.length) return;
    // a file dropped again replaces the previous one of the same name
    analyze([...files.map((f) => f.file).filter((f) => !csv.some((c) => c.name === f.name)), ...csv]);
  };

  const kinds = new Set(files.map((f) => f.report.kind));
  const importable = files.some((f) => ["products", "customers", "inventory", "orders"].includes(f.report.kind) && !f.report.error);

  const importFiles = async () => {
    setStarting(true);
    try {
      const form = new FormData();
      files.filter((f) => !f.report.error).forEach((f) => form.append("files", f.file));
      form.append("options", JSON.stringify(options));
      const { data } = await api.post<ShopifyJob>("/v1/admin/shopify/import", form, MULTIPART);
      setJob(data);
      clearTimeout(timer.current);
      timer.current = setTimeout(poll, 800);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setStarting(false);
    }
  };

  const remember = (s: string) => {
    try {
      localStorage.setItem(SHOP_KEY, s);
    } catch {
      /* not remembered */
    }
  };

  // the credentials of the API calls: the OAuth connection, else the app's
  // client ID and secret, else a legacy app's token
  // the store as resolved (its myshopify.com address), else as typed
  const shopValue = resolved?.domain || shop;
  const credentials = () =>
    connection ? { connection } : legacy ? { shop: shopValue, token, method: "legacy" } : { shop: shopValue, clientId, clientSecret, method: "app" };

  const reloadConfig = () =>
    api
      .get<ShopifyConfig>("/v1/admin/shopify/config")
      .then(({ data }) => setConfig((c) => ({ ...c, ...data })))
      .catch(() => {});

  const forget = async () => {
    try {
      await api.delete("/v1/admin/shopify/credentials");
      setClientId("");
      setClientSecret("");
      setToken("");
      setInfo(null);
      toast.success(t("shopify.forgotten"));
      reloadConfig();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setForgetting(false);
    }
  };

  const runTest = async (creds: any) => {
    setTesting(true);
    setInfo(null);
    setApiError(null);
    setOauthDetail("");
    setNeedsOAuth(false);
    try {
      const { data } = await api.post<ShopifyTest>("/v1/admin/shopify/test", creds);
      setInfo(data);
      if (data.domain) remember(shopName(data.domain));
      reloadConfig(); // the credentials that worked are now saved
    } catch (err) {
      if (err?.response?.data?.i18n_code === "errors.shopifyNotSameOrganization") setNeedsOAuth(true);
      else if (err?.response?.data?.i18n_code === "errors.shopifyConnectionExpired") setConnection(null);
      setApiError(err);
    } finally {
      setTesting(false);
    }
  };
  const test = (e: FormEvent) => {
    e?.preventDefault();
    runTest(credentials());
  };

  // back from Shopify's approval page: ?connection=… (or ?shopifyError=…)
  useEffect(() => {
    const q = new URLSearchParams(window.location.search);
    const conn = q.get("connection");
    const failed = q.get("shopifyError");
    if (!conn && !failed) return;
    window.history.replaceState(null, "", window.location.pathname);
    setTab("api");
    if (failed) {
      toast.error(t(`shopify.oauthErrors.${failed}`, { defaultValue: t("shopify.oauthErrors.exchange") }));
      // what Shopify answered when the code exchange failed
      if (q.get("shopifyDetail")) setOauthDetail(q.get("shopifyDetail") || "");
      return;
    }
    if (q.get("shop")) setShop(shopName(q.get("shop") || ""));
    setConnection(conn);
    runTest({ connection: conn });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const connectOAuth = async () => {
    setApiError(null);
    try {
      const { data } = await api.post<{ url: string; redirectUri: string }>("/v1/admin/shopify/oauth/start", { shop: shopValue, clientId, clientSecret });
      remember(shopName(shopValue));
      window.location.assign(data.url);
    } catch (err) {
      setApiError(err);
    }
  };

  const importAPI = async () => {
    setStarting(true);
    setApiError(null);
    try {
      const { data } = await api.post<ShopifyJob>("/v1/admin/shopify/import-api", { ...credentials(), options });
      setJob(data);
      clearTimeout(timer.current);
      timer.current = setTimeout(poll, 800);
    } catch (err) {
      setApiError(err);
    } finally {
      setStarting(false);
    }
  };

  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(t("shopify.copied"));
    } catch {
      /* clipboard unavailable */
    }
  };
  const scopes = (config.scopes || "").split(",").filter(Boolean);

  const currencyMismatch = info && info.currency && info.localCurrency && info.currency !== info.localCurrency;

  return (
    <div className="stack">
      <PageHead title={t("shopify.title")} subtitle={t("shopify.subtitle")} />
      <Tabs
        tabs={[
          { id: "files", label: t("shopify.tabFiles") },
          { id: "api", label: t("shopify.tabApi") },
        ]}
        active={tab}
        onChange={setTab}
      />

      {tab === "files" && (
        <section className="card stack">
          <p className="muted">{t("shopify.filesIntro")}</p>
          <label
            className={`dropzone ${dragging ? "is-dragging" : ""} ${analyzing ? "is-busy" : ""}`}
            onDragOver={(e) => {
              e.preventDefault();
              setDragging(true);
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragging(false);
              addFiles(Array.from(e.dataTransfer.files || []));
            }}
          >
            <input
              type="file"
              accept=".csv,text/csv"
              multiple
              className="sr-only"
              disabled={analyzing || running}
              onChange={(e) => {
                const list = Array.from(e.target.files || []);
                e.target.value = "";
                addFiles(list);
              }}
            />
            <FiUploadCloud aria-hidden="true" className="dropzone-icon" />
            <strong>{analyzing ? t("shopify.analyzing") : t("shopify.drop")}</strong>
            <span className="small muted">{t("shopify.dropHint")}</span>
          </label>
          {files.length > 0 && (
            <ul className="shopify-files">
              {files.map((f) => (
                <FileSummary key={f.file.name} file={f.report} onRemove={() => analyze(files.filter((x) => x !== f).map((x) => x.file))} />
              ))}
            </ul>
          )}
          {duplicates && duplicates.products + duplicates.customers + duplicates.stockLevels + (duplicates.orders || 0) > 0 && (
            <p className="small muted">
              {t("shopify.duplicates", { products: duplicates.products, customers: duplicates.customers, stock: duplicates.stockLevels, orders: duplicates.orders || 0 })}
            </p>
          )}
          {importable && (
            <>
              <Options
                options={options}
                setOptions={setOptions}
                show={[
                  ...(kinds.has("products") ? ["products", "only", "categories", "images", "updateExisting"] : []),
                  ...(kinds.has("customers") ? ["customers"] : []),
                  ...(kinds.has("orders") ? ["orders", "updateExisting"] : []),
                ]}
                hints={kinds.has("orders") ? { updateExisting: kinds.has("products") ? "shopify.options.updateAllHint" : "shopify.options.updateOrdersHint" } : {}}
                texts={kinds.has("orders") ? { updateExisting: kinds.has("products") ? "shopify.options.updateAll" : "shopify.options.updateOrders" } : {}}
              />
              {kinds.has("inventory") && !kinds.has("products") && <p className="small muted">{t("shopify.inventoryOnly")}</p>}
              <div className="row">
                <button type="button" className="btn btn-primary" onClick={importFiles} disabled={starting || running}>
                  <FiPlay aria-hidden="true" /> {t("shopify.import")}
                </button>
              </div>
            </>
          )}
        </section>
      )}

      {tab === "api" && (
        <section className="card stack">
          <details className="small" open={!info && !connection}>
            <summary>{t("shopify.apiHowTo")}</summary>
            <ol className="stack-sm">
              <li>
                {t("shopify.apiStep1")}{" "}
                <a href="https://dev.shopify.com/dashboard/" target="_blank" rel="noreferrer noopener">
                  dev.shopify.com <FiExternalLink aria-hidden="true" />
                </a>
              </li>
              <li>
                {t("shopify.apiStep2")}
                <div className="shopify-config stack-sm">
                  <CopyField label={t("shopify.appUrl")} hint={t("shopify.appUrlHint")} value={APP_URL} onCopy={copy} />
                  <CopyField label={t("shopify.scopesLabel")} value={config.scopes} onCopy={copy}>
                    <ul className="shopify-scope-list">
                      {scopes.map((sc) => (
                        <li key={sc}>
                          <code>{sc}</code> <span className="muted">{t(`shopify.scopes.${sc}`, { defaultValue: "" })}</span>
                        </li>
                      ))}
                    </ul>
                  </CopyField>
                  {config.redirectUri && (
                    <CopyField label={t("shopify.redirectUrl")} hint={t("shopify.redirectHint")} value={config.redirectUri} onCopy={copy} />
                  )}
                </div>
              </li>
              <li>{t("shopify.apiStep3")}</li>
              <li>{t("shopify.apiStep4")}</li>
            </ol>
          </details>

          {connection ? (
            <div className="row wrap">
              <span className="badge badge-completed">
                <FiLink aria-hidden="true" /> {t("shopify.oauthConnected", { shop })}
              </span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => { setConnection(null); setInfo(null); }}>
                <FiXCircle aria-hidden="true" /> {t("shopify.disconnect")}
              </button>
            </div>
          ) : (
            <form className="stack" onSubmit={test}>
              <Field label={t("shopify.shop")} hint={t("shopify.shopHint")} required>
                {(id) => (
                  <div className={isHandle(shop) ? "input-affix" : undefined}>
                    <input
                      id={id}
                      className="input"
                      value={shop}
                      onChange={(e) => setShop(shopInput(e.target.value))}
                      placeholder="my-shop"
                      required
                      autoComplete="off"
                      spellCheck={false}
                      dir="ltr"
                      aria-describedby={`${id}-resolved`}
                    />
                    {isHandle(shop) && (
                      <span className="input-affix-suffix" aria-hidden="true">
                        .myshopify.com
                      </span>
                    )}
                  </div>
                )}
              </Field>
              <ShopResolution resolving={resolving} resolved={resolved} />
              {legacy ? (
                <Field label={t("shopify.token")} hint={t("shopify.tokenHint")} required={!savedToken}>
                  {(id) => (
                    <input
                      id={id}
                      className="input"
                      type="password"
                      value={token}
                      onChange={(e) => setToken(e.target.value)}
                      placeholder={savedToken ? t("shopify.savedPlaceholder") : "shpat_…"}
                      autoComplete="off"
                      required={!savedToken}
                    />
                  )}
                </Field>
              ) : (
                <div className="form-grid">
                  <TextField label={t("shopify.clientId")} value={clientId} onChange={setClientId} required autoComplete="off" />
                  <Field label={t("shopify.clientSecret")} hint={t("shopify.secretHint")} required={!savedSecret}>
                    {(id) => (
                      <input
                        id={id}
                        className="input"
                        type="password"
                        value={clientSecret}
                        onChange={(e) => setClientSecret(e.target.value)}
                        placeholder={savedSecret ? t("shopify.savedPlaceholder") : ""}
                        autoComplete="off"
                        required={!savedSecret}
                      />
                    )}
                  </Field>
                </div>
              )}
              <div className="row wrap">
                <button
                  type="submit"
                  className="btn btn-secondary has-tooltip"
                  disabled={testing || !shop || (legacy ? !token && !savedToken : !clientId || (!clientSecret && !savedSecret))}
                  data-tooltip={legacy ? t("shopify.testLegacyTip") : t("shopify.testTip")}
                >
                  <FiKey aria-hidden="true" /> {testing ? t("common.loading") : t("shopify.test")}
                  <span className="sr-only">: {legacy ? t("shopify.testLegacyTip") : t("shopify.testTip")}</span>
                </button>
                {!legacy && (
                  <button
                    type="button"
                    className={`btn ${needsOAuth ? "btn-primary" : "btn-secondary"} has-tooltip`}
                    onClick={connectOAuth}
                    disabled={!shop || !clientId || (!clientSecret && !savedSecret)}
                    data-tooltip={t("shopify.connectTip")}
                  >
                    <FiLink aria-hidden="true" /> {t("shopify.connectOAuth")}
                    <span className="sr-only">: {t("shopify.connectTip")}</span>
                  </button>
                )}
                <button
                  type="button"
                  className={`btn btn-secondary has-tooltip ${legacy ? "is-active" : ""}`}
                  onClick={() => setLegacy((v) => !v)}
                  aria-pressed={legacy}
                  data-tooltip={legacy ? t("shopify.useApp") : t("shopify.useLegacy")}
                >
                  <FiRotateCcw aria-hidden="true" /> {legacy ? t("shopify.newMethod") : t("shopify.oldMethod")}
                  <span className="sr-only">: {legacy ? t("shopify.useApp") : t("shopify.useLegacy")}</span>
                </button>
                {saved.shop && (
                  <button type="button" className="btn btn-secondary text-danger has-tooltip" onClick={() => setForgetting(true)} data-tooltip={t("shopify.forgetTip")}>
                    <FiTrash2 aria-hidden="true" /> {t("shopify.forget")}
                    <span className="sr-only">: {t("shopify.forgetTip")}</span>
                  </button>
                )}
              </div>
              <p className="small muted">
                {!config.canSave
                  ? t("shopify.cannotSave")
                  : saved.shop
                    ? t("shopify.savedNote", { shop: saved.shop, date: saved.savedAt ? new Date(saved.savedAt).toLocaleString(locale) : "" })
                    : t("shopify.willSave")}
              </p>
              {needsOAuth && <p className="small">{t("shopify.needsOAuth")}</p>}
            </form>
          )}
          {apiError && (
            <div className="stack-sm">
              <p className="text-danger">{errMsg(apiError)}</p>
              {apiError?.response?.data?.i18n_code === "errors.shopifyInvalidClient" && (
                <ul className="small">
                  {["checkSecret", "checkSameApp", "checkInstalled", "checkRotated"].map((k) => (
                    <li key={k}>{t(`shopify.invalidClient.${k}`)}</li>
                  ))}
                </ul>
              )}
              <ErrorConsole text={aiErrorText(apiError)} />
            </div>
          )}
          {oauthDetail && <ErrorConsole text={oauthDetail} />}
          {info && (
            <div className="stack">
              <p>
                <FiCheckCircle aria-hidden="true" className="text-success" /> {t("shopify.connected", { name: info.name, domain: info.domain })}
              </p>
              <p className="small muted">
                {(["products", "collections", "customers"] as const)
                  .filter((k) => info[k] !== undefined && info[k] !== null)
                  .map((k) => t(`shopify.apiCounts.${k}`, { n: info[k] }))
                  .join(" · ")}
              </p>
              {currencyMismatch && <p className="small text-danger">{t("shopify.currencyMismatch", { theirs: info.currency, ours: info.localCurrency })}</p>}
              <Options options={options} setOptions={setOptions} show={["products", "only", "categories", "images", "updateExisting", "customers"]} />
              <div className="row">
                <button type="button" className="btn btn-primary" onClick={importAPI} disabled={starting || running || (!options.products && !options.customers && !options.categories)}>
                  <FiZap aria-hidden="true" /> {t("shopify.import")}
                </button>
              </div>
            </div>
          )}
        </section>
      )}

      <ConfirmModal
        show={forgetting}
        title={t("shopify.forget")}
        body={t("shopify.forgetConfirm", { shop: saved.shop })}
        confirmLabel={t("shopify.forget")}
        onConfirm={forget}
        onCancel={() => setForgetting(false)}
      />
      <Progress job={job} />
    </div>
  );
};

export default ShopifyImport;
