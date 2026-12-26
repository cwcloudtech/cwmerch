import { useEffect, useState } from "react";
import { usePermalinks } from "../../lib/permalinks";
import { Link, useNavigate, useParams } from "react-router-dom";
import { toast } from "react-toastify";
import { FiArrowLeft, FiArrowRight, FiCopy, FiExternalLink, FiPlus, FiSave, FiTrash2, FiX } from "react-icons/fi";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { dateInput, dateToApi, type Draft, idsToText, slugify, textToIds } from "../../lib/util";
import TagPicker from "../../components/TagPicker";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, uploadMedia, UploadButton } from "../../components/admin";
import { ConfirmModal, ErrorBox, SelectField, Spinner, Tabs, TextArea, TextField, Toggle } from "../../components/ui";
import ProductAttributes from "./ProductAttributes";
import RichTextEditor from "../../components/RichTextEditor";
import SeoPanel, { type SeoForm, EMPTY_SEO, ScoreBadges } from "../../components/seo/SeoPanel";
import ProductVariations from "./ProductVariations";
import ProductModels from "./ProductModels";
import { Select } from "../../components/Select";
import { MediaButton } from "../../components/MediaPicker";
import { RefList } from "../../components/RefPicker";
import type { Image, Product, ProductField, Result, SeoPage, TaxClass, Term, TermRef } from "../../api/types";

// The product being edited: numbers may still be text, and a new one has
// nothing of what the server computes.
type Computed = "permalink" | "path" | "price" | "onSale" | "priceMin" | "priceMax" | "shippingClassId" | "averageRating" | "ratingCount" | "totalSales" | "variationIds" | "createdAt" | "updatedAt";
type ProductForm = Omit<Draft<Product>, Computed | "id"> & { id: number } & Partial<Pick<Product, Computed>>;

const NEW_PRODUCT: ProductForm = {
  id: 0,
  name: "",
  slug: "",
  type: "simple",
  status: "draft",
  featured: false,
  catalogVisibility: "visible",
  description: "",
  shortDescription: "",
  sku: "",
  regularPrice: "",
  salePrice: "",
  dateOnSaleFrom: null,
  dateOnSaleTo: null,
  taxStatus: "taxable",
  taxClass: "",
  manageStock: false,
  stockQuantity: null,
  stockStatus: "instock",
  backorders: "no",
  lowStockAmount: null,
  soldIndividually: false,
  weight: "",
  length: "",
  width: "",
  height: "",
  shippingClass: "",
  virtual: false,
  downloadable: false,
  downloads: [],
  downloadLimit: -1,
  downloadExpiry: -1,
  externalUrl: "",
  buttonText: "",
  purchaseNote: "",
  menuOrder: 0,
  reviewsAllowed: true,
  categories: [],
  tags: [],
  images: [],
  attributes: [],
  defaultAttributes: [],
  upsellIds: [],
  crossSellIds: [],
  groupedProducts: [],
  relatedCategoryId: 0,
  relatedIds: [],
  relatedMode: "first",
};

// IdsField edits a list of product ids as comma-separated text.
const IdsField = ({ label, hint, value, onChange }: { label: string; hint: string; value: number[]; onChange: (ids: number[]) => void }) => {
  const [text, setText] = useState(idsToText(value));
  useEffect(() => setText(idsToText(value)), [value]);
  return <TextField label={label} hint={hint} value={text} onChange={setText} onBlur={() => onChange(textToIds(text))} />;
};

// nameWords / preciseCategory mirror the API: the product's category whose
// name shares the most words with its name and tags, then the smallest.
const nameWords = (text: string) =>
  new Set(
    slugify(text || "")
      .split("-")
      .filter((w) => w.length >= 3)
      .map((w) => (w.length > 3 && /[sx]$/.test(w) ? w.slice(0, -1) : w))
  );

