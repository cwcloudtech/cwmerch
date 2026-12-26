import { type ReactNode, useEffect, useState } from "react";
import { FiX } from "react-icons/fi";
import { api, asArray, normalizePaged, type Paged } from "../api/client";
import { useI18n } from "../i18n/I18nContext";
import type { Content, Image, Product, Term } from "../api/types";

// A result of the picker (a product, a category, a page...).
export interface Ref {
  id: number;
  name: string;
  path?: string;
  image?: Image | null;
  images?: Image[];
}

// what a picker searches: products, product categories, pages, articles
const search = async (kind: string, q: string): Promise<Ref[]> => {
  if (kind === "category") {
    const list = asArray((await api.get<Term[]>("/v1/admin/categories")).data);
    return list.filter((c) => c.name.toLowerCase().includes(q.toLowerCase())).slice(0, 12);
  }
  if (kind === "product") {
    return normalizePaged((await api.get<Paged<Product>>("/v1/admin/products", { params: { search: q || undefined, status: "publish", perPage: 12 } })).data, 1).items;
  }
  const { data } = await api.get<Paged<Content>>("/v1/admin/content", { params: { type: kind, search: q || undefined, status: "publish", perPage: 12 } });
  return normalizePaged(data, 1)
    .items.filter((c) => !c.reserved && !c.empty && !c.locked && !c.hidden)
    .map((c) => ({ id: c.id, name: c.title, path: c.path, images: c.image ? [c.image] : [] }));
};

const RefPicker = ({ kind, onPick, exclude = [] }: { kind: string; onPick: (item: Ref) => void; exclude?: number[] }) => {
  const { t } = useI18n();
  const [q, setQ] = useState("");
  const [items, setItems] = useState<Ref[] | null>(null);
  useEffect(() => {
    let live = true;
    const timer = setTimeout(() => {
      search(kind, q.trim())
        .then((l) => live && setItems(l))
        .catch(() => live && setItems([]));
    }, 250);
    return () => {
      live = false;
      clearTimeout(timer);
    };
  }, [kind, q]);
  const shown = (items || []).filter((i) => !exclude.includes(i.id));
  return (
    <div className="ref-picker">
      <input
        type="search"
        className="input input-sm"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        onKeyDown={(e) => e.key === "Enter" && e.preventDefault()}
        placeholder={t("common.search")}
        aria-label={t("common.search")}
      />
      {items && (
        <ul className="ref-picker-list">
          {shown.map((i) => (
            <li key={i.id}>
              <button type="button" onClick={() => onPick(i)}>
                {(i.images?.[0]?.src || i.image?.src) && <img src={i.images?.[0]?.src || i.image?.src} alt="" width="28" height="28" loading="lazy" />}
                <span>{i.name}</span>
              </button>
            </li>
          ))}
          {shown.length === 0 && <li className="muted small">{t("common.noResults")}</li>}
        </ul>
      )}
    </div>
  );
};

// RefList is a list of products or categories chosen with the picker; names
// of the ids already there are looked up.
interface RefListProps {
  kind: string;
  label: ReactNode;
  hint?: ReactNode;
  ids: number[];
  onChange: (ids: number[]) => void;
}

export const RefList = ({ kind, label, hint, ids, onChange }: RefListProps) => {
  const { t } = useI18n();
  const [names, setNames] = useState<Record<number, string>>({});
  const key = ids.join(",");
  useEffect(() => {
    const missing = ids.filter((id) => !names[id]);
    if (!missing.length) return undefined;
    let live = true;
    const add = (l: Term[] | Product[]) => live && setNames((n) => ({ ...n, ...Object.fromEntries(l.map((x) => [x.id, x.name])) }));
    if (kind === "category") api.get<Term[]>("/v1/admin/categories").then(({ data }) => add(asArray(data))).catch(() => {});
    else missing.forEach((id) => api.get<Product>(`/v1/admin/products/${id}`).then(({ data }) => add([data])).catch(() => {}));
    return () => {
      live = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, kind]);
  return (
    <fieldset className="fieldset stack">
      <legend>{label}</legend>
      {hint && <p className="hint">{hint}</p>}
      {ids.length > 0 && (
        <ul className="ref-chips">
          {ids.map((id) => (
            <li key={id} className="chip">
              {names[id] || `#${id}`}
              <button type="button" onClick={() => onChange(ids.filter((x) => x !== id))} aria-label={`${t("common.remove")} ${names[id] || id}`}>
                <FiX aria-hidden="true" />
              </button>
            </li>
          ))}
        </ul>
      )}
      <RefPicker
        kind={kind}
        exclude={ids}
        onPick={(r) => {
          setNames((n) => ({ ...n, [r.id]: r.name }));
          onChange([...ids, r.id]);
        }}
      />
    </fieldset>
  );
};

export default RefPicker;
