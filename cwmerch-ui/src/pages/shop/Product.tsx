import { type FormEvent, type ReactNode, useEffect, useMemo, useState } from "react";
import { usePermalinks } from "../../lib/permalinks";
import { Link, useNavigate } from "react-router-dom";
import { toast } from "react-toastify";
import { notifyAdded } from "../../components/CartAddedToast";
import { FiBox, FiExternalLink, FiEye, FiSend, FiShoppingBag, FiX } from "react-icons/fi";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { trackAddToCart, trackProduct } from "../../lib/analytics";
import { usePublishProduct } from "../../lib/currentProduct";
import { useSeo, truncate } from "../../lib/seo";
import { sameOption, slugify } from "../../lib/util";
import { useShop } from "../../context/ShopContext";
import { useCart } from "../../context/CartContext";
import { useAuth } from "../../context/AuthContext";
import QuantityStepper from "../../components/QuantityStepper";
import SwatchPicker from "../../components/SwatchPicker";
import { useI18n, type Vars } from "../../i18n/I18nContext";
import Price from "../../components/Price";
import { ProductGrid } from "../../components/ProductCard";
import Breadcrumbs from "../../components/Breadcrumbs";
import Img from "../../components/Img";
import ModelViewer from "../../components/ModelViewer";
import { Empty, ErrorBox, Spinner, StarInput, Stars, TagBadges, Tabs, TextArea, TextField } from "../../components/ui";
import { Select } from "../../components/Select";
import type { Image, Product, ProductAttribute, ProductFieldValue, ProductModel, ProductReview, ShopSettings, Variation } from "../../api/types";

const attrKey = (a: ProductAttribute) => a.slug || a.name || "";

// matchVariation resolves the variation for the selected attributes: an empty
// option on the variation means "any".
const matchVariation = (variations: Variation[], attributes: ProductAttribute[], selected: Record<string, string>) => {
  const varAttrs = attributes.filter((a) => a.variation);
  if (varAttrs.some((a) => !selected[attrKey(a)])) return null;
  return (
    variations.find((v) =>
      (v.attributes || []).every((va) => {
        const key = va.slug || va.name || "";
        const sel = selected[key] ?? selected[varAttrs.find((a) => sameOption(a.name, va.name))?.slug || ""];
        return !va.option || (sel && sameOption(va.option, sel));
      })
    ) || null
  );
};

// showsQuantity applies the shop's stock display setting: always (""), only when
// the stock is low (the variation's threshold, else the product's, else the
// shop's) or never.
const showsQuantity = (item: Product | Variation, product: undefined | Product, settings: ShopSettings) => {
  if (settings.stockFormat === "no_amount") return false;
  if (settings.stockFormat !== "low_amount") return true;
  return Number(item.stockQuantity) <= Number(item.lowStockAmount ?? product?.lowStockAmount ?? settings.lowStockAmount ?? 2);
};

const stockText = (item: Product | Variation, t: (key: string, vars?: Vars) => string, settings: ShopSettings, product?: Product) => {
  if (!item) return "";
  if (item.stockStatus === "outofstock") return t("product.outOfStock");
  if (item.stockStatus === "onbackorder") return t("product.onBackorder");
  if (item.manageStock && item.stockQuantity !== null && item.stockQuantity !== undefined && showsQuantity(item, product, settings)) return t("product.inStockCount", { count: item.stockQuantity });
  return t("product.inStock");
};

const QuantityInput = ({ value, onChange, max, id }: { value: number; onChange: (quantity: number) => void; max: undefined | number; id: string }) => {
  const { t } = useI18n();
  return <QuantityStepper id={id} label={t("cart.quantity")} value={value} onChange={onChange} max={max} />;
};

// Gallery shows the product's photos, then its 3D models (an interactive
// viewer: turn, zoom, augmented reality on a phone); a variation's own photo
// comes first while it is chosen.
// A photo or a 3D model of the gallery.
interface GalleryItem extends Image {
  model?: boolean;
  poster?: string;
}

