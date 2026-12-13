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
import { FiChevronDown, FiMinus, FiPlus } from "react-icons/fi";
import { useShop } from "../context/ShopContext";
import { usePermalinks } from "../lib/permalinks";
import { useI18n } from "../i18n/I18nContext";

// The main menu configured in Appearance > Main menu (appearance.menu): its
// entries in the scrolling nav row, and the open sub-menu in a panel drawn
// outside of the row (so that the row's overflow never clips it), under its
// entry. Three levels at most: when sub-entries have their own, the panel is
// a mega-menu (one column per sub-entry, unless it is set in the column of
// the previous one) on a computer and an accordion on a phone. An empty menu
// keeps the automatic one (see ShopLayout).

const isExternal = (url) => /^https?:\/\//i.test(url || "");

// useMainMenu resolves the configured entries into {label, to, children}
// (children have their own children: the third level); a category the
// storefront doesn't show (hidden, empty) drops its entry, and an entry
// without a link nor sub-entries left is dropped too.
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
  const tree = (items, depth) =>
    (items || [])
      .map((it) => {
        const own = resolve(it);
        if (!own) return null;
        const children = depth < 2 ? tree(it.children, depth + 1) : [];
        if (!own.to && children.length === 0) return null;
        return { ...own, sameColumn: depth === 1 && !!it.sameColumn, children };
      })
      .filter(Boolean);
  return tree(menu, 0);
};

// every link of an entry and of its sub-entries (to mark it active)
const allLinks = (e) => [e.to, ...e.children.flatMap(allLinks)];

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
  // phone accordion: the unfolded sub-entry of the open panel
  const [unfolded, setUnfolded] = useState(null);
  const canHover =
    typeof window !== "undefined" &&
    window.matchMedia?.("(hover: hover) and (pointer: fine)").matches;

  const close = useCallback(() => setOpen(null), [setOpen]);
  useEffect(() => setUnfolded(null), [open]);
  const mega = open !== null && entries[open]?.children.some((c) => c.children.length > 0);
  // mega-menu columns, each a list of groups: one column per sub-entry with
  // its own sub-entries; those without any share a single group (in the
  // column where the first of them stands). A sub-entry set "same column"
  // goes under the previous one instead.
  const columns = [];
  if (mega) {
    let leaves = null;
    entries[open].children.forEach((c, j) => {
      const col = c.sameColumn ? columns[columns.length - 1] : null;
      if (col) {
        const last = col.groups[col.groups.length - 1];
        if (c.children.length === 0 && last.items) last.items.push(c);
        else col.groups.push(c.children.length > 0 ? { entry: c, j } : { items: [c], j });
      } else if (c.children.length > 0) columns.push({ j, groups: [{ entry: c, j }] });
      else if (leaves) leaves.items.push(c);
      else columns.push({ j, groups: [(leaves = { items: [c], j })] });
    });
  }
  const cols = columns.length;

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
    // a mega-menu is as wide as its columns need (230px each), within the window
    const width = Math.min(
      mega ? Math.min(Math.max(cols * 230 + 24, 520), 1240) : 320,
      window.innerWidth - 16,
    );
    const rtl = getComputedStyle(b).direction === "rtl";
    let left = rtl ? r.right - width : r.left;
    left = Math.max(8, Math.min(left, window.innerWidth - width - 8));
    setPos({ top: r.bottom + 6, left, width });
  }, [open, mega, cols]);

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

  // a group of the mega-menu: a sub-entry with its own sub-entries (title,
  // then its list; an accordion row on a phone), or sub-entries without any
  const renderGroup = ({ entry: c, items, j }) =>
    items ? (
      <li key={j} className="main-menu-group main-menu-group-leaves">
        {items.map((l, k) => (
          <div key={k} className="main-menu-group-head">
            {l.to ? (
              <MenuLink to={l.to} className="main-menu-group-title" onClick={close} end>
                {l.label}
              </MenuLink>
            ) : (
              <span className="main-menu-group-title">{l.label}</span>
            )}
          </div>
        ))}
      </li>
    ) : (
      <li
        key={j}
        className={`main-menu-group ${c.children.length > 0 ? "has-children" : ""} ${unfolded === j ? "is-unfolded" : ""}`}
      >
        <div className="main-menu-group-head">
          {c.to ? (
            <MenuLink
              to={c.to}
              className="main-menu-group-title"
              onClick={close}
              end
            >
              {c.label}
            </MenuLink>
          ) : (
            <span className="main-menu-group-title">{c.label}</span>
          )}
          {c.children.length > 0 && (
            <button
              type="button"
              className="main-menu-toggle"
              aria-expanded={unfolded === j}
              aria-label={c.label}
              onClick={() => setUnfolded(unfolded === j ? null : j)}
            >
              {unfolded === j ? (
                <FiMinus aria-hidden="true" />
              ) : (
                <FiPlus aria-hidden="true" />
              )}
            </button>
          )}
        </div>
        {c.children.length > 0 && (
          <ul className="main-menu-list main-menu-level3">
            {c.children.map((g, k) => (
              <li key={k}>
                <MenuLink
                  to={g.to}
                  className="main-menu-sub main-menu-subsub"
                  onClick={close}
                  end
                >
                  {g.label}
                </MenuLink>
              </li>
            ))}
          </ul>
        )}
      </li>
    );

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
              allLinks(e).some((to) =>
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
            className={`main-menu-panel ${pos.right === 0 ? "is-full" : ""} ${mega ? "is-mega" : ""}`}
            style={{
              top: pos.top,
              left: pos.left,
              right: pos.right,
              width: pos.width,
            }}
            onMouseEnter={() => clearTimeout(closeTimer.current)}
            onMouseLeave={hoverClose}
          >
            {current.to && (
              <MenuLink
                to={current.to}
                className="main-menu-all"
                onClick={close}
                end
              >
                {t("nav.seeAll", { name: current.label })}
              </MenuLink>
            )}
            {mega ? (
              <ul
                className="main-menu-groups"
                style={
                  // all the columns on one row while each keeps 170px;
                  // otherwise they wrap (see .main-menu-groups)
                  pos.width && (pos.width - 24) / cols >= 170
                    ? { gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }
                    : undefined
                }
              >
                {columns.map((col) => (
                  <li key={col.j} className="main-menu-column">
                    <ul className="main-menu-column-groups">
                      {col.groups.map((g) => renderGroup(g))}
                    </ul>
                  </li>
                ))}
              </ul>
            ) : (
              <ul className="main-menu-list">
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
            )}
          </div>,
          document.body,
        )}
    </>
  );
};

export default MainMenu;
