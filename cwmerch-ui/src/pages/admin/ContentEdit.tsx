import { type FormEvent, useEffect, useState } from "react";
import { Link, useNavigate, useParams, useSearchParams } from "react-router-dom";
import { toast } from "react-toastify";
import { FiArrowLeft, FiExternalLink, FiHelpCircle, FiRotateCcw, FiSave, FiTrash2 } from "react-icons/fi";
import { api, asArray, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, SelectField, Spinner, TextArea, TextField, Toggle } from "../../components/ui";
import ContentEditor from "../../components/ContentEditor";
import FaqEditor, { type FaqItem, withKeys, withoutKeys } from "../../components/FaqEditor";
import { type FaqPage, joinFaq, splitFaq } from "../../lib/faq";
import { RefList } from "../../components/RefPicker";
import TagPicker from "../../components/TagPicker";
import SeoPanel, { type SeoForm, EMPTY_SEO } from "../../components/seo/SeoPanel";
import { MediaButton } from "../../components/MediaPicker";
import type { Content, ContentSettingsResponse, SeoPage, Term } from "../../api/types";

// what is being written: a new page has nothing of what the server computes
type ContentForm = Omit<Content, "reserved" | "empty" | "locked" | "hidden" | "publishedAt" | "updatedAt"> & Partial<Content>;

const EMPTY: Omit<ContentForm, "type"> = { id: 0, title: "", slug: "", status: "draft", excerpt: "", content: "", builder: "", overridden: false, parent: 0, menuOrder: 0, image: null, categories: [], tags: [], shopTags: [], products: [], productCategories: [], path: "" };

type FaqDraft = Omit<FaqPage, "items"> & { items: FaqItem[] };

