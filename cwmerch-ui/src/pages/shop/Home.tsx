import type { ComponentPropsWithoutRef, CSSProperties, ReactNode } from "react";
import { Link } from "react-router-dom";
import { usePermalinks } from "../../lib/permalinks";
import ReactMarkdown from "react-markdown";
import remarkGfm from "remark-gfm";
import { api, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useSeo } from "../../lib/seo";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import HeroSlider from "../../components/HeroSlider";
import TestimonialsSlider from "../../components/TestimonialsSlider";
import { ProductGrid } from "../../components/ProductCard";
import Img from "../../components/Img";
import { Spinner } from "../../components/ui";
import { tagIcon } from "../../lib/tagIcons";
import { shopUrlTransform } from "../../lib/markdownLinks";
import type { HomeSection, Product, PublicTestimonial, Term } from "../../api/types";

type Section = Partial<HomeSection> & Pick<HomeSection, "type">;

const DEFAULT_SECTIONS: Section[] = [
  { type: "categories", limit: 8 },
  { type: "featured", limit: 8 },
  { type: "latest", limit: 8 },
];

const QUERY: Record<string, Record<string, unknown>> = {
  featured: { featured: true },
  latest: { orderby: "date" },
  onSale: { onSale: true },
  bestSellers: { orderby: "popularity" },
};

const cols = (n: number | string | undefined) => (Number(n) >= 2 && Number(n) <= 6 ? Number(n) : 0);

// SectionTitle: the title above the products or categories; a hidden one
// stays for screen readers (the page keeps its outline).
const SectionTitle = ({ section, children }: { section: Section; children?: ReactNode }) => <h2 className={section.hideTitle ? "sr-only" : "section-title"}>{children}</h2>;

// Shell: the frame of every home section: its own background and text color
// (full width), its spacing, its content in the page's width.
const Shell = ({ section, className = "", children }: { section: Section; className?: string; children?: ReactNode }) => {
  const bg = section.background;
  const style: CSSProperties = {};
  if (bg) style.background = bg;
  if (section.textColor) style.color = section.textColor;
  const spacing = section.spacing ? `spacing-${section.spacing}` : "";
  const sizes = `${section.titleSize ? `title-${section.titleSize}` : ""} ${section.textSize ? `text-${section.textSize}` : ""}`;
  return (
    <section className={`home-section section-${section.type} ${bg ? "has-bg" : ""} ${spacing} ${sizes} ${className}`} style={bg || section.textColor ? style : undefined}>
      <div className="container">{children}</div>
    </section>
  );
};

// SmartLink: a shop path in the app, an address outside it.
const SmartLink = ({ to, className, children, ...rest }: { to: string } & Omit<ComponentPropsWithoutRef<"a">, "href">) =>
  /^(https?:|mailto:|tel:)/i.test(to || "") ? (
    <a href={to} className={className} {...rest}>
      {children}
    </a>
  ) : (
    <Link to={to} className={className} {...rest}>
      {children}
    </Link>
  );

const Markdown = ({ children }: { children?: string }) => (
  <div className="markdown">
    <ReactMarkdown remarkPlugins={[remarkGfm]} urlTransform={shopUrlTransform}>{children || ""}</ReactMarkdown>
  </div>
);

// FeaturesSection: reassurance blocks (icon, title, short text, link).
const FeaturesSection = ({ section }: { section: Section }) => {
  const items = section.items || [];
  if (items.length === 0) return null;
  const n = cols(section.columns) || Math.min(items.length, 4);
  return (
    <Shell section={section} className={`features-section align-${section.align || "center"}`}>
      {section.title && <h2 className="section-title">{section.title}</h2>}
      <div className="features-grid" style={{ "--features-cols": n, "--features-cols-sm": Math.min(2, n) }}>
        {items.map((it, i) => {
          const Icon = tagIcon(it.icon);
          const body = (
            <>
              {Icon && (
                <span className="feature-icon" aria-hidden="true">
                  <Icon />
                </span>
              )}
              {it.title && <strong className="feature-title">{it.title}</strong>}
              {it.text && <span className="feature-text">{it.text}</span>}
            </>
          );
          return it.link ? (
            <SmartLink key={i} to={it.link} className="feature">
              {body}
            </SmartLink>
          ) : (
            <div key={i} className="feature">
              {body}
            </div>
          );
        })}
      </div>
    </Shell>
  );
};