const Gallery = ({ images, models, override, name }: { images: Image[]; models: undefined | ProductModel[]; override: undefined | null | Image; name: string }) => {
  const { t } = useI18n();
  const list = useMemo((): GalleryItem[] => {
    const base = images || [];
    const photos = override?.src && !base.some((i) => i.src === override.src) ? [override, ...base] : base;
    return [...photos, ...(models || []).map((m) => ({ ...m, model: true }))];
  }, [images, models, override]);
  const [active, setActive] = useState(0);
  useEffect(() => {
    if (override?.src) {
      const i = list.findIndex((x) => x.src === override.src);
      if (i >= 0) setActive(i);
    }
  }, [override, list]);
  if (list.length === 0) return <div className="gallery"><div className="gallery-main"><Img alt={name} /></div></div>;
  const main = list[Math.min(active, list.length - 1)];
  return (
    <div className="gallery">
      <div className={`gallery-main ${main.model ? "is-model" : ""}`}>
        {main.model ? <ModelViewer key={main.src} src={main.src} poster={main.poster} alt={main.alt || name} /> : <Img src={main.src} alt={main.alt || name} />}
      </div>
      {list.length > 1 && (
        <div className="gallery-thumbs" role="list">
          {list.map((img, i) => (
            <button
              key={`${img.model ? "m" : "i"}-${img.id || img.src}`}
              type="button"
              role="listitem"
              className={`thumb ${i === active ? "is-active" : ""} ${img.model ? "is-model" : ""}`}
              onClick={() => setActive(i)}
              aria-label={img.model ? t("product.showModel", { n: i + 1 }) : t("product.showImage", { n: i + 1 })}
              aria-pressed={i === active}
            >
              {img.model && !img.poster ? <FiBox aria-hidden="true" /> : <Img src={img.model ? img.poster : img.src} alt="" loading="lazy" />}
              {img.model && <span className="thumb-badge">3D</span>}
            </button>
          ))}
        </div>
      )}
    </div>
  );
};

const Reviews = ({ product, onPosted }: { product: Product; onPosted: () => void }) => {
  const { t, errMsg, formatDate } = useI18n();
  const { settings } = useShop();
  const { user } = useAuth();
  const { data: reviews, loading, reload } = useAsync(async () => asArray((await api.get<ProductReview[]>(`/v1/shop/products/${product.id}/reviews`)).data), [product.id], []);
  const [form, setForm] = useState({ rating: 0, review: "", author: "", email: "" });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const ratingOn = settings.enableReviewRating !== false;
  const ratingRequired = ratingOn && settings.reviewRatingRequired;
  const canReview = settings.enableReviews !== false && product.reviewsAllowed !== false;

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    if (ratingRequired && !form.rating) {
      setError(t("reviews.ratingRequired"));
      return;
    }
    setBusy(true);
    try {
      await api.post<ProductReview>(`/v1/shop/products/${product.id}/reviews`, {
        rating: form.rating || 0,
        review: form.review,
        ...(user ? {} : { author: form.author, email: form.email }),
      });
      toast.success(t("reviews.thanks"));
      setForm({ rating: 0, review: "", author: "", email: "" });
      reload();
      onPosted?.();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="reviews">
      <h2>{reviews.length ? t("reviews.countFor", { count: reviews.length, name: product.name }) : t("reviews.title")}</h2>
      {loading ? (
        <Spinner />
      ) : reviews.length === 0 ? (
        <p className="muted">{t("reviews.none")}</p>
      ) : (
        <ol className="review-list">
          {reviews.map((r) => (
            <li key={r.id} className="review">
              <div className="review-head">
                <strong>{r.reviewer}</strong>
                {r.verified && <span className="badge badge-completed">{t("reviews.verified")}</span>}
                <time className="muted small" dateTime={r.createdAt}>
                  {formatDate(r.createdAt)}
                </time>
              </div>
              {ratingOn && Number(r.rating) > 0 && <Stars rating={r.rating} />}
              <p>{r.review}</p>
            </li>
          ))}
        </ol>
      )}
      {canReview && (
        <form className="review-form card" onSubmit={submit}>
          <h3>{reviews.length ? t("reviews.add") : t("reviews.beFirst", { name: product.name })}</h3>
          {settings.verifiedOwnersOnly && <p className="muted small">{t("reviews.verifiedOnly")}</p>}
          {ratingOn && <StarInput value={form.rating} onChange={(rating) => setForm({ ...form, rating })} required={ratingRequired} />}
          <TextArea label={t("reviews.yourReview")} value={form.review} onChange={(review) => setForm({ ...form, review })} required rows={4} />
          {!user && (
            <div className="form-grid">
              <TextField label={t("reviews.name")} value={form.author} onChange={(author) => setForm({ ...form, author })} required autoComplete="name" />
              <TextField label={t("reviews.email")} type="email" value={form.email} onChange={(email) => setForm({ ...form, email })} required autoComplete="email" />
            </div>
          )}
          <ErrorBox error={error} />
          <button type="submit" className="btn btn-primary" disabled={busy}>
            <FiSend aria-hidden="true" /> {t("reviews.submit")}
          </button>
        </form>
      )}
    </div>
  );
};