// ContentEdit edits a WordPress page or blog post: text, layout or HTML, SEO
// data, image, categories, and the products shown under it. Only what was
// changed is sent: the rest stays as WordPress wrote it.
const ContentEdit = () => {
  const { id } = useParams();
  const isNew = id === "new";
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const { t, locale, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const [c, setC] = useState<ContentForm | null>(isNew ? { ...EMPTY, type: params.get("type") === "post" ? "post" : "page" } : null);
  const [touched, setTouched] = useState<Record<string, boolean>>({});
  const [tags, setTags] = useState("");
  const [seo, setSeo] = useState<SeoForm>(EMPTY_SEO);
  const [seoTouched, setSeoTouched] = useState(false);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [resetting, setResetting] = useState(false);
  // the page's FAQ block, edited apart from the text around it (null: none)
  const [faq, setFaq] = useState<FaqDraft | null>(null);
  const [faqGen, setFaqGen] = useState(0);
  const [removingFaq, setRemovingFaq] = useState(false);

  const load = (data: Content) => {
    setC(data);
    const parts = data.type === "page" ? splitFaq(data.content) : null;
    setFaq(parts && { ...parts, items: withKeys(parts.items) });
    setFaqGen((g) => g + 1);
    setTags(data.tags.map((x) => x.name).join(", "));
    setTouched({});
  };
  useEffect(() => {
    if (isNew) return;
    setError(null);
    api
      .get<Content>(`/v1/admin/content/${id}`)
      .then(({ data }) => load(data))
      .catch(setError);
    api
      .get<SeoPage>(`/v1/admin/seo/content/${id}`, { params: { lng: locale } })
      .then(({ data }) => setSeo({ ...EMPTY_SEO, ...data.meta }))
      .catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id]);

  const post = c?.type === "post";
  const { data: cats } = useAsync(async () => (post ? asArray((await api.get<Term[]>("/v1/admin/blog-categories")).data) : []), [post], []);
  const { data: parents } = useAsync(
    async () => (c && !post ? normalizePaged((await api.get<Paged<Content>>("/v1/admin/content", { params: { type: "page", perPage: 100 } })).data, 1).items : []),
    [!!c, post],
    []
  );

  const { data: nav, setData: setNav } = useAsync(async () => (await api.get<ContentSettingsResponse>("/v1/admin/content-settings")).data, []);
  // saved at once, like the switches of the list
  const toggleNav = async (key: "hiddenPages" | "footerPages", on: boolean) => {
    if (!nav || !c) return;
    const others = nav[key].filter((x) => x !== c.id);
    try {
      setNav((await api.put<ContentSettingsResponse>("/v1/admin/content-settings", { [key]: on ? [...others, c.id] : others })).data);
      reloadShop();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  // saved at once too; what is being written stays unsaved
  const togglePublic = async (on: boolean) => {
    if (!c) return;
    try {
      const { data } = await api.put<Content>(`/v1/admin/content/${c.id}`, { public: on });
      setC((x) => x && { ...x, status: data.status, hidden: data.hidden, empty: data.empty });
      reloadShop();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  if (!c) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (k: string) => (v: any) => {
    setC((x) => x && { ...x, [k]: v });
    setTouched((x) => ({ ...x, [k]: true }));
  };
  const back = post ? "/admin/blog" : "/admin/pages";
  // a change of the FAQ or of the text around it rewrites the page's content
  const setFaqPart = (patch: Partial<FaqDraft>) => {
    if (!faq) return;
    const next = { ...faq, ...patch };
    setFaq(next);
    set("content")(joinFaq({ ...next, items: withoutKeys(next.items) }));
  };
  const addFaq = () => {
    const next = { before: c.content || "", items: withKeys([{ question: "", answer: "", open: false }]), after: "" };
    setFaq(next);
    setFaqGen((g) => g + 1);
    set("content")(joinFaq({ ...next, items: withoutKeys(next.items) }));
  };
  const removeFaq = () => {
    set("content")([faq?.before, faq?.after].filter((x) => x && x.trim()).join("\n"));
    setFaq(null);
    setFaqGen((g) => g + 1);
    setRemovingFaq(false);
  };

  const save = async (e: FormEvent) => {
    e?.preventDefault();
    setBusy(true);
    setError(null);
    const body: Record<string, any> = {};
    ["title", "slug", "status", "excerpt", "content", "parent", "menuOrder", "products", "productCategories"].forEach((k) => {
      if (touched[k]) body[k] = c[k as keyof ContentForm];
    });
    if (touched.parent) body.parent = Number(c.parent) || 0;
    if (touched.menuOrder) body.menuOrder = Number(c.menuOrder) || 0;
    if (touched.image) body.imageId = c.image?.id || 0;
    if (touched.shopTags) body.shopTags = (c.shopTags || []).map((x) => x.id);
    if (touched.categories) body.categories = c.categories.map((x) => x.id);
    if (touched.tags) body.tags = tags.split(",").map((x) => x.trim()).filter(Boolean);
    try {
      const { data } = isNew ? await api.post<Content>("/v1/admin/content", { type: c.type, status: c.status, ...body }) : await api.put<Content>(`/v1/admin/content/${c.id}`, body);
      if (seoTouched) {
        await api.put<SeoPage>(`/v1/admin/seo/content/${data.id}`, seo, { params: { lng: locale } });
        setSeoTouched(false);
      }
      toast.success(t("admin.saved"));
      reloadShop();
      if (isNew) navigate(`/admin/content/${data.id}`, { replace: true });
      else load(data);
    } catch (err) {
      setError(errMsg(err));
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  const reset = async () => {
    setResetting(false);
    try {
      load((await api.post<Content>(`/v1/admin/content/${c.id}/reset`)).data);
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const live = c.id && c.status === "publish" && !c.empty && !c.locked && !c.hidden;

  return (
    <form className="stack-lg" onSubmit={save}>
      <PageHead title={isNew ? t(`content.add.${c.type}`) : c.title || `#${c.id}`}>
        <Link to={back} className="btn btn-secondary btn-sm">
          <FiArrowLeft aria-hidden="true" /> {t("common.back")}
        </Link>
        {live && (
          <a href={c.path} target="_blank" rel="noreferrer" className="btn btn-secondary btn-sm">
            <FiExternalLink aria-hidden="true" /> {t("seo.viewPage")}
          </a>
        )}
        <button type="submit" className="btn btn-primary btn-sm" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.save")}
        </button>
      </PageHead>
      <ErrorBox error={error} />
      <div className="admin-columns">
        <div className="stack-lg">
          <section className="card stack">
            <TextField label={t("content.title")} value={c.title} onChange={set("title")} required maxLength={200} />
            <TextField label={t("admin.products.slug")} value={decodeURI(c.slug || "")} onChange={set("slug")} hint={t("content.slugHint")} />
            {c.builder && (
              <div className="notice notice-warning small stack">
                <span>{t(c.overridden ? "content.overridden" : "content.builder", { builder: t(`content.builders.${c.builder}`) })}</span>
                {c.overridden && (
                  <span>
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => setResetting(true)}>
                      <FiRotateCcw aria-hidden="true" /> {t("content.reset")}
                    </button>
                  </span>
                )}
              </div>
            )}
            {faq ? (
              <>
                <ContentEditor key={`before-${faqGen}`} label={t("faq.before")} value={faq.before} onChange={(before) => setFaqPart({ before })} />
                <div className="stack">
                  <div className="row wrap">
                    <h3 className="grow">
                      <FiHelpCircle aria-hidden="true" /> {t("faq.title")}
                    </h3>
                    <button type="button" className="btn btn-secondary btn-sm" onClick={() => setRemovingFaq(true)}>
                      <FiTrash2 aria-hidden="true" /> {t("faq.removeAll")}
                    </button>
                  </div>
                  <p className="muted small">{t("faq.hint")}</p>
                  <FaqEditor items={faq.items} onChange={(items) => setFaqPart({ items })} />
                </div>
                <ContentEditor key={`after-${faqGen}`} label={t("faq.after")} value={faq.after} onChange={(after) => setFaqPart({ after })} />
              </>
            ) : (
              <>
                <ContentEditor key={`content-${faqGen}`} label={t("pages.content")} value={c.content || ""} onChange={set("content")} />
                {!post && (
                  <div>
                    <button type="button" className="btn btn-secondary btn-sm" onClick={addFaq}>
                      <FiHelpCircle aria-hidden="true" /> {t("faq.addToPage")}
                    </button>
                  </div>
                )}
              </>
            )}
            <TextArea label={t("content.excerpt")} hint={t("content.excerptHint")} value={c.excerpt} onChange={set("excerpt")} rows={2} />
          </section>
          <SeoPanel
            kind={c.type}
            id={c.id}
            meta={seo}
            onChange={(m) => {
              setSeo(m);
              setSeoTouched(true);
            }}
            draft={{
              name: c.title,
              slug: c.slug,
              description: c.content || "",
              shortDescription: c.excerpt,
              status: c.status,
              categories: c.categories,
              ...(touched.image ? { images: c.image ? [{ src: c.image.src, alt: c.image.alt || "" }] : [] } : {}),
            }}
            onApplyDraft={(field, value) => {
              if (field === "slug") set("slug")(value);
              else if (field === "text") set("content")(value);
              else if (field === "shortDescription") set("excerpt")(value);
            }}
          />
        </div>
        <aside className="stack-lg">
          <section className="card stack">
            <SelectField
              label={t("content.status")}
              value={c.status}
              onChange={set("status")}
              options={["publish", "draft", "pending", "private", ...(c.status === "future" ? ["future"] : [])].map((s) => ({ value: s, label: s === "future" ? t("content.scheduled") : t(`productStatus.${s}`) }))}
            />
            {c.id > 0 && !c.reserved && (
              <Toggle checked={c.status === "publish" && !c.hidden} onChange={togglePublic} label={t("content.public")} hint={t(c.empty ? "content.emptyHint" : "content.publicHint")} />
            )}
            {!post && c.id > 0 && nav && (
              <>
                <Toggle checked={!nav.hiddenPages.includes(c.id)} onChange={(on) => toggleNav("hiddenPages", !on)} label={t("content.showInMenu")} />
                <Toggle checked={nav.footerPages.includes(c.id)} onChange={(on) => toggleNav("footerPages", on)} label={t("content.showInFooter")} />
              </>
            )}
            <div className="field">
              <span className="field-label">{t("content.image")}</span>
              <div className="row wrap">
                {c.image?.src ? <img src={c.image.src} alt="" className="thumb-md" /> : <span className="img-placeholder thumb-md" />}
                <MediaButton label={t("media.chooseImage")} onPick={([m]) => set("image")({ id: m.id, src: m.src, name: m.name, alt: m.alt })} />
                {c.image && (
                  <button type="button" className="link-btn small" onClick={() => set("image")(null)}>
                    <FiTrash2 aria-hidden="true" /> {t("common.remove")}
                  </button>
                )}
              </div>
            </div>
            {post ? (
              <>
                <fieldset className="fieldset content-cats-list">
                  <legend>{t("content.categories")}</legend>
                  {cats.map((x) => (
                    <label key={x.id} className="check">
                      <input
                        type="checkbox"
                        checked={c.categories.some((y) => y.id === x.id)}
                        onChange={(e) => set("categories")(e.target.checked ? [...c.categories, { id: x.id, name: x.name, slug: x.slug }] : c.categories.filter((y) => y.id !== x.id))}
                      />{" "}
                      {x.name}
                    </label>
                  ))}
                  <Link to="/admin/blog?tab=categories" className="small">
                    {t("content.manageCategories")}
                  </Link>
                </fieldset>
                <TextField
                  label={t("content.tags")}
                  hint={t("content.tagsHint")}
                  value={tags}
                  onChange={(v) => {
                    setTags(v);
                    setTouched((x) => ({ ...x, tags: true }));
                  }}
                />
              </>
            ) : (
              <>
                <SelectField
                  label={t("content.parent")}
                  value={c.parent || 0}
                  onChange={set("parent")}
                  options={[{ value: 0, label: t("admin.terms.none") }, ...parents.filter((p) => p.id !== c.id).map((p) => ({ value: p.id, label: p.title || `#${p.id}` }))]}
                />
                <TextField label={t("content.order")} type="number" value={c.menuOrder} onChange={set("menuOrder")} />
              </>
            )}
          </section>
          <section className="card stack">
            <TagPicker hint={t("tags.hint")} value={c.shopTags || []} onChange={set("shopTags")} />
          </section>
          <section className="card stack">
            <h2>{t("content.shopLinks")}</h2>
            <p className="hint">{t("content.shopLinksHint")}</p>
            <RefList kind="product" label={t("admin.nav.products")} ids={c.products} onChange={set("products")} />
            <RefList kind="category" label={t("admin.nav.categories")} ids={c.productCategories} onChange={set("productCategories")} />
          </section>
        </aside>
      </div>
      <ConfirmModal
        show={removingFaq}
        title={t("faq.removeAll")}
        body={t("faq.removeConfirm")}
        confirmLabel={t("faq.removeAll")}
        onConfirm={removeFaq}
        onCancel={() => setRemovingFaq(false)}
      />
      <ConfirmModal show={resetting} title={t("content.reset")} body={t("content.resetBody")} confirmLabel={t("content.reset")} onConfirm={reset} onCancel={() => setResetting(false)} />
    </form>
  );
};

export default ContentEdit;