// ImageTextSection: a text beside (or under) an image, with a button.
const ImageTextSection = ({ section }: { section: Section }) => (
  <Shell section={section} className={`image-text-section layout-${section.layout || "left"} align-${section.align || "left"}`}>
    <div className="image-text">
      {section.image && (
        <div className="image-text-media">
          <Img src={section.image} alt={section.title || ""} loading="lazy" />
        </div>
      )}
      <div className="image-text-body">
        {section.title && <h2 className="section-title">{section.title}</h2>}
        <Markdown>{section.content}</Markdown>
        {section.buttonText && section.buttonLink && (
          <div>
            <SmartLink to={section.buttonLink} className="btn btn-primary">
              {section.buttonText}
            </SmartLink>
          </div>
        )}
      </div>
    </div>
  </Shell>
);

// BannerSection: an editorial banner anywhere on the page (one slide).
const BannerSection = ({ section }: { section: Section }) =>
  section.slide && (section.slide.image || section.slide.title) ? (
    <div className={`home-section section-banner banner-section ${section.spacing ? `spacing-${section.spacing}` : ""}`}>
      <HeroSlider banner={{ enabled: true, height: section.height || "medium", slides: [section.slide] }} />
    </div>
  ) : null;

const ProductsSection = ({ section }: { section: Section }) => {
  const links = usePermalinks();
  const { t } = useI18n();
  const limit = Math.min(100, Number(section.limit) || 8);
  const { data, loading } = useAsync(
    async () => normalizePaged((await api.get<Paged<Product>>("/v1/shop/products", { params: { ...QUERY[section.type], perPage: limit, page: 1 } })).data).items,
    [section.type, limit],
    []
  );
  if (!loading && data.length === 0) return null;
  const more = links.shop + (section.type === "onSale" ? "?onSale=1" : section.type === "latest" ? "?orderby=date" : section.type === "bestSellers" ? "?orderby=popularity" : "");
  return (
    <Shell section={section}>
      <div className="section-head">
        <SectionTitle section={section}>{section.title || t(`home.section.${section.type}`)}</SectionTitle>
        <Link to={more} className="link-more">
          {t("home.viewAll")}
        </Link>
      </div>
      {loading ? <Spinner /> : <ProductGrid products={data} columns={section.columns} />}
    </Shell>
  );
};

// CategoryProductsSection: a showcase of one category's products (its
// subcategories included), optionally in stock only, linking to the category.
const CategoryProductsSection = ({ section }: { section: Section }) => {
  const links = usePermalinks();
  const { categories } = useShop();
  const { t } = useI18n();
  const limit = Math.min(48, Number(section.limit) || 4);
  const category = categories.find((c) => String(c.id) === String(section.category));
  const { data, loading } = useAsync(
    async () => {
      if (!section.category) return [];
      const params: Record<string, unknown> = { category: section.category, perPage: limit, page: 1 };
      if (section.inStock) params.stockStatus = "instock";
      if (section.orderby) params.orderby = section.orderby;
      return normalizePaged((await api.get<Paged<Product>>("/v1/shop/products", { params })).data).items;
    },
    [section.category, section.inStock, section.orderby, limit],
    []
  );
  if (!loading && data.length === 0) return null;
  return (
    <Shell section={section}>
      <div className="section-head">
        <SectionTitle section={section}>{section.title || category?.name || t("home.section.category")}</SectionTitle>
        {category && (
          <Link to={links.category(category)} className="link-more">
            {t("home.viewAll")}
          </Link>
        )}
      </div>
      {loading ? <Spinner /> : <ProductGrid products={data} columns={section.columns} />}
    </Shell>
  );
};

export const CategoryGrid = ({ categories, columns }: { categories: Term[]; columns?: number | string }) => {
  const links = usePermalinks();
  const cols = Number(columns) >= 2 && Number(columns) <= 6 ? Number(columns) : 0;
  return (
  <div className={cols ? `category-grid has-cols cols-${cols}` : "category-grid"} style={cols ? { "--category-cols": cols } : undefined}>
    {categories.map((c) => (
      <Link key={c.id} to={links.category(c)} className="category-card">
        <Img src={c.image?.src} alt={c.name} loading="lazy" />
        <span className="category-card-name">
          {c.name}
          {Number(c.count) > 0 && <small> ({c.count})</small>}
        </span>
      </Link>
    ))}
  </div>
  );
};

const CategoriesSection = ({ section }: { section: Section }) => {
  const { categories } = useShop();
  const { t } = useI18n();
  // the chosen categories in their order, else the top-level ones
  const chosen = (section.categories || []).map((id) => categories.find((c) => String(c.id) === String(id))).filter((c) => !!c);
  const top = chosen.length
    ? chosen
    : categories.filter((c) => !Number(c.parent) && c.slug !== "uncategorized").slice(0, Number(section.limit) || 8);
  if (top.length === 0) return null;
  return (
    <Shell section={section}>
      <div className="section-head">
        <SectionTitle section={section}>{section.title || t("home.section.categories")}</SectionTitle>
      </div>
      <CategoryGrid categories={top} columns={section.columns} />
    </Shell>
  );
};

