import { type FormEvent, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { api } from "../../../api/client";
import { useShop } from "../../../context/ShopContext";
import { DEFAULT_FLAGS, LANGUAGES, flagEmoji, normalizeConfig, useI18n } from "../../../i18n/I18nContext";
import { useAllCountries } from "../useAllCountries";
import { ErrorBox, SelectField, Spinner, TextArea, TextField, Toggle } from "../../../components/ui";
import { FiSave } from "react-icons/fi";
import type { CurrencyLabelSet, ShopConfig } from "../../../api/types";

// ShopTab: the shop switch (GET/PUT /v1/admin/shop-config). With the public
// shop off, cwmerch runs as an internal information system (back office only).
// What a shop that never saved them has.
const DEFAULTS: Partial<ShopConfig> = { shopEnabled: true, registrationEnabled: true, closedMessage: "", hidePoweredBy: false, requireShippingAddress: false, shippingAddressFirst: false, hideShippingCalculator: false, whatsapp: "", currencySymbol: "", orderReceivedMessage: "", pauseStatusEmails: false, preprod: false };

const ShopTab = () => {
  const { t, errMsg } = useI18n();
  const countries = useAllCountries();
  const { reload: reloadShop, settings } = useShop();
  // the labels the shop currency may show (Settings > Currencies)
  const [currencyLabels, setCurrencyLabels] = useState<{ symbol: string; labels: string[] }>({ symbol: "", labels: [] });
  useEffect(() => {
    if (!settings.currency) return;
    api
      .get<CurrencyLabelSet>(`/v1/admin/currencies/${settings.currency}`)
      .then(({ data }) => setCurrencyLabels({ symbol: data.symbol || "", labels: data.labels || [] }))
      .catch(() => {});
  }, [settings.currency]);
  const [config, setConfig] = useState<ShopConfig | null>(null);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .get<ShopConfig>("/v1/admin/shop-config")
      .then(({ data }) => setConfig({ ...DEFAULTS, ...data, ...normalizeConfig(data) }))
      .catch(setError);
  }, []);

  if (!config) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (k: string) => (v: any) => setConfig((c) => c && { ...c, [k]: v });
  // flagOptions: every country with its flag, the language's default first.
  const flagOptions = (code: string) => {
    const def = DEFAULT_FLAGS[code];
    const name = (cc: string) => countries.find((c) => c.code === cc)?.name || cc;
    return [
      { value: def, label: `${flagEmoji(def)} ${name(def)} (${def}) — ${t("shopConfig.languageFlagDefault")}` },
      ...countries
        .filter((c) => /^[A-Z]{2}$/.test(c.code || "") && c.code !== def)
        .map((c) => ({ value: c.code, label: `${flagEmoji(c.code)} ${c.name} (${c.code})` })),
    ];
  };
  // toggleLanguage keeps at least one language on and the default among the enabled ones.
  const toggleLanguage = (code: string) => (on: boolean) =>
    setConfig((c) => {
      if (!c) return c;
      const languages = LANGUAGES.map((l) => l.code).filter((x) => (x === code ? on : c.languages.includes(x)));
      if (languages.length === 0) return c;
      return { ...c, languages, defaultLanguage: languages.includes(c.defaultLanguage) ? c.defaultLanguage : languages[0] };
    });

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const { data } = await api.put<ShopConfig>("/v1/admin/shop-config", {
        shopEnabled: !!config.shopEnabled,
        registrationEnabled: !!config.registrationEnabled,
        closedMessage: config.closedMessage || "",
        languages: config.languages,
        defaultLanguage: config.defaultLanguage,
        languageFlags: config.languageFlags,
        hidePoweredBy: !!config.hidePoweredBy,
        requireShippingAddress: !!config.requireShippingAddress,
        shippingAddressFirst: !!config.shippingAddressFirst,
        hideShippingCalculator: !!config.hideShippingCalculator,
        whatsapp: (config.whatsapp || "").trim(),
        currencySymbol: (config.currencySymbol || "").trim(),
        orderReceivedMessage: (config.orderReceivedMessage || "").trim(),
        pauseStatusEmails: !!config.pauseStatusEmails,
        preprod: !!config.preprod,
      });
      if (data && typeof data === "object") setConfig((c) => c && { ...c, ...data, ...normalizeConfig({ ...c, ...data }) });
      toast.success(t("admin.saved"));
      reloadShop();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <form className="stack-lg" onSubmit={save}>
      <section className="card stack settings-section">
        <h2>{t("shopConfig.title")}</h2>
        <p className="muted small">{t("shopConfig.intro")}</p>
        <Toggle checked={config.shopEnabled} onChange={set("shopEnabled")} label={t("shopConfig.shopEnabled")} hint={t("shopConfig.shopEnabledHint")} />
        {!config.shopEnabled && <p className="notice notice-info">{t("shopConfig.closedNotice")}</p>}
        <Toggle checked={!!config.preprod} onChange={set("preprod")} label={t("shopConfig.preprod")} hint={t("shopConfig.preprodHint")} />
        {config.preprod && <p className="notice notice-warning">{t("shopConfig.preprodNotice")}</p>}
        <TextArea label={t("shopConfig.closedMessage")} hint={t("shopConfig.closedMessageHint")} value={config.closedMessage} onChange={set("closedMessage")} rows={4} />
        <Toggle checked={config.registrationEnabled} onChange={set("registrationEnabled")} label={t("shopConfig.registrationEnabled")} hint={t("shopConfig.registrationEnabledHint")} />
        <Toggle checked={!config.hidePoweredBy} onChange={(on) => set("hidePoweredBy")(!on)} label={t("shopConfig.poweredBy")} hint={t("shopConfig.poweredByHint")} />
      </section>
      <section className="card stack settings-section">
        <h2>{t("shopConfig.ordersAndContact")}</h2>
        <Toggle checked={config.requireShippingAddress} onChange={set("requireShippingAddress")} label={t("shopConfig.requireShipping")} hint={t("shopConfig.requireShippingHint")} />
        {config.requireShippingAddress && (
          <div className="settings-sub">
            <Toggle checked={!!config.shippingAddressFirst} onChange={set("shippingAddressFirst")} label={t("shopConfig.shippingFirst")} hint={t("shopConfig.shippingFirstHint")} />
          </div>
        )}
        <Toggle checked={!config.hideShippingCalculator} onChange={(v) => set("hideShippingCalculator")(!v)} label={t("shopConfig.shippingCalculator")} hint={t("shopConfig.shippingCalculatorHint")} />
        <SelectField
          label={t("shopConfig.currencyDisplay")}
          hint={t("shopConfig.currencyDisplayHint")}
          value={config.currencySymbol || ""}
          onChange={set("currencySymbol")}
          options={[
            { value: "", label: t("shopConfig.currencyDisplayDefault", { symbol: currencyLabels.symbol || "" }) },
            ...currencyLabels.labels.map((l) => ({ value: l, label: l })),
            ...(config.currencySymbol && !currencyLabels.labels.includes(config.currencySymbol) ? [{ value: config.currencySymbol, label: config.currencySymbol }] : []),
          ]}
        />
        <TextField label={t("shopConfig.whatsapp")} hint={t("shopConfig.whatsappHint")} type="tel" value={config.whatsapp} onChange={set("whatsapp")} placeholder="+216 12 345 678" dir="ltr" maxLength={30} />
        <Toggle checked={!!config.pauseStatusEmails} onChange={set("pauseStatusEmails")} label={t("pauseStatusEmails.label")} hint={t("pauseStatusEmails.hint")} />
        <TextArea label={t("shopConfig.orderReceivedMessage")} hint={t("shopConfig.orderReceivedMessageHint")} value={config.orderReceivedMessage || ""} onChange={set("orderReceivedMessage")} rows={3} maxLength={2000} />
      </section>
      <section className="card stack settings-section">
        <h2>{t("shopConfig.languages")}</h2>
        <p className="muted small">{t("shopConfig.languagesIntro")}</p>
        <div className="stack">
          {LANGUAGES.map((l) => {
            const on = config.languages.includes(l.code);
            const last = on && config.languages.length === 1;
            return (
              <div key={l.code}>
                <Toggle
                  checked={on}
                  disabled={last}
                  onChange={toggleLanguage(l.code)}
                  label={<span lang={l.code}>{l.label}</span>}
                  hint={last ? t("shopConfig.languagesAtLeastOne") : undefined}
                />
                {on && (
                  <SelectField
                    className="language-flag"
                    label={t("shopConfig.languageFlag")}
                    value={config.languageFlags?.[l.code] || DEFAULT_FLAGS[l.code]}
                    onChange={(cc) => setConfig((c) => c && { ...c, languageFlags: { ...c.languageFlags, [l.code]: String(cc) } })}
                    searchable
                    options={flagOptions(l.code)}
                  />
                )}
              </div>
            );
          })}
        </div>
        <SelectField
          label={t("shopConfig.defaultLanguage")}
          hint={t("shopConfig.defaultLanguageHint")}
          value={config.defaultLanguage}
          onChange={set("defaultLanguage")}
          options={LANGUAGES.filter((l) => config.languages.includes(l.code)).map((l) => ({ value: l.code, label: l.label }))}
        />
      </section>
      <div className="sticky-save">
        <button type="submit" className="btn btn-primary" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </form>
  );
};

export default ShopTab;
