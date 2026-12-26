import { type ReactNode, createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import { api } from "../api/client";
import type { Cart, Location, ShippingRate } from "../api/types";

const CART_KEY = "cwmerch.cart";
const ESTIMATE_KEY = "cwmerch.cartEstimate";

export interface CartOption {
  slug: string;
  option: string;
}
type Id = number | string;
interface Line {
  productId: number;
  variationId: number;
  quantity: number;
  attributes?: CartOption[];
}
interface CartState {
  items: Line[];
  coupons: string[];
}
type EstimateAddress = Pick<Location, "country" | "state" | "postcode" | "city">;
interface Estimate {
  customer: EstimateAddress;
  shippingMethod: string;
  // the rates offered when the customer picked theirs
  shippingOffered?: string[];
}

interface CartValue extends CartState {
  estimate: Estimate;
  cart: Cart | null;
  pricing: boolean;
  error: any;
  count: number;
  addItem: (productId: Id, variationId?: Id, quantity?: Id, soldIndividually?: boolean, attributes?: CartOption[]) => void;
  setQuantity: (productId: Id, variationId: Id, quantity: Id) => void;
  removeItem: (productId: Id, variationId: Id) => void;
  applyCoupon: (code: string) => void;
  removeCoupon: (code: string) => void;
  setCustomer: (customer: Partial<EstimateAddress>) => void;
  setShippingMethod: (shippingMethod: string) => void;
  reprice: () => Promise<Cart | null>;
  clear: () => void;
}

const readJSON = <T,>(key: string, fallback: T): T => {
  try {
    const raw = localStorage.getItem(key);
    return raw ? { ...fallback, ...JSON.parse(raw) } : fallback;
  } catch {
    return fallback;
  }
};
const writeJSON = (key: string, value: unknown) => {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    /* storage unavailable */
  }
};

const EMPTY: CartState = { items: [], coupons: [] };
const EMPTY_ESTIMATE: Estimate = { customer: { country: "", state: "", postcode: "", city: "" }, shippingMethod: "" };

const attrsKey = (attrs?: CartOption[]) => JSON.stringify((attrs || []).map((a) => [a.slug, a.option]).sort());
const sameLine = (a: Line, b: { productId: Id; variationId?: Id; attributes?: CartOption[] }) =>
  Number(a.productId) === Number(b.productId) &&
  Number(a.variationId || 0) === Number(b.variationId || 0) &&
  (b.attributes === undefined || attrsKey(a.attributes) === attrsKey(b.attributes));

const CartContext = createContext<CartValue | null>(null);

