import { useEffect, useId, useRef, useState } from "react";
import { Link, useLocation } from "react-router-dom";
import { FiBookOpen, FiFileText } from "react-icons/fi";
import { useShop } from "../context/ShopContext";
import { useI18n } from "../i18n/I18nContext";

// ContentMenu: the header's "Pages" (a menu) and "Blog" icons; neither is
// shown when there's nothing to read.
const ContentMenu = () => {
  const { settings } = useShop();
  const { t } = useI18n();
  const { pathname } = useLocation();
  const [open, setOpen] = useState(false);
  const ref = useRef(null);
  const menuId = useId();
  const nav = settings.content || {};
  const pages = [...(settings.pages || []).map((p) => ({ title: p.title || t(`pages.defaults.${p.slug}`), path: `/${p.slug}` })), ...(nav.pages || [])];
  const title = nav.pagesTitle || t("nav.pages");

  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    if (!open) return undefined;
    const onDown = (e) => ref.current && !ref.current.contains(e.target) && setOpen(false);
    const onKey = (e) => e.key === "Escape" && setOpen(false);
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
              <ul>
                {pages.map((p) => (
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
