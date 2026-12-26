import { useEffect, useMemo, useState } from "react";
import { usePermalinks } from "../../lib/permalinks";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { api, asArray, EMPTY_PAGE, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useSeo } from "../../lib/seo";
import { stripHtml } from "../../lib/util";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { ProductGrid } from "../../components/ProductCard";
import Breadcrumbs, { type Crumb } from "../../components/Breadcrumbs";
import { Empty, ErrorBox, Pagination, Spinner, TagBadge, Toggle } from "../../components/ui";
import { Select } from "../../components/Select";
import { FiFilter, FiShoppingBag } from "react-icons/fi";
import type { Content, Product, Term } from "../../api/types";

const PER_PAGE = 12;
const SORTS = ["menu_order", "popularity", "rating", "date", "price", "price-desc"];

const CategoryTree = ({ categories, active, parent = 0, depth = 0 }: { categories: Term[]; active?: string; parent?: number; depth?: number }) => {
  const links = usePermalinks();
  const children = categories.filter((c) => Number(c.parent || 0) === Number(parent));
  if (children.length === 0) return null;
  return (
    <ul className={depth ? "cat-tree-sub" : "cat-tree"}>
      {children.map((c) => (
        <li key={c.id}>
          <Link to={links.category(c)} className={active === c.slug ? "is-active" : ""} aria-current={active === c.slug ? "page" : undefined}>
            {c.name} {c.count > 0 && <small className="muted">({c.count})</small>}
          </Link>
          <CategoryTree categories={categories} active={active} parent={c.id} depth={depth + 1} />
        </li>
      ))}
    </ul>
  );
};

