import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiCheckCircle, FiDatabase, FiPlay, FiTrash2 } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, SelectField, TextField } from "../../components/ui";
import { type ImportOptions, Options, Progress } from "./ShopifyImport";
import type { MagentoConfig, MagentoTest, ShopifyJob } from "../../api/types";

const DEFAULT_OPTIONS: ImportOptions = { categories: true, products: true, customers: true, images: true, updateExisting: true, pages: true, orders: false };
const EMPTY = { host: "", port: 3306, database: "", user: "", password: "", prefix: "", tls: "", imagesUrl: "", store: "" };

// MagentoImport brings a Magento 2 shop in: read from its MySQL / MariaDB
// database (only SELECT; a read-only user is enough), its images downloaded
// from its media address. A product found again (the same Magento product)
// is updated, never a product another shop's import brought; customers keep
// their password; the past orders come as they were, without any side
// effect (an option); the CMS pages and a blog extension's posts too.
const MagentoImport = () => {
  const { t, errMsg } = useI18n();
  const [conn, setConn] = useState(EMPTY);
  const [config, setConfig] = useState<Partial<MagentoConfig>>({ hasPassword: false, canSave: false });
  const [options, setOptions] = useState(DEFAULT_OPTIONS);
  const [info, setInfo] = useState<null | MagentoTest>(null);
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
      .get<MagentoConfig>("/v1/admin/magento/config")
      .then(({ data }) => {
        setConfig(data);
        if (data.host) setConn((c) => ({ ...c, ...data, password: "" }));
      })
      .catch(() => {});
  }, []);
  const poll = useCallback(async () => {
    timer.current = undefined;
    try {
      const { data } = await api.get<ShopifyJob>("/v1/admin/magento/job");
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
  const savedPassword = config.hasPassword && conn.host === config.host && conn.database === config.database && conn.user === config.user;
  const payload = () => ({ ...conn, port: Number(conn.port) || 3306 });
  const ready = conn.host.trim() && conn.database.trim() && conn.user.trim();

  const test = async () => {
    setTesting(true);
    setError("");
    try {
      const { data } = await api.post<MagentoTest>("/v1/admin/magento/test", payload());
      setInfo(data);
      if (!conn.store && data.store) setConn((c) => ({ ...c, store: data.store }));
      if (!conn.imagesUrl && data.imagesUrl) setConn((c) => ({ ...c, imagesUrl: data.imagesUrl }));
      api.get<MagentoConfig>("/v1/admin/magento/config").then(({ data: c }) => setConfig(c)).catch(() => {});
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
      const { data } = await api.post<ShopifyJob>("/v1/admin/magento/import", { ...payload(), options });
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
      await api.delete("/v1/admin/magento/credentials");
      setConfig((c) => ({ ...c, hasPassword: false, host: "" }));
      setConn(EMPTY);
      setInfo(null);
      toast.success(t("magento.forgotten"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <div className="stack">
      <PageHead title={t("magento.title")} />
      <p className="muted">{t("magento.intro")}</p>
      <section className="card stack">
        <h2>
          <FiDatabase aria-hidden="true" /> {t("magento.connection")}
        </h2>
        <p className="small muted">{t("magento.connectionHint")}</p>
        <div className="form-grid">
          <TextField label={t("magento.host")} value={conn.host} onChange={set("host")} required autoComplete="off" placeholder="db.my-shop.com" />
          <TextField label={t("magento.port")} type="number" min={1} max={65535} value={conn.port} onChange={set("port")} />
          <TextField label={t("magento.database")} value={conn.database} onChange={set("database")} required autoComplete="off" />
          <TextField label={t("magento.prefix")} hint={t("magento.prefixHint")} value={conn.prefix} onChange={set("prefix")} />
          <TextField label={t("magento.user")} hint={t("magento.userHint")} value={conn.user} onChange={set("user")} required autoComplete="off" />
          <TextField
            label={t("magento.password")}
            type="password"
            value={conn.password}
            onChange={set("password")}
            autoComplete="new-password"
            placeholder={savedPassword ? t("magento.passwordSaved") : ""}
            hint={config.canSave ? t("magento.passwordHint") : t("magento.passwordNotSaved")}
          />
          <SelectField
            label={t("magento.tls")}
            value={conn.tls}
            onChange={set("tls")}
            options={[
              { value: "", label: t("magento.tlsNone") },
              { value: "preferred", label: t("magento.tlsPreferred") },
              { value: "true", label: t("magento.tlsVerified") },
              { value: "skip-verify", label: t("magento.tlsSkipVerify") },
            ]}
          />
          <TextField
            label={t("magento.imagesUrl")}
            hint={t("magento.imagesUrlHint")}
            type="url"
            value={conn.imagesUrl}
            onChange={set("imagesUrl")}
            placeholder={t("magento.imagesUrlPlaceholder")}
          />
        </div>
        <ErrorBox error={error} />
        <div className="row wrap">
          <button type="button" className="btn btn-secondary" onClick={test} disabled={!ready || testing || running}>
            {testing ? t("common.loading") : t("magento.test")}
          </button>
          {config.host && (
            <button type="button" className="btn btn-link danger" onClick={() => setForgetting(true)}>
              <FiTrash2 aria-hidden="true" /> {t("magento.forget")}
            </button>
          )}
        </div>
      </section>
      {info && (
        <section className="card stack">
          <h2>
            <FiCheckCircle aria-hidden="true" /> {info.name || t("magento.title")}{" "}
            <span className="muted small">Magento {info.version}</span>
          </h2>
          <ul className="small">
            <li>{t("magento.counts.categories", { n: info.categories })}</li>
            <li>{t("magento.counts.products", { n: info.products, variants: info.variants, images: info.images })}</li>
            {info.unsupported > 0 && <li>{t("magento.counts.unsupported", { n: info.unsupported })}</li>}
            <li>{t("magento.counts.customers", { n: info.customers, kept: info.passwords })}</li>
            <li>
              {`${t("magento.counts.pages", { n: info.pages || 0 })} (${
                info.blogs?.length ? t("magento.counts.blogs", { names: info.blogs.join(", ") }) : t("magento.counts.noBlog")
              })`}
            </li>
            <li>{t("magento.counts.orders", { n: info.orders || 0 })}</li>
            {info.currency && info.localCurrency && info.currency !== info.localCurrency && (
              <li>
                <strong>{t("magento.currencyDiffers", { theirs: info.currency, ours: info.localCurrency })}</strong>
              </li>
            )}
          </ul>
          <div className="form-grid">
            <SelectField
              label={t("magento.store")}
              hint={t("magento.storeHint")}
              value={conn.store || info.store}
              onChange={(v) => {
                setConn((c) => ({ ...c, store: v }));
                setInfo((i) => (i ? { ...i, store: v } : i));
              }}
              options={(info.stores || []).map((s) => ({
                value: s.code,
                label: `${s.name} (${s.website}, ${s.locale})${s.default ? ` · ${t("magento.default")}` : ""}`,
              }))}
            />
          </div>
          <Options options={options} setOptions={setOptions} show={["products", "only", "categories", "images", "updateExisting", "customers", "pages", "orders"]}
            hints={{
              categories: "magento.hints.categories",
              images: "magento.hints.images",
              updateExisting: "magento.hints.updateExisting",
              customers: "magento.hints.customers",
              pages: "magento.hints.pages",
              orders: "magento.hints.orders",
            }}
          />
          <div>
            <button type="button" className="btn btn-primary" onClick={start} disabled={starting || running}>
              <FiPlay aria-hidden="true" /> {t("magento.start")}
            </button>
          </div>
        </section>
      )}
      <Progress job={job} passwordsNote="magento.passwordsNote" />
      <ConfirmModal
        show={forgetting}
        title={t("magento.forget")}
        body={t("magento.forgetBody")}
        confirmLabel={t("magento.forget")}
        onConfirm={forget}
        onCancel={() => setForgetting(false)}
      />
    </div>
  );
};

export default MagentoImport;
