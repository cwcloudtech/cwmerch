// What a form holds while an API object is edited: a number typed in an input
// is still text.
export type Draft<T> = { [K in keyof T]: NonNullable<T[K]> extends number ? T[K] | string : T[K] };

// An item of an editable list, with the key React needs while it has no id.
export type Keyed<T> = T & { _key?: number | string };

export const slugify = (s: unknown) =>
  String(s || "")
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");

export const sameOption = (a: unknown, b: unknown) => slugify(a) === slugify(b);

export const idsToText = (ids?: number[] | null) => (Array.isArray(ids) ? ids.join(", ") : "");
export const textToIds = (text?: string | null) =>
  String(text || "")
    .split(/[\s,;]+/)
    .map((x) => parseInt(x, 10))
    .filter((n) => Number.isFinite(n) && n > 0);

export const listToText = (list?: string[] | null, sep = ", ") => (Array.isArray(list) ? list.join(sep) : "");
export const textToList = (text?: string | null, re = /[,;\n]+/) =>
  String(text || "")
    .split(re)
    .map((x) => x.trim())
    .filter(Boolean);

export const numOrNull = (v: string | number | null | undefined) => (v === "" || v === null || v === undefined ? null : Number(v));

export const isoDay = (d: Date | string | number) => {
  const x = d instanceof Date ? d : new Date(d);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${x.getFullYear()}-${pad(x.getMonth() + 1)}-${pad(x.getDate())}`;
};

export const daysAgo = (n: number) => {
  const d = new Date();
  d.setDate(d.getDate() - n);
  return isoDay(d);
};

export const dateInput = (v?: string | null) => (v ? String(v).slice(0, 10) : "");
export const dateToApi = (v?: string | null) => (v ? `${v}T00:00:00Z` : null);

export const ORDER_STATUSES = ["pending", "processing", "on-hold", "completed", "cancelled", "refunded", "failed", "checkout-draft"];
export const ROLES = ["superuser", "manager", "customer", "disabled", "ban"];
export const isAdminRole = (role?: string | null) => role === "superuser" || role === "manager";

// stripHtml for short previews of HTML product descriptions.
export const stripHtml = (html?: string | null) => String(html || "").replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