const preciseCategory = (product: ProductForm, categories: Term[]) => {
  const words = nameWords([product.name, ...(product.tags || []).map((x) => x.name)].join(" "));
  const score = (c: TermRef) => [...nameWords(c.name)].filter((w) => words.has(w)).length;
  return (product.categories || [])
    .map((c) => categories.find((x) => Number(x.id) === Number(c.id)))
    .filter((c) => !!c)
    .filter((c) => Number(c.count || 0) > 1)
    .sort((a, b) => score(b) - score(a) || Number(a.count) - Number(b.count) || Number(a.id) - Number(b.id))[0];
};

// RelatedProducts sets where the product page's "Similar products" come from.
const RelatedProducts = ({ product, categories, onChange }: { product: ProductForm; categories: Term[]; onChange: (patch: Partial<Product>) => void }) => {
  const { t } = useI18n();
  const auto = preciseCategory(product, categories);
  const sorted = [...categories].sort((a, b) => a.name.localeCompare(b.name));
  const chosen = Number(product.relatedCategoryId || 0);
  const options = [
    { value: "0", label: auto ? t("admin.products.relatedAutoNamed", { name: auto.name }) : t("admin.products.relatedAuto") },
    ...sorted.map((c) => ({ value: String(c.id), label: `${c.name} (${c.count || 0})` })),
  ];
  if (chosen && !categories.some((c) => Number(c.id) === chosen)) options.push({ value: String(chosen), label: `#${chosen}` });
  return (
    <fieldset className="fieldset stack">
      <legend>{t("admin.products.related")}</legend>
      <p className="hint">{t("admin.products.relatedHint")}</p>
      <SelectField
        label={t("admin.products.relatedCategory")}
        hint={t("admin.products.relatedCategoryHint")}
        value={String(chosen)}
        onChange={(v) => onChange({ relatedCategoryId: Number(v) })}
        options={options}
      />
      <RefList
        kind="product"
        label={t("admin.products.relatedIds")}
        hint={t("admin.products.relatedIdsHint")}
        ids={(product.relatedIds || []).filter((id) => id !== product.id)}
        onChange={(ids) => onChange({ relatedIds: ids })}
      />
      {(product.relatedIds || []).length > 0 && (
        <SelectField
          label={t("admin.products.relatedMode")}
          value={product.relatedMode || "first"}
          onChange={(v) => onChange({ relatedMode: v })}
          options={[
            { value: "first", label: t("admin.products.relatedModes.first") },
            { value: "replace", label: t("admin.products.relatedModes.replace") },
          ]}
        />
      )}
    </fieldset>
  );
};

const CategoryChecklist = ({ categories, value, onChange }: { categories: Term[]; value: TermRef[]; onChange: (categories: TermRef[]) => void }) => {
  const ids = value.map((c) => Number(c.id));
  const render = (parent: number, depth: number) =>
    categories
      .filter((c) => Number(c.parent || 0) === parent)
      .map((c) => (
        <li key={c.id} style={{ paddingInlineStart: depth * 16 }}>
          <label className="check-row">
            <input
              type="checkbox"
              checked={ids.includes(Number(c.id))}
              onChange={(e) => onChange(e.target.checked ? [...value, { id: c.id, name: c.name, slug: c.slug }] : value.filter((x) => Number(x.id) !== Number(c.id)))}
            />
            {c.name}
          </label>
          <ul className="plain-list">{render(Number(c.id), depth + 1)}</ul>
        </li>
      ));
  return <ul className="plain-list category-checklist">{render(0, 0)}</ul>;
};

