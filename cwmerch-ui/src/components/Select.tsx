import { Children, type CSSProperties, isValidElement, type KeyboardEvent as ReactKeyboardEvent, type ReactElement, type ReactNode, type RefObject, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { FiCheck, FiCheckSquare, FiChevronDown, FiSearch, FiSquare, FiX } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";

// Themed dropdowns replacing the native <select> (styled by the OS, not by the
// shop's theme), after cwclock's SingleSelect / AutocompleteSelect / MultiSelect:
// a trigger showing the chosen value, a floating panel (portalled, so a modal's
// overflow never clips it) and, past SEARCH_FROM options, a search box that
// narrows the list (accents and case ignored).
//
// A hidden native <select> mirrors the value: the browser's autofill (country,
// region in an address form) and form validation (required) keep working.
// Options come from `options` ([{value, label, disabled, group}]) or from
// <option>/<optgroup> children, so a native <select> converts as is.

export type SelectValue = string | number;
export interface SelectOption<V extends SelectValue = SelectValue> {
  value: V;
  label?: ReactNode;
  disabled?: boolean;
  group?: string;
}
interface Option<V extends SelectValue> {
  value: V;
  label: ReactNode;
  disabled?: boolean;
  group?: string;
}
interface SelectBase<V extends SelectValue> {
  id?: string;
  options?: SelectOption<V>[];
  children?: ReactNode;
  placeholder?: string;
  disabled?: boolean;
  searchable?: boolean;
  className?: string;
  "aria-label"?: string;
}
export interface SelectProps<V extends SelectValue = any> extends SelectBase<V> {
  value?: V | null;
  onChange?: (value: V) => void;
  required?: boolean;
  name?: string;
  autoComplete?: string;
  size?: "sm";
  title?: string;
  "aria-describedby"?: string;
}
export interface MultiSelectProps<V extends SelectValue = any> extends SelectBase<V> {
  value?: V[];
  onChange?: (value: V[]) => void;
}

const SEARCH_FROM = 10;
// The theme variables a panel needs: portalled under <body>, it must take
// them from where its trigger is (the back office redefines them on its shell).
const THEME_VARS = ["--c-card", "--c-surface", "--c-border", "--c-text", "--c-muted", "--c-primary", "--c-primary-text", "--c-radius", "--c-bg", "--c-danger"];
const PANEL_MAX = 320;

type AnyElement = ReactElement<{ children?: ReactNode; value?: any; disabled?: boolean; label?: string }>;

const textOf = (node: ReactNode): string =>
  Children.toArray(node)
    .map((c) => (typeof c === "string" || typeof c === "number" ? String(c) : isValidElement(c) ? textOf((c as AnyElement).props.children) : ""))
    .join("");

const optionsFromChildren = <V extends SelectValue>(children: ReactNode, group = ""): Option<V>[] => {
  const out: Option<V>[] = [];
  Children.toArray(children).forEach((child) => {
    if (!isValidElement(child)) return;
    const c = child as AnyElement;
    if (c.type === "option") {
      const label = textOf(c.props.children);
      out.push({ value: c.props.value ?? label, label, disabled: !!c.props.disabled, group });
    } else if (c.type === "optgroup") {
      out.push(...optionsFromChildren<V>(c.props.children, c.props.label || ""));
    } else if (c.props?.children) {
      out.push(...optionsFromChildren<V>(c.props.children, group));
    }
  });
  return out;
};

const fold = (s: unknown) =>
  String(s ?? "")
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase();

const useOptions = <V extends SelectValue>(options: SelectOption<V>[] | undefined, children: ReactNode): Option<V>[] =>
  useMemo(
    () => (options ? options.map((o) => ({ ...o, value: o.value ?? ("" as V), label: o.label ?? String(o.value ?? "") })) : optionsFromChildren(children)),
    [options, children]
  );

// usePanel: open state, outside click / Escape, and the fixed position of the
// portalled panel under (or, near the bottom of the viewport, above) the trigger.
interface PanelPos {
  vars: Record<string, string>;
  top?: number;
  bottom?: number;
  left?: number;
  right?: number;
  minWidth: number;
  maxHeight: number;
}

const usePanel = (triggerRef: RefObject<HTMLButtonElement>) => {
  const panelRef = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<PanelPos | null>(null);

  const place = useCallback(() => {
    const el = triggerRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const below = window.innerHeight - r.bottom;
    const up = below < Math.min(PANEL_MAX, 240) && r.top > below;
    const cs = getComputedStyle(el);
    const rtl = cs.direction === "rtl";
    const vars: Record<string, string> = { fontFamily: cs.fontFamily, direction: cs.direction };
    THEME_VARS.forEach((v) => {
      const val = cs.getPropertyValue(v);
      if (val) vars[v] = val.trim();
    });
    setPos({
      vars,
      top: up ? undefined : r.bottom + 4,
      bottom: up ? window.innerHeight - r.top + 4 : undefined,
      left: rtl ? undefined : Math.max(8, Math.min(r.left, window.innerWidth - Math.max(r.width, 220) - 8)),
      right: rtl ? Math.max(8, window.innerWidth - r.right) : undefined,
      minWidth: r.width,
      maxHeight: Math.max(160, Math.min(PANEL_MAX, (up ? r.top : below) - 16)),
    });
  }, [triggerRef]);

  useLayoutEffect(() => {
    if (!open) return undefined;
    place();
    const onDown = (e: MouseEvent) => {
      if (triggerRef.current?.contains(e.target as Node) || panelRef.current?.contains(e.target as Node)) return;
      setOpen(false);
    };
    window.addEventListener("resize", place);
    window.addEventListener("scroll", place, true);
    document.addEventListener("mousedown", onDown);
    return () => {
      window.removeEventListener("resize", place);
      window.removeEventListener("scroll", place, true);
      document.removeEventListener("mousedown", onDown);
    };
  }, [open, place, triggerRef]);

  return { open, setOpen, pos, panelRef };
};

const Panel = ({ pos, panelRef, children, className = "" }: { pos: PanelPos | null; panelRef: RefObject<HTMLDivElement>; children: ReactNode; className?: string }) =>
  pos
    ? createPortal(
        <div
          ref={panelRef}
          className={`select-panel ${className}`}
          style={{ ...pos.vars, top: pos.top, bottom: pos.bottom, left: pos.left, right: pos.right, minWidth: pos.minWidth } as CSSProperties}
        >
          {children}
        </div>,
        document.body
      )
    : null;

const SearchBox = ({ query, setQuery, onKeyDown, label }: { query: string; setQuery: (query: string) => void; onKeyDown: (e: ReactKeyboardEvent) => void; label: string }) => (
  <div className="select-search">
    <FiSearch aria-hidden="true" />
    <input type="text" value={query} onChange={(e) => setQuery(e.target.value)} onKeyDown={onKeyDown} placeholder={label} aria-label={label} autoFocus />
  </div>
);

// Select: one value.
export const Select = <V extends SelectValue = any>({
  id,
  value,
  onChange,
  options,
  children,
  placeholder,
  required,
  disabled,
  searchable,
  name,
  autoComplete,
  className = "",
  size,
  title,
  "aria-label": ariaLabel,
  "aria-describedby": ariaDescribedBy,
}: SelectProps<V>) => {
  const { t } = useI18n();
  const autoId = useId();
  const listId = `${autoId}-list`;
  const triggerRef = useRef<HTMLButtonElement>(null);
  const all = useOptions(options, children);
  const { open, setOpen, pos, panelRef } = usePanel(triggerRef);
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(-1);
  const typed = useRef({ text: "", at: 0 });
  const search = searchable ?? all.length > SEARCH_FROM;
  const current = all.find((o) => String(o.value) === String(value ?? ""));
  const sm = size === "sm" || /\binput-sm\b/.test(className);

  const list = useMemo(() => {
    const q = fold(query.trim());
    return q ? all.filter((o) => fold(o.label).includes(q) || fold(o.group).includes(q)) : all;
  }, [all, query]);

  const openPanel = () => {
    if (disabled) return;
    setQuery("");
    setActive(Math.max(0, current ? all.indexOf(current) : -1));
    setOpen(true);
  };
  const close = (focus = true) => {
    setOpen(false);
    setQuery("");
    if (focus) triggerRef.current?.focus();
  };
  const choose = (o?: Option<V>) => {
    if (!o || o.disabled) return;
    if (String(o.value) !== String(value ?? "")) onChange?.(o.value);
    close();
  };

  useEffect(() => {
    if (!open || active < 0) return;
    panelRef.current?.querySelector(`[data-index="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active, open, panelRef]);

  const move = (delta: number) => {
    if (!list.length) return;
    let i = active;
    for (let n = 0; n < list.length; n++) {
      i = (i + delta + list.length) % list.length;
      if (!list[i].disabled) break;
    }
    setActive(i);
  };

  const onKeyDown = (e: ReactKeyboardEvent) => {
    if (!open) {
      if (["ArrowDown", "ArrowUp", "Enter", " "].includes(e.key)) {
        e.preventDefault();
        openPanel();
      }
      return;
    }
    switch (e.key) {
      case "ArrowDown":
        e.preventDefault();
        move(1);
        break;
      case "ArrowUp":
        e.preventDefault();
        move(-1);
        break;
      case "Home":
        if (!search) {
          e.preventDefault();
          setActive(0);
        }
        break;
      case "End":
        if (!search) {
          e.preventDefault();
          setActive(list.length - 1);
        }
        break;
      case "Enter":
        e.preventDefault();
        choose(list[active]);
        break;
      case "Escape":
        e.preventDefault();
        close();
        break;
      case "Tab":
        close(false);
        break;
      default:
        // Type-ahead (no search box): jump to the option starting with the typed letters.
        if (!search && e.key.length === 1 && !e.ctrlKey && !e.metaKey) {
          const now = Date.now();
          typed.current = { text: (now - typed.current.at < 700 ? typed.current.text : "") + fold(e.key), at: now };
          const i = list.findIndex((o) => fold(o.label).startsWith(typed.current.text));
          if (i >= 0) setActive(i);
        }
    }
  };

  let lastGroup: string | undefined = "";
  return (
    <div className={`select ${sm ? "select-sm" : ""} ${open ? "is-open" : ""} ${className.replace(/\binput(-sm)?\b/g, "")}`}>
      <button
        ref={triggerRef}
        id={id}
        type="button"
        className={`select-trigger ${current && String(current.value) !== "" ? "" : "is-placeholder"}`}
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-activedescendant={open && !search && active >= 0 ? `${listId}-${active}` : undefined}
        aria-label={ariaLabel}
        aria-describedby={ariaDescribedBy}
        aria-required={required || undefined}
        title={title}
        disabled={disabled}
        onClick={() => (open ? close() : openPanel())}
        onKeyDown={onKeyDown}
      >
        <span className="select-value">{current ? current.label : placeholder || "—"}</span>
        <FiChevronDown className="select-chevron" aria-hidden="true" />
      </button>
      <select
        className="select-native"
        tabIndex={-1}
        aria-hidden="true"
        name={name}
        autoComplete={autoComplete}
        required={required}
        disabled={disabled}
        value={value ?? ""}
        onChange={(e) => onChange?.(e.target.value as V)}
        onFocus={() => triggerRef.current?.focus()}
      >
        {!all.some((o) => String(o.value) === "") && <option value="" />}
        {all.map((o, i) => (
          <option key={`${o.value}-${i}`} value={o.value} disabled={o.disabled}>
            {o.label}
          </option>
        ))}
      </select>
      {open && (
        <Panel pos={pos} panelRef={panelRef}>
          {search && <SearchBox query={query} setQuery={(q) => {
                setQuery(q);
                setActive(0);
              }} onKeyDown={onKeyDown} label={t("common.search")} />}
          <ul id={listId} role="listbox" className="select-list" style={{ maxHeight: pos ? pos.maxHeight - (search ? 52 : 8) : undefined }} aria-label={ariaLabel}>
            {list.length === 0 && <li className="select-empty">{t("common.noResults")}</li>}
            {list.map((o, i) => {
              const header = o.group && o.group !== lastGroup ? o.group : null;
              lastGroup = o.group;
              const selected = String(o.value) === String(value ?? "");
              return [
                header && (
                  <li key={`g-${header}`} className="select-group" role="presentation">
                    {header}
                  </li>
                ),
                <li
                  key={`${o.value}-${i}`}
                  id={`${listId}-${i}`}
                  data-index={i}
                  role="option"
                  aria-selected={selected}
                  aria-disabled={o.disabled || undefined}
                  className={`select-option ${selected ? "is-selected" : ""} ${i === active ? "is-active" : ""} ${o.disabled ? "is-disabled" : ""}`}
                  onMouseEnter={() => setActive(i)}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => choose(o)}
                >
                  <span className="select-option-label">{o.label}</span>
                  {selected && <FiCheck className="select-check" aria-hidden="true" />}
                </li>,
              ];
            })}
          </ul>
        </Panel>
      )}
    </div>
  );
};

// MultiSelect: several values (checkbox list, search past SEARCH_FROM, select
// all / none). value is an array.
export const MultiSelect = <V extends SelectValue = any>({ id, value = [], onChange, options, children, placeholder, disabled, searchable, className = "", "aria-label": ariaLabel }: MultiSelectProps<V>) => {
  const { t } = useI18n();
  const autoId = useId();
  const listId = `${autoId}-list`;
  const triggerRef = useRef<HTMLButtonElement>(null);
  const all = useOptions(options, children);
  const { open, setOpen, pos, panelRef } = usePanel(triggerRef);
  const [query, setQuery] = useState("");
  const search = searchable ?? all.length > SEARCH_FROM;
  const chosen = new Set((value || []).map(String));
  const list = useMemo(() => {
    const q = fold(query.trim());
    return q ? all.filter((o) => fold(o.label).includes(q)) : all;
  }, [all, query]);
  const labels = all.filter((o) => chosen.has(String(o.value))).map((o) => o.label);
  const summary = labels.length === 0 ? placeholder || "—" : labels.length <= 2 ? labels.join(", ") : t("common.nSelected", { n: labels.length });

  const toggle = (o: Option<V>) => {
    if (o.disabled) return;
    const next = chosen.has(String(o.value)) ? value.filter((v) => String(v) !== String(o.value)) : [...value, o.value];
    onChange?.(next);
  };
  const setAll = (on: boolean) => {
    const visible = new Set(list.map((o) => String(o.value)));
    onChange?.(on ? [...new Set([...value.map(String), ...visible])] as V[] : value.filter((v) => !visible.has(String(v))));
  };

  return (
    <div className={`select ${open ? "is-open" : ""} ${className.replace(/\binput(-sm)?\b/g, "")}`}>
      <button
        ref={triggerRef}
        id={id}
        type="button"
        className={`select-trigger ${labels.length ? "" : "is-placeholder"}`}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        aria-label={ariaLabel}
        disabled={disabled}
        onClick={() => setOpen(!open)}
        onKeyDown={(e) => e.key === "Escape" && setOpen(false)}
      >
        <span className="select-value">{summary}</span>
        <FiChevronDown className="select-chevron" aria-hidden="true" />
      </button>
      {open && (
        <Panel pos={pos} panelRef={panelRef} className="select-panel-multi">
          {search && <SearchBox query={query} setQuery={setQuery} onKeyDown={(e) => e.key === "Escape" && setOpen(false)} label={t("common.search")} />}
          <div className="select-actions">
            <button type="button" className="link-btn small" onClick={() => setAll(true)}>
              <FiCheckSquare aria-hidden="true" /> {t("common.selectAll")}
            </button>
            <button type="button" className="link-btn small" onClick={() => setAll(false)}>
              <FiSquare aria-hidden="true" /> {t("common.selectNone")}
            </button>
            {value.length > 0 && <span className="muted small">{t("common.nSelected", { n: value.length })}</span>}
          </div>
          <ul id={listId} role="listbox" aria-multiselectable="true" className="select-list" style={{ maxHeight: pos ? pos.maxHeight - (search ? 88 : 44) : undefined }}>
            {list.length === 0 && <li className="select-empty">{t("common.noResults")}</li>}
            {list.map((o, i) => {
              const on = chosen.has(String(o.value));
              return (
                <li key={`${o.value}-${i}`} role="option" aria-selected={on} className={`select-option ${on ? "is-selected" : ""}`}>
                  <label className="select-check-row">
                    <input type="checkbox" checked={on} disabled={o.disabled} onChange={() => toggle(o)} />
                    <span className="select-option-label">{o.label}</span>
                  </label>
                </li>
              );
            })}
          </ul>
          {value.length > 0 && (
            <button type="button" className="select-clear" onClick={() => onChange?.([])}>
              <FiX aria-hidden="true" /> {t("common.clearSelection")}
            </button>
          )}
        </Panel>
      )}
    </div>
  );
};

export default Select;