const Catalogue = ({ mode = "shop", slug }: { mode?: string; slug?: string }) => {
  const links = usePermalinks();
  const [params, setParams] = useSearchParams();
  const { pathname } = useLocation();
  // a listing page's address (its pagination links; page 1 without ?page)
  const pageHref = (p: number) => {
    const next = new URLSearchParams(params);
    if (p > 1) next.set("page", String(p));
    else next.delete("page");
    const q = next.toString();
    return pathname + (q ? `?${q}` : "");
  };
  const { categories, shopName, money, settings } = useShop();
  const { t } = useI18n();
  const [filtersOpen, setFiltersOpen] = useState(false);
  const { data: tags } = useAsync(async () => asArray((await api.get<Term[]>("/v1/shop/tags")).data), [], []);

  const page = Math.max(1, Number(params.get("page")) || 1);
  const search = params.get("search") || "";
  // A search is sorted by relevance by default (title matches first); the
  // shop chooses the options offered and the default one (Settings > Products).
  const shopSorts = settings.catalogSorts?.length ? settings.catalogSorts.filter((s) => SORTS.includes(s)) : SORTS;
  const defaultSort = search ? "relevance" : shopSorts.includes(settings.defaultSort) ? settings.defaultSort : shopSorts[0] || "menu_order";
  const sorts = search ? ["relevance", ...shopSorts] : shopSorts;
  const orderby = params.get("orderby") || defaultSort;
  const onSale = params.get("onSale") === "1";
  const minPrice = params.get("minPrice") || "";
  const maxPrice = params.get("maxPrice") || "";
  const category = mode === "category" ? slug : params.get("category") || "";
  const tag = mode === "tag" ? slug : params.get("tag") || "";

  const [priceDraft, setPriceDraft] = useState({ min: minPrice, max: maxPrice });
  useEffect(() => setPriceDraft({ min: minPrice, max: maxPrice }), [minPrice, maxPrice]);

  const currentCategory = categories.find((c) => c.slug === category);
  const currentTag = tags.find((x) => x.slug === tag);
  // a category with a text but no products is a presentation page (no "No
  // products found" under its text)
  const presentation = !!currentCategory?.description && !(currentCategory.count > 0);
  // a tag's page also lists the pages and blog posts carrying it
  const { data: tagged } = useAsync(async () => (tag ? asArray((await api.get<Content[]>(`/v1/shop/tags/${encodeURIComponent(tag)}/contents`)).data) : []), [tag], []);

  const { data, loading, error } = useAsync(
    async () =>
      normalizePaged(
        (
          await api.get<Paged<Product>>("/v1/shop/products", {
            params: {
              search: search || undefined,
              category: category || undefined,
              tag: tag || undefined,
              minPrice: minPrice || undefined,
              maxPrice: maxPrice || undefined,
              onSale: onSale || undefined,
              orderby,
              page,
              perPage: PER_PAGE,
            },
          })
        ).data,
        page,
        PER_PAGE
      ),
    [search, category, tag, minPrice, maxPrice, onSale, orderby, page],
    EMPTY_PAGE
  );

  const update = (changes: { minPrice: string; maxPrice: string } | { onSale: boolean } | { orderby: string } | { page: string | number }) => {
    const next = new URLSearchParams(params);
    Object.entries(changes).forEach(([k, v]) => {
      if (v === "" || v === null || v === undefined || v === false) next.delete(k);
      else next.set(k, v === true ? "1" : String(v));
    });
    if (!("page" in changes)) next.delete("page");
    setParams(next);
  };

  const title = currentCategory ? currentCategory.name : currentTag ? currentTag.name : search ? t("shop.resultsFor", { search }) : t("shop.title");
  const crumbs = useMemo(() => {
    const list: Crumb[] = [{ label: t("nav.shop"), to: links.shop }];
    if (currentCategory) {
      const chain: Term[] = [];
      let c: Term | null | undefined = currentCategory;
      while (c) {
        chain.unshift(c);
        const parentId: number = Number(c.parent || 0);
        c = parentId ? categories.find((x) => Number(x.id) === parentId) : null;
      }
      chain.forEach((x) => list.push({ label: x.name, to: links.category(x) }));
    } else if (currentTag) list.push({ label: currentTag.name });
    else if (search) list.push({ label: title });
    return list;
  }, [currentCategory, currentTag, categories, search, title, t, links]);

  useSeo({
    title: `${title} – ${shopName}`,
    description: stripHtml(currentCategory?.description || currentTag?.description || "") || t("shop.seoDescription", { shop: shopName }),
    image: currentCategory?.image?.src,
    noindex: !!search,
    server: true,
    jsonLd: {
      "@context": "https://schema.org",
      "@type": "BreadcrumbList",
      itemListElement: crumbs.map((c, i) => ({ "@type": "ListItem", position: i + 1, name: c.label, ...(c.to ? { item: window.location.origin + c.to } : {}) })),
    },
  });

  return (
    <div className="container catalogue">
      <Breadcrumbs items={crumbs} />
      <header className="page-header">
        <h1>{title}</h1>
        {currentCategory?.description && <div className="term-description" dangerouslySetInnerHTML={{ __html: currentCategory.description }} />}
      </header>
      <div className="catalogue-layout">
        <aside className={`filters catalogue-filters ${filtersOpen ? "is-open" : ""}`} aria-label={t("shop.filters")}>
          <section className="filter-categories">
            <h2 className="filter-title">{t("shop.categories")}</h2>
            <ul className="cat-tree">
              <li>
                <Link to={links.shop} className={!category && mode === "shop" ? "is-active" : ""}>
                  {t("shop.allProducts")}
                </Link>
              </li>
            </ul>
            <CategoryTree categories={categories} active={category} />
          </section>
          <section className="filter-price">
            <h2 className="filter-title">{t("shop.price")}</h2>
            <form
              className="price-filter"
              onSubmit={(e) => {
                e.preventDefault();
                update({ minPrice: priceDraft.min, maxPrice: priceDraft.max });
              }}
            >
              <label>
                <span className="sr-only">{t("shop.minPrice")}</span>
                <input className="input input-sm" type="number" min="0" step="any" placeholder={t("shop.min")} value={priceDraft.min} onChange={(e) => setPriceDraft({ ...priceDraft, min: e.target.value })} />
              </label>
              <span aria-hidden="true">–</span>
              <label>
                <span className="sr-only">{t("shop.maxPrice")}</span>
                <input className="input input-sm" type="number" min="0" step="any" placeholder={t("shop.max")} value={priceDraft.max} onChange={(e) => setPriceDraft({ ...priceDraft, max: e.target.value })} />
              </label>
              <button type="submit" className="btn btn-secondary btn-sm">
                <FiFilter aria-hidden="true" /> {t("shop.filter")}
              </button>
            </form>
            {(minPrice || maxPrice) && (
              <p className="small muted">
                {minPrice ? money(minPrice) : "…"} – {maxPrice ? money(maxPrice) : "…"}
              </p>
            )}
          </section>
          <section className="filter-on-sale">
            <Toggle checked={onSale} onChange={(v) => update({ onSale: v })} label={t("shop.onSaleOnly")} />
          </section>
          {tags.length > 0 && (
            <section className="filter-tags">
              <h2 className="filter-title">{t("shop.tags")}</h2>
              <div className="tag-cloud">
                {tags.map((x) => (
                  <TagBadge key={x.id} tag={x} to={links.tag(x)} active={tag ? tag === x.slug : undefined} />
                ))}
              </div>
            </section>
          )}
        </aside>
        <div className="catalogue-main">
          <div className="catalogue-toolbar">
            <button type="button" className="btn btn-secondary btn-sm show-mobile filters-toggle" aria-expanded={filtersOpen} onClick={() => setFiltersOpen((o) => !o)}>
              <FiFilter aria-hidden="true" /> {t("shop.filters")}
            </button>
            <p className="muted small" aria-live="polite">
              {t("shop.resultCount", { count: data.total })}
            </p>
            <label className="inline-field">
              <span>{t("shop.sortBy")}</span>
              <Select className="input input-sm" aria-label={t("shop.sortBy")} value={orderby} onChange={(v) => update({ orderby: v === defaultSort ? "" : v })}>
                {sorts.map((s) => (
                  <option key={s} value={s}>
                    {t(`shop.sort.${s}`)}
                  </option>
                ))}
              </Select>
            </label>
          </div>
          <ErrorBox error={error} />
          {tagged.length > 0 && (
            <section className="tagged-contents" aria-labelledby="tagged-contents-title">
              <h2 id="tagged-contents-title">{t("tags.contents")}</h2>
              <ul>
                {tagged.map((c) => (
                  <li key={c.id}>
                    <Link to={c.path}>{c.title}</Link>
                    {c.excerpt && <p className="muted small">{c.excerpt}</p>}
                  </li>
                ))}
              </ul>
            </section>
          )}
          {loading ? (
            <Spinner />
          ) : data.items.length === 0 && (tagged.length > 0 || (presentation && !search && !minPrice && !maxPrice && !onSale)) ? null : data.items.length === 0 ? (
            <Empty title={t("shop.noProducts")} body={t("shop.noProductsBody")}>
              <Link to={links.shop} className="btn btn-secondary">
                <FiShoppingBag aria-hidden="true" /> {t("shop.allProducts")}
              </Link>
            </Empty>
          ) : (
            <ProductGrid products={data.items} />
          )}
          <Pagination page={data.page || page} totalPages={data.totalPages} onChange={(p) => update({ page: p > 1 ? p : "" })} hrefOf={pageHref} />
        </div>
      </div>
    </div>
  );
};

export default Catalogue;
