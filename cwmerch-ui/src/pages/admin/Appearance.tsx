import type { Keyed } from "../../lib/util";
import { type DragEvent as ReactDragEvent, type FormEvent, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { Link } from "react-router-dom";
import { FiArrowDown, FiArrowUp, FiChevronDown, FiChevronRight, FiDownloadCloud, FiMaximize2, FiMinimize2, FiMove, FiPlus, FiRotateCcw, FiSave, FiTrash2 } from "react-icons/fi";
import { api, asArray, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { applyAppearance, COLOR_KEYS, cssVarsFor, GOOGLE_FONTS, loadGoogleFonts, SYSTEM_FONTS } from "../../lib/appearance";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import HeroSlider from "../../components/HeroSlider";
import { PageHead } from "../../components/admin";
import CodeEditor from "../../components/code/CodeEditor";
import TagIconPicker from "../../components/TagIconPicker";
import MenuEditor, { type CatOption, type MenuDraft, menuWithKeys, menuWithoutKeys } from "./MenuEditor";
import { ColorField, ErrorBox, Field, SelectField, Spinner, TextArea, TextField, Toggle } from "../../components/ui";
import { MediaButton } from "../../components/MediaPicker";
import type { AdminAppearance, Appearance, Colors, Content, Fonts, HomeItem, HomeSection, ImageImportStatus, ImportResult, Look, MediaImportJob, Slide, Term, Theme } from "../../api/types";

const SECTION_TYPES = ["features", "imageText", "banner", "testimonials", "faq", "text", "categories", "category", "featured", "latest", "onSale", "bestSellers"];
// the sections that choose how many blocks a row holds on a computer
const COLUMN_TYPES = ["features", "featured", "latest", "onSale", "bestSellers", "category"];
const PRODUCT_TYPES = ["featured", "latest", "onSale", "bestSellers", "category", "categories"];
// the sections whose text size can change
const TEXT_TYPES = ["text", "imageText", "features", "testimonials", "faq"];
// what a section starts with when its type is chosen
const SECTION_STARTS: Record<string, Partial<HomeSection>> = {
  features: { items: [{}, {}, {}, {}] as HomeItem[], align: "center" },
  imageText: { layout: "left" },
  banner: { slide: { overlay: 30, align: "center", textColor: "#ffffff" } as Slide, height: "medium" },
  category: { limit: 4 },
  testimonials: { limit: 5 },
  faq: { limit: 0 },
};
const SECTION_ORDERS = ["", "date", "popularity", "rating", "price", "price-desc", "title"];

// categoryOptions: every product category as "Parent › Child (count)", sorted by path.
const categoryOptions = (cats: Term[]) => {
  const byId = new Map(cats.map((c) => [String(c.id), c]));
  const path = (c: Term, seen = new Set<number>()): string => {
    const p = byId.get(String(c.parent));
    return p && !seen.has(p.id) ? `${path(p, seen.add(c.id))} › ${c.name}` : c.name;
  };
  return cats.map((c) => ({ value: String(c.id), name: path(c), label: `${path(c)} (${c.count ?? 0})` })).sort((a, b) => a.label.localeCompare(b.label));
};
// CategoriesPicker: the categories a "categories" section shows, in their
// order (none: the top-level ones), and how many per row on a computer.
const CategoriesPicker = ({ section, catOptions, onChange }: { section: HomeSection; catOptions: CatOption[]; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  const chosen = (section.categories || []).map(String);
  const setChosen = (categories: string[]) => onChange({ categories });
  const nameOf = (id: string) => catOptions.find((o) => o.value === id)?.name || `#${id}`;
  return (
    <div className="stack">
      <div className="row wrap align-end">
        <SelectField
          className="grow"
          label={t("appearance.addCategory")}
          hint={t("appearance.categoriesHint")}
          value=""
          onChange={(id) => id && !chosen.includes(id) && setChosen([...chosen, id])}
          placeholder={t("appearance.chooseCategory")}
          options={catOptions.filter((o) => !chosen.includes(o.value))}
          searchable
        />
        <SelectField
          label={t("appearance.columns")}
          value={section.columns ? String(section.columns) : ""}
          onChange={(columns) => onChange({ columns: Number(columns) || 0 })}
          placeholder={t("appearance.columnsDefault")}
          options={[2, 3, 4, 5, 6].map((n) => ({ value: String(n), label: String(n) }))}
        />
      </div>
      {chosen.length > 0 && chosen.length < (Number(section.columns) || 4) && (
        <p className="notice notice-warning small">{t("appearance.categoriesFew", { n: chosen.length, cols: Number(section.columns) || 4 })}</p>
      )}
      {chosen.length === 0 ? (
        <p className="muted small">{t("appearance.categoriesAuto")}</p>
      ) : (
        <ol className="chosen-categories">
          {chosen.map((id, j) => (
            <li key={id} className="row align-center">
              <span className="grow">{nameOf(id)}</span>
              <span className="row-actions">
                <button type="button" className="icon-btn" onClick={() => setChosen(move(chosen, j, -1))} disabled={j === 0} aria-label={t("common.moveUp")}>
                  <FiArrowUp />
                </button>
                <button type="button" className="icon-btn" onClick={() => setChosen(move(chosen, j, 1))} disabled={j === chosen.length - 1} aria-label={t("common.moveDown")}>
                  <FiArrowDown />
                </button>
                <button type="button" className="icon-btn danger" onClick={() => setChosen(chosen.filter((x) => x !== id))} aria-label={t("common.remove")}>
                  <FiTrash2 />
                </button>
              </span>
            </li>
          ))}
        </ol>
      )}
    </div>
  );
};

// AlignField: left, center or right.
const AlignField = ({ value, onChange, fallback = "left" }: { value?: string; onChange: (align: string) => void; fallback?: string }) => {
  const { t } = useI18n();
  return (
    <SelectField
      label={t("appearance.align")}
      value={value || fallback}
      onChange={onChange}
      options={["left", "center", "right"].map((x) => ({ value: x, label: t(`appearance.aligns.${x}`) }))}
    />
  );
};

// ColumnsField: 2 to 6 blocks per row on a computer ("" = the default).
const ColumnsField = ({ value, onChange, fallback }: { value?: number; onChange: (columns: number) => void; fallback: number }) => {
  const { t } = useI18n();
  return (
    <SelectField
      label={t("appearance.columns")}
      value={value ? String(value) : ""}
      onChange={(v) => onChange(Number(v) || 0)}
      placeholder={t("appearance.columnsAuto", { n: fallback })}
      options={[2, 3, 4, 5, 6].map((n) => ({ value: String(n), label: String(n) }))}
    />
  );
};

// FeaturesEditor: the reassurance blocks (icon, title, short text, link).
const FeaturesEditor = ({ section, onChange }: { section: HomeSection; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  const items = section.items || [];
  const setItems = (next: HomeItem[]) => onChange({ items: next });
  const setItem = (j: number, patch: Partial<HomeItem>) => setItems(items.map((it, k) => (k === j ? { ...it, ...patch } : it)));
  return (
    <div className="stack">
      <div className="row wrap align-end">
        <ColumnsField value={section.columns} onChange={(columns) => onChange({ columns })} fallback={Math.min(items.length, 4) || 4} />
        <AlignField value={section.align} onChange={(align) => onChange({ align })} fallback="center" />
      </div>
      {items.map((it, j) => (
        <fieldset key={j} className="fieldset stack">
          <legend>{t("appearance.blockN", { n: j + 1 })}</legend>
          <div className="row end">
            <button type="button" className="icon-btn" onClick={() => setItems(move(items, j, -1))} disabled={j === 0} aria-label={t("common.moveUp")}>
              <FiArrowUp />
            </button>
            <button type="button" className="icon-btn" onClick={() => setItems(move(items, j, 1))} disabled={j === items.length - 1} aria-label={t("common.moveDown")}>
              <FiArrowDown />
            </button>
            <button type="button" className="icon-btn danger" onClick={() => setItems(items.filter((_, k) => k !== j))} aria-label={t("common.remove")}>
              <FiTrash2 />
            </button>
          </div>
          <TagIconPicker label={t("appearance.blockIcon")} value={it.icon || ""} onChange={(icon) => setItem(j, { icon })} />
          <div className="form-grid">
            <TextField label={t("appearance.blockTitle")} value={it.title} onChange={(title) => setItem(j, { title })} maxLength={200} />
            <TextField label={t("appearance.blockLink")} value={it.link} onChange={(link) => setItem(j, { link })} placeholder="/shop" dir="ltr" />
          </div>
          <TextArea label={t("appearance.blockText")} value={it.text} onChange={(text) => setItem(j, { text })} rows={2} maxLength={1000} />
        </fieldset>
      ))}
      {items.length < 12 && (
        <div>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setItems([...items, {}])}>
            <FiPlus aria-hidden="true" /> {t("appearance.addBlock")}
          </button>
        </div>
      )}
    </div>
  );
};

// ImageTextEditor: a text beside (or under) an image, with a button.
const ImageTextEditor = ({ section, onChange }: { section: HomeSection; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  return (
    <div className="stack">
      <ImageInput label={t("appearance.sectionImage")} value={section.image} onChange={(image) => onChange({ image })} />
      <div className="row wrap align-end">
        <SelectField
          label={t("appearance.layout")}
          value={section.layout || "left"}
          onChange={(layout) => onChange({ layout })}
          options={["left", "right", "top"].map((x) => ({ value: x, label: t(`appearance.layouts.${x}`) }))}
        />
        <AlignField value={section.align} onChange={(align) => onChange({ align })} />
      </div>
      <TextArea label={t("appearance.content")} hint={t("appearance.markdownHint")} value={section.content} onChange={(content) => onChange({ content })} rows={5} />
      <div className="form-grid">
        <TextField label={t("appearance.buttonText")} value={section.buttonText} onChange={(buttonText) => onChange({ buttonText })} />
        <TextField label={t("appearance.buttonLink")} value={section.buttonLink} onChange={(buttonLink) => onChange({ buttonLink })} placeholder="/shop" dir="ltr" />
      </div>
    </div>
  );
};

// BannerEditor: an editorial banner (one slide of the home banner).
const BannerEditor = ({ section, onChange }: { section: HomeSection; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  const sl: Partial<Slide> = section.slide || {};
  const set = (patch: Partial<Slide>) => onChange({ slide: { ...sl, ...patch } as Slide });
  return (
    <div className="stack">
      <ImageInput label={t("appearance.slideImage")} value={sl.image} onChange={(image) => set({ image })} />
      <ImageInput label={t("appearance.slideMobileImage")} value={sl.mobileImage} onChange={(mobileImage) => set({ mobileImage })} />
      <div className="form-grid">
        <TextField label={t("appearance.slideTitle")} value={sl.title} onChange={(title) => set({ title })} />
        <TextField label={t("appearance.slideSubtitle")} value={sl.subtitle} onChange={(subtitle) => set({ subtitle })} />
        <TextField label={t("appearance.buttonText")} value={sl.buttonText} onChange={(buttonText) => set({ buttonText })} />
        <TextField label={t("appearance.buttonLink")} value={sl.buttonLink} onChange={(buttonLink) => set({ buttonLink })} placeholder="/shop" dir="ltr" />
        <AlignField value={sl.align} onChange={(align) => set({ align })} fallback="center" />
        <SelectField label={t("appearance.height")} value={section.height || "medium"} onChange={(height) => onChange({ height })} options={["small", "medium", "large", "full"].map((x) => ({ value: x, label: t(`appearance.heights.${x}`) }))} />
        <Field label={t("appearance.overlay", { n: sl.overlay ?? 0 })}>
          {(id) => <input id={id} type="range" min="0" max="90" step="5" value={sl.overlay ?? 0} onChange={(e) => set({ overlay: Number(e.target.value) })} />}
        </Field>
        <ColorField label={t("appearance.textColor")} value={sl.textColor} placeholder="#ffffff" onChange={(textColor) => set({ textColor })} />
      </div>
    </div>
  );
};

// TestimonialsEditor: how many testimonials the slider shows and the color of
// their stars; the testimonials themselves are managed in Testimonials.
const TestimonialsEditor = ({ section, onChange }: { section: HomeSection; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  return (
    <>
      <p className="muted small">
        {t("appearance.testimonialsHint")}{" "}
        <Link to="/admin/testimonials">{t("appearance.manageTestimonials")}</Link>
      </p>
      <div className="row wrap align-end">
        <TextField label={t("appearance.testimonialsCount")} type="number" min="1" max="48" value={section.limit ?? 5} onChange={(limit) => onChange({ limit: Number(limit) })} />
        <ColorField label={t("appearance.starColor")} value={section.starColor} onChange={(starColor) => onChange({ starColor })}>
          {section.starColor && (
            <button type="button" className="link-btn small" onClick={() => onChange({ starColor: "" })}>
              {t("appearance.noColor")}
            </button>
          )}
        </ColorField>
      </div>
    </>
  );
};

// FaqEditor: the page holding the questions (its FAQ block, edited in
// Pages), an optional intro and how many questions the home shows (0: all;
// fewer adds a link to the page).
const FaqEditor = ({ section, onChange }: { section: HomeSection; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  const { data: pages } = useAsync(
    async () => normalizePaged((await api.get<Paged<Content>>("/v1/admin/content", { params: { type: "page", perPage: 100, status: "publish" } })).data, 1).items,
    [],
    []
  );
  return (
    <>
      <p className="muted small">
        {t("appearance.faqHint")} <Link to="/admin/pages">{t("appearance.manageFaq")}</Link>
      </p>
      <div className="row wrap align-end">
        <SelectField
          label={t("appearance.faqPage")}
          value={section.page ? String(section.page) : ""}
          onChange={(page) => onChange({ page })}
          placeholder={t("appearance.faqPagePick")}
          options={pages.map((p) => ({ value: String(p.id), label: p.title || p.slug }))}
          className="grow"
        />
        <TextField label={t("appearance.faqCount")} hint={t("appearance.faqCountHint")} type="number" min="0" max="100" value={section.limit ?? 0} onChange={(limit) => onChange({ limit: Number(limit) })} />
      </div>
      <TextArea label={t("appearance.faqIntro")} hint={t("appearance.markdownHint")} value={section.content || ""} onChange={(content) => onChange({ content })} rows={2} />
    </>
  );
};

// SectionStyle: what every section can change: its background, text color
// and spacing, the size of its title and of its text (folded: most sections
// keep the shop's look).
const SectionStyle = ({ section, onChange }: { section: HomeSection; onChange: (patch: Partial<HomeSection>) => void }) => {
  const { t } = useI18n();
  const custom = section.background || section.textColor || section.spacing || section.titleSize || section.textSize;
  const titleSize = section.type !== "banner" && !section.hideTitle;
  const textSize = TEXT_TYPES.includes(section.type);
  return (
    <details className="section-style" open={!!custom}>
      <summary>{t("appearance.sectionStyle")}</summary>
      <div className="form-grid-3">
        <ColorField label={t("appearance.sectionBackground")} value={section.background} onChange={(background) => onChange({ background })}>
          {section.background && (
            <button type="button" className="link-btn small" onClick={() => onChange({ background: "" })}>
              {t("appearance.noColor")}
            </button>
          )}
        </ColorField>
        <ColorField label={t("appearance.textColor")} value={section.textColor} onChange={(textColor) => onChange({ textColor })}>
          {section.textColor && (
            <button type="button" className="link-btn small" onClick={() => onChange({ textColor: "" })}>
              {t("appearance.noColor")}
            </button>
          )}
        </ColorField>
        <SelectField
          label={t("appearance.spacing")}
          hint={t("appearance.spacingHint")}
          value={section.spacing || ""}
          onChange={(spacing) => onChange({ spacing })}
          placeholder={t("appearance.spacings.normal")}
          options={["compact", "large"].map((x) => ({ value: x, label: t(`appearance.spacings.${x}`) }))}
        />
        {titleSize && (
          <SelectField
            label={t("appearance.titleSize")}
            value={section.titleSize || ""}
            onChange={(v) => onChange({ titleSize: v })}
            placeholder={t("appearance.sizes.normal")}
            options={["small", "large", "xlarge"].map((x) => ({ value: x, label: t(`appearance.sizes.${x}`) }))}
          />
        )}
        {textSize && (
          <SelectField
            label={t("appearance.textSize")}
            value={section.textSize || ""}
            onChange={(v) => onChange({ textSize: v })}
            placeholder={t("appearance.sizes.normal")}
            options={["small", "large"].map((x) => ({ value: x, label: t(`appearance.sizes.${x}`) }))}
          />
        )}
      </div>
    </details>
  );
};

const SOCIALS = ["facebook", "instagram", "x", "tiktok", "youtube", "whatsapp", "pinterest"];
const FONT_CHOICES = [...GOOGLE_FONTS, ...SYSTEM_FONTS.filter((f) => !["serif", "sans-serif", "monospace"].includes(f))];

// The form: its sections and menu entries carry a key of their own.
type Section = Keyed<HomeSection>;
interface AppearanceForm extends Omit<Appearance, "colors" | "homeSections" | "menu" | "updatedAt"> {
  colors: Partial<Colors>;
  homeSections: Section[];
  menu: MenuDraft[];
}
// What the shop shows without an override of its own (WordPress, Divi...).
type Detected = Partial<Omit<Look, "colors" | "fonts" | "sources">> & { colors: Partial<Colors>; fonts: Partial<Fonts>; sources: Record<string, string> };

const DEFAULTS: Omit<AppearanceForm, "menu"> = {
  name: "",
  tagline: "",
  logo: null,
  favicon: "",
  theme: "",
  colors: {},
  fonts: { heading: "", body: "" },
  radius: 8,
  banner: { enabled: false, autoplay: true, intervalSeconds: 6, height: "medium", slides: [] },
  announcement: { enabled: false, text: "", link: "" },
  homeSections: [],
  social: {},
  contact: { phone: "", email: "", address: "" },
  footerText: "",
  logoBackdropHeader: false,
  logoBackdropFooter: false,
  customCss: "",
};

const EMPTY_DETECTED: Detected = { name: "", tagline: "", colors: {}, fonts: {}, sources: {} };

// effective is what the storefront shows: each override, else the detected
// value (Divi, WooCommerce, WordPress, else cwmerch's default).
const effective = (a: AppearanceForm, d: Detected): AppearanceForm => {
  const colors: Partial<Colors> = {};
  COLOR_KEYS.forEach(([k]) => {
    colors[k] = (a.colors?.[k] || "").trim() || d.colors?.[k] || "";
  });
  return {
    ...a,
    name: a.name || d.name || "",
    tagline: a.tagline || d.tagline || "",
    logo: a.logo?.src ? a.logo : d.logo || null,
    colors,
    fonts: { heading: a.fonts?.heading || d.fonts?.heading || "", body: a.fonts?.body || d.fonts?.body || "" },
  };
};

// SourceBadge says where an inherited value comes from.
const SourceBadge = ({ source }: { source?: string }) => {
  const { t } = useI18n();
  if (!source) return null;
  return <span className={`source-badge source-${source}`}>{t(`appearance.source.${source}`)}</span>;
};

// ColorOverride edits one color override; empty = the detected value (shown
// as the placeholder, with its source).
interface ColorOverrideProps {
  name: string;
  value?: string;
  detected?: string;
  source?: string;
  onChange: (value: string) => void;
}

const ColorOverride = ({ name, value, detected, source, onChange }: ColorOverrideProps) => {
  const { t } = useI18n();
  const own = (value || "").trim();
  return (
    <ColorField label={t(`appearance.colors.${name}`)} value={value} placeholder={detected} onChange={onChange}>
      {own ? (
        <button type="button" className="icon-btn" onClick={() => onChange("")} title={t("appearance.useDetected")} aria-label={t("appearance.useDetected")}>
          <FiRotateCcw />
        </button>
      ) : (
        <SourceBadge source={source} />
      )}
    </ColorField>
  );
};

// The preset made of the detected look (see the API's woo.WordPressThemeID).
const DETECTED_THEME = "wordpress";

// Every home section gets a key of the form's own (_key, never sent): the
// open/closed state and the React keys follow a section that moves. keepKeys
// gives back the keys of the previous list (a save keeps the order).
let sectionSeq = 0;
const newKey = () => `s${++sectionSeq}`;
const withKeys = (list: Section[], previous: Section[] = []): Section[] => (list || []).map((s, i) => ({ ...s, _key: previous[i]?._key || newKey() }));
const withoutKeys = (list: Section[]) => (list || []).map(({ _key, ...s }) => s);

const fromServer = (data: AdminAppearance, previousSections?: Section[]): AppearanceForm => {
  const { detected: _detected, ...rest } = data || {};
  return {
    ...DEFAULTS,
    ...rest,
    homeSections: withKeys(rest.homeSections, previousSections),
    menu: menuWithKeys(rest.menu),
    colors: { ...(rest.colors || {}) },
    fonts: { ...{ heading: "", body: "" }, ...rest.fonts },
    banner: { ...DEFAULTS.banner, ...rest.banner },
    announcement: { ...DEFAULTS.announcement, ...rest.announcement },
    contact: { ...DEFAULTS.contact, ...rest.contact },
  };
};

const NEW_SLIDE = { image: "", mobileImage: "", title: "", subtitle: "", buttonText: "", buttonLink: "/shop", align: "center", overlay: 30, textColor: "#ffffff" };

const move = <T,>(list: T[], i: number, d: number) => {
  const j = i + d;
  if (j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[i], next[j]] = [next[j], next[i]];
  return next;
};

// moveTo puts the item at from just before the one at to (to = length: last).
const moveTo = <T,>(list: T[], from: number, to: number) => {
  if (from === to || from + 1 === to) return list;
  const next = [...list];
  const [item] = next.splice(from, 1);
  next.splice(to > from ? to - 1 : to, 0, item);
  return next;
};

// sectionSummary: what a folded section shows beside its type: its title,
// else the start of its text, its blocks, its banner's title or its category.
const sectionSummary = (s: HomeSection, catOptions: CatOption[]) => {
  const clip = (v: string) => (v.length > 70 ? `${v.slice(0, 70)}…` : v);
  if (s.title?.trim()) return clip(s.title.trim());
  if (s.content?.trim()) return clip(s.content.replace(/[#*_>`[\]]/g, "").replace(/\s+/g, " ").trim());
  if (s.items?.length) return clip(s.items.map((it) => it.title).filter(Boolean).join(" · "));
  if (s.slide?.title) return clip(s.slide.title);
  if (s.type === "category") return catOptions.find((o) => o.value === String(s.category))?.name || "";
  return "";
};

// ImageInput edits an image URL; empty = the detected one (shown faded, as
// the placeholder, with its source) when there is one.
interface ImageInputProps {
  label: string;
  value?: string;
  onChange: (src: string) => void;
  detected?: string;
  source?: string;
  external?: string;
  onReimport?: () => void;
}

const ImageInput = ({ label, value, onChange, detected, source, external, onReimport }: ImageInputProps) => {
  const { t } = useI18n();
  const inherited = !value && detected;
  return (
    <Field label={label}>
      {(id) => (
        <div className="row wrap">
          {value ? (
            <img src={value} alt="" className="thumb-md" />
          ) : inherited ? (
            <img src={detected} alt="" className="thumb-md is-inherited" />
          ) : (
            <span className="img-placeholder thumb-md" />
          )}
          <input id={id} className="input grow" type="url" value={value || ""} onChange={(e) => onChange(e.target.value)} placeholder={detected || "https://..."} />
          {inherited && <SourceBadge source={source} />}
          {external && (
            <>
              <span className="badge badge-on-hold" title={external}>
                {t("appearance.external")}
              </span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={onReimport}>
                <FiDownloadCloud aria-hidden="true" /> {t("appearance.reimport")}
              </button>
            </>
          )}
          <MediaButton label={t("media.chooseImage")} onPick={([m]) => onChange(m.src)} />
        </div>
      )}
    </Field>
  );
};

const Preview = ({ a }: { a: AppearanceForm }) => {
  const { t } = useI18n();
  const { money } = useShop();
  useEffect(() => loadGoogleFonts(a.fonts), [a.fonts]);
  return (
    <div className="storefront appearance-preview" style={cssVarsFor(a)} aria-label={t("appearance.preview")}>
      {a.announcement?.enabled && a.announcement.text && <div className="announcement">{a.announcement.text}</div>}
      <div className="site-header preview-header">
        <div className="header-row">
          <span className={`brand ${a.logoBackdropHeader ? "brand-backdrop" : ""}`}>
            {a.logo?.src ? <img src={a.logo.src} alt="" className="brand-logo" /> : <img src="/cwmerch-logo-small.png" alt={a.name || "cwmerch"} className="brand-logo brand-logo-default" width="1229" height="590" />}
          </span>
          {a.tagline && <span className="tagline">{a.tagline}</span>}
        </div>
      </div>
      <HeroSlider banner={{ ...a.banner, enabled: true, autoplay: false }} preview />
      {(a.banner?.slides || []).length === 0 && <p className="muted small preview-note">{t("appearance.noSlides")}</p>}
      <div className="preview-body">
        <h2 className="preview-heading">{t("home.section.featured")}</h2>
        <div className="product-grid preview-grid">
          {[0, 1].map((i) => (
            <article key={i} className="product-card">
              <div className="product-card-media">
                <div className="img-placeholder" />
                {i === 0 && <span className="sale-flash">{t("product.sale")}</span>}
              </div>
              <div className="product-card-body">
                <h3 className="product-card-title">{t("appearance.sampleProduct")}</h3>
                <span className="price">
                  {i === 0 && <del>{money(39)}</del>} <ins>{money(29)}</ins>
                </span>
              </div>
              <div className="product-card-actions">
                <span className="btn btn-primary btn-sm btn-block">{t("product.addToCart")}</span>
              </div>
            </article>
          ))}
        </div>
      </div>
      <div className="site-footer preview-footer">
        <span className={`brand brand-sm ${a.logoBackdropFooter ? "brand-backdrop" : ""}`}>
          {a.logo?.src ? <img src={a.logo.src} alt="" className="brand-logo" /> : <img src="/cwmerch-logo-small.png" alt={a.name || "cwmerch"} className="brand-logo brand-logo-default" width="1229" height="590" />}
        </span>
        <p>{a.footerText || `© ${a.name || "cwmerch"}`}</p>
      </div>
    </div>
  );
};

// ExternalImagesCard: the images still served by another site (typically the
// former WordPress) and the button copying them all into the database, so that
// site can be switched off.
const ExternalImagesCard = ({ status, onImported }: { status: ImageImportStatus; onImported: (value: ImageImportStatus) => void }) => {
  const { t, errMsg } = useI18n();
  const [job, setJob] = useState<null | MediaImportJob>(status?.job || null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const poll = useCallback(() => {
    clearTimeout(timer.current);
    api
      .get<ImageImportStatus>("/v1/admin/media/db-import")
      .then(({ data }) => {
        setJob(data.job);
        if (data.job?.status === "running") timer.current = setTimeout(poll, 1000);
        else onImported(data);
      })
      .catch(() => {});
  }, [onImported]);
  useEffect(() => {
    if (status?.job?.status === "running") poll();
    return () => clearTimeout(timer.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  if (!status) return null;
  const running = job?.status === "running";
  const pending = (status.appearance?.length || 0) + (status.pending || 0) + (status.content || 0);
  if (!pending && !job) return null;
  const pct = job?.total ? Math.round((job.done / job.total) * 100) : running ? 0 : 100;
  const start = async () => {
    try {
      const { data } = await api.post<MediaImportJob>("/v1/admin/media/db-import", {});
      setJob(data);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  return (
    <section className="card stack">
      <div className="row-between">
        <h2>{t("appearance.externalTitle")}</h2>
        {pending > 0 && (
          <button type="button" className="btn btn-primary btn-sm" onClick={start} disabled={running}>
            <FiDownloadCloud aria-hidden="true" /> {running ? t("appearance.importing") : t("appearance.importAll")}
          </button>
        )}
      </div>
      <p className="muted small">{t("appearance.externalHint")}</p>
      <p>{t("appearance.externalCounts", { appearance: status.appearance?.length || 0, library: status.pending || 0, total: status.total || 0 })}</p>
      {status.content > 0 && (
        <details>
          <summary className="small">{t("appearance.externalContent", { n: status.content })}</summary>
          <ul className="small">
            {(status.contentSamples || []).map((c) => (
              <li key={c.url}>
                <span className="muted">{c.where}</span> · <code>{c.url}</code>
              </li>
            ))}
            {status.content > (status.contentSamples || []).length && <li className="muted">…</li>}
          </ul>
        </details>
      )}
      {job && (
        <div className="stack">
          {running && (
            <div className="progress" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
              <div className="progress-bar" style={{ width: `${pct}%` }} />
            </div>
          )}
          <p className="small">
            {t("appearance.importProgress", { done: job.done || 0, total: job.total || 0, imported: job.imported || 0, failed: job.failed || 0 })}
            {job.status === "done" && <span className="badge badge-completed">{t("appearance.importDone")}</span>}
            {job.status === "failed" && <span className="badge badge-failed">{job.error}</span>}
          </p>
          {job.errors?.length > 0 && (
            <details>
              <summary className="small">{t("appearance.importErrors", { n: job.errors.length })}</summary>
              <ul className="small">
                {job.errors.map((e, i) => (
                  <li key={i}>
                    <code>{e.from}</code> — {e.error}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </div>
      )}
    </section>
  );
};

const Appearance = () => {
  const { t, errMsg } = useI18n();
  const { setAppearance } = useShop();
  const [a, setA] = useState<AppearanceForm | null>(null);
  const [detected, setDetected] = useState<Detected>(EMPTY_DETECTED);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [imports, setImports] = useState<null | ImageImportStatus>(null);
  // the home sections unfolded in the form (by _key; all folded at first)
  const [openSections, setOpenSections] = useState(() => new Set<Section["_key"]>());
  // the section being dragged and where it would land (an insertion index)
  const [drag, setDrag] = useState<{ from: number; to: number | null } | null>(null);
  const { data: themes } = useAsync(async () => asArray((await api.get<Theme[]>("/v1/shop/themes")).data), [], []);
  const { data: productCats } = useAsync(async () => asArray((await api.get<Term[]>("/v1/admin/categories/")).data), [], []);

  useEffect(() => {
    api
      .get<AdminAppearance>("/v1/admin/appearance")
      .then(({ data }) => {
        setDetected({ ...EMPTY_DETECTED, ...data?.detected });
        setA(fromServer(data));
      })
      .catch(setError);
    loadImports();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const loadImports = useCallback(() => {
    api
      .get<ImageImportStatus>("/v1/admin/media/db-import")
      .then(({ data }) => setImports(data))
      .catch(() => {});
  }, []);

  if (!a) return error ? <ErrorBox error={error} /> : <Spinner />;

  const set = (k: keyof AppearanceForm) => (v: any) => setA((x) => x && { ...x, [k]: v });
  const setIn = (k: "banner" | "announcement" | "contact" | "social" | "fonts" | "colors", sub: string) => (v: any) => setA((x) => x && { ...x, [k]: { ...(x[k] || {}), [sub]: v } });
  const slides = a.banner.slides || [];
  const setSlides = (next: Slide[]) => setA((x) => x && { ...x, banner: { ...x.banner, slides: next } });
  const setSlide = (i: number, patch: Partial<Slide>) => setSlides(slides.map((s, j) => (j === i ? { ...s, ...patch } : s)));
  const sections = a.homeSections || [];
  const catOptions = categoryOptions(productCats || []);
  const setSections = (next: Section[]) => set("homeSections")(next);
  const setSection = (i: number, patch: Partial<HomeSection>) => setSections(sections.map((s, j) => (j === i ? { ...s, ...patch } : s)));
  const isOpen = (s: Section) => openSections.has(s._key);
  const toggleSection = (s: Section) =>
    setOpenSections((o) => {
      const next = new Set(o);
      if (next.has(s._key)) next.delete(s._key);
      else next.add(s._key);
      return next;
    });
  const addSection = () => {
    const s = { type: "featured", title: "", limit: 8, content: "", _key: newKey() };
    setSections([...sections, s]);
    setOpenSections((o) => new Set(o).add(s._key));
  };
  // drag and drop: the dragged section goes before the one under the pointer
  // (or after it, on its lower half)
  const dropAt = (e: ReactDragEvent<HTMLDivElement>, i: number) => {
    const r = e.currentTarget.getBoundingClientRect();
    return e.clientY > r.top + r.height / 2 ? i + 1 : i;
  };

  // A preset overrides every color and font; the detected one ("wordpress")
  // clears the overrides so everything is inherited again.
  const pickTheme = (th: Theme) =>
    setA(
      (x) =>
        x &&
        (th.id === DETECTED_THEME ? { ...x, theme: "", colors: {}, fonts: { heading: "", body: "" } } : { ...x, theme: th.id, colors: { ...th.colors }, fonts: { ...th.fonts } })
    );
  const activeTheme = a.theme || DETECTED_THEME;
  const externalOf = (field: string) => (imports?.appearance || []).find((x) => x.field === field)?.url;
  // Re-import one image: only that field changes in the form (unsaved edits
  // elsewhere are kept); the detected logo's copy shows as the detected one.
  const reimport = (field: string) => async () => {
    try {
      const { data } = await api.post<{ results: ImportResult[]; appearance: AdminAppearance }>("/v1/admin/appearance/import-images", { fields: [field] });
      const res = (data.results || []).find((x) => x.field === field);
      if (!res || res.error) {
        toast.error(res?.error || t("appearance.reimportFailed"));
        return;
      }
      if (field === "logo") {
        if (a.logo?.src) set("logo")({ id: 0, src: res.to });
        if (data.appearance?.detected) setDetected({ ...EMPTY_DETECTED, ...data.appearance.detected });
      } else if (field === "favicon") {
        if (a.favicon) set("favicon")(res.to);
        if (data.appearance?.detected) setDetected({ ...EMPTY_DETECTED, ...data.appearance.detected });
      } else if (field === "background") {
        if (a.background?.src) set("background")({ ...a.background, src: res.to });
        if (data.appearance?.detected) setDetected({ ...EMPTY_DETECTED, ...data.appearance.detected });
      } else {
        const m = field.match(/^banner\.slides\.(\d+)\.(image|mobileImage)$/);
        if (m) setSlide(Number(m[1]), { [m[2]]: res.to });
      }
      toast.success(t("appearance.reimported"));
      loadImports();
      const { data: served } = await api.get<Appearance>("/v1/shop/appearance");
      setAppearance(served);
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const afterImportAll = () => {
    loadImports();
    api
      .get<AdminAppearance>("/v1/admin/appearance")
      .then(({ data }) => {
        setDetected({ ...EMPTY_DETECTED, ...data?.detected });
        setA((x) => {
          if (!x) return x;
          const fresh = fromServer(data);
          // keep the form's other edits: only the image fields come from the server
          return { ...x, logo: fresh.logo, favicon: fresh.favicon, background: fresh.background, banner: { ...x.banner, slides: (x.banner.slides || []).map((sl, i) => ({ ...sl, image: fresh.banner.slides?.[i]?.image ?? sl.image, mobileImage: fresh.banner.slides?.[i]?.mobileImage ?? sl.mobileImage })) } };
        });
      })
      .catch(() => {});
  };
  const view = effective(a, detected);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const body = { ...a, homeSections: withoutKeys(a.homeSections), menu: menuWithoutKeys(a.menu), radius: Number(a.radius || 0), banner: { ...a.banner, intervalSeconds: Number(a.banner.intervalSeconds || 6) } };
      // Only the overrides are sent and stored (empty = inherited); the
      // detected values are never written.
      const { data } = await api.put<AdminAppearance>("/v1/admin/appearance", body);
      if (data && typeof data === "object") {
        setA(fromServer(data, a.homeSections));
        if (data.detected) setDetected({ ...EMPTY_DETECTED, ...data.detected });
      }
      const { data: served } = await api.get<Appearance>("/v1/shop/appearance");
      setAppearance(served);
      applyAppearance(served);
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack-lg">
      <PageHead title={t("admin.nav.appearance")} subtitle={t("appearance.intro")} />
      {imports && <ExternalImagesCard status={imports} onImported={afterImportAll} />}
      <form className="appearance-layout" onSubmit={save}>
        <div className="stack-lg">
          <section className="card stack">
            <h2>{t("appearance.identity")}</h2>
            <div className="form-grid">
              <TextField label={t("appearance.name")} value={a.name} onChange={set("name")} placeholder={detected.name} />
              <TextField label={t("appearance.tagline")} value={a.tagline} onChange={set("tagline")} placeholder={detected.tagline} />
            </div>
            <ImageInput
              label={t("appearance.logo")}
              value={a.logo?.src || ""}
              onChange={(src) => set("logo")(src ? { id: a.logo?.id || 0, src } : null)}
              detected={detected.logo?.src}
              source={detected.sources?.logo}
              external={externalOf("logo")}
              onReimport={reimport("logo")}
            />
            <div className="form-grid">
              <Toggle
                checked={!!a.logoBackdropHeader}
                onChange={set("logoBackdropHeader")}
                label={t("appearance.logoBackdropHeader")}
                hint={t("appearance.logoBackdropHint")}
              />
              <Toggle
                checked={!!a.logoBackdropFooter}
                onChange={set("logoBackdropFooter")}
                label={t("appearance.logoBackdropFooter")}
                hint={t("appearance.logoBackdropHint")}
              />
            </div>
            <ImageInput
              label={t("appearance.favicon")}
              value={a.favicon}
              onChange={set("favicon")}
              detected={detected.favicon}
              source={detected.sources?.favicon}
              external={externalOf("favicon")}
              onReimport={reimport("favicon")}
            />
            <ImageInput
              label={t("appearance.backgroundImage")}
              value={a.background?.src || ""}
              onChange={(src) => set("background")(src ? { size: "cover", repeat: "no-repeat", position: "center top", attachment: "scroll", ...(a.background || {}), src } : null)}
              detected={detected.background?.src}
              source={detected.sources?.background}
              external={externalOf("background")}
              onReimport={reimport("background")}
            />
            {(a.background?.src || detected.background?.src) && (
              <div className="form-grid">
                <SelectField
                  label={t("appearance.backgroundSize")}
                  value={a.background?.size || detected.background?.size || "cover"}
                  disabled={!a.background?.src}
                  onChange={(size) => set("background")({ ...a.background, size })}
                  options={["cover", "contain", "auto"].map((x) => ({ value: x, label: t(`appearance.bgSize.${x}`) }))}
                />
                <SelectField
                  label={t("appearance.backgroundRepeat")}
                  value={a.background?.repeat || detected.background?.repeat || "no-repeat"}
                  disabled={!a.background?.src}
                  onChange={(repeat) => set("background")({ ...a.background, repeat })}
                  options={["no-repeat", "repeat", "repeat-x", "repeat-y"].map((x) => ({ value: x, label: t(`appearance.bgRepeat.${x}`) }))}
                />
                <SelectField
                  label={t("appearance.backgroundAttachment")}
                  value={a.background?.attachment || detected.background?.attachment || "scroll"}
                  disabled={!a.background?.src}
                  onChange={(attachment) => set("background")({ ...a.background, attachment })}
                  options={["scroll", "fixed"].map((x) => ({ value: x, label: t(`appearance.bgAttachment.${x}`) }))}
                />
              </div>
            )}
          </section>

          <section className="card stack">
            <h2>{t("appearance.theme")}</h2>
            <p className="muted small">{t("appearance.inheritHint")}</p>
            <div className="theme-grid" role="radiogroup" aria-label={t("appearance.theme")}>
              {themes.map((th) => (
                <label key={th.id} className={`theme-swatch ${activeTheme === th.id ? "is-active" : ""}`}>
                  <input type="radio" name="theme" className="sr-only" checked={activeTheme === th.id} onChange={() => pickTheme(th)} />
                  <span className="swatch-colors" aria-hidden="true">
                    {(["primary", "secondary", "accent", "background", "text"] as const).map((k) => (
                      <span key={k} style={{ background: th.colors?.[k] }} />
                    ))}
                  </span>
                  <span>{th.id === DETECTED_THEME ? t("appearance.detectedTheme", { sources: th.name }) : th.name}</span>
                </label>
              ))}
              {themes.length === 0 && <p className="muted small">{t("appearance.noThemes")}</p>}
            </div>
            <div className="color-grid">
              {COLOR_KEYS.map(([key]) => (
                <ColorOverride
                  key={key}
                  name={key}
                  value={a.colors?.[key]}
                  detected={detected.colors?.[key]}
                  source={detected.sources?.[`colors.${key}`]}
                  onChange={setIn("colors", key)}
                />
              ))}
            </div>
            <div className="form-grid">
              <Field label={t("appearance.headingFont")}>
                {(id) => (
                  <div className="row">
                    <input id={id} className="input" list="font-list" value={a.fonts?.heading || ""} placeholder={detected.fonts?.heading || ""} onChange={(e) => setIn("fonts", "heading")(e.target.value)} />
                    {!a.fonts?.heading && <SourceBadge source={detected.sources?.["fonts.heading"]} />}
                  </div>
                )}
              </Field>
              <Field label={t("appearance.bodyFont")}>
                {(id) => (
                  <div className="row">
                    <input id={id} className="input" list="font-list" value={a.fonts?.body || ""} placeholder={detected.fonts?.body || ""} onChange={(e) => setIn("fonts", "body")(e.target.value)} />
                    {!a.fonts?.body && <SourceBadge source={detected.sources?.["fonts.body"]} />}
                  </div>
                )}
              </Field>
              <datalist id="font-list">
                {FONT_CHOICES.map((f) => (
                  <option key={f} value={f} />
                ))}
              </datalist>
              <TextField label={t("appearance.radius")} type="number" min="0" max="32" value={a.radius} onChange={set("radius")} />
            </div>
          </section>

          <section className="card stack">
            <div className="section-head">
              <h2>{t("appearance.banner")}</h2>
              <Toggle checked={!!a.banner.enabled} onChange={setIn("banner", "enabled")} label={t("appearance.bannerEnabled")} />
            </div>
            <div className="form-grid-3">
              <Toggle checked={!!a.banner.autoplay} onChange={setIn("banner", "autoplay")} label={t("appearance.autoplay")} />
              <TextField label={t("appearance.interval")} type="number" min="2" value={a.banner.intervalSeconds} onChange={setIn("banner", "intervalSeconds")} />
              <SelectField label={t("appearance.height")} value={a.banner.height} onChange={setIn("banner", "height")} options={["small", "medium", "large", "full"].map((x) => ({ value: x, label: t(`appearance.heights.${x}`) }))} />
            </div>
            {slides.map((s, i) => (
              <fieldset key={i} className="fieldset stack">
                <legend>{t("appearance.slideN", { n: i + 1 })}</legend>
                <div className="row end">
                  <button type="button" className="icon-btn" onClick={() => setSlides(move(slides, i, -1))} disabled={i === 0} aria-label={t("common.moveUp")}>
                    <FiArrowUp />
                  </button>
                  <button type="button" className="icon-btn" onClick={() => setSlides(move(slides, i, 1))} disabled={i === slides.length - 1} aria-label={t("common.moveDown")}>
                    <FiArrowDown />
                  </button>
                  <button type="button" className="icon-btn danger" onClick={() => setSlides(slides.filter((_, j) => j !== i))} aria-label={t("common.remove")}>
                    <FiTrash2 />
                  </button>
                </div>
                <ImageInput label={t("appearance.slideImage")} value={s.image} onChange={(image) => setSlide(i, { image })} external={externalOf(`banner.slides.${i}.image`)} onReimport={reimport(`banner.slides.${i}.image`)} />
                <ImageInput
                  label={t("appearance.slideMobileImage")}
                  value={s.mobileImage}
                  onChange={(mobileImage) => setSlide(i, { mobileImage })}
                  external={externalOf(`banner.slides.${i}.mobileImage`)}
                  onReimport={reimport(`banner.slides.${i}.mobileImage`)}
                />
                <div className="form-grid">
                  <TextField label={t("appearance.slideTitle")} value={s.title} onChange={(title) => setSlide(i, { title })} />
                  <TextField label={t("appearance.slideSubtitle")} value={s.subtitle} onChange={(subtitle) => setSlide(i, { subtitle })} />
                  <TextField label={t("appearance.buttonText")} value={s.buttonText} onChange={(buttonText) => setSlide(i, { buttonText })} />
                  <TextField label={t("appearance.buttonLink")} value={s.buttonLink} onChange={(buttonLink) => setSlide(i, { buttonLink })} />
                  <SelectField label={t("appearance.align")} value={s.align || "center"} onChange={(align) => setSlide(i, { align })} options={["left", "center", "right"].map((x) => ({ value: x, label: t(`appearance.aligns.${x}`) }))} />
                  <Field label={t("appearance.overlay", { n: s.overlay ?? 0 })}>
                    {(id) => <input id={id} type="range" min="0" max="90" step="5" value={s.overlay ?? 0} onChange={(e) => setSlide(i, { overlay: Number(e.target.value) })} />}
                  </Field>
                  <label className="color-field">
                    <input type="color" value={s.textColor || "#ffffff"} onChange={(e) => setSlide(i, { textColor: e.target.value })} />
                    <span>{t("appearance.textColor")}</span>
                  </label>
                </div>
              </fieldset>
            ))}
            <div>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => setSlides([...slides, { ...NEW_SLIDE }])}>
                <FiPlus aria-hidden="true" /> {t("appearance.addSlide")}
              </button>
            </div>
          </section>

          <section className="card stack">
            <div className="section-head">
              <h2>{t("appearance.announcement")}</h2>
              <Toggle checked={!!a.announcement.enabled} onChange={setIn("announcement", "enabled")} label={t("appearance.show")} />
            </div>
            <div className="form-grid">
              <TextField label={t("appearance.announcementText")} value={a.announcement.text} onChange={setIn("announcement", "text")} />
              <TextField label={t("appearance.announcementLink")} value={a.announcement.link} onChange={setIn("announcement", "link")} />
            </div>
          </section>

          <MenuEditor menu={a.menu} onChange={set("menu")} catOptions={catOptions} productCats={productCats} />

          <section className="card stack">
            <div className="section-head">
              <h2>{t("appearance.homeSections")}</h2>
              {sections.length > 0 && (
                <span className="row wrap">
                  <button type="button" className="btn btn-secondary btn-sm" onClick={() => setOpenSections(new Set(sections.map((s) => s._key)))}>
                    <FiMaximize2 aria-hidden="true" /> {t("appearance.expandAll")}
                  </button>
                  <button type="button" className="btn btn-secondary btn-sm" onClick={() => setOpenSections(new Set())}>
                    <FiMinimize2 aria-hidden="true" /> {t("appearance.collapseAll")}
                  </button>
                </span>
              )}
            </div>
            <p className="muted small">{t("appearance.homeSectionsHint")}</p>
            <div
              className="section-list"
              onDragOver={(e) => drag && e.preventDefault()}
              onDrop={(e) => {
                e.preventDefault();
                if (drag && drag.to != null) setSections(moveTo(sections, drag.from, drag.to));
                setDrag(null);
              }}
            >
            {sections.map((s, i) => {
              const open = isOpen(s);
              const summary = sectionSummary(s, catOptions);
              const still = !drag || drag.to == null || drag.to === drag.from || drag.to === drag.from + 1;
              const dropClass = still ? "" : drag.to === i ? "drop-before" : drag.to === sections.length && i === sections.length - 1 ? "drop-after" : "";
              return (
              <div
                key={s._key}
                className={`card-inner stack section-card ${open ? "is-open" : ""} ${drag?.from === i ? "is-dragging" : ""} ${dropClass}`}
                onDragOver={(e) => {
                  if (!drag) return;
                  e.preventDefault();
                  const to = dropAt(e, i);
                  if (to !== drag.to) setDrag({ ...drag, to });
                }}
              >
                <div
                  className="section-card-head"
                  draggable
                  onDragStart={(e) => {
                    e.dataTransfer.effectAllowed = "move";
                    e.dataTransfer.setData("text/plain", String(i));
                    setDrag({ from: i, to: null });
                  }}
                  onDragEnd={() => setDrag(null)}
                >
                  <span className="drag-handle" title={t("appearance.dragToMove")} aria-hidden="true">
                    <FiMove />
                  </span>
                  <button type="button" className="section-card-toggle" aria-expanded={open} onClick={() => toggleSection(s)}>
                    {open ? <FiChevronDown aria-hidden="true" /> : <FiChevronRight className="flip-rtl" aria-hidden="true" />}
                    <span className="section-num">{i + 1}</span>
                    <strong>{t(`home.section.${s.type}`)}</strong>
                    {summary && <span className="section-summary">{summary}</span>}
                  </button>
                  <span className="row-actions">
                    <button type="button" className="icon-btn" onClick={() => setSections(move(sections, i, -1))} disabled={i === 0} aria-label={t("common.moveUp")}>
                      <FiArrowUp />
                    </button>
                    <button type="button" className="icon-btn" onClick={() => setSections(move(sections, i, 1))} disabled={i === sections.length - 1} aria-label={t("common.moveDown")}>
                      <FiArrowDown />
                    </button>
                    <button type="button" className="icon-btn danger" onClick={() => setSections(sections.filter((_, j) => j !== i))} aria-label={t("common.remove")}>
                      <FiTrash2 />
                    </button>
                  </span>
                </div>
                {open && (
                <>
                <div className="row wrap align-end">
                  <SelectField
                    label={t("appearance.sectionType")}
                    value={s.type}
                    onChange={(type) => setSection(i, type !== s.type && SECTION_STARTS[type] ? { type, ...SECTION_STARTS[type] } : { type })}
                    options={SECTION_TYPES.map((x) => ({ value: x, label: t(`home.section.${x}`) }))}
                  />
                  <TextField
                    label={t("appearance.sectionTitle")}
                    value={s.title}
                    onChange={(title) => setSection(i, { title })}
                    placeholder={
                      s.type === "category"
                        ? catOptions.find((o) => o.value === String(s.category))?.name || t("appearance.sectionTitleCategory")
                        : s.type === "faq"
                          ? t("appearance.faqTitlePlaceholder")
                          : t(`home.section.${s.type}`)
                    }
                    className="grow"
                  />
                  {PRODUCT_TYPES.includes(s.type) && <Toggle checked={!s.hideTitle} onChange={(show) => setSection(i, { hideTitle: !show })} label={t("appearance.showTitle")} />}
                  {PRODUCT_TYPES.includes(s.type) && !(s.type === "categories" && s.categories?.length) && <TextField label={t("appearance.limit")} type="number" min="1" max="48" value={s.limit ?? 8} onChange={(limit) => setSection(i, { limit: Number(limit) })} />}
                </div>
                {s.type === "text" && (
                  <>
                    <TextArea label={t("appearance.content")} hint={t("appearance.markdownHint")} value={s.content} onChange={(content) => setSection(i, { content })} rows={4} />
                    <div className="row wrap align-end">
                      <AlignField value={s.align} onChange={(align) => setSection(i, { align })} />
                      <SelectField
                        label={t("appearance.textWidth")}
                        value={s.width || ""}
                        onChange={(width) => setSection(i, { width })}
                        placeholder={t("appearance.widths.normal")}
                        options={["narrow", "full"].map((x) => ({ value: x, label: t(`appearance.widths.${x}`) }))}
                      />
                    </div>
                  </>
                )}
                {s.type === "features" && <FeaturesEditor section={s} onChange={(patch) => setSection(i, patch)} />}
                {s.type === "imageText" && <ImageTextEditor section={s} onChange={(patch) => setSection(i, patch)} />}
                {s.type === "banner" && <BannerEditor section={s} onChange={(patch) => setSection(i, patch)} />}
                {s.type === "testimonials" && <TestimonialsEditor section={s} onChange={(patch) => setSection(i, patch)} />}
                {s.type === "faq" && <FaqEditor section={s} onChange={(patch) => setSection(i, patch)} />}
                {COLUMN_TYPES.includes(s.type) && s.type !== "features" && (
                  <div className="row wrap align-end">
                    <ColumnsField value={s.columns} onChange={(columns) => setSection(i, { columns })} fallback={4} />
                  </div>
                )}
                {s.type === "categories" && (
                  <CategoriesPicker section={s} catOptions={catOptions} onChange={(patch) => setSection(i, patch)} />
                )}
                {s.type === "category" && (
                  <div className="row wrap align-end">
                    <SelectField
                      className="grow"
                      label={t("appearance.sectionCategory")}
                      required
                      value={s.category ? String(s.category) : ""}
                      onChange={(category) => setSection(i, { category })}
                      placeholder={t("appearance.chooseCategory")}
                      options={catOptions}
                      searchable
                    />
                    <SelectField
                      label={t("appearance.sectionOrder")}
                      value={s.orderby || ""}
                      onChange={(orderby) => setSection(i, { orderby })}
                      options={SECTION_ORDERS.map((x) => ({ value: x, label: t(`appearance.sectionOrders.${x || "default"}`) }))}
                    />
                    <Toggle checked={!!s.inStock} onChange={(inStock) => setSection(i, { inStock })} label={t("appearance.inStockOnly")} />
                  </div>
                )}
                <SectionStyle section={s} onChange={(patch) => setSection(i, patch)} />
                </>
                )}
              </div>
              );
            })}
            </div>
            <div>
              <button type="button" className="btn btn-secondary btn-sm" onClick={addSection}>
                <FiPlus aria-hidden="true" /> {t("appearance.addSection")}
              </button>
            </div>
          </section>

          <section className="card stack">
            <h2>{t("appearance.footerContact")}</h2>
            <div className="form-grid">
              <TextField label={t("address.phone")} value={a.contact.phone} onChange={setIn("contact", "phone")} />
              <TextField label={t("auth.email")} type="email" value={a.contact.email} onChange={setIn("contact", "email")} />
              <TextField className="span-2" label={t("appearance.address")} value={a.contact.address} onChange={setIn("contact", "address")} />
              {SOCIALS.map((k) => (
                <TextField key={k} label={t(`appearance.social.${k}`)} value={a.social?.[k] || ""} onChange={setIn("social", k)} placeholder={k === "whatsapp" ? "+216 12 345 678" : "https://"} hint={k === "whatsapp" ? t("appearance.whatsappHint") : undefined} />
              ))}
            </div>
            <TextArea label={t("appearance.footerText")} value={a.footerText} onChange={set("footerText")} rows={2} />
          </section>

          <section className="card stack">
            <h2>{t("appearance.customCss")}</h2>
            <CodeEditor language="css" label={t("appearance.customCssLabel")} hint={t("appearance.customCssHint")} value={a.customCss || ""} onChange={set("customCss")} />
          </section>
          {/* always at hand while scrolling, whatever the screen */}
          <div className="sticky-save">
            <button type="submit" className="btn btn-primary" disabled={busy}>
              <FiSave aria-hidden="true" /> {t("common.saveChanges")}
            </button>
          </div>
        </div>
        <aside className="appearance-side">
          <div className="sticky-side stack">
            <h2>{t("appearance.preview")}</h2>
            <Preview a={view} />
          </div>
        </aside>
      </form>
    </div>
  );
};

export default Appearance;
