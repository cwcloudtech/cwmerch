import type { IconType } from "react-icons";
import { type FormEvent, type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { usePermalinks } from "../lib/permalinks";
import { Link, NavLink, Outlet, useLocation, useNavigate } from "react-router-dom";
import { FiChevronLeft, FiChevronRight, FiLock, FiMail, FiMapPin, FiPhone, FiSearch, FiSettings, FiShoppingBag, FiSliders, FiUser } from "react-icons/fi";
import { FaFacebook, FaInstagram, FaXTwitter, FaTiktok, FaYoutube, FaWhatsapp, FaPinterest } from "react-icons/fa6";
import { useShop } from "../context/ShopContext";
import { useCart } from "../context/CartContext";
import { useAuth } from "../context/AuthContext";
import { useI18n } from "../i18n/I18nContext";
import ContentMenu from "./ContentMenu";
import MainMenu, { useMainMenu } from "./MainMenu";
import NewsletterForm from "../components/NewsletterForm";
import LanguageSwitcher from "./LanguageSwitcher";
import ShopClosed from "../pages/shop/ShopClosed";
import Preprod from "../pages/shop/Preprod";
import { useVersion } from "../lib/manifest";
import { api } from "../api/client";
import { useAsync } from "../lib/useAsync";
import Announcements from "../components/AnnouncementBanner";
import SeoPageAudit from "../components/seo/SeoPageAudit";
import VisitorChat from "../components/VisitorChat";
import WhatsAppButton from "../components/WhatsAppButton";
import CookieBanner, { COOKIES_EVENT } from "../components/CookieBanner";
import Analytics from "../components/Analytics";
import ShopLogo from "../components/ShopLogo";
import PreprodBadge from "../components/PreprodBadge";
import type { PublicAnnouncement } from "../api/types";

// Public storefront routes replaced by the "closed" page when the shop is off
// (home, catalogue, product, category, tag, cart, checkout — not order-received/payment).
export const isClosedRoute = (pathname: string) => /^\/(?:shop|cart|checkout)?\/?$/.test(pathname) || /^\/product(?:-category|-tag)?\//.test(pathname);

interface ChatConfig {
  enabled: boolean;
  title?: string;
  welcome?: string;
}

const SOCIAL: [key: string, icon: IconType, label: string][] = [
  ["facebook", FaFacebook, "Facebook"],
  ["instagram", FaInstagram, "Instagram"],
  ["x", FaXTwitter, "X"],
  ["tiktok", FaTiktok, "TikTok"],
  ["youtube", FaYoutube, "YouTube"],
  ["whatsapp", FaWhatsapp, "WhatsApp"],
  ["pinterest", FaPinterest, "Pinterest"],
];

const socialHref = (key: string, value: string) => {
  if (!value) return "";
  if (/^https?:\/\//i.test(value)) return value;
  if (key === "whatsapp") return `https://wa.me/${value.replace(/[^\d]/g, "")}`;
  return value;
};

export const SocialLinks = ({ social }: { social: Record<string, string> | undefined }) => {
  const links = SOCIAL.filter(([key]) => social?.[key]);
  if (links.length === 0) return null;
  return (
    <ul className="social-links">
      {links.map(([key, Icon, label]) => (
        <li key={key}>
          <a href={socialHref(key, social?.[key] || "")} target="_blank" rel="noopener noreferrer" aria-label={label} title={label}>
            <Icon aria-hidden="true" />
          </a>
        </li>
      ))}
    </ul>
  );
};

// Brand shows the shop's own logo, else the cwmerch logo (mascot + wordmark).
// backdrop: the logo on a lighter, translucent badge (Appearance switches,
// for a dark logo on a dark header / footer).
export const Brand = ({ name, small, backdrop, className = "" }: { name: string; small?: boolean; backdrop: undefined | boolean; className?: string }) => (
  <Link to="/" className={`brand ${small ? "brand-sm" : ""} ${backdrop ? "brand-backdrop" : ""} ${className}`} aria-label={name || undefined}>
    <ShopLogo alt={name} />
    <PreprodBadge />
  </Link>
);

// NavScroller keeps the menu on one line: it slides horizontally instead of
// wrapping, on its own (every few seconds, back to the start at the end;
// paused while hovered, focused or touched, off with reduced motion) or with
// the arrows / touch / trackpad, and brings the current page's link into view.
const AUTO_SLIDE_MS = 3500;
// While a sub-menu is open (`paused`) the automatic slide stops; the arrows,
// a swipe or a trackpad slide close it (`onUserSlide`).
const NavScroller = ({ children, label, paused = false, onUserSlide }: { children?: ReactNode; label: string; paused?: boolean; onUserSlide: () => void }) => {
  const { t } = useI18n();
  const ref = useRef<HTMLDivElement>(null);
  const location = useLocation();
  const [edges, setEdges] = useState({ prev: false, next: false });
  const pausedUntil = useRef(0);
  const hovered = useRef(false);
  const held = useRef(paused);
  held.current = paused;
  const userSlide = useRef(onUserSlide);
  userSlide.current = onUserSlide;
  const pausedAt = useRef(0);
  if (paused && !pausedAt.current) pausedAt.current = Date.now();
  if (!paused) pausedAt.current = 0;

  const update = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    // RTL scrollLeft runs from 0 to negative values.
    const pos = Math.abs(el.scrollLeft);
    setEdges({ prev: pos > 2, next: pos + el.clientWidth < el.scrollWidth - 2 });
  }, []);

  useEffect(() => {
    const el = ref.current;
    if (!el) return undefined;
    update();
    // the row moving under an open sub-menu closes it (not right after the
    // opening, which may bring its entry into view)
    const onScroll = () => {
      update();
      if (held.current && Date.now() - pausedAt.current > 300) userSlide.current?.();
    };
    el.addEventListener("scroll", onScroll, { passive: true });
    const ro = typeof ResizeObserver !== "undefined" ? new ResizeObserver(update) : null;
    ro?.observe(el);
    window.addEventListener("resize", update);
    return () => {
      el.removeEventListener("scroll", onScroll);
      ro?.disconnect();
      window.removeEventListener("resize", update);
    };
  }, [update, children]);

  useEffect(() => {
    const el = ref.current;
    const active = el?.querySelector(".active");
    if (!el || !active) return;
    const box = el.getBoundingClientRect();
    const a = active.getBoundingClientRect();
    if (a.left < box.left || a.right > box.right) {
      el.scrollBy({ left: a.left - box.left - (box.width - a.width) / 2, behavior: "smooth" });
    }
  }, [location.pathname]);

  const slide = useCallback((towardEnd: boolean) => {
    const el = ref.current;
    if (!el) return;
    const rtl = getComputedStyle(el).direction === "rtl";
    const step = el.clientWidth * 0.6;
    el.scrollBy({ left: (towardEnd !== rtl ? 1 : -1) * step, behavior: "smooth" });
  }, []);

  // A manual slide pauses the automatic one for a while.
  const pause = (ms = 8000) => {
    pausedUntil.current = Date.now() + ms;
  };

  useEffect(() => {
    if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return undefined;
    const id = window.setInterval(() => {
      const el = ref.current;
      if (!el || held.current || hovered.current || document.hidden || Date.now() < pausedUntil.current) return;
      if (el.contains(document.activeElement)) return;
      const pos = Math.abs(el.scrollLeft);
      if (el.scrollWidth - el.clientWidth < 4) return; // everything fits
      if (pos + el.clientWidth >= el.scrollWidth - 2) el.scrollTo({ left: 0, behavior: "smooth" });
      else slide(true);
    }, AUTO_SLIDE_MS);
    return () => window.clearInterval(id);
  }, [slide]);

  return (
    <nav
      className={`site-nav ${edges.prev ? "has-prev" : ""} ${edges.next ? "has-next" : ""}`}
      aria-label={label}
      onMouseEnter={() => (hovered.current = true)}
      onMouseLeave={() => (hovered.current = false)}
      onTouchStart={() => pause()}
      onWheel={() => pause()}
    >
      <div className="container nav-wrap">
        <button type="button" className="nav-arrow nav-arrow-prev" onClick={() => (pause(), userSlide.current?.(), slide(false))} aria-label={t("nav.scrollPrev")} tabIndex={-1} hidden={!edges.prev}>
          <FiChevronLeft aria-hidden="true" />
        </button>
        <div className="nav-row" ref={ref}>
          {children}
        </div>
        <button type="button" className="nav-arrow nav-arrow-next" onClick={() => (pause(), userSlide.current?.(), slide(true))} aria-label={t("nav.scrollNext")} tabIndex={-1} hidden={!edges.next}>
          <FiChevronRight aria-hidden="true" />
        </button>
      </div>
    </nav>
  );
};

