import {
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { createPortal } from "react-dom";
import { NavLink, useLocation } from "react-router-dom";
import { FiChevronDown } from "react-icons/fi";
import { useShop } from "../context/ShopContext";
import { usePermalinks } from "../lib/permalinks";
import { useI18n } from "../i18n/I18nContext";

// The main menu configured in Appearance > Main menu (appearance.menu): its
// entries in the scrolling nav row, and the open sub-menu in a panel drawn
// outside of the row (so that the row's overflow never clips it), under its
// entry. An empty menu keeps the automatic one (see ShopLayout).

const isExternal = (url) => /^https?:\/\//i.test(url || "");

// useMainMenu resolves the configured entries into {label, to, children}; a
// category the storefront doesn't show (hidden, empty) drops its entry.
export const useMainMenu = () => {
  const { appearance, categories, shopClosed } = useShop();
  const links = usePermalinks();
  const menu = appearance?.menu;
  if (!Array.isArray(menu) || menu.length === 0) return null;
  const resolve = (it) => {
    if (!it.type) return { label: it.label, to: null };
    if (shopClosed && (it.type === "category" || it.type === "tag"))
      return null;
    if (it.type === "category") {
      const c = categories.find((x) => Number(x.id) === Number(it.id));
      return c ? { label: it.label || c.name, to: links.category(c) } : null;
    }
    if (it.type === "tag")
      return { label: it.label, to: links.tag({ slug: it.slug }) };
    return it.url ? { label: it.label, to: it.url } : null;
  };
  return menu
    .map((it) => {
      const own = resolve(it);
      if (!own) return null;
      const children = (it.children || []).map(resolve).filter(Boolean);
      if (!own.to && children.length === 0) return null;
      return { ...own, children };
    })
    .filter(Boolean);
};

const MenuLink = ({ to, className, children, onClick, end }) =>
  isExternal(to) ? (
    <a
      href={to}
      className={className}
      target="_blank"
      rel="noopener noreferrer"
      onClick={onClick}
    >
      {children}
    </a>
  ) : (
    <NavLink to={to} className={className} onClick={onClick} end={end}>
      {children}
    </NavLink>
  );

const samePath = (location, to) => {
  if (!to || isExternal(to)) return false;
  const [path] = to.split(/[?#]/);
  return location.pathname === path;
};

// MainMenu renders the entries; `open` is the index of the open sub-menu
// (null: none), owned by the layout so that the scroller can pause.
const MainMenu = ({ entries, open, setOpen }) => {
  const { t } = useI18n();
  const location = useLocation();
  const panelId = useId();
  const buttons = useRef([]);
  const panel = useRef(null);
  const closeTimer = useRef(0);
  const [pos, setPos] = useState(null);
  const canHover =
    typeof window !== "undefined" &&
    window.matchMedia?.("(hover: hover) and (pointer: fine)").matches;

  const close = useCallback(() => setOpen(null), [setOpen]);

  // a new page closes the sub-menu
  useEffect(() => close(), [location.pathname, location.search, close]);

  // place the panel under its entry (again on scroll / resize)
  const place = useCallback(() => {
    const b = open === null ? null : buttons.current[open];
    if (!b) return setPos(null);
    const r = b.getBoundingClientRect();
    const nav = b.closest(".site-nav")?.getBoundingClientRect();
    const narrow = window.innerWidth < 600;
    if (narrow)
      return setPos({ top: (nav?.bottom ?? r.bottom) - 1, left: 0, right: 0 });
    const width = Math.min(320, window.innerWidth - 16);
    const rtl = getComputedStyle(b).direction === "rtl";
    let left = rtl ? r.right - width : r.left;
    left = Math.max(8, Math.min(left, window.innerWidth - width - 8));
    setPos({ top: r.bottom + 6, left, width });
  }, [open]);

  useLayoutEffect(() => {
    place();
    if (open === null) return undefined;
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, { passive: true });
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place);
    };
  }, [open, place]);

  // click outside, Escape: close
  useEffect(() => {
    if (open === null) return undefined;
    const onDown = (e) => {
      if (
        panel.current?.contains(e.target) ||
        buttons.current[open]?.contains(e.target)
      )
        return;
      close();
    };
    const onKey = (e) => {
      if (e.key !== "Escape") return;
      buttons.current[open]?.focus();
      close();
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open, close]);

  const hoverOpen = (i) => {
    if (!canHover) return;
    clearTimeout(closeTimer.current);
    setOpen(i);
  };
  const hoverClose = () => {
    if (!canHover) return;
    clearTimeout(closeTimer.current);
    closeTimer.current = setTimeout(close, 250);
  };
  useEffect(() => () => clearTimeout(closeTimer.current), []);

  const current = open === null ? null : entries[open];

  return (
    <>
      {entries.map((e, i) =>
        e.children.length === 0 ? (
          <MenuLink
            key={i}
            to={e.to}
            className="main-menu-item"
            end={e.to === "/"}
          >
            {e.label}
          </MenuLink>
        ) : (
          <button
            key={i}
            type="button"
            ref={(el) => (buttons.current[i] = el)}
            className={`main-menu-item main-menu-parent ${open === i ? "is-open" : ""} ${
              [e.to, ...e.children.map((c) => c.to)].some((to) =>
                samePath(location, to),
              )
                ? "active"
                : ""
            }`}
            aria-expanded={open === i}
            aria-haspopup="true"
            aria-controls={open === i ? panelId : undefined}
            onClick={() => setOpen(open === i && !canHover ? null : i)}
            onMouseEnter={() => hoverOpen(i)}
            onMouseLeave={hoverClose}
          >
            {e.label} <FiChevronDown aria-hidden="true" />
          </button>
        ),
      )}
      {current &&
        pos &&
        createPortal(
          <div
            id={panelId}
            ref={panel}
            className={`main-menu-panel ${pos.right === 0 ? "is-full" : ""}`}
            style={{
              top: pos.top,
              left: pos.left,
              right: pos.right,
              width: pos.width,
            }}
            onMouseEnter={() => clearTimeout(closeTimer.current)}
            onMouseLeave={hoverClose}
          >
            <ul className="main-menu-list">
              {current.to && (
                <li>
                  <MenuLink
                    to={current.to}
                    className="main-menu-all"
                    onClick={close}
                    end
                  >
                    {t("nav.seeAll", { name: current.label })}
                  </MenuLink>
                </li>
              )}
              {current.children.map((c, j) => (
                <li key={j}>
                  <MenuLink
                    to={c.to}
                    className="main-menu-sub"
                    onClick={close}
                    end
                  >
                    {c.label}
                  </MenuLink>
                </li>
              ))}
            </ul>
          </div>,
          document.body,
        )}
    </>
  );
};

export default MainMenu;
