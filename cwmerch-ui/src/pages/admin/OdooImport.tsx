import type { Draft } from "../../lib/util";
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiCheckCircle, FiDatabase, FiGlobe, FiPlay, FiTrash2 } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, SelectField, Tabs, TextField } from "../../components/ui";
import { type ImportOptions, Options, Progress } from "./ShopifyImport";
import type { OdooConfig, OdooConfigConn, OdooConn, OdooTest, ShopifyJob } from "../../api/types";

const DEFAULT_OPTIONS: ImportOptions = { categories: true, products: true, customers: true, images: true, updateExisting: true, pages: true, orders: false };
type Source = "db" | "api";
const EMPTY: Record<Source, Draft<OdooConn>> = {
  db: { mode: "db", host: "", port: 5432, database: "", user: "", password: "", tls: "", imagesUrl: "", language: "" },
  api: { mode: "api", url: "", database: "", login: "", apiKey: "", imagesUrl: "", language: "" },
};

// OdooImport brings an Odoo shop in (eCommerce, Odoo 16 and later), two
// ways: from its PostgreSQL database (an Odoo on a server of one's own; only
// SELECT) or through its external API with a user's API key (also Odoo
// Online). Both read the same things and mark them the same way: a product
// found again (the same Odoo product, else the same slug / SKU) is updated,
// never a product another shop's import brought. Images are downloaded from
// the website (/web/image/...).
const OdooImport = () => {
  const { t, errMsg } = useI18n();
  const [tab, setTab] = useState<Source>("db");
  const [conns, setConns] = useState(EMPTY);
  const [config, setConfig] = useState<Record<Source, Partial<OdooConfigConn>> & { canSave: boolean }>({ db: {}, api: {}, canSave: false });
  const [options, setOptions] = useState(DEFAULT_OPTIONS);
  const [info, setInfo] = useState<null | OdooTest>(null);
  const [error, setError] = useState("");
  const [testing, setTesting] = useState(false);
  const [starting, setStarting] = useState(false);
  const [forgetting, setForgetting] = useState(false);
  const [job, setJob] = useState<null | ShopifyJob>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const conn = conns[tab];
  const set = (k: string) => (v: any) => {
    setConns((c) => ({ ...c, [tab]: { ...c[tab], [k]: v } }));
    setInfo(null);
  };

  const loadConfig = useCallback(
    () =>
      api
        .get<OdooConfig>("/v1/admin/odoo/config")
        .then(({ data }) => {
          setConfig(data);
          setConns((c) => ({
            db: data.db?.host ? { ...c.db, ...data.db, mode: "db", password: "" } : c.db,
            api: data.api?.url ? { ...c.api, ...data.api, mode: "api", apiKey: "" } : c.api,
          }));
          return data;
        })
        .catch(() => null),
    []
  );
  useEffect(() => {
    loadConfig().then((data) => {
      if (data && !data.db?.host && data.api?.url) setTab("api");
    });
  }, [loadConfig]);
  const poll = useCallback(async () => {
    timer.current = undefined;
    try {
      const { data } = await api.get<ShopifyJob>("/v1/admin/odoo/job");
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
  const saved = config[tab] || {};
  const savedSecret =
    saved.hasSecret &&
    (tab === "db"
      ? conn.host === saved.host && conn.database === saved.database && conn.user === saved.user
      : conn.url === saved.url && conn.database === saved.database && conn.login === saved.login);
  const payload = () => (tab === "db" ? { ...conn, port: Number(conn.port) || 5432 } : { ...conn });
  const ready =
    tab === "db"
      ? conn.host?.trim() && conn.database.trim() && conn.user?.trim()
      : conn.url?.trim() && conn.login?.trim() && (conn.apiKey?.trim() || savedSecret);

  const changeTab = (v: string) => {
    setTab(v as Source);
    setInfo(null);
    setError("");
  };
  const test = async () => {
    setTesting(true);
    setError("");
    try {
      const { data } = await api.post<OdooTest>("/v1/admin/odoo/test", payload());
      setInfo(data);
      setConns((c) => ({
        ...c,
        [tab]: { ...c[tab], language: c[tab].language || data.language, database: c[tab].database || data.database },
      }));
      loadConfig();
    } catch (err) {
      setInfo(null);
      setError(errMsg(err));
    } finally {
      setTesting(false);
    }
  };
  const start = async () => {
    setStarting(true);
    try {
      const { data } = await api.post<ShopifyJob>("/v1/admin/odoo/import", { ...payload(), options });
      setJob(data);
      clearTimeout(timer.current);
      timer.current = setTimeout(poll, 1000);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setStarting(false);
    }
  };
  const forget = async () => {
    setForgetting(false);
    try {
      await api.delete(`/v1/admin/odoo/credentials?mode=${tab}`);
      setConns((c) => ({ ...c, [tab]: EMPTY[tab] }));
      setInfo(null);
      loadConfig();
      toast.success(t("odoo.forgotten"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <div className="stack odoo-import">
      <PageHead title={t("odoo.title")} />
      <p className="muted">{t("odoo.intro")}</p>
      <Tabs
        tabs={[
          { id: "db", label: t("odoo.tabDb") },
          { id: "api", label: t("odoo.tabApi") },
        ]}
        active={tab}
        onChange={changeTab}
      />
      <section className="card stack">
        {tab === "db" ? (
          <>
            <h2>
              <FiDatabase aria-hidden="true" /> {t("odoo.dbTitle")}
            </h2>
            <p className="small muted">{t("odoo.dbHint")}</p>
            <div className="form-grid">
              <TextField label={t("odoo.host")} value={conn.host} onChange={set("host")} required autoComplete="off" placeholder="db.my-odoo.com" />
              <TextField label={t("odoo.port")} type="number" min={1} max={65535} value={conn.port} onChange={set("port")} />
              <TextField label={t("odoo.database")} value={conn.database} onChange={set("database")} required autoComplete="off" />
              <TextField label={t("odoo.user")} hint={t("odoo.userHint")} value={conn.user} onChange={set("user")} required autoComplete="off" />
              <TextField
                label={t("odoo.password")}
                type="password"
                value={conn.password}
                onChange={set("password")}
                autoComplete="new-password"
                placeholder={savedSecret ? t("odoo.secretSaved") : ""}
                hint={config.canSave ? t("odoo.secretHint") : t("odoo.secretNotSaved")}
              />
              <SelectField
                label={t("odoo.tls")}
                value={conn.tls}
                onChange={set("tls")}
                options={[
                  { value: "", label: t("odoo.tlsPrefer") },
                  { value: "disable", label: t("odoo.tlsDisable") },
                  { value: "require", label: t("odoo.tlsRequire") },
                  { value: "verify-full", label: t("odoo.tlsVerify") },
                ]}
              />
              <TextField
                label={t("odoo.imagesUrl")}
                hint={t("odoo.imagesUrlHint")}
                type="url"
                value={conn.imagesUrl}
                onChange={set("imagesUrl")}
                placeholder="https://www.my-shop.com"
              />
            </div>
          </>
        ) : (
          <>
            <h2>
              <FiGlobe aria-hidden="true" /> {t("odoo.apiTitle")}
            </h2>
            <p className="small muted">{t("odoo.apiHint")}</p>
            <div className="form-grid">
              <TextField label={t("odoo.url")} type="url" value={conn.url} onChange={set("url")} required autoComplete="off" placeholder="https://my-shop.odoo.com" />
              <TextField label={t("odoo.database")} hint={t("odoo.apiDatabaseHint")} value={conn.database} onChange={set("database")} autoComplete="off" />
              <TextField label={t("odoo.login")} hint={t("odoo.loginHint")} value={conn.login} onChange={set("login")} required autoComplete="off" />
              <TextField
                label={t("odoo.apiKey")}
                type="password"
                value={conn.apiKey}
                onChange={set("apiKey")}
                autoComplete="new-password"
                placeholder={savedSecret ? t("odoo.secretSaved") : ""}
                hint={`${t("odoo.apiKeyHint")} ${config.canSave ? t("odoo.secretHint") : t("odoo.secretNotSaved")}`}
              />
              <TextField
                label={t("odoo.imagesUrl")}
                hint={t("odoo.apiImagesUrlHint")}
                type="url"
                value={conn.imagesUrl}
                onChange={set("imagesUrl")}
                placeholder={conn.url || "https://www.my-shop.com"}
              />
            </div>
          </>
        )}
        <ErrorBox error={error} />
        <div className="row wrap">
          <button type="button" className="btn btn-secondary" onClick={test} disabled={!ready || testing || running}>
            {testing ? t("common.loading") : t("odoo.test")}
          </button>
          {(tab === "db" ? saved.host : saved.url) && (
            <button type="button" className="btn btn-link danger" onClick={() => setForgetting(true)}>
              <FiTrash2 aria-hidden="true" /> {t("odoo.forget")}
            </button>
          )}
        </div>
      </section>
      {info && (
        <section className="card stack">
          <h2>
            <FiCheckCircle aria-hidden="true" /> {info.name || t("odoo.title")}{" "}
            <span className="muted small">
              Odoo {info.version} · {info.database}
            </span>
          </h2>
          <ul className="small">
            <li>{t("odoo.counts.categories", { n: info.categories })}</li>
            <li>{t("odoo.counts.products", { n: info.products, variants: info.variants, images: info.images })}</li>
            <li>{t("odoo.counts.customers", { n: info.customers })}</li>
            <li>{t("odoo.counts.pages", { pages: info.pages || 0, posts: info.posts || 0 })}</li>
            <li>{t("odoo.counts.orders", { n: info.orders || 0 })}</li>
            {!info.website && (
              <li>
                <strong>{t("odoo.noWebsite")}</strong>
              </li>
            )}
            {info.currency && info.localCurrency && info.currency !== info.localCurrency && (
              <li>
                <strong>{t("odoo.currencyDiffers", { theirs: info.currency, ours: info.localCurrency })}</strong>
              </li>
            )}
          </ul>
          <div className="form-grid">
            <SelectField
              label={t("odoo.language")}
              hint={t("odoo.languageHint")}
              value={conn.language || info.language}
              onChange={set("language")}
              options={(info.languages || []).map((l) => ({ value: l.code, label: `${l.name}${l.default ? ` (${t("odoo.default")})` : ""}` }))}
            />
          </div>
          <Options
            options={options}
            setOptions={setOptions}
            show={["products", "only", "categories", "images", "updateExisting", "customers", "pages", "orders"]}
            hints={{
              categories: "odoo.hints.categories",
              images: "odoo.hints.images",
              updateExisting: "odoo.hints.updateExisting",
              customers: "odoo.hints.customers",
              pages: "odoo.hints.pages",
              orders: "odoo.hints.orders",
            }}
          />
          <div>
            <button type="button" className="btn btn-primary" onClick={start} disabled={starting || running}>
              <FiPlay aria-hidden="true" /> {t("odoo.start")}
            </button>
          </div>
        </section>
      )}
      <Progress job={job} passwordsNote="odoo.passwordsNote" />
      <ConfirmModal
        show={forgetting}
        title={t("odoo.forget")}
        body={t(tab === "db" ? "odoo.forgetBodyDb" : "odoo.forgetBodyApi")}
        confirmLabel={t("odoo.forget")}
        onConfirm={forget}
        onCancel={() => setForgetting(false)}
      />
    </div>
  );
};

export default OdooImport;
