// The storefront's trackers, as configured in the back office (Settings →
// Analytics): CWCloud and Matomo are 1-pixel images (no cookie, no script),
// Google Analytics is only loaded once the visitor has accepted it.
import type { Cart, Order, Product, PublicAnalytics, Variation } from "../api/types";

const CONSENT_KEY = "cwmerch.analyticsConsent";
export const CONSENT_EVENT = "cwmerch:analytics-consent";
const PURCHASES_KEY = "cwmerch.trackedOrders";
// what may follow a page's path: never an order key or a token
const KEPT_PARAMS = /^(utm_\w+|gclid|search|page)$/;

let config: PublicAnalytics = {};
let googleLoaded = "";
let lastUrl = "";

export const readConsent = () => {
  try {
    return localStorage.getItem(CONSENT_KEY) || "";
  } catch {
    return "";
  }
};

export const saveConsent = (value: string) => {
  try {
    localStorage.setItem(CONSENT_KEY, value);
  } catch {
    /* storage unavailable: asked again next time */
  }
  if (config.google) window[`ga-disable-${config.google.id}`] = value !== "granted";
  window.dispatchEvent(new CustomEvent(CONSENT_EVENT, { detail: value }));
};

const pageUrl = () => {
  const { origin, pathname, search } = window.location;
  const kept = new URLSearchParams([...new URLSearchParams(search)].filter(([k]) => KEPT_PARAMS.test(k))).toString();
  return origin + pathname + (kept ? `?${kept}` : "");
};

const pixel = (src: string, referrerPolicy: ReferrerPolicy = "strict-origin-when-cross-origin") => {
  const img = new Image(1, 1);
  img.referrerPolicy = referrerPolicy;
  img.src = src;
};

const matomo = (params: Record<string, string>) => {
  if (!config.matomo) return;
  const { url, siteId } = config.matomo;
  const q = new URLSearchParams({ idsite: String(siteId), rec: "1", apiv: "1", rand: String(Math.random()).slice(2), url: pageUrl(), res: `${window.screen.width}x${window.screen.height}`, ...params });
  pixel(`${url}/matomo.php?${q}`);
};

// gtag must push "arguments", not an array
function gtag(..._args: unknown[]) {
  window.dataLayer = window.dataLayer || [];
  // eslint-disable-next-line prefer-rest-params
  window.dataLayer.push(arguments);
}

const googleReady = () => {
  const g = config.google;
  if (!g || readConsent() !== "granted") return false;
  if (googleLoaded !== g.id) {
    googleLoaded = g.id;
    gtag("js", new Date());
    gtag("config", g.id, { send_page_view: false, page_location: pageUrl(), allow_google_signals: !!g.advertising, allow_ad_personalization_signals: !!g.advertising });
    const s = document.createElement("script");
    s.async = true;
    s.src = `https://www.googletagmanager.com/gtag/js?id=${encodeURIComponent(g.id)}`;
    document.head.appendChild(s);
  }
  gtag("set", { page_location: pageUrl() });
  return true;
};

export const configureAnalytics = (next?: PublicAnalytics | null) => {
  config = next || {};
};

// trackPage: one view per address (not again when the page only re-renders).
export const trackPage = ({ googleOnly = false } = {}) => {
  const url = pageUrl();
  if (!googleOnly) {
    if (url === lastUrl) return;
    const from = lastUrl || document.referrer;
    lastUrl = url;
    if (config.cwcloud) {
      // the tracker reads the page in the Referer: only when it holds no secret
      const clean = window.location.origin + window.location.pathname + window.location.search === url;
      pixel(`${config.cwcloud}?r=${String(Math.random()).slice(2)}`, clean ? "no-referrer-when-downgrade" : undefined);
    }
    if (config.matomo) matomo({ action_name: document.title, ...(from ? { urlref: from.split("?")[0] } : {}) });
  }
  if (googleReady()) gtag("event", "page_view", { page_title: document.title, page_location: url });
};

const itemOf = (product: Product, variation?: Variation | null, quantity = 1) => ({
  item_id: String((variation || product).sku || product.sku || product.id),
  item_name: product.name,
  price: Number((variation || product).price) || 0,
  quantity,
  ...(product.categories?.[0]?.name ? { item_category: product.categories[0].name } : {}),
});

const event = (name: string, data: Record<string, unknown>) => {
  if (config.google?.events && googleReady()) gtag("event", name, data);
};

export const trackProduct = (product: Product, currency: string) => event("view_item", { currency, value: Number(product.price) || 0, items: [itemOf(product)] });

export const trackAddToCart = (product: Product, variation: Variation | null | undefined, quantity: number | string, currency: string) => {
  const item = itemOf(product, variation, Number(quantity) || 1);
  event("add_to_cart", { currency, value: item.price * item.quantity, items: [item] });
};

export const trackCheckout = (cart: Cart, currency: string) =>
  event("begin_checkout", {
    currency,
    value: Number(cart.total) || 0,
    items: (cart.items || []).map((l) => ({ item_id: String(l.sku || l.productId), item_name: l.name, price: Number(l.price) || 0, quantity: Number(l.quantity) || 1 })),
  });

// trackPurchase: once per order in this browser.
export const trackPurchase = (order?: Order | null) => {
  if (!order?.id || (!config.google && !config.matomo)) return;
  try {
    const done = JSON.parse(localStorage.getItem(PURCHASES_KEY) || "[]");
    if (done.includes(order.id)) return;
    localStorage.setItem(PURCHASES_KEY, JSON.stringify([...done, order.id].slice(-50)));
  } catch {
    return; // can't remember it: better none than counted twice
  }
  const id = String(order.number || order.id);
  const total = Number(order.total) || 0;
  if (config.matomo) matomo({ idgoal: "0", ec_id: id, revenue: String(total), ec_tx: String(Number(order.totalTax) || 0), ec_sh: String(Number(order.shippingTotal) || 0), action_name: document.title });
  if (config.google?.ecommerce && googleReady()) {
    gtag("event", "purchase", {
      transaction_id: id,
      currency: order.currency,
      value: total,
      tax: Number(order.totalTax) || 0,
      shipping: Number(order.shippingTotal) || 0,
      items: (order.lineItems || []).map((l) => ({ item_id: String(l.sku || l.productId), item_name: l.name, quantity: Number(l.quantity) || 1, price: (Number(l.total) || 0) / (Number(l.quantity) || 1) })),
    });
  }
};
