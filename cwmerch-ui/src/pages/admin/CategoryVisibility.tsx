import { useMemo, useState } from "react";
import { toast } from "react-toastify";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { ErrorBox, Spinner, Toggle } from "../../components/ui";
import type { Term } from "../../api/types";

// CategoryVisibility: every product category as a tree, each with an on/off
// switch for the storefront. A hidden category hides its subcategories; empty
// categories (no product in them nor below) are hidden automatically, like
// WooCommerce does. Products are not affected, nor WordPress.
const decode = (s: string) => {
  const el = document.createElement("textarea");
  el.innerHTML = s || "";
  return el.value;
};

const CategoryVisibility = () => {
  const { t, errMsg } = useI18n();
  const [search, setSearch] = useState("");
  const [hidden, setHidden] = useState<null | Set<number> | Set<unknown>>(null);
  const [busy, setBusy] = useState(false);
  const { data, loading, error } = useAsync(
    async () => {
      const [cats, vis] = await Promise.all([api.get<Term[]>("/v1/admin/categories/"), api.get<{ hidden: number[] }>("/v1/admin/category-visibility")]);
      setHidden(new Set((vis.data?.hidden || []).map(Number)));
      return asArray(cats.data);
    },
    [],
    []
  );

  const tree = useMemo(() => {
    const children = new Map<number, Term[]>();
    data.forEach((c) => {
      const p = Number(c.parent) || 0;
      if (!children.has(p)) children.set(p, []);
      children.get(p)?.push(c);
    });
    children.forEach((list) => list.sort((a, b) => decode(a.name).localeCompare(decode(b.name))));
    // products in the category or below (direct counts, like WooCommerce)
    const total = new Map<number, number>();
    const sum = (c: Term, seen = new Set<number>()): number => {
      const known = total.get(c.id);
      if (known !== undefined) return known;
      if (seen.has(c.id)) return 0;
      seen.add(c.id);
      const n = (Number(c.count) || 0) + (children.get(c.id) || []).reduce((acc, k) => acc + sum(k, seen), 0);
      total.set(c.id, n);
      return n;
    };
    data.forEach((c) => sum(c));
    const rows: { c: Term; depth: number; inherited: boolean; off?: boolean; empty: boolean }[] = [];
    const walk = (parent: number, depth: number, underHidden: boolean) => {
      (children.get(parent) || []).forEach((c) => {
        const off = hidden?.has(Number(c.id));
        rows.push({ c, depth, inherited: underHidden, off, empty: total.get(c.id) === 0 });
        walk(c.id, depth + 1, underHidden || !!off);
      });
    };
    walk(0, 0, false);
    // orphans (parent not in the list)
    const ids = new Set(data.map((c) => c.id));
    data.filter((c) => Number(c.parent) && !ids.has(Number(c.parent))).forEach((c) => rows.push({ c, depth: 0, inherited: false, off: hidden?.has(Number(c.id)), empty: total.get(c.id) === 0 }));
    return rows;
  }, [data, hidden]);

  const toggle = async (id: number, visible: boolean) => {
    const next = new Set(hidden);
    if (visible) next.delete(Number(id));
    else next.add(Number(id));
    setBusy(true);
    try {
      const { data: saved } = await api.put("/v1/admin/category-visibility", { hidden: [...next] });
      setHidden(new Set((saved.hidden || []).map(Number)));
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const q = search.trim().toLowerCase();
  const rows = q ? tree.filter((r) => decode(r.c.name).toLowerCase().includes(q) || (r.c.slug || "").includes(q)) : tree;
  const shownCount = tree.filter((r) => !r.off && !r.inherited && !r.empty).length;

  return (
    <div className="stack">
      <PageHead title={t("admin.nav.categoryVisibility")} subtitle={t("categoryVisibility.intro")} />
      <ErrorBox error={error} />
      {loading || !hidden ? (
        <Spinner />
      ) : (
        <section className="card stack">
          <div className="row-between wrap">
            <p className="muted small">{t("categoryVisibility.counts", { shown: shownCount, total: tree.length })}</p>
            <SearchBox value={search} onSearch={setSearch} placeholder={t("categoryVisibility.search")} />
          </div>
          <ul className="plain-list category-tree">
            {rows.map(({ c, depth, inherited, off, empty }) => (
              <li key={c.id} className={`category-tree-row ${off || inherited ? "is-hidden" : ""}`} style={{ paddingInlineStart: `${depth * 22 + 8}px` }}>
                <div className="category-tree-name">
                  <strong>{decode(c.name)}</strong>
                  <span className="muted small"> · {t("categoryVisibility.products", { n: Number(c.count) || 0 })}</span>
                  {inherited && <span className="badge">{t("categoryVisibility.hiddenByParent")}</span>}
                  {!inherited && !off && empty && <span className="badge badge-pending">{t("categoryVisibility.emptyAuto")}</span>}
                </div>
                <Toggle
                  checked={!off}
                  disabled={busy}
                  onChange={(v) => toggle(c.id, v)}
                  label={<span className="sr-only">{t("categoryVisibility.toggle", { name: decode(c.name) })}</span>}
                />
              </li>
            ))}
          </ul>
          {rows.length === 0 && <p className="muted">{t("categoryVisibility.none")}</p>}
        </section>
      )}
    </div>
  );
};

export default CategoryVisibility;