const GroupedChildren = ({ ids }: { ids: number[] }) => {
  const links = usePermalinks();
  const { t } = useI18n();
  const { addItem } = useCart();
  const { data: children, loading } = useAsync(
    async () => (await Promise.allSettled(ids.map((id) => api.get<Product>(`/v1/shop/products/${id}`)))).filter((r) => r.status === "fulfilled").map((r) => r.value.data),
    [ids.join(",")],
    []
  );
  const { settings } = useShop();
  const [qty, setQty] = useState<Record<number, number>>({});
  if (loading) return <Spinner />;
  const addAll = () => {
    let n = 0;
    children.forEach((c) => {
      const q = Number(qty[c.id] || 0);
      if (q > 0) {
        addItem(c.id, 0, q, c.soldIndividually);
        n += q;
      }
    });
    if (n) notifyAdded(t("cart.addedCount", { count: n }));
  };
  return (
    <div className="grouped">
      <table className="table">
        <tbody>
          {children.map((c) => (
            <tr key={c.id}>
              <td>
                {c.type === "simple" && c.stockStatus !== "outofstock" ? (
                  <input
                    className="input qty-input"
                    type="number"
                    min="0"
                    max={c.manageStock && c.backorders === "no" ? (c.stockQuantity ?? undefined) : undefined}
                    value={qty[c.id] || 0}
                    aria-label={t("product.quantityFor", { name: c.name })}
                    onChange={(e) => setQty({ ...qty, [c.id]: Math.max(0, Number(e.target.value) || 0) })}
                  />
                ) : (
                  <Link to={links.product(c)} className="btn btn-secondary btn-sm">
                    <FiEye aria-hidden="true" /> {t("product.viewProduct")}
                  </Link>
                )}
              </td>
              <td>
                <Link to={links.product(c)}>{c.name}</Link>
              </td>
              <td>
                <Price item={c} />
              </td>
              <td className="small muted">{stockText(c, t, settings)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <button type="button" className="btn btn-primary" onClick={addAll}>
        <FiShoppingBag aria-hidden="true" /> {t("product.addToCart")}
      </button>
    </div>
  );
};

const Related = ({ ids }: { ids: number[] }) => {
  const { t } = useI18n();
  const { data } = useAsync(
    async () => (await Promise.allSettled(ids.slice(0, 8).map((id) => api.get<Product>(`/v1/shop/products/${id}`)))).filter((r) => r.status === "fulfilled").map((r) => r.value.data),
    [ids.join(",")],
    []
  );
  if (data.length === 0) return null;
  return (
    <section className="related">
      <h2>{t("product.related")}</h2>
      <ProductGrid products={data} />
    </section>
  );
};

// fallback: what to show when no product is at this address (%product_cat%
// permalinks: any path may be one).
const Product = ({ slug, fallback = null }: { slug: string; fallback?: null | ReactNode }) => {
  const links = usePermalinks();
  const { t } = useI18n();
  const { settings, shopName, categories } = useShop();
  const { addItem } = useCart();
  const { data: product, loading, error, reload } = useAsync(async () => (await api.get<Product>(`/v1/shop/products/${encodeURIComponent(slug)}`)).data, [slug]);
  const [selected, setSelected] = useState<Record<string, string>>({});
  const [quantity, setQuantity] = useState(1);
  const [tab, setTab] = useState("description");
  const navigate = useNavigate();

  // Reached by a former slug or by its id: show its current address.
  useEffect(() => {
    if (!product?.slug || product.slug === slug) return;
    const to = links.product(product);
    if (to && to !== window.location.pathname) navigate(to + window.location.search, { replace: true });
  }, [product, slug, links, navigate]);

  useEffect(() => {
    if (!product) return;
    const defaults: Record<string, string> = {};
    (product.defaultAttributes || []).forEach((d) => {
      defaults[d.slug || d.name || ""] = d.option || "";
    });
    setSelected(defaults);
    setQuantity(1);
    setTab(product.description || product.fields?.some((f) => f.placement !== "summary" && f.placement !== "additional") ? "description" : "additional");
  }, [product]);

  const shown = !loading && !error && product;
  usePublishProduct(shown ? product.name : "", shown ? window.location.origin + links.product(product) : "");

  useEffect(() => {
    if (product) trackProduct(product, settings.currency);
  }, [product, settings.currency]);

  const variation = useMemo(
    () => (product?.type === "variable" ? matchVariation(product.variations || [], product.attributes || [], selected) : null),
    [product, selected]
  );

  const item = product?.type === "variable" ? variation : product;
  const purchasable = item && item.stockStatus !== "outofstock" && (product?.type !== "variable" || variation) && (item.price as unknown) !== "" && item.price !== null;
  const maxQty = item && item.manageStock && item.backorders === "no" && Number(item.stockQuantity) > 0 ? Number(item.stockQuantity) : undefined;

  const firstImage = product?.images?.[0]?.src;
  const crumbCat = product?.categories?.[0];
  const fullCat = crumbCat ? categories.find((c) => c.id === crumbCat.id) || crumbCat : null;
  const availability = product?.stockStatus === "outofstock" ? "OutOfStock" : product?.stockStatus === "onbackorder" ? "BackOrder" : "InStock";

  useSeo({
    title: product ? `${product.name} – ${shopName}` : shopName,
    description: product ? truncate(product.shortDescription || product.description, 160) : "",
    image: firstImage,
    type: "product",
    server: !!product,
    jsonLd: product
      ? [
          {
            "@context": "https://schema.org",
            "@type": "Product",
            name: product.name,
            description: truncate(product.shortDescription || product.description, 300),
            sku: product.sku || undefined,
            image: (product.images || []).map((i) => i.src),
            url: window.location.origin + links.product(product),
            offers: product.noPrice
              ? undefined
              : product.type === "variable" && Number(product.priceMin) !== Number(product.priceMax)
                ? { "@type": "AggregateOffer", lowPrice: product.priceMin, highPrice: product.priceMax, priceCurrency: settings.currency, availability: `https://schema.org/${availability}` }
                : { "@type": "Offer", price: product.price, priceCurrency: settings.currency, availability: `https://schema.org/${availability}`, url: window.location.origin + links.product(product) },
            ...(Number(product.ratingCount) > 0
              ? { aggregateRating: { "@type": "AggregateRating", ratingValue: product.averageRating, reviewCount: product.ratingCount } }
              : {}),
          },
          {
            "@context": "https://schema.org",
            "@type": "BreadcrumbList",
            itemListElement: [
              { "@type": "ListItem", position: 1, name: t("nav.home"), item: window.location.origin + "/" },
              ...(fullCat ? [{ "@type": "ListItem", position: 2, name: fullCat.name, item: window.location.origin + links.category(fullCat) }] : []),
              { "@type": "ListItem", position: fullCat ? 3 : 2, name: product.name },
            ],
          },
        ]
      : null,
  });

  if (loading) return <Spinner />;
  if (error || !product) {
    if (fallback && error?.response?.status === 404) return fallback;
    return (
      <div className="container">
        {error?.response?.status === 404 ? (
          <Empty title={t("product.notFound")}>
            <Link to={links.shop} className="btn btn-primary">
              <FiShoppingBag aria-hidden="true" /> {t("shop.allProducts")}
            </Link>
          </Empty>
        ) : (
          <ErrorBox error={error} />
        )}
      </div>
    );
  }

  const add = () => {
    if (!purchasable) return;
    // A variation attribute left as "any" carries the option the customer picked.
    const anyAttrs = (variation?.attributes || [])
      .filter((va) => !va.option)
      .map((va) => ({ slug: va.slug || va.name || "", option: selected[va.slug || va.name || ""] || "" }))
      .filter((a) => a.option);
    addItem(product.id, variation?.id || 0, product.soldIndividually ? 1 : quantity, product.soldIndividually, anyAttrs);
    trackAddToCart(product, variation, product.soldIndividually ? 1 : quantity, settings.currency);
    notifyAdded(t("cart.added", { name: product.name }));
  };

  const varAttrs = (product.attributes || []).filter((a) => a.variation);
  const infoAttrs = (product.attributes || []).filter((a) => a.visible !== false);
  const hasDimensions = product.length || product.width || product.height;
  const hasAttributes = infoAttrs.length > 0 || product.weight || hasDimensions;

  // Options available for an attribute given the other selections (WooCommerce greys out impossible combos).
  const optionAvailable = (attr: ProductAttribute, option: string) =>
    (product.variations || []).some((v) =>
      (v.attributes || []).every((va) => {
        const key = va.slug || va.name || "";
        const value = key === attrKey(attr) ? option : selected[key];
        return !va.option || !value || sameOption(va.option, value);
      })
    );

  // swatchAvailable: the same for the swatches, which also know the options
  // typed on the product (their variations carry another key than theirs).
  const swatchAvailable = (attr: ProductAttribute, option: string) =>
    (product.variations || []).some((v) =>
      (v.attributes || []).every((va) => {
        const key = va.slug || va.name || "";
        const target = varAttrs.find((a) => attrKey(a) === key) || varAttrs.find((a) => slugify(a.name) && sameOption(a.name, va.name || key));
        const value = target === attr ? option : target && selected[attrKey(target)];
        return !va.option || !value || sameOption(va.option, value);
      })
    );

  // Extra fields (Settings > Product fields): next to the price, titled
  // blocks under the description, foldable sections (accordion) after them,
  // or foldable sections in the "Additional information" tab.
  const summaryFields = (product.fields || []).filter((f) => f.placement === "summary");
  const detailFields = (product.fields || []).filter((f) => !["summary", "accordion", "additional"].includes(f.placement));
  const accordionFields = (product.fields || []).filter((f) => f.placement === "accordion");
  const additionalFields = (product.fields || []).filter((f) => f.placement === "additional");
  const showAdditional = hasAttributes || additionalFields.length > 0;
  const accordion = (fields: ProductFieldValue[]) => (
    <div className="product-accordion">
      {fields.map((f) => (
        <details key={f.key} className={`product-accordion-item product-field-${f.key}`} open={!!f.open}>
          <summary className="product-accordion-title">{f.label}</summary>
          <div className="product-accordion-body">{fieldValue(f)}</div>
        </details>
      ))}
    </div>
  );
  const fieldValue = (f: ProductFieldValue) =>
    f.type === "html" ? (
      <div className="product-field-value" dangerouslySetInnerHTML={{ __html: f.value }} />
    ) : (
      <p className="product-field-value">{f.value}</p>
    );

  const tabs = [
    ...(product.description || detailFields.length > 0 || accordionFields.length > 0 ? [{ id: "description", label: t("product.description") }] : []),
    ...(showAdditional ? [{ id: "additional", label: t("product.additional") }] : []),
    ...(settings.enableReviews !== false && product.reviewsAllowed !== false ? [{ id: "reviews", label: t("product.reviewsTab", { count: product.ratingCount || 0 }) }] : []),
  ];

  return (
    <div className="container product-page">
      <Breadcrumbs items={[{ label: t("nav.shop"), to: links.shop }, ...(fullCat ? [{ label: fullCat.name, to: links.category(fullCat) }] : []), { label: product.name }]} />
      <div className="product-main">
        <Gallery images={product.images} models={product.models} override={variation?.image} name={product.name} />
        <div className="product-summary">
          <h1>{product.name}</h1>
          {Number(product.ratingCount) > 0 && (
            <button type="button" className="link-btn" onClick={() => setTab("reviews")}>
              <Stars rating={product.averageRating} count={product.ratingCount} />
            </button>
          )}
          <p className="product-price">
            <Price item={variation || product} range={!variation} />
          </p>
          {summaryFields.length > 0 && (
            <p className="product-fields-summary">
              {summaryFields.map((f, i) => (
                <span key={f.key} className={`product-field-value product-field-${f.key}`}>
                  {i > 0 && " "}
                  {f.value}
                </span>
              ))}
            </p>
          )}
          {product.shortDescription && <div className="short-description" dangerouslySetInnerHTML={{ __html: product.shortDescription }} />}

          {product.type === "external" ? (
            <a className="btn btn-primary btn-lg" href={product.externalUrl} target="_blank" rel="noopener noreferrer">
              {product.buttonText || t("product.buy")} <FiExternalLink aria-hidden="true" />
            </a>
          ) : product.type === "grouped" ? (
            <GroupedChildren ids={product.groupedProducts || []} />
          ) : (
            <form
              className="add-to-cart"
              onSubmit={(e) => {
                e.preventDefault();
                add();
              }}
            >
              {product.type === "variable" && (
                <div className="variations">
                  {varAttrs.map((a) =>
                    a.swatches ? (
                      <SwatchPicker
                        key={attrKey(a)}
                        label={a.name}
                        options={a.options || []}
                        swatches={a.swatches}
                        value={selected[attrKey(a)] || ""}
                        onChange={(v) => setSelected({ ...selected, [attrKey(a)]: v })}
                        isAvailable={(o) => swatchAvailable(a, o)}
                      />
                    ) : (
                      <div className="field" key={attrKey(a)}>
                        <label className="field-label" htmlFor={`attr-${attrKey(a)}`}>
                          {a.name}
                        </label>
                        <Select
                          id={`attr-${attrKey(a)}`}
                          className="input"
                          value={selected[attrKey(a)] || ""}
                          onChange={(v) => setSelected({ ...selected, [attrKey(a)]: v })}
                        >
                          <option value="">{t("product.chooseOption")}</option>
                          {(a.options || []).map((o) => (
                            <option key={o} value={o} disabled={!optionAvailable(a, o)}>
                              {o}
                            </option>
                          ))}
                        </Select>
                      </div>
                    )
                  )}
                  {Object.values(selected).some(Boolean) && (
                    <button type="button" className="link-btn small" onClick={() => setSelected({})}>
                      <FiX aria-hidden="true" /> {t("product.clear")}
                    </button>
                  )}
                  {variation ? (
                    <div className="variation-info" aria-live="polite">
                      {variation.description && <div dangerouslySetInnerHTML={{ __html: variation.description }} />}
                      <p className={`stock ${variation.stockStatus}`}>{stockText(variation, t, settings, product)}</p>
                      {variation.sku && <p className="small muted">{t("product.sku")}: {variation.sku}</p>}
                    </div>
                  ) : (
                    varAttrs.every((a) => selected[attrKey(a)]) && (
                      <p className="notice notice-error" role="status">
                        {t("product.noVariation")}
                      </p>
                    )
                  )}
                </div>
              )}
              {product.type !== "variable" && <p className={`stock ${product.stockStatus}`}>{stockText(product, t, settings)}</p>}
              <div className="buy-row">
                {!product.soldIndividually && <QuantityInput id="qty" value={quantity} onChange={setQuantity} max={maxQty} />}
                <button type="submit" className="btn btn-primary btn-lg" disabled={!purchasable}>
                  <FiShoppingBag aria-hidden="true" /> {t("product.addToCart")}
                </button>
              </div>
            </form>
          )}

          <div className="product-meta small muted">
            {product.sku && (
              <p className="product-sku">
                {t("product.sku")}: {product.sku}
              </p>
            )}
            {product.categories?.length > 0 && (
              <p className="product-categories">
                {t("product.categories")}:{" "}
                {product.categories.map((c, i) => (
                  <span key={c.id}>
                    {i > 0 && ", "}
                    <Link to={links.category(c)}>{c.name}</Link>
                  </span>
                ))}
              </p>
            )}
            {product.tags?.length > 0 && (
              <div className="product-tags">
                <span className="sr-only">{t("product.tags")}</span>
                <TagBadges tags={product.tags} linkOf={links.tag} />
              </div>
            )}
          </div>
        </div>
      </div>

      {tabs.length > 0 && (
        <div className="product-tabs">
          <Tabs tabs={tabs} active={tab} onChange={setTab} />
          {/* the description and additional information panels are always
              in the page (hidden when not selected): search engines read
              them without clicking a tab */}
          {tabs.some((x) => x.id === "description") && (
            <div className="tab-panel tab-panel-description" role="tabpanel" hidden={tab !== "description"}>
              {product.description && <div className="description" dangerouslySetInnerHTML={{ __html: product.description }} />}
              {detailFields.length > 0 && (
                <div className="product-fields">
                  {detailFields.map((f) => (
                    <section key={f.key} className={`product-field product-field-${f.key}`}>
                      <h4 className="product-field-title">{f.label}</h4>
                      {fieldValue(f)}
                    </section>
                  ))}
                </div>
              )}
              {accordionFields.length > 0 && accordion(accordionFields)}
            </div>
          )}
          {showAdditional && (
            <div className="tab-panel tab-panel-additional" role="tabpanel" hidden={tab !== "additional"}>
              {hasAttributes && (
                <table className="table attributes-table">
                  <tbody>
                    {product.weight && (
                      <tr>
                        <th scope="row">{t("product.weight")}</th>
                        <td>
                          {product.weight} {settings.weightUnit}
                        </td>
                      </tr>
                    )}
                    {hasDimensions && (
                      <tr>
                        <th scope="row">{t("product.dimensions")}</th>
                        <td>
                          {[product.length, product.width, product.height].filter(Boolean).join(" × ")} {settings.dimensionUnit}
                        </td>
                      </tr>
                    )}
                    {infoAttrs.map((a) => (
                      <tr key={attrKey(a)}>
                        <th scope="row">{a.name}</th>
                        <td>{(a.options || []).join(", ")}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
              {additionalFields.length > 0 && accordion(additionalFields)}
            </div>
          )}
          {tab === "reviews" && (
            <div className="tab-panel tab-panel-reviews" role="tabpanel">
              <Reviews product={product} onPosted={reload} />
            </div>
          )}
        </div>
      )}

      {product.related && product.related.length > 0 && <Related ids={product.related} />}
    </div>
  );
};

export default Product;