const ProductEditor = () => {
  const links = usePermalinks();
  const { id } = useParams();
  const isNew = !id || id === "new";
  const navigate = useNavigate();
  const { t, errMsg } = useI18n();
  const [p, setP] = useState(isNew ? NEW_PRODUCT : null);
  const [tab, setTab] = useState("general");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  const [deleting, setDeleting] = useState<null | string>(null);
  const [seo, setSeo] = useState<SeoForm>(EMPTY_SEO);
  const [seoAnalysis, setSeoAnalysis] = useState<null | Result>(null);
  // Extra fields (Settings > Product fields): definitions, values, edited keys.
  const [fieldDefs, setFieldDefs] = useState<ProductField[]>([]);
  const [fieldValues, setFieldValues] = useState<Record<string, any>>({});
  const [fieldsDirty, setFieldsDirty] = useState<Record<string, boolean>>({});

  const { data: categories } = useAsync(async () => asArray((await api.get<Term[]>("/v1/admin/categories", { params: { perPage: 100 } })).data), [], []);
  const { data: shippingClasses } = useAsync(async () => asArray((await api.get<Term[]>("/v1/admin/shipping/classes")).data), [], []);
  const { data: taxClasses } = useAsync(async () => asArray((await api.get<TaxClass[]>("/v1/admin/tax-classes")).data), [], []);

  useEffect(() => {
    if (isNew) {
      setSeo(EMPTY_SEO);
      return undefined;
    }
    let cancelled = false;
    api
      .get<SeoPage>(`/v1/admin/seo/products/${id}`)
      .then(({ data }) => !cancelled && setSeo({ ...EMPTY_SEO, ...data.meta }))
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [id, isNew]);

  useEffect(() => {
    let cancelled = false;
    setFieldsDirty({});
    (isNew ? api.get<{ fields: ProductField[]; values?: Record<string, any> }>("/v1/admin/product-fields/") : api.get<{ fields: ProductField[]; values: Record<string, any> }>(`/v1/admin/products/${id}/fields`))
      .then(({ data }) => {
        if (cancelled) return;
        setFieldDefs(data.fields || []);
        setFieldValues(data.values || {});
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [id, isNew]);

  useEffect(() => {
    if (isNew) {
      setP(NEW_PRODUCT);
      return;
    }
    let cancelled = false;
    api
      .get<Product>(`/v1/admin/products/${id}`)
      .then(({ data }) => {
        if (cancelled) return;
        setP({ ...NEW_PRODUCT, ...data });
      })
      .catch((e) => !cancelled && setError(e));
    return () => {
      cancelled = true;
    };
  }, [id, isNew]);

  if (!p) return error ? <ErrorBox error={error} /> : <Spinner />;

  const set = (k: string) => (v: any) => setP((x) => x && { ...x, [k]: v });

  const buildPayload = (overrides = {}) => {
    const { variations: _v, related: _r, ...rest } = p;
    return {
      ...rest,
      slug: p.slug || slugify(p.name),
      regularPrice: p.regularPrice === "" ? null : p.regularPrice,
      salePrice: p.salePrice === "" ? null : p.salePrice,
      stockQuantity: p.manageStock ? Number(p.stockQuantity || 0) : null,
      lowStockAmount: p.lowStockAmount === "" ? null : p.lowStockAmount,
      menuOrder: Number(p.menuOrder || 0),
      downloadLimit: Number(p.downloadLimit ?? -1),
      downloadExpiry: Number(p.downloadExpiry ?? -1),
      categories: p.categories.map((c) => ({ id: c.id })),
      tags: (p.tags || []).map((x) => ({ id: x.id, name: x.name, slug: x.slug })),
      images: p.images.map((img, i) => ({ id: img.id, src: img.src, name: img.name, alt: img.alt, position: i })),
      ...overrides,
    };
  };

  const save = async (overrides?: Partial<Product>) => {
    setBusy(true);
    setError(null);
    try {
      const body = buildPayload(overrides);
      const { data } = isNew ? await api.post<Product>("/v1/admin/products", body) : await api.put<Product>(`/v1/admin/products/${p.id}`, body);
      if (data?.id) {
        const saved = await api.put<SeoPage>(`/v1/admin/seo/products/${data.id}`, seo);
        setSeo({ ...EMPTY_SEO, ...saved.data.meta });
        const edited = Object.fromEntries(Object.keys(fieldsDirty).map((k) => [k, fieldValues[k] ?? ""]));
        if (Object.keys(edited).length > 0) {
          const res = await api.put<{ values: Record<string, any> }>(`/v1/admin/products/${data.id}/fields`, { values: edited });
          setFieldValues(res.data.values || {});
          setFieldsDirty({});
        }
      }
      toast.success(t("admin.products.saved"));
      if (data?.id) {
        setP({ ...NEW_PRODUCT, ...data });
        if (isNew) navigate(`/admin/products/${data.id}`, { replace: true });
      }
    } catch (err) {
      setError(errMsg(err));
      window.scrollTo({ top: 0, behavior: "smooth" });
    } finally {
      setBusy(false);
    }
  };

  // addImages adds images chosen in the media library (or just uploaded) to the gallery, once each.
  const addImages = (items: Image[]) =>
    setP((x) => x && {
      ...x,
      images: [...x.images, ...items.filter((m) => !x.images.some((i) => i.id === m.id)).map((m) => ({ id: m.id, src: m.src, name: m.name, alt: m.alt }))],
    });

  const moveImage = (i: number, d: number) =>
    setP((x) => {
      if (!x) return x;
      const j = i + d;
      if (j < 0 || j >= x.images.length) return x;
      const images = [...x.images];
      [images[i], images[j]] = [images[j], images[i]];
      return { ...x, images };
    });

  const duplicate = async () => {
    try {
      const { data } = await api.post<Product>(`/v1/admin/products/${p.id}/duplicate`, {});
      toast.success(t("admin.products.duplicated"));
      if (data?.id) navigate(`/admin/products/${data.id}`);
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const remove = async () => {
    const force = deleting === "force";
    setDeleting(null);
    try {
      await api.delete(`/v1/admin/products/${p.id}`, { params: force ? { force: true } : {} });
      toast.success(force ? t("admin.deleted") : t("admin.trashed"));
      navigate("/admin/products");
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const isVariable = p.type === "variable";
  const tabs = [
    { id: "general", label: t("admin.products.tabGeneral") },
    ...(p.type !== "grouped" && p.type !== "external" ? [{ id: "inventory", label: t("admin.products.tabInventory") }] : [{ id: "inventory", label: t("admin.products.tabInventory") }]),
    ...(!p.virtual && p.type !== "grouped" && p.type !== "external" ? [{ id: "shipping", label: t("admin.products.tabShipping") }] : []),
    { id: "linked", label: t("admin.products.tabLinked") },
    { id: "attributes", label: t("admin.products.tabAttributes") },
    ...(isVariable ? [{ id: "variations", label: t("admin.products.tabVariations") }] : []),
    { id: "advanced", label: t("admin.products.tabAdvanced") },
  ];

  const downloads = p.downloads || [];
  const setDownload = (i: number, patch: { name: string } | { file: string }) => set("downloads")(downloads.map((d, j) => (j === i ? { ...d, ...patch } : d)));

  return (
    <div className="stack-lg">
      <PageHead title={isNew ? t("admin.nav.addProduct") : t("admin.products.edit")}>
        {!isNew && p.status === "publish" && (
          <a href={links.product(p)} target="_blank" rel="noopener noreferrer" className="btn btn-secondary btn-sm">
            <FiExternalLink aria-hidden="true" /> {t("admin.products.view")}
          </a>
        )}
        <Link to="/admin/products" className="btn btn-secondary btn-sm">
          <FiArrowLeft aria-hidden="true" /> {t("common.back")}
        </Link>
      </PageHead>
      <ErrorBox error={error} />
      <form
        className="admin-columns"
        onSubmit={(e) => {
          e.preventDefault();
          save();
        }}
      >
        <div className="stack-lg">
          <section className="card stack">
            <TextField label={t("admin.products.name")} value={p.name} onChange={set("name")} required className="field-lg" />
            <TextField label={t("admin.products.slug")} value={p.slug} onChange={(v) => set("slug")(slugify(v))} placeholder={slugify(p.name)} />
            <RichTextEditor label={t("admin.products.description")} value={p.description} onChange={set("description")} minHeight={260} />
          </section>

          <section className="card stack">
            <div className="section-head">
              <h2>{t("admin.products.data")}</h2>
              <div className="row wrap">
                <label className="sr-only" htmlFor="ptype">
                  {t("admin.products.type")}
                </label>
                <Select id="ptype" className="input input-sm" value={p.type} onChange={(v) => set("type")(v)}>
                  {["simple", "variable", "grouped", "external"].map((x) => (
                    <option key={x} value={x}>
                      {t(`productType.${x}`)}
                    </option>
                  ))}
                </Select>
                {(p.type === "simple" || p.type === "variable") && (
                  <>
                    <Toggle checked={!!p.virtual} onChange={set("virtual")} label={t("admin.products.virtual")} />
                    <Toggle checked={!!p.downloadable} onChange={set("downloadable")} label={t("admin.products.downloadable")} />
                  </>
                )}
              </div>
            </div>
            <Tabs tabs={tabs} active={tab} onChange={setTab} className="tabs-scroll" />
            <div className="tab-panel" role="tabpanel">
              {tab === "general" && (
                <div className="stack">
                  {p.type === "external" && (
                    <div className="form-grid">
                      <TextField label={t("admin.products.externalUrl")} type="url" value={p.externalUrl} onChange={set("externalUrl")} />
                      <TextField label={t("admin.products.buttonText")} value={p.buttonText} onChange={set("buttonText")} placeholder={t("product.buy")} />
                    </div>
                  )}
                  {p.type !== "variable" && p.type !== "grouped" && (
                    <div className="form-grid">
                      <TextField label={t("admin.products.regularPrice")} type="number" step="0.01" min="0" value={p.regularPrice ?? ""} onChange={set("regularPrice")} />
                      <TextField label={t("admin.products.salePrice")} type="number" step="0.01" min="0" value={p.salePrice ?? ""} onChange={set("salePrice")} />
                      <TextField label={t("admin.products.saleFrom")} type="date" value={dateInput(p.dateOnSaleFrom)} onChange={(d) => set("dateOnSaleFrom")(dateToApi(d))} />
                      <TextField label={t("admin.products.saleTo")} type="date" value={dateInput(p.dateOnSaleTo)} onChange={(d) => set("dateOnSaleTo")(dateToApi(d))} />
                    </div>
                  )}
                  {isVariable && <p className="muted small">{t("admin.products.variablePriceHint")}</p>}
                  <div className="form-grid">
                    <SelectField label={t("admin.products.taxStatus")} value={p.taxStatus} onChange={set("taxStatus")} options={["taxable", "shipping", "none"].map((x) => ({ value: x, label: t(`taxStatus.${x}`) }))} />
                    <SelectField label={t("admin.products.taxClass")} value={p.taxClass} onChange={set("taxClass")} options={[{ value: "", label: t("tax.standard") }, ...taxClasses.map((c) => ({ value: c.slug, label: c.name }))]} />
                  </div>
                  {p.downloadable && (
                    <fieldset className="fieldset stack">
                      <legend>{t("admin.products.downloadableFiles")}</legend>
                      {downloads.map((d, i) => (
                        <div key={d.id || i} className="row wrap">
                          <TextField label={t("admin.products.fileName")} value={d.name} onChange={(name) => setDownload(i, { name })} />
                          <TextField label={t("admin.products.fileUrl")} value={d.file} onChange={(file) => setDownload(i, { file })} className="grow" />
                          <button type="button" className="icon-btn danger" onClick={() => set("downloads")(downloads.filter((_, j) => j !== i))} aria-label={t("common.remove")}>
                            <FiTrash2 />
                          </button>
                        </div>
                      ))}
                      <div className="row wrap">
                        <button type="button" className="btn btn-secondary btn-sm" onClick={() => set("downloads")([...downloads, { id: "", name: "", file: "" }])}>
                          <FiPlus aria-hidden="true" /> {t("admin.products.addFile")}
                        </button>
                        <UploadButton
                          label={t("admin.products.uploadFile")}
                          accept="*/*"
                          onFiles={async ([f]) => {
                            try {
                              const m = await uploadMedia(api, f);
                              set("downloads")([...downloads, { id: "", name: m.name || f.name, file: m.src }]);
                            } catch (err) {
                              toast.error(errMsg(err));
                            }
                          }}
                        />
                      </div>
                      <div className="form-grid">
                        <TextField label={t("admin.products.downloadLimit")} hint={t("admin.products.unlimitedHint")} type="number" value={p.downloadLimit ?? -1} onChange={set("downloadLimit")} />
                        <TextField label={t("admin.products.downloadExpiry")} hint={t("admin.products.unlimitedHint")} type="number" value={p.downloadExpiry ?? -1} onChange={set("downloadExpiry")} />
                      </div>
                    </fieldset>
                  )}
                </div>
              )}
              {tab === "inventory" && (
                <div className="stack">
                  <TextField label={t("product.sku")} value={p.sku} onChange={set("sku")} />
                  {p.type !== "grouped" && p.type !== "external" && <Toggle checked={!!p.manageStock} onChange={set("manageStock")} label={t("admin.products.manageStock")} />}
                  {p.manageStock ? (
                    <div className="form-grid">
                      <TextField label={t("admin.products.stockQuantity")} type="number" step="1" value={p.stockQuantity ?? 0} onChange={set("stockQuantity")} />
                      <SelectField label={t("admin.products.backorders")} value={p.backorders} onChange={set("backorders")} options={["no", "notify", "yes"].map((x) => ({ value: x, label: t(`backorders.${x}`) }))} />
                      <TextField label={t("admin.products.lowStock")} type="number" value={p.lowStockAmount ?? ""} onChange={set("lowStockAmount")} />
                    </div>
                  ) : (
                    <SelectField label={t("admin.products.stockStatus")} value={p.stockStatus} onChange={set("stockStatus")} options={["instock", "outofstock", "onbackorder"].map((x) => ({ value: x, label: t(`stock.${x}`) }))} />
                  )}
                  <Toggle checked={!!p.soldIndividually} onChange={set("soldIndividually")} label={t("admin.products.soldIndividually")} />
                </div>
              )}
              {tab === "shipping" && (
                <div className="form-grid">
                  <TextField label={t("admin.products.weight")} value={p.weight} onChange={set("weight")} />
                  <TextField label={t("admin.products.length")} value={p.length} onChange={set("length")} />
                  <TextField label={t("admin.products.width")} value={p.width} onChange={set("width")} />
                  <TextField label={t("admin.products.height")} value={p.height} onChange={set("height")} />
                  <SelectField
                    label={t("admin.products.shippingClass")}
                    value={p.shippingClass}
                    onChange={set("shippingClass")}
                    options={[{ value: "", label: t("admin.products.noShippingClass") }, ...shippingClasses.map((c) => ({ value: c.slug, label: c.name }))]}
                  />
                </div>
              )}
              {tab === "linked" && (
                <div className="stack">
                  {p.type === "grouped" && (
                    <IdsField label={t("admin.products.groupedProducts")} hint={t("admin.products.idsHint")} value={p.groupedProducts} onChange={set("groupedProducts")} />
                  )}
                  <RelatedProducts product={p} categories={categories} onChange={(patch) => setP((x) => x && { ...x, ...patch })} />
                  <RefList kind="product" label={t("admin.products.upsells")} hint={t("admin.products.upsellsHint")} ids={p.upsellIds || []} onChange={set("upsellIds")} />
                  <RefList kind="product" label={t("admin.products.crossSells")} hint={t("admin.products.crossSellsHint")} ids={p.crossSellIds || []} onChange={set("crossSellIds")} />
                </div>
              )}
              {tab === "attributes" && <ProductAttributes attributes={p.attributes} onChange={set("attributes")} isVariable={isVariable} />}
              {tab === "variations" && (
                <div className="stack">
                  {(p.attributes || []).some((a) => a.variation) && (
                    <fieldset className="fieldset">
                      <legend>{t("admin.variations.defaultForm")}</legend>
                      <div className="row wrap">
                        {(p.attributes || [])
                          .filter((a) => a.variation)
                          .map((a) => (
                            <SelectField
                              key={a.slug || a.name}
                              label={a.name}
                              value={(p.defaultAttributes || []).find((d) => (d.slug || d.name) === (a.slug || a.name))?.option || ""}
                              placeholder={t("admin.variations.noDefault")}
                              options={(a.options || []).map((o) => ({ value: o, label: o }))}
                              onChange={(option) =>
                                set("defaultAttributes")([
                                  ...(p.defaultAttributes || []).filter((d) => (d.slug || d.name) !== (a.slug || a.name)),
                                  ...(option ? [{ slug: a.slug, name: a.name, option }] : []),
                                ])
                              }
                            />
                          ))}
                      </div>
                    </fieldset>
                  )}
                  <p className="muted small">{t("admin.variations.saveAttributesFirst")}</p>
                  <ProductVariations product={p} shippingClasses={shippingClasses} taxClasses={taxClasses} />
                </div>
              )}
              {tab === "advanced" && (
                <div className="stack">
                  <TextArea label={t("admin.products.purchaseNote")} value={p.purchaseNote} onChange={set("purchaseNote")} rows={3} />
                  <TextField label={t("admin.products.menuOrder")} type="number" value={p.menuOrder} onChange={set("menuOrder")} />
                  <Toggle checked={p.reviewsAllowed !== false} onChange={set("reviewsAllowed")} label={t("admin.products.reviewsAllowed")} />
                </div>
              )}
            </div>
          </section>

          <section className="card">
            <RichTextEditor label={t("admin.products.shortDescription")} value={p.shortDescription} onChange={set("shortDescription")} minHeight={120} />
          </section>

          {fieldDefs.length > 0 && (
            <ProductFieldsCard
              defs={fieldDefs}
              values={fieldValues}
              onChange={(k, v) => {
                setFieldValues((x) => ({ ...x, [k]: v }));
                setFieldsDirty((x) => ({ ...x, [k]: true }));
              }}
            />
          )}

          <SeoPanel
            kind="product"
            id={isNew ? 0 : p.id}
            meta={seo}
            onChange={(m) => {
              setSeo(m);
            }}
            draft={{
              name: p.name,
              slug: p.slug || slugify(p.name),
              description: p.description,
              shortDescription: p.shortDescription,
              sku: p.sku,
              status: p.status,
              categories: p.categories.map((c) => ({ id: c.id, slug: c.slug, name: c.name || categories.find((x) => x.id === c.id)?.name || "" })),
              images: p.images.map((img) => ({ src: img.src, alt: img.alt || "" })),
            }}
            onApplyDraft={(field, value) => {
              if (field === "slug") set("slug")(slugify(value));
              else if (field === "text") set("description")(value);
              else if (field === "shortDescription") set("shortDescription")(value);
            }}
            categories={p.categories.map((c) => ({ id: c.id, slug: c.slug, name: c.name || categories.find((x) => x.id === c.id)?.name || String(c.id) }))}
            onAnalysis={setSeoAnalysis}
          />
        </div>

        <aside className="stack-lg">
          <section className="card stack">
            <h2>{t("admin.products.publish")}</h2>
            <SelectField label={t("admin.products.status")} value={p.status} onChange={set("status")} options={["publish", "draft", "pending", "private"].map((x) => ({ value: x, label: t(`productStatus.${x}`) }))} />
            <SelectField
              label={t("admin.products.visibility")}
              value={p.catalogVisibility}
              onChange={set("catalogVisibility")}
              options={["visible", "catalog", "search", "hidden"].map((x) => ({ value: x, label: t(`visibility.${x}`) }))}
            />
            <Toggle checked={!!p.featured} onChange={set("featured")} label={t("admin.products.featured")} />
            {seoAnalysis && <ScoreBadges analysis={seoAnalysis} />}
            <div className="row wrap">
              <button type="submit" className="btn btn-primary" disabled={busy}>
                <FiSave aria-hidden="true" /> {isNew ? t("admin.products.create") : t("common.update")}
              </button>
              {!isNew && (
                <button type="button" className="btn btn-secondary btn-sm" onClick={duplicate}>
                  <FiCopy aria-hidden="true" /> {t("admin.products.duplicate")}
                </button>
              )}
            </div>
            {!isNew && (
              <div className="row wrap">
                {p.status !== "trash" ? (
                  <button type="button" className="link-btn danger" onClick={() => setDeleting("trash")}>
                    <FiTrash2 aria-hidden="true" /> {t("admin.trash")}
                  </button>
                ) : null}
                <button type="button" className="link-btn danger" onClick={() => setDeleting("force")}>
                  <FiTrash2 aria-hidden="true" /> {t("admin.deletePermanently")}
                </button>
              </div>
            )}
          </section>

          <section className="card stack">
            <h2>{t("admin.products.images")}</h2>
            <p className="muted small">{t("admin.products.imagesHint")}</p>
            <ul className="image-list">
              {p.images.map((img, i) => (
                <li key={`${img.id}-${i}`} className={i === 0 ? "is-featured" : ""}>
                  <img src={img.src} alt={img.alt || ""} />
                  {i === 0 && <span className="badge">{t("admin.products.featuredImage")}</span>}
                  <div className="image-actions">
                    <button type="button" className="icon-btn" onClick={() => moveImage(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                      <FiArrowLeft className="flip-rtl" />
                    </button>
                    <button type="button" className="icon-btn" onClick={() => moveImage(i, 1)} disabled={i === p.images.length - 1} aria-label={t("common.moveDown")}>
                      <FiArrowRight className="flip-rtl" />
                    </button>
                    <button type="button" className="icon-btn danger" onClick={() => set("images")(p.images.filter((_, j) => j !== i))} aria-label={t("common.remove")}>
                      <FiX />
                    </button>
                  </div>
                  <label className="sr-only" htmlFor={`alt-${i}`}>
                    {t("admin.products.altText")}
                  </label>
                  <input
                    id={`alt-${i}`}
                    className="input input-sm"
                    placeholder={t("admin.products.altText")}
                    value={img.alt || ""}
                    onChange={(e) => set("images")(p.images.map((x, j) => (j === i ? { ...x, alt: e.target.value } : x)))}
                  />
                </li>
              ))}
            </ul>
            <MediaButton label={t("admin.products.addImages")} multiple onPick={addImages} />
          </section>

          {!isNew && p.id && <ProductModels productId={p.id} />}

          <section className="card stack">
            <h2>{t("product.categories")}</h2>
            <CategoryChecklist categories={categories} value={p.categories} onChange={set("categories")} />
            <Link to="/admin/categories" className="small">
              {t("admin.products.manageCategories")}
            </Link>
          </section>

          <section className="card stack">
            <h2>{t("product.tags")}</h2>
            <TagPicker label={t("admin.products.tagsLabel")} hint={t("tags.hint")} value={p.tags || []} onChange={set("tags")} />
          </section>
        </aside>
      </form>
      <ConfirmModal
        show={!!deleting}
        title={deleting === "force" ? t("admin.deletePermanently") : t("admin.trash")}
        body={t(deleting === "force" ? "admin.products.deleteBody" : "admin.products.trashBody", { name: p.name })}
        onConfirm={remove}
        onCancel={() => setDeleting(null)}
        confirmLabel={deleting === "force" ? t("admin.deletePermanently") : t("admin.trash")}
      />
    </div>
  );
};

export default ProductEditor;

// The product's extra fields (Settings > Product fields), saved with it.
const ProductFieldsCard = ({ defs, values, onChange }: { defs: ProductField[]; values: Record<string, any>; onChange: (key: string, value: any) => void }) => {
  const { t } = useI18n();
  return (
    <section className="card stack product-fields-card">
      <div className="section-head">
        <h2>{t("productFields.title")}</h2>
        <Link to="/admin/settings/productFields" className="small">
          {t("productFields.manage")}
        </Link>
      </div>
      {defs.map((f) => {
        const label = f.visible ? f.label : `${f.label} (${t("productFields.hidden")})`;
        const value = values[f.key] ?? "";
        const change = (v: any) => onChange(f.key, v);
        if (f.type === "html") return <RichTextEditor key={f.key} label={label} value={value} onChange={change} minHeight={120} />;
        if (f.type === "textarea") return <TextArea key={f.key} label={label} value={value} onChange={change} rows={3} />;
        if (f.type === "choice" && f.choices?.length)
          return (
            <SelectField
              key={f.key}
              label={label}
              value={value}
              onChange={change}
              options={[{ value: "", label: "—" }, ...(f.choices.includes(value) || !value ? [] : [{ value, label: value }]), ...f.choices.map((c) => ({ value: c, label: c }))]}
            />
          );
        return <TextField key={f.key} label={label} value={value} onChange={change} type={f.type === "number" ? "number" : "text"} step="any" />;
      })}
    </section>
  );
};
