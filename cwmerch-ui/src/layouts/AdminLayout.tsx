import type { IconType } from "react-icons";
import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Link, Navigate, NavLink, Outlet, useLocation } from "react-router-dom";
import {
  FiBarChart2,
  FiBox,
  FiCopy,
  FiCpu,
  FiFile,
  FiFileText,
  FiGrid,
  FiHome,
  FiLogOut,
  FiMenu,
  FiPercent,
  FiVolume2,
  FiTrendingUp,
  FiRepeat,
  FiSettings,
  FiShield,
  FiShoppingCart,
  FiSliders,
  FiUsers,
  FiX,
  FiList,
  FiDroplet,
  FiEdit,
  FiChevronsLeft,
  FiChevronsRight,
  FiImage,
  FiBookOpen,
  FiShoppingBag,
  FiStar,
  FiMessageSquare,
  FiMail,
} from "react-icons/fi";
import { useAuth } from "../context/AuthContext";
import { useI18n } from "../i18n/I18nContext";
import { useSeo } from "../lib/seo";
import { useDocT } from "../lib/documents";
import { useVersion } from "../lib/manifest";
import { useShop } from "../context/ShopContext";
import PreprodBadge from "../components/PreprodBadge";
import LanguageSwitcher from "./LanguageSwitcher";

interface NavLinkItem {
  to: string;
  key: string;
  end?: boolean;
}
interface NavItem extends NavLinkItem {
  icon: IconType;
  children?: NavLinkItem[];
}

const NAV: NavItem[] = [
  { to: "/admin", key: "admin.nav.dashboard", icon: FiHome, end: true },
  { to: "/admin/orders", key: "admin.nav.orders", icon: FiShoppingCart },
  { to: "/admin/invoices", key: "admin.nav.invoices", icon: FiFile },
  {
    to: "/admin/products",
    key: "admin.nav.products",
    icon: FiBox,
    children: [
      { to: "/admin/products", key: "admin.nav.allProducts", end: true },
      { to: "/admin/products/new", key: "admin.nav.addProduct" },
      { to: "/admin/categories", key: "admin.nav.categories" },
      { to: "/admin/category-visibility", key: "admin.nav.categoryVisibility" },
      { to: "/admin/tags", key: "admin.nav.tags" },
      { to: "/admin/attributes", key: "admin.nav.attributes" },
    ],
  },
  { to: "/admin/reviews", key: "admin.nav.reviews", icon: FiStar },
  { to: "/admin/coupons", key: "admin.nav.coupons", icon: FiPercent },
  { to: "/admin/announcements", key: "admin.nav.announcements", icon: FiVolume2 },
  { to: "/admin/newsletter", key: "admin.nav.newsletter", icon: FiMail },
  { to: "/admin/testimonials", key: "admin.nav.testimonials", icon: FiMessageSquare },
  { to: "/admin/customers", key: "admin.nav.customers", icon: FiUsers },
  { to: "/admin/ip-bans", key: "admin.nav.ipBans", icon: FiShield },
  { to: "/admin/reports", key: "admin.nav.reports", icon: FiBarChart2 },
  { to: "/admin/accounting", key: "admin.nav.accounting", icon: FiFileText },
  { to: "/admin/appearance", key: "admin.nav.appearance", icon: FiDroplet },
  { to: "/admin/pages", key: "admin.nav.pages", icon: FiBookOpen },
  { to: "/admin/blog", key: "admin.nav.blog", icon: FiEdit },
  {
    to: "/admin/media",
    key: "admin.nav.media",
    icon: FiImage,
    children: [
      { to: "/admin/media", key: "admin.nav.mediaLibrary", end: true },
      { to: "/admin/media/reimport", key: "admin.nav.imageReimport" },
    ],
  },
  {
    to: "/admin/shopify-import",
    key: "admin.nav.importShops",
    icon: FiShoppingBag,
    children: [
      { to: "/admin/shopify-import", key: "admin.nav.shopifyImport" },
      { to: "/admin/prestashop-import", key: "admin.nav.prestashopImport" },
      { to: "/admin/odoo-import", key: "admin.nav.odooImport" },
      { to: "/admin/magento-import", key: "admin.nav.magentoImport" },
      { to: "/admin/woocommerce-import", key: "admin.nav.wooImport" },
    ],
  },
  { to: "/admin/seo", key: "admin.nav.seo", icon: FiTrendingUp },
  { to: "/admin/settings", key: "admin.nav.settings", icon: FiSettings },
  { to: "/admin/assistant", key: "admin.nav.assistant", icon: FiCpu },
];

