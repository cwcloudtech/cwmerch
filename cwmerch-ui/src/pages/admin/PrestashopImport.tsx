import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiCheckCircle, FiDatabase, FiPlay, FiTrash2 } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, SelectField, TextField } from "../../components/ui";
import { type ImportOptions, Options, Progress } from "./ShopifyImport";
import type { PrestashopConfig, PrestashopTest, ShopifyJob } from "../../api/types";

const DEFAULT_OPTIONS: ImportOptions = { categories: true, products: true, customers: true, images: true, theme: true, updateExisting: true, pages: true, orders: false };
const EMPTY = { host: "", port: 3306, database: "", user: "", password: "", prefix: "ps_", tls: "", imagesUrl: "", language: "", shop: 0 };

// PrestashopImport brings a PrestaShop shop in (1.6, 1.7, 8, 9): read from
// its MySQL / MariaDB database (only SELECT; a read-only user is enough),
// its images downloaded from its address. A product found again (the same
// PrestaShop product, else the same slug / SKU) is updated, never a product
// another shop's import brought; customers keep their password (1.7+); the
// past orders come as they were, without any side effect (an option); the
// CMS pages and the blog module's posts too.
const PrestashopImport = () => {
  const { t, errMsg } = useI18n();
  const [conn, setConn] = useState(EMPTY);
  const [config, setConfig] = useState<Partial<PrestashopConfig>>({ hasPassword: false, canSave: false });
  const [options, setOptions] = useState(DEFAULT_OPTIONS);
  const [info, setInfo] = useState<null | PrestashopTest>(null);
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
      .get<PrestashopConfig>("/v1/admin/prestashop/config")
      .then(({ data }) => {
        setConfig(data);
        if (data.host) setConn((c) => ({ ...c, ...data, password: "" }));
      })
      .catch(() => {});
  }, []);
  const poll = useCallback(async () => {
    timer.current = undefined;
    try {
      const { data } = await api.get<ShopifyJob>("/v1/admin/prestashop/job");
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
  const payload = () => ({ ...conn, port: Number(conn.port) || 3306, shop: Number(conn.shop) || 0 });
  const ready = conn.host.trim() && conn.database.trim() && conn.user.trim();

  const test = async () => {
    setTesting(true);
    setError("");
    try {
      const { data } = await api.post<PrestashopTest>("/v1/admin/prestashop/test", payload());
      setInfo(data);
      if (!conn.language && data.language) setConn((c) => ({ ...c, language: data.language }));
      api.get<PrestashopConfig>("/v1/admin/prestashop/config").then(({ data: c }) => setConfig(c)).catch(() => {});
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
      const { data } = await api.post<ShopifyJob>("/v1/admin/prestashop/import", { ...payload(), options });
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
      await api.delete("/v1/admin/prestashop/credentials");
      setConfig((c) => ({ ...c, hasPassword: false, host: "" }));
      setConn(EMPTY);
      setInfo(null);
      toast.success(t("prestashop.forgotten"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <div className="stack">
      <PageHead title={t("prestashop.title")} />
      <p className="muted">{t("prestashop.intro")}</p>
      <section className="card stack">
        <h2>
          <FiDatabase aria-hidden="true" /> {t("prestashop.connection")}
        </h2>
        <p className="small muted">{t("prestashop.connectionHint")}</p>
        <div className="form-grid">
          <TextField label={t("prestashop.host")} value={conn.host} onChange={set("host")} required autoComplete="off" placeholder="db.my-shop.com" />
          <TextField label={t("prestashop.port")} type="number" min={1} max={65535} value={conn.port} onChange={set("port")} />
          <TextField label={t("prestashop.database")} value={conn.database} onChange={set("database")} required autoComplete="off" />
          <TextField label={t("prestashop.prefix")} hint={t("prestashop.prefixHint")} value={conn.prefix} onChange={set("prefix")} />
          <TextField label={t("prestashop.user")} hint={t("prestashop.userHint")} value={conn.user} onChange={set("user")} required autoComplete="off" />
          <TextField
            label={t("prestashop.password")}
            type="password"
            value={conn.password}
            onChange={set("password")}
            autoComplete="new-password"
            placeholder={savedPassword ? t("prestashop.passwordSaved") : ""}
            hint={config.canSave ? t("prestashop.passwordHint") : t("prestashop.passwordNotSaved")}
          />
          <SelectField
            label={t("prestashop.tls")}
            value={conn.tls}
            onChange={set("tls")}
            options={[
              { value: "", label: t("prestashop.tlsNone") },
              { value: "preferred", label: t("prestashop.tlsPreferred") },
              { value: "true", label: t("prestashop.tlsVerified") },
              { value: "skip-verify", label: t("prestashop.tlsSkipVerify") },
            ]}
          />
          <TextField
            label={t("prestashop.imagesUrl")}
            hint={t("prestashop.imagesUrlHint")}
            type="url"
            value={conn.imagesUrl}
            onChange={set("imagesUrl")}
            placeholder="https://www.my-shop.com"
          />
        </div>
        <ErrorBox error={error} />
        <div className="row wrap">
          <button type="button" className="btn btn-secondary" onClick={test} disabled={!ready || testing || running}>
            {testing ? t("common.loading") : t("prestashop.test")}
          </button>
          {config.host && (
            <button type="button" className="btn btn-link danger" onClick={() => setForgetting(true)}>
              <FiTrash2 aria-hidden="true" /> {t("prestashop.forget")}
            </button>
          )}
        </div>
      </section>
      {info && (
        <section className="card stack">
          <h2>
            <FiCheckCircle aria-hidden="true" /> {info.name || t("prestashop.title")}{" "}
            <span className="muted small">PrestaShop {info.version}</span>
          </h2>
          <ul className="small">
            <li>{t("prestashop.counts.categories", { n: info.categories })}</li>
            <li>{t("prestashop.counts.products", { n: info.products, combinations: info.combinations, images: info.images })}</li>
            <li>{t("prestashop.counts.customers", { n: info.customers, kept: info.bcryptPasswords })}</li>
            <li>
              {`${t("prestashop.counts.pages", { n: info.pages || 0 })} (${
                info.blogs?.length ? t("prestashop.counts.blogs", { names: info.blogs.join(", ") }) : t("prestashop.counts.noBlog")
              })`}
            </li>
            <li>{t("prestashop.counts.orders", { n: info.orders || 0 })}</li>
            {info.currency && info.localCurrency && info.currency !== info.localCurrency && (
              <li>
                <strong>{t("prestashop.currencyDiffers", { theirs: info.currency, ours: info.localCurrency })}</strong>
              </li>
            )}
          </ul>
          <div className="form-grid">
            <SelectField
              label={t("prestashop.language")}
              hint={t("prestashop.languageHint")}
              value={conn.language || info.language}
              onChange={(v) => setConn((c) => ({ ...c, language: v }))}
              options={(info.languages || []).map((l) => ({ value: l.iso, label: `${l.name}${l.default ? ` (${t("prestashop.default")})` : ""}` }))}
            />
            {info.shops > 1 && (
              <TextField label={t("prestashop.shop")} hint={t("prestashop.shopHint")} type="number" min={1} value={conn.shop || info.shop} onChange={set("shop")} />
            )}
          </div>
          {info.theme && (
            <div className="small">
              <strong>{t("prestashop.themeFound")}</strong>{" "}
              {[
                info.theme.logo && t("prestashop.themeParts.logo"),
                info.theme.favicon && t("prestashop.themeParts.favicon"),
                info.theme.slides?.length > 0 && t("prestashop.themeParts.slides", { n: info.theme.slides.length }),
                info.theme.primary && t("prestashop.themeParts.colors"),
                (info.theme.homeTitle || info.theme.homeDescription) && t("prestashop.themeParts.homeSeo"),
              ]
                .filter(Boolean)
                .join(", ") || t("prestashop.themeNothing")}
              {info.theme.primary && (
                <span className="swatch-colors" aria-hidden="true">
                  {[info.theme.primary, info.theme.secondary].filter(Boolean).map((c) => (
                    <span key={c} style={{ background: c }} title={c} />
                  ))}
                </span>
              )}
            </div>
          )}
          <Options options={options} setOptions={setOptions} show={["products", "only", "categories", "images", "theme", "updateExisting", "customers", "pages", "orders"]}
            hints={{
              categories: "prestashop.hints.categories",
              images: "prestashop.hints.images",
              updateExisting: "prestashop.hints.updateExisting",
              customers: "prestashop.hints.customers",
              pages: "prestashop.hints.pages",
              orders: "prestashop.hints.orders",
            }}
          />
          <div>
            <button type="button" className="btn btn-primary" onClick={start} disabled={starting || running}>
              <FiPlay aria-hidden="true" /> {t("prestashop.start")}
            </button>
          </div>
        </section>
      )}
      <Progress job={job} passwordsNote="prestashop.passwordsNote" />
      <ConfirmModal
        show={forgetting}
        title={t("prestashop.forget")}
        body={t("prestashop.forgetBody")}
        confirmLabel={t("prestashop.forget")}
        onConfirm={forget}
        onCancel={() => setForgetting(false)}
      />
    </div>
  );
};

export default PrestashopImport;
