import { type Dispatch, type ReactNode, type SetStateAction, createContext, useCallback, useContext, useEffect, useMemo, useState } from "react";
import type { AxiosResponse } from "axios";
import { api, asArray, SHOP_DISABLED_EVENT } from "../api/client";
import type { Appearance, Country, ShopSettings, Term } from "../api/types";
import { type Amount, formatMoney } from "../lib/money";
import { applyAppearance } from "../lib/appearance";
import { useI18n } from "../i18n/I18nContext";
import { Spinner } from "../components/ui";

// SHOP_READY_EVENT tells index.html's loading splash the shop can show.
const SHOP_READY_EVENT = "cwmerch:ready";

// The shop's settings (currency, names, theme…) are retried before giving up:
// showing the defaults (€, "cwmerch") would show wrong prices, e.g. while the
// API restarts during a deployment.
const RETRY_DELAYS = [500, 1000, 2000, 3000, 5000];
const RETRY_EVERY = 15000;
const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
const retryable = (err: any) => !err?.response || err.response.status >= 500 || err.response.status === 429;

const getWithRetry = async <T,>(url: string): Promise<AxiosResponse<T>> => {
  for (let i = 0; ; i++) {
    try {
      return await api.get<T>(url);
    } catch (err) {
      if (i >= RETRY_DELAYS.length || !retryable(err)) throw err;
      await wait(RETRY_DELAYS[i]);
    }
  }
};

// ShopUnavailable replaces the shop while its settings can't be read.
const ShopUnavailable = ({ onRetry }: { onRetry: () => void }) => {
  const { t } = useI18n();
  return (
    <div className="container shop-unavailable stack" role="alert">
      <h1>{t("shopUnavailable.title")}</h1>
      <p>{t("shopUnavailable.body")}</p>
      <p>
        <button type="button" className="btn btn-primary" onClick={onRetry}>
          {t("shopUnavailable.retry")}
        </button>
      </p>
    </div>
  );
};

// What a storefront call may read before the API answered: everything else is
// there once settingsReady.
const DEFAULT_SETTINGS = {
  name: "cwmerch",
  currency: "EUR",
  currencySymbol: "€",
  currencyPosition: "right_space",
  thousandSeparator: " ",
  decimalSeparator: ",",
  decimals: 2,
  calcTaxes: false,
  taxDisplayShop: "incl",
  taxDisplayCart: "incl",
  enableCoupons: true,
  enableReviews: true,
  enableReviewRating: true,
  reviewRatingRequired: false,
  guestCheckout: true,
  signupAtCheckout: true,
  paymentGateways: [],
  contactEnabled: true,
  oidcProviders: [],
  shopEnabled: true,
  closedMessage: "",
  registrationEnabled: true,
} as unknown as ShopSettings;

interface Shop {
  settings: ShopSettings;
  appearance: Appearance | null;
  setAppearance: Dispatch<SetStateAction<Appearance | null>>;
  shopName: string;
  loaded: boolean;
  shopClosed: boolean;
  registrationEnabled: boolean;
  categories: Term[];
  countries: Country[];
  reload: () => Promise<void>;
  money: (amount: Amount) => string;
  cartIncl: boolean;
  shopIncl: boolean;
  countryName: (code?: string | null) => string;
  stateName: (country?: string | null, state?: string | null) => string;
}

const ShopContext = createContext<Shop | null>(null);

export const ShopProvider = ({ children }: { children: ReactNode }) => {
  const { configureLanguages } = useI18n();
  const [settings, setSettings] = useState(DEFAULT_SETTINGS);
  const [loaded, setLoaded] = useState(false);
  // settingsReady: the shop's settings were read once (until then nothing is
  // shown with the defaults); unavailable: they could not be read.
  const [settingsReady, setSettingsReady] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  const [categories, setCategories] = useState<Term[]>([]);
  const [countries, setCountries] = useState<Country[]>([]);
  const [appearance, setAppearance] = useState<Appearance | null>(null);
  // forcedClosed: a storefront call answered 403 errors.shopDisabled although the
  // settings we hold still say the shop is open (e.g. it was closed meanwhile).
  const [forcedClosed, setForcedClosed] = useState(false);

  useEffect(() => {
    const onDisabled = () => setForcedClosed(true);
    window.addEventListener(SHOP_DISABLED_EVENT, onDisabled);
    return () => window.removeEventListener(SHOP_DISABLED_EVENT, onDisabled);
  }, []);

  const reload = useCallback(async () => {
    setForcedClosed(false);
    const [s, c, k, a] = await Promise.allSettled([
      getWithRetry<Partial<ShopSettings>>("/v1/shop/settings"),
      api.get<Term[]>("/v1/shop/categories"),
      api.get("/v1/shop/countries"),
      getWithRetry<Appearance>("/v1/shop/appearance"),
    ]);
    if (a.status === "fulfilled" && a.value.data) {
      setAppearance(a.value.data);
      applyAppearance(a.value.data);
    } else {
      applyAppearance(null);
    }
    if (s.status === "fulfilled") {
      setSettingsReady(true);
      setUnavailable(false);
      setSettings({ ...DEFAULT_SETTINGS, ...s.value.data });
      // Enabled UI languages + default come with the public settings.
      configureLanguages({ languages: s.value.data?.languages, defaultLanguage: s.value.data?.defaultLanguage, languageFlags: s.value.data?.languageFlags });
    }
    if (c.status === "fulfilled") setCategories(asArray(c.value.data));
    if (k.status === "fulfilled") setCountries(asArray(k.value.data));
    if (s.status === "rejected") setUnavailable(true);
    setLoaded(true);
  }, [configureLanguages]);

  useEffect(() => {
    reload();
  }, [reload]);

  // the shop's settings and look are applied: index.html's loading splash goes
  useEffect(() => {
    if (!loaded) return undefined;
    const id = requestAnimationFrame(() => window.dispatchEvent(new Event(SHOP_READY_EVENT)));
    return () => cancelAnimationFrame(id);
  }, [loaded]);

  // never read: try again regularly
  useEffect(() => {
    if (!unavailable || settingsReady) return undefined;
    const id = setInterval(reload, RETRY_EVERY);
    return () => clearInterval(id);
  }, [unavailable, settingsReady, reload]);

  const shopName = appearance?.name || settings.name || "cwmerch";
  const shopClosed = settings.shopEnabled === false || forcedClosed;
  const registrationEnabled = settings.registrationEnabled !== false;

  const value = useMemo<Shop>(
    () => ({
      settings,
      appearance,
      setAppearance,
      shopName,
      loaded,
      shopClosed,
      registrationEnabled,
      categories,
      countries,
      reload,
      money: (amount: Amount) => formatMoney(amount, settings),
      // Cart-side display: WooCommerce's split keeps totals excl. tax and the tax apart.
      cartIncl: settings.calcTaxes && settings.taxDisplayCart === "incl",
      shopIncl: settings.taxDisplayShop === "incl",
      countryName: (code?: string | null) => countries.find((c) => c.code === code)?.name || code || "",
      stateName: (country?: string | null, state?: string | null) =>
        countries.find((c) => c.code === country)?.states?.find((s) => s.code === state)?.name || state || "",
    }),
    [settings, appearance, shopName, loaded, shopClosed, registrationEnabled, categories, countries, reload]
  );

  let content = children;
  if (!settingsReady) content = unavailable ? <ShopUnavailable onRetry={reload} /> : <Spinner />;
  return <ShopContext.Provider value={value}>{content}</ShopContext.Provider>;
};

export const useShop = () => useContext(ShopContext) as Shop;