const SUPER_NAV: NavItem[] = [
  { to: "/admin/users", key: "admin.nav.users", icon: FiSliders },
  { to: "/admin/audit", key: "admin.nav.audit", icon: FiList },
  { to: "/admin/clone", key: "admin.nav.clone", icon: FiCopy },
  { to: "/admin/search-replace", key: "admin.nav.searchReplace", icon: FiRepeat },
];

// The sidebar can be collapsed to an icon rail (desktop only, remembered in
// this browser), after cwclock's: each icon then shows its label in a
// flyout on hover / focus, with the sub-menu links for a section that has
// some. The flyout is portalled (the sidebar scrolls, it would be clipped).
const COLLAPSED_KEY = "cwmerch.adminSidebarCollapsed";
const readCollapsed = () => {
  try {
    return localStorage.getItem(COLLAPSED_KEY) === "1";
  } catch {
    return false;
  }
};
const isDesktop = () => typeof window !== "undefined" && window.matchMedia("(min-width: 900px)").matches;

const AdminLayout = () => {
  const { user, isAdmin, isSuperuser, logout } = useAuth();
  const { t } = useI18n();
  const dt = useDocT(); // "Invoices" or "Purchase orders"
  const location = useLocation();
  const [open, setOpen] = useState(false);
  const [collapsed, setCollapsed] = useState(readCollapsed);
  const [fly, setFly] = useState<{ label: string; children?: NavLinkItem[]; top: number; left?: number; right?: number } | null>(null);
  const hideTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const toggleCollapsed = () => {
    setFly(null);
    setCollapsed((c) => {
      try {
        localStorage.setItem(COLLAPSED_KEY, c ? "0" : "1");
      } catch {
        /* storage unavailable: until the next page load */
      }
      return !c;
    });
  };
  const showFly = (e: { currentTarget: HTMLElement }, label: string, children?: NavLinkItem[]) => {
    if (!collapsed || !isDesktop()) return;
    clearTimeout(hideTimer.current);
    const r = e.currentTarget.getBoundingClientRect();
    const rtl = document.documentElement.dir === "rtl";
    setFly({ label, children, top: r.top, ...(rtl ? { right: window.innerWidth - r.left + 8 } : { left: r.right + 8 }) });
  };
  const hideFly = () => {
    clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => setFly(null), 120);
  };
  const keepFly = () => clearTimeout(hideTimer.current);
  useSeo({ title: `${t("nav.admin")} – cwmerch`, noindex: true });
  const { settings } = useShop();
  // the build's version (manifest.json), else the API's, shown like cwclock
  const version = useVersion(settings?.version);
  useEffect(() => {
    setOpen(false);
    setFly(null);
  }, [location.pathname]);
  useEffect(() => () => clearTimeout(hideTimer.current), []);

  if (!user) return <Navigate to={`/my-account?redirect=${encodeURIComponent(location.pathname)}`} replace />;
  if (!isAdmin) return <Navigate to="/my-account" replace />;

  const items = isSuperuser ? [...NAV, ...SUPER_NAV] : NAV;
  const inSection = (item: NavItem) => location.pathname.startsWith(item.to) || (item.children || []).some((c) => location.pathname.startsWith(c.to));

  return (
    <div className="admin-shell">
      <a href="#admin-main" className="skip-link">
        {t("common.skipToContent")}
      </a>
      <aside className={`admin-sidebar ${open ? "is-open" : ""} ${collapsed ? "is-collapsed" : ""}`} aria-label={t("nav.admin")}>
        <div className="admin-brand">
          <Link to="/admin" className="brand">
            <img src="/cwmerch-icon-512.png" alt="" width="36" height="36" />
            <span className="wordmark">cwmerch</span>
            <PreprodBadge />
          </Link>
          <button type="button" className="icon-btn show-mobile" onClick={() => setOpen(false)} aria-label={t("common.closeMenu")}>
            <FiX />
          </button>
        </div>
        <button
          type="button"
          className="admin-collapse-toggle"
          onClick={toggleCollapsed}
          aria-expanded={!collapsed}
          aria-label={collapsed ? t("admin.expandSidebar") : t("admin.collapseSidebar")}
          onMouseEnter={(e) => showFly(e, t("admin.expandSidebar"))}
          onMouseLeave={hideFly}
        >
          {collapsed ? <FiChevronsRight aria-hidden="true" className="flip-rtl" /> : <FiChevronsLeft aria-hidden="true" className="flip-rtl" />}
          <span>{t("admin.collapseSidebar")}</span>
        </button>
        <nav className="admin-nav">
          {items.map((item) => {
            const Icon = item.icon;
            return (
              <div key={item.to} className={`admin-nav-group ${item.children && inSection(item) ? "is-open" : ""}`}>
                <NavLink
                  to={item.to}
                  end={item.end}
                  className="admin-nav-link"
                  aria-label={collapsed ? dt(item.key) : undefined}
                  onMouseEnter={(e) => showFly(e, dt(item.key), item.children)}
                  onFocus={(e) => showFly(e, dt(item.key), item.children)}
                  onMouseLeave={hideFly}
                  onBlur={hideFly}
                >
                  <Icon aria-hidden="true" /> <span>{dt(item.key)}</span>
                </NavLink>
                {item.children && inSection(item) && (
                  <div className="admin-subnav">
                    {item.children.map((c) => (
                      <NavLink key={c.to} to={c.to} end={c.end}>
                        {t(c.key)}
                      </NavLink>
                    ))}
                  </div>
                )}
              </div>
            );
          })}
        </nav>
        <div className="admin-sidebar-foot">
          <Link
            to="/"
            className="admin-nav-link"
            aria-label={collapsed ? t("admin.nav.visitStore") : undefined}
            onMouseEnter={(e) => showFly(e, t("admin.nav.visitStore"))}
            onFocus={(e) => showFly(e, t("admin.nav.visitStore"))}
            onMouseLeave={hideFly}
            onBlur={hideFly}
          >
            <FiGrid aria-hidden="true" /> <span>{t("admin.nav.visitStore")}</span>
          </Link>
          <button
            type="button"
            className="admin-nav-link link-like"
            onClick={logout}
            aria-label={collapsed ? t("account.logout") : undefined}
            onMouseEnter={(e) => showFly(e, t("account.logout"))}
            onFocus={(e) => showFly(e, t("account.logout"))}
            onMouseLeave={hideFly}
            onBlur={hideFly}
          >
            <FiLogOut aria-hidden="true" className="flip-rtl" /> <span>{t("account.logout")}</span>
          </button>
          {version && (
            <div className="admin-version" title={`v${version}`}>
              v{version}
            </div>
          )}
        </div>
      </aside>
      {open && <div className="admin-scrim" onClick={() => setOpen(false)} aria-hidden="true" />}
      {fly &&
        collapsed &&
        createPortal(
          <div
            className={`admin-flyout ${fly.children ? "has-links" : ""}`}
            style={{ top: fly.top, left: fly.left, right: fly.right }}
            role={fly.children ? "menu" : "tooltip"}
            onMouseEnter={keepFly}
            onMouseLeave={hideFly}
          >
            <strong>{fly.label}</strong>
            {fly.children && (
              <div className="admin-flyout-links">
                {fly.children.map((c) => (
                  <NavLink key={c.to} to={c.to} end={c.end} role="menuitem" onFocus={keepFly} onBlur={hideFly}>
                    {t(c.key)}
                  </NavLink>
                ))}
              </div>
            )}
          </div>,
          document.body
        )}
      <div className="admin-body">
        <header className="admin-topbar">
          <button type="button" className="icon-btn show-mobile" onClick={() => setOpen(true)} aria-label={t("common.openMenu")} aria-expanded={open}>
            <FiMenu />
          </button>
          <span className="muted small">{user.displayName || user.email}</span>
          <span className="spacer" />
          <LanguageSwitcher />
        </header>
        <main id="admin-main" className="admin-main">
          <Outlet />
        </main>
      </div>
    </div>
  );
};

export default AdminLayout;