// TestimonialsSection: a slider of the displayed testimonials (managed in
// the back office's Testimonials), the first Limit of them, in their order.
const TestimonialsSection = ({ section }: { section: Section }) => {
  const limit = Math.min(48, Number(section.limit) || 5);
  const { data, loading } = useAsync(
    async () => normalizePaged((await api.get<Paged<PublicTestimonial>>("/v1/shop/testimonials", { params: { page: 1, perPage: limit } })).data).items,
    [limit],
    []
  );
  if (!loading && data.length === 0) return null;
  return (
    <Shell section={section} className="testimonials-section">
      {section.title && <h2 className="section-title">{section.title}</h2>}
      {loading ? <Spinner /> : <TestimonialsSlider testimonials={data} starColor={section.starColor} />}
    </Shell>
  );
};

// FaqSection: the questions of a page's FAQ block (edited in Pages), as
// foldable answers — the same classes as on the page (cwmerch-faq…), so one
// custom CSS styles both; "see all" opens the page when the section shows
// only the first ones.
const FaqSection = ({ section }: { section: Section }) => {
  const { t } = useI18n();
  const faq = section.faq;
  if (!faq || faq.items.length === 0) return null;
  return (
    <Shell section={section} className="faq-section">
      {(section.title || faq.title) && <h2 className="section-title">{section.title || faq.title}</h2>}
      {section.content && <Markdown>{section.content}</Markdown>}
      <div className="cwmerch-faq">
        {faq.items.map((it, i) => (
          <details key={i} className="cwmerch-faq-item" open={!!it.open}>
            <summary className="cwmerch-faq-question">{it.question}</summary>
            <div className="cwmerch-faq-answer" dangerouslySetInnerHTML={{ __html: it.answer }} />
          </details>
        ))}
      </div>
      {faq.total > faq.items.length && faq.path && (
        <p className="faq-more">
          <Link to={faq.path} className="link-more">
            {t("home.faqAll", { count: faq.total })}
          </Link>
        </p>
      )}
    </Shell>
  );
};

const TextSection = ({ section }: { section: Section }) => (
  <Shell section={section} className={`text-section align-${section.align || "left"} width-${section.width || "normal"}`}>
    {section.title && <h2 className="section-title">{section.title}</h2>}
    <Markdown>{section.content}</Markdown>
  </Shell>
);

const Home = () => {
  const { appearance, shopName, settings } = useShop();
  const origin = typeof window !== "undefined" ? window.location.origin : "";
  useSeo({
    title: appearance?.tagline ? `${shopName} – ${appearance.tagline}` : shopName,
    description: appearance?.tagline || settings.description,
    image: appearance?.banner?.slides?.[0]?.image || appearance?.logo?.src,
    server: true,
    jsonLd: [
      { "@context": "https://schema.org", "@type": "WebSite", name: shopName, url: origin, potentialAction: { "@type": "SearchAction", target: `${origin}/shop?search={search_term_string}`, "query-input": "required name=search_term_string" } },
      { "@context": "https://schema.org", "@type": "Organization", name: shopName, url: origin, ...(appearance?.logo?.src ? { logo: appearance.logo.src } : {}) },
    ],
  });
  const sections = appearance?.homeSections?.length ? appearance.homeSections : DEFAULT_SECTIONS;
  return (
    <div className="home">
      <h1 className="sr-only">{settings.homeHeading || shopName}</h1>
      <HeroSlider banner={appearance?.banner} />
      {sections.map((s, i) => {
        if (s.type === "categories") return <CategoriesSection key={i} section={s} />;
        if (s.type === "category") return <CategoryProductsSection key={i} section={s} />;
        if (s.type === "text") return <TextSection key={i} section={s} />;
        if (s.type === "features") return <FeaturesSection key={i} section={s} />;
        if (s.type === "imageText") return <ImageTextSection key={i} section={s} />;
        if (s.type === "banner") return <BannerSection key={i} section={s} />;
        if (s.type === "testimonials") return <TestimonialsSection key={i} section={s} />;
        if (s.type === "faq") return <FaqSection key={i} section={s} />;
        if (QUERY[s.type]) return <ProductsSection key={i} section={s} />;
        return null;
      })}
    </div>
  );
};

export default Home;
