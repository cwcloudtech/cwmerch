import { useEffect, useId, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { FiBookOpen, FiFileText } from "react-icons/fi";
import { useShop } from "../context/ShopContext";
import { useI18n } from "../i18n/I18nContext";
import { FilterField } from "../components/ui";

// ContentMenu: the header's "Pages" (a menu, with a filter on top) and "Blog"
// icons; neither is shown when there's nothing to read.

// fold: lower case, without accents, to compare titles
const fold = (s: string) =>
  (s || "")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase();
const ContentMenu = () => {
  const { settings } = useShop();
  const { t } = useI18n();
  const { pathname } = useLocation();
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const menuId = useId();
  const nav = settings.content || {};
  const pages = [...(settings.pages || []).map((p) => ({ title: p.title || t(`pages.defaults.${p.slug}`), path: `/${p.slug}` })), ...(nav.pages || [])];
  const title = nav.pagesTitle || t("nav.pages");
  const [query, setQuery] = useState("");
  const q = fold(query.trim());
  const shown = q ? pages.filter((p) => fold(p.title).includes(q)) : pages;

  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    if (!open) setQuery("");
  }, [open]);
  useEffect(() => {
    if (!open) return undefined;
    const onDown = (e: PointerEvent) => ref.current && !ref.current.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <>
      {pages.length > 0 && (
        <div className={`lang-switch pages-menu ${open ? "is-open" : ""}`} ref={ref}>
          <button
            type="button"
            className="icon-btn has-tooltip"
            aria-expanded={open}
            aria-controls={menuId}
            aria-label={title}
            data-tooltip={open ? undefined : title}
            onClick={() => setOpen((o) => !o)}
          >
            <FiFileText aria-hidden="true" />
          </button>
          {open && (
            <nav className="lang-menu pages-menu-panel" id={menuId} aria-label={title}>
              <span className="lang-menu-title">
                <FiFileText aria-hidden="true" /> {title}
              </span>
              <FilterField value={query} onChange={setQuery} delay={0} label={t("content.filterLabel")} placeholder={t("content.filterPlaceholder.page")} />
              {shown.length === 0 && <p className="muted small pages-menu-empty">{t("content.noMatch", { q: query.trim() })}</p>}
              <ul>
                {shown.map((p) => (
                  <li key={p.path}>
                    <Link to={p.path} onClick={() => setOpen(false)} aria-current={pathname.replace(/\/$/, "") === p.path ? "page" : undefined}>
                      {p.title}
                    </Link>
                  </li>
                ))}
              </ul>
            </nav>
          )}
        </div>
      )}
      {nav.blog && (
        <Link to={nav.blog.path} className="icon-btn has-tooltip" aria-label={nav.blog.title} data-tooltip={nav.blog.title}>
          <FiBookOpen aria-hidden="true" />
        </Link>
      )}
    </>
  );
};

export default ContentMenu;