// The cart lives in localStorage as {items:[{productId, variationId, quantity}], coupons:[]};
// every change is re-priced by POST /v1/shop/cart, which is the only source of totals.
export const CartProvider = ({ children }: { children: ReactNode }) => {
  const [state, setState] = useState<CartState>(() => {
    const s = readJSON(CART_KEY, EMPTY);
    return { items: Array.isArray(s.items) ? s.items : [], coupons: Array.isArray(s.coupons) ? s.coupons : [] };
  });
  const [estimate, setEstimate] = useState(() => readJSON(ESTIMATE_KEY, EMPTY_ESTIMATE));
  const [cart, setCart] = useState<Cart | null>(null);
  const [pricing, setPricing] = useState(false);
  const [error, setError] = useState<any>(null);
  const seq = useRef(0);

  useEffect(() => writeJSON(CART_KEY, state), [state]);
  useEffect(() => writeJSON(ESTIMATE_KEY, estimate), [estimate]);

  const reprice = useCallback(async () => {
    const id = ++seq.current;
    if (state.items.length === 0) {
      setCart(null);
      setPricing(false);
      return null;
    }
    setPricing(true);
    try {
      const body = {
        items: state.items,
        coupons: state.coupons,
        customer: estimate.customer,
        ...(estimate.shippingMethod ? { shippingMethod: estimate.shippingMethod } : {}),
      };
      const { data } = await api.post<Cart>("/v1/shop/cart", body);
      if (id !== seq.current) return data;
      setCart(data);
      setError(null);
      // The customer picked a paid method, and a cheaper one shows up since
      // (free shipping once the cart reaches its minimum): drop their pick so
      // the API preselects the cheapest again.
      const rates = data?.shippingRates || [];
      const picked = rates.find((r) => r.id === estimate.shippingMethod);
      const offered = estimate.shippingOffered || [];
      const price = (r: ShippingRate) => Number(r.cost || 0) + Number(r.tax || 0);
      if (picked && rates.some((r) => !offered.includes(r.id) && price(r) < price(picked))) {
        setEstimate((e) => ({ ...e, shippingMethod: "", shippingOffered: [] }));
      }
      // Drop coupons the API refused (its notice explains why).
      const accepted = (data?.coupons || []).map((c) => String(c.code).toLowerCase());
      if (state.coupons.some((c) => !accepted.includes(c))) {
        setState((s) => ({ ...s, coupons: s.coupons.filter((c) => accepted.includes(c)) }));
      }
      return data;
    } catch (e) {
      if (id === seq.current) setError(e);
      return null;
    } finally {
      if (id === seq.current) setPricing(false);
    }
  }, [state, estimate]);

  useEffect(() => {
    const handle = setTimeout(reprice, 200);
    return () => clearTimeout(handle);
  }, [reprice]);

  // attributes: the options chosen for a variation's "any" attributes ([{slug, option}]).
  const addItem = useCallback((productId: Id, variationId: Id = 0, quantity: Id = 1, soldIndividually = false, attributes?: CartOption[]) => {
    setState((s) => {
      const line: Line = { productId: Number(productId), variationId: Number(variationId || 0), quantity: Number(quantity), ...(attributes?.length ? { attributes } : {}) };
      const existing = s.items.find((i) => sameLine(i, line));
      const items = existing
        ? s.items.map((i) => (sameLine(i, line) ? { ...i, quantity: soldIndividually ? 1 : i.quantity + line.quantity } : i))
        : [...s.items, line];
      return { ...s, items };
    });
  }, []);

  const setQuantity = useCallback((productId: Id, variationId: Id, quantity: Id) => {
    const q = Math.max(0, Number(quantity) || 0);
    setState((s) => ({
      ...s,
      items:
        q === 0
          ? s.items.filter((i) => !sameLine(i, { productId, variationId }))
          : s.items.map((i) => (sameLine(i, { productId, variationId }) ? { ...i, quantity: q } : i)),
    }));
  }, []);

  const removeItem = useCallback((productId: Id, variationId: Id) => setQuantity(productId, variationId, 0), [setQuantity]);

  const applyCoupon = useCallback((code: string) => {
    const c = String(code || "").trim().toLowerCase();
    if (!c) return;
    setState((s) => (s.coupons.includes(c) ? s : { ...s, coupons: [...s.coupons, c] }));
  }, []);

  const removeCoupon = useCallback((code: string) => {
    const c = String(code || "").toLowerCase();
    setState((s) => ({ ...s, coupons: s.coupons.filter((x) => x !== c) }));
  }, []);

  const setCustomer = useCallback((customer: Partial<EstimateAddress>) => {
    setEstimate((e) => {
      const next = { ...e.customer, ...customer };
      if (JSON.stringify(next) === JSON.stringify(e.customer)) return e;
      return { ...e, customer: next };
    });
  }, []);

  // the rates offered when the customer picks one, to notice a cheaper newcomer
  const offeredRef = useRef<string[]>([]);
  offeredRef.current = (cart?.shippingRates || []).map((r) => r.id);
  const setShippingMethod = useCallback(
    (shippingMethod: string) => setEstimate((e) => ({ ...e, shippingMethod, shippingOffered: offeredRef.current })),
    []
  );

  const clear = useCallback(() => {
    setState(EMPTY);
    setCart(null);
  }, []);

  const value = useMemo<CartValue>(
    () => ({
      items: state.items,
      coupons: state.coupons,
      estimate,
      cart,
      pricing,
      error,
      count: state.items.reduce((n, i) => n + Number(i.quantity || 0), 0),
      addItem,
      setQuantity,
      removeItem,
      applyCoupon,
      removeCoupon,
      setCustomer,
      setShippingMethod,
      reprice,
      clear,
    }),
    [state, estimate, cart, pricing, error, addItem, setQuantity, removeItem, applyCoupon, removeCoupon, setCustomer, setShippingMethod, reprice, clear]
  );

  return <CartContext.Provider value={value}>{children}</CartContext.Provider>;
};

export const useCart = () => useContext(CartContext) as CartValue;