const ShopLayout = () => {
  const { settings, appearance, shopName, categories, shopClosed } = useShop();
  const { count } = useCart();
  const mainMenu = useMainMenu();
  const [menuOpen, setMenuOpen] = useState<number | null>(null);
  const { user, isAdmin } = useAuth();
  const { t } = useI18n();
  const navigate = useNavigate();
  const links = usePermalinks();
  const location = useLocation();
  const [search, setSearch] = useState("");
  const version = useVersion(settings.version);
  const { data: announcements } = useAsync(
    () => api.get<PublicAnnouncement[]>("/v1/shop/announcements").then(({ data }) => (Array.isArray(data) ? data : [])).catch(() => []),
    [],
    []
  );

  const { data: chatConfig } = useAsync<Partial<ChatConfig>>(
    () => api.get<ChatConfig>("/v1/shop/chat").then(({ data }): Partial<ChatConfig> => data || {}).catch(() => ({})),
    [],
    {}
  );

  const closedHere = shopClosed && isClosedRoute(location.pathname);
  const topCategories = categories.filter((c) => !Number(c.parent) && c.slug !== "uncategorized");
  const announcement = appearance?.announcement;
  const contact = appearance?.contact || {};
  const tagline = appearance?.tagline || settings.description;

  const onSearch = (e: FormEvent) => {
    e.preventDefault();
    navigate(`${links.shop}?search=${encodeURIComponent(search.trim())}`);
  };

  // preprod mode: the storefront for the shop's administrators only (the
  // sign-in screen signed out, a 403 for any other account); the API refuses
  // its data the same way
  if (settings.preprod && !isAdmin) {
    return (
      <main id="main" className="site-main site-preprod">
        <Preprod />
      </main>
    );
  }

  return (
    <div className="storefront shop-shell">
      <a href="#main" className="skip-link">
        {t("common.skipToContent")}
      </a>
      {announcement?.enabled && announcement.text && (
        <div className="announcement">
          {announcement.link ? (
            /^https?:\/\//i.test(announcement.link) ? (
              <a href={announcement.link}>{announcement.text}</a>
            ) : (
              <Link to={announcement.link}>{announcement.text}</Link>
            )
          ) : (
            <span>{announcement.text}</span>
          )}
        </div>
      )}
      <header className="site-header">
        <div className="container header-row">
          <div className="brand-block">
            <Brand name={shopName} backdrop={appearance?.logoBackdropHeader} />
            {tagline && <span className="tagline hide-mobile">{tagline}</span>}
          </div>
          {shopClosed ? (
            <span className="spacer" />
          ) : (
          <form className="header-search" role="search" onSubmit={onSearch}>
            <label htmlFor="site-search" className="sr-only">
              {t("shop.searchProducts")}
            </label>
            <input
              id="site-search"
              type="search"
              className="input"
              placeholder={t("shop.searchProducts")}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
            />
            <button type="submit" className="icon-btn" aria-label={t("common.search")}>
              <FiSearch />
            </button>
          </form>
          )}
          <div className="header-actions">
            <LanguageSwitcher />
            <ContentMenu />
            {isAdmin && (
              <Link to="/admin" className="icon-btn has-tooltip" aria-label={t("nav.admin")} data-tooltip={t("nav.admin")}>
                <FiSettings />
              </Link>
            )}
            <Link to="/my-account" className="icon-btn has-tooltip" aria-label={user ? t("nav.myAccount") : t("nav.signIn")} data-tooltip={user ? t("nav.myAccount") : t("nav.signIn")}>
              <FiUser />
            </Link>
            {!shopClosed && (
              <Link to="/cart" className="icon-btn cart-link has-tooltip" aria-label={t("nav.cartCount", { count })} data-tooltip={t("nav.cart")}>
                <FiShoppingBag />
                {count > 0 && (
                  <span className="cart-badge" aria-hidden="true">
                    {count}
                  </span>
                )}
              </Link>
            )}
          </div>
        </div>
        <NavScroller label={t("nav.main")} paused={menuOpen !== null} onUserSlide={() => setMenuOpen(null)}>
          {mainMenu ? (
            <MainMenu entries={mainMenu} open={menuOpen} setOpen={setMenuOpen} />
          ) : (
            <>
            <NavLink to="/" end>
              {t("nav.home")}
            </NavLink>
            {!shopClosed && <NavLink to={links.shop}>{t("nav.shop")}</NavLink>}
            {!shopClosed &&
              topCategories.map((c) => (
                <NavLink key={c.id} to={links.category(c)}>
                  {c.name}
                </NavLink>
              ))}
            {settings.contactEnabled !== false && <NavLink to="/contact">{t("nav.contact")}</NavLink>}
            </>
          )}
        </NavScroller>
      </header>
      <main id="main" className="site-main">
        {settings.preprod && isAdmin && (
          <p className="preprod-banner" role="status">
            <FiLock aria-hidden="true" /> {t("preprod.adminBanner")}
          </p>
        )}
        {!closedHere && <Announcements items={announcements} home={location.pathname === "/"} />}
        {closedHere ? <ShopClosed /> : <Outlet />}
      </main>
      {isAdmin && !closedHere && <SeoPageAudit />}
      {chatConfig?.enabled && !closedHere && <VisitorChat config={chatConfig} raised={isAdmin} />}
      {settings.whatsapp && <WhatsAppButton number={settings.whatsapp} level={(isAdmin && !closedHere ? 56 : 0) + (chatConfig?.enabled && !closedHere ? 66 : 0)} />}
      <Analytics off={isAdmin} />
      <CookieBanner consent={!!settings.analytics?.google && !isAdmin} hasTerms={(settings.pages || []).some((p) => p.slug === "terms")} />
      <footer className="site-footer">
        <div className="container footer-grid">
          <div className="footer-about">
            <Brand name={shopName} small backdrop={appearance?.logoBackdropFooter} className="footer-brand" />
            {tagline && <p className="footer-muted footer-tagline">{tagline}</p>}
            <SocialLinks social={appearance?.social} />
            <NewsletterForm />
          </div>
          <nav aria-label={t("nav.footer")} className="footer-links">
            <h2 className="footer-title">{t("footer.shop")}</h2>
            {!shopClosed && (
              <Link to={links.shop} className="footer-link footer-link-shop">
                {t("nav.shop")}
              </Link>
            )}
            <Link to="/my-account" className="footer-link footer-link-account">
              {t("nav.myAccount")}
            </Link>
            {!shopClosed && (
              <Link to="/cart" className="footer-link footer-link-cart">
                {t("nav.cart")}
              </Link>
            )}
            {settings.contactEnabled !== false && (
              <Link to="/contact" className="footer-link footer-link-contact">
                {t("nav.contact")}
              </Link>
            )}
            {(settings.pages || []).filter((p) => p.footer !== false).map((p) => (
              <Link key={p.slug} to={`/${p.slug}`} className={`footer-link footer-link-legal footer-link-${p.slug}`}>
                {p.title || t(`pages.defaults.${p.slug}`)}
              </Link>
            ))}
            {(settings.content?.footer || []).map((p) => (
              <Link key={p.path} to={p.path} className="footer-link footer-link-page">
                {p.title}
              </Link>
            ))}
            {settings.content?.blog && (
              <Link to={settings.content.blog.path} className="footer-link footer-link-blog">
                {settings.content.blog.title}
              </Link>
            )}
            {settings.analytics?.google && !isAdmin && (
              <button type="button" className="link-btn footer-cookies" onClick={() => window.dispatchEvent(new Event(COOKIES_EVENT))}>
                <FiSliders aria-hidden="true" /> {t("cookies.manage")}
              </button>
            )}
          </nav>
          {(contact.phone || contact.email || contact.address) && (
            <div className="footer-contact">
              <h2 className="footer-title">{t("footer.contact")}</h2>
              {contact.phone && (
                <a href={`tel:${contact.phone.replace(/\s+/g, "")}`}>
                  <FiPhone aria-hidden="true" /> <bdi dir="ltr">{contact.phone}</bdi>
                </a>
              )}
              {contact.email && (
                <a href={`mailto:${contact.email}`}>
                  <FiMail aria-hidden="true" /> {contact.email}
                </a>
              )}
              {contact.address && (
                <span>
                  <FiMapPin aria-hidden="true" /> {contact.address}
                </span>
              )}
            </div>
          )}
        </div>
        <div className="container footer-bottom">
          {appearance?.footerText ? <p className="footer-copyright">{appearance.footerText}</p> : <p className="footer-copyright">© {new Date().getFullYear()} {shopName}</p>}
          {settings.poweredBy !== false && (
            <p className="small powered-by">
              {t("footer.poweredBy")}{" "}
              <a href="https://www.cwcloud.tech/docs/tutorials/cwmerch" target="_blank" rel="noopener noreferrer">
                cwmerch
              </a>
              {version && (
                <>
                  {" "}
                  <bdi dir="ltr" className="powered-by-version">
                    v{version.replace(/^v/i, "")}
                  </bdi>
                </>
              )}
            </p>
          )}
        </div>
      </footer>
    </div>
  );
};

export default ShopLayout;
