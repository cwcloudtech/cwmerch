import { type MouseEvent as ReactMouseEvent, useCallback, useEffect } from "react";
import { Link, Navigate, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import { api, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { usePermalinks } from "../../lib/permalinks";
import { useSeo } from "../../lib/seo";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { ErrorBox, FilterField, Pagination, Spinner, TagBadges } from "../../components/ui";
import { ProductGrid } from "../../components/ProductCard";
import Breadcrumbs from "../../components/Breadcrumbs";
import Img from "../../components/Img";
import NotFound from "./NotFound";
import { FiArrowLeft } from "react-icons/fi";
import type { Blog, Content, ContentRoute, Product } from "../../api/types";

// Links inside the content to the shop's own pages don't reload it.
const useInnerLinks = () => {
  const navigate = useNavigate();
  return (e: ReactMouseEvent) => {
    const a = (e.target as HTMLElement).closest?.<HTMLAnchorElement>("a[href]");
    if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || (a.target && a.target !== "_self")) return;
    const href = a.getAttribute("href") || "";
    if (!/^\/(?!\/|v1\/|wp-)/.test(href)) return;
    e.preventDefault();
    navigate(href);
  };
};

// The products and categories the back office tied to the content.
const ShopLinks = ({ content }: { content: Content }) => {
  const { t } = useI18n();
  const { categories, shopClosed } = useShop();
  const links = usePermalinks();
  const ids = content.products || [];
  const cats = (content.productCategories || []).map((id) => categories.find((c) => c.id === id)).filter((c) => !!c);
  const { data: products } = useAsync(
    async () => {
      if (shopClosed || (!ids.length && !cats.length)) return [];
      const res = await Promise.allSettled([
        ...ids.slice(0, 24).map((id) => api.get<Product>(`/v1/shop/products/${id}`).then(({ data }) => [data])),
        ...cats.map((c) => api.get<Paged<Product>>("/v1/shop/products", { params: { category: c.slug, perPage: 8 } }).then(({ data }) => normalizePaged(data, 1).items)),
      ]);
      const seen = new Set();
      return res.flatMap((r) => (r.status === "fulfilled" ? r.value : [])).filter((p) => p && !seen.has(p.id) && seen.add(p.id));
    },
    [content.id, shopClosed, categories.length],
    []
  );
  if (shopClosed || (!products.length && !cats.length)) return null;
  return (
    <section className="content-products">
      <h2>{t("content.relatedProducts")}</h2>
      {cats.length > 0 && (
        <p className="row wrap">
          {cats.map((c) => (
            <Link key={c.id} to={links.category(c)} className="chip">
              {c.name}
            </Link>
          ))}
        </p>
      )}
      <ProductGrid products={products} />
    </section>
  );
};

const Article = ({ route }: { route: ContentRoute }) => {
  const { t, formatDate } = useI18n();
  const { shopName, settings } = useShop();
  const c = route.content!;
  const post = route.kind === "post";
  const blog = settings.content?.blog;
  useSeo({ title: `${c.title} – ${shopName}`, description: c.excerpt || c.content, image: c.image?.src, type: post ? "article" : "website", server: true });
  const onClick = useInnerLinks();
  const links = usePermalinks();
  return (
    <div className="container content-page">
      <Breadcrumbs items={[...(post && blog ? [{ label: blog.title, to: blog.path }] : []), { label: c.title }]} />
      <article>
        {/* a page builder content often has its own */}
        {(post || !/<h1[\s>]/i.test(c.content || "")) && <h1>{c.title}</h1>}
        {post && (
          <p className="muted small content-meta">
            <time dateTime={c.publishedAt}>{formatDate(c.publishedAt)}</time>
            {c.categories.map((x) => (
              <span key={x.id}> · {x.name}</span>
            ))}
          </p>
        )}
        <TagBadges tags={c.shopTags} linkOf={links.tag} className="content-tags" />
        {post && c.image?.src && !c.content?.includes(c.image.src) && <Img src={c.image.src} alt={c.image.alt || c.title} className="content-cover" />}
        <div className="rich-content wp-content" onClick={onClick} dangerouslySetInnerHTML={{ __html: c.content || "" }} />
      </article>
      <ShopLinks content={c} />
      {post && blog && (
        <p>
          <Link to={blog.path} className="btn btn-secondary">
            <FiArrowLeft aria-hidden="true" /> {t("content.backToBlog")}
          </Link>
        </p>
      )}
    </div>
  );
};

const Blog = ({ route }: { route: ContentRoute }) => {
  const { t, formatDate } = useI18n();
  const { shopName } = useShop();
  const [params, setParams] = useSearchParams();
  const { pathname: blogPath } = useLocation();
  const page = Math.max(1, Number(params.get("page")) || 1);
  const term = route.term;
  const search = (params.get("q") || "").trim();
  const filter = term ? { [route.kind === "post_tag" ? "tag" : "category"]: term.slug } : {};
  const { data, loading, error } = useAsync(
    async () => (await api.get<Blog & { posts: Paged<Content> }>("/v1/shop/blog", { params: { page, perPage: 12, ...filter, search: search || undefined } })).data,
    [route.path, page, search]
  );
  // the filter goes in the address (?q=), back to the first page
  const onFilter = useCallback((q: string) => setParams(q.trim() ? { q: q.trim() } : {}, { replace: true }), [setParams]);
  useSeo({ title: `${term?.name || data?.title || "Blog"} – ${shopName}`, server: true });
  if (loading && !data) return <Spinner />;
  if (error || !data) return <ErrorBox error={error} />;
  const posts = normalizePaged(data.posts, page);
  return (
    <div className="container content-blog">
      <Breadcrumbs items={[{ label: data.title, to: data.path }, ...(term ? [{ label: term.name }] : [])]} />
      <h1>{term?.name || data.title}</h1>
      {term?.description ? <div className="rich-content" dangerouslySetInnerHTML={{ __html: term.description }} /> : !term && data.intro && <p className="content-intro">{data.intro}</p>}
      {/* the filter as wide as the categories' row */}
      <div className="blog-filters">
        {data.categories.length > 1 && (
          <nav className="row wrap content-cats" aria-label={t("content.categories")}>
            <Link to={data.path} className={`chip ${term ? "" : "is-active"}`}>
              {t("common.all")}
            </Link>
            {data.categories.map((c) => (
              <Link key={c.id} to={c.path || ""} className={`chip ${term?.id === c.id ? "is-active" : ""}`} aria-current={term?.id === c.id ? "page" : undefined}>
                {c.name}
              </Link>
            ))}
          </nav>
        )}
        <FilterField value={search} onChange={onFilter} label={t("content.filterLabel")} placeholder={t("content.filterPlaceholder.post")} />
      </div>
      {posts.items.length === 0 && <p className="muted">{search ? t("content.noMatch", { q: search }) : t("content.none.post")}</p>}
      <div className="post-grid">
        {posts.items.map((p) => (
          <article key={p.id} className="post-card">
            {p.image?.src && (
              <Link to={p.path} tabIndex={-1} aria-hidden="true" className="post-card-media">
                <Img src={p.image.src} alt="" loading="lazy" />
              </Link>
            )}
            <div className="post-card-body">
              <span className="muted small">
                {formatDate(p.publishedAt)}
                {p.categories[0] && ` · ${p.categories[0].name}`}
              </span>
              <h2>
                <Link to={p.path}>{p.title}</Link>
              </h2>
              <p>{p.excerpt}</p>
              <Link to={p.path} className="post-card-more" aria-label={`${t("content.readMore")} – ${p.title}`}>
                {t("content.readMore")}
              </Link>
            </div>
          </article>
        ))}
      </div>
      <Pagination
        page={page}
        totalPages={posts.totalPages}
        onChange={(n) => setParams({ ...(search ? { q: search } : {}), ...(n > 1 ? { page: String(n) } : {}) })}
        hrefOf={(n) => {
          const q = new URLSearchParams({ ...(search ? { q: search } : {}), ...(n > 1 ? { page: String(n) } : {}) }).toString();
          return blogPath + (q ? `?${q}` : "");
        }}
      />
    </div>
  );
};

const trim = (p: string) => {
  try {
    return decodeURI(p).replace(/\/+$/, "").toLowerCase();
  } catch {
    return p;
  }
};

// ContentPage is what WordPress has at this address: a page, a blog post, the
// blog, one of its categories or tags; else "not found".
const ContentPage = () => {
  const { pathname, search, hash } = useLocation();
  const { data: route, loading, error } = useAsync(async () => {
    const { data } = await api.get<ContentRoute>("/v1/shop/content", { params: { path: pathname } });
    return { ...data, asked: pathname };
  }, [pathname]);
  const ready = route && route.asked === pathname;
  useEffect(() => {
    if (ready && hash) document.getElementById(decodeURIComponent(hash.slice(1)))?.scrollIntoView();
  }, [ready, hash]);
  if (error) return error.response?.status === 404 ? <NotFound /> : <ErrorBox error={error} />;
  if (loading || !ready) return <Spinner />;
  if (trim(route.path) !== trim(pathname)) return <Navigate to={route.path + search + hash} replace />;
  return route.content ? <Article key={route.path} route={route} /> : <Blog key={route.path} route={route} />;
};

export default ContentPage;
