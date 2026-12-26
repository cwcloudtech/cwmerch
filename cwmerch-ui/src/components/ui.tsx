import { type ComponentPropsWithoutRef, type CSSProperties, Fragment, type ReactNode, useEffect, useId, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { FiCheck, FiChevronLeft, FiChevronRight, FiSearch, FiX } from "react-icons/fi";
import { FaStar, FaRegStar, FaStarHalfAlt } from "react-icons/fa";
import { useI18n } from "../i18n/I18nContext";
import Select, { type SelectOption, type SelectProps, type SelectValue } from "./Select";
import type { TermRef } from "../api/types";
import { tagIcon } from "../lib/tagIcons";

interface ToggleProps {
  checked?: boolean | null;
  onChange: (checked: boolean) => void;
  label?: ReactNode;
  disabled?: boolean;
  hint?: ReactNode;
  id?: string;
}

// Toggle is a switch built on a real checkbox (keyboard + screen reader friendly).
export const Toggle = ({ checked, onChange, label, disabled, hint, id }: ToggleProps) => {
  const autoId = useId();
  const inputId = id || autoId;
  return (
    <label className={`toggle ${disabled ? "is-disabled" : ""}`} htmlFor={inputId}>
      <input
        id={inputId}
        type="checkbox"
        role="switch"
        checked={!!checked}
        disabled={disabled}
        onChange={(e) => onChange(e.target.checked)}
      />
      <span className="toggle-track" aria-hidden="true">
        <span className="toggle-thumb" />
      </span>
      {label && <span className="toggle-label">{label}</span>}
      {hint && <span className="hint">{hint}</span>}
    </label>
  );
};

interface FieldBase {
  label?: ReactNode;
  hint?: ReactNode;
  required?: boolean;
  className?: string;
}
interface FieldProps extends FieldBase {
  children: ReactNode | ((id: string) => ReactNode);
  htmlFor?: string;
}
// A control's own attributes, less those its field sets.
type Rest<T extends "input" | "textarea"> = Omit<ComponentPropsWithoutRef<T>, "value" | "onChange" | "className" | "id" | "required">;
type TextValue = string | number | null;

// Field wraps a single control with a real <label>.
export const Field = ({ label, hint, children, required, className = "", htmlFor }: FieldProps) => {
  const autoId = useId();
  const id = htmlFor || autoId;
  const child = typeof children === "function" ? children(id) : children;
  return (
    <div className={`field ${className}`}>
      {label && (
        <label htmlFor={id} className="field-label">
          {label}
          {required && <span className="required" aria-hidden="true"> *</span>}
        </label>
      )}
      {child}
      {hint && <p className="hint">{hint}</p>}
    </div>
  );
};

// Input/Select/Textarea bound to a Field id via render-prop children.
interface TextFieldProps extends FieldBase, Rest<"input"> {
  value?: TextValue;
  onChange: (value: string) => void;
}

export const TextField = ({ label, hint, required, value, onChange, type = "text", className, ...rest }: TextFieldProps) => (
  <Field label={label} hint={hint} required={required} className={className}>
    {(id) => (
      <input
        id={id}
        className="input"
        type={type}
        value={value ?? ""}
        required={required}
        onChange={(e) => onChange(e.target.value)}
        {...rest}
      />
    )}
  </Field>
);

// FilterField: a search field that filters as one types (onChange is called
// once typing pauses for `delay` ms; 0: at every key).
interface FilterFieldProps extends Rest<"input"> {
  value?: string;
  onChange: (value: string) => void;
  label: ReactNode;
  delay?: number;
  className?: string;
}

export const FilterField = ({ value, onChange, label, placeholder, delay = 300, className = "", ...rest }: FilterFieldProps) => {
  const id = useId();
  const [draft, setDraft] = useState(value || "");
  const sent = useRef(value || "");
  useEffect(() => {
    // follow a value changed from outside (another page, a reset)
    if ((value || "") !== sent.current) {
      sent.current = value || "";
      setDraft(value || "");
    }
  }, [value]);
  useEffect(() => {
    if (draft === sent.current) return undefined;
    const send = () => {
      sent.current = draft;
      onChange(draft);
    };
    if (!delay) {
      send();
      return undefined;
    }
    const timer = setTimeout(send, delay);
    return () => clearTimeout(timer);
  }, [draft, delay, onChange]);
  return (
    <div className={`filter-field ${className}`} role="search">
      <label className="sr-only" htmlFor={id}>
        {label}
      </label>
      <FiSearch aria-hidden="true" className="filter-field-icon" />
      <input id={id} className="input" type="search" value={draft} placeholder={placeholder} onChange={(e) => setDraft(e.target.value)} autoComplete="off" {...rest} />
    </div>
  );
};

interface TextAreaProps extends FieldBase, Rest<"textarea"> {
  value?: TextValue;
  onChange: (value: string) => void;
}

export const TextArea = ({ label, hint, required, value, onChange, rows = 4, className, ...rest }: TextAreaProps) => (
  <Field label={label} hint={hint} required={required} className={className}>
    {(id) => (
      <textarea
        id={id}
        className="input"
        rows={rows}
        value={value ?? ""}
        required={required}
        onChange={(e) => onChange(e.target.value)}
        {...rest}
      />
    )}
  </Field>
);

interface SelectFieldProps<V extends SelectValue> extends FieldBase, Omit<SelectProps<V>, "options" | "className" | "id" | "required" | "children"> {
  options: SelectOption<V>[];
}

export const SelectField = <V extends SelectValue = any>({ label, hint, required, value, onChange, options, className, placeholder, ...rest }: SelectFieldProps<V>) => (
  <Field label={label} hint={hint} required={required} className={className}>
    {(id) => (
      <Select
        id={id}
        value={value}
        required={required}
        onChange={onChange}
        placeholder={placeholder}
        options={placeholder !== undefined ? [{ value: "" as V, label: placeholder }, ...options] : options}
        {...rest}
      />
    )}
  </Field>
);

export const Spinner = ({ label }: { label?: string }) => {
  const { t } = useI18n();
  return (
    <div className="spinner-wrap" role="status" aria-live="polite">
      <span className="spinner" aria-hidden="true" />
      <span className="sr-only">{label || t("common.loading")}</span>
    </div>
  );
};

export const Empty = ({ title, body, children }: { title?: ReactNode; body?: ReactNode; children?: ReactNode }) => (
  <div className="empty">
    {title && <strong>{title}</strong>}
    {body && <p>{body}</p>}
    {children}
  </div>
);

export const ErrorBox = ({ error }: { error?: unknown }) => {
  const { errMsg } = useI18n();
  if (!error) return null;
  return (
    <div className="notice notice-error" role="alert">
      {typeof error === "string" ? error : errMsg(error)}
    </div>
  );
};

interface ModalProps {
  show: boolean;
  title?: string;
  onClose?: () => void;
  children?: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
}

export const Modal = ({ show, title, onClose, children, footer, wide }: ModalProps) => {
  const ref = useRef<HTMLDivElement>(null);
  const closeRef = useRef(onClose);
  useEffect(() => {
    closeRef.current = onClose;
  });
  useEffect(() => {
    if (!show) return undefined;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && closeRef.current?.();
    document.addEventListener("keydown", onKey);
    const prev = document.activeElement as HTMLElement | null;
    ref.current?.focus();
    return () => {
      document.removeEventListener("keydown", onKey);
      prev?.focus?.();
    };
  }, [show]);
  const { t } = useI18n();
  if (!show) return null;
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose?.()}>
      <div className={`modal ${wide ? "modal-wide" : ""}`} role="dialog" aria-modal="true" aria-label={title} tabIndex={-1} ref={ref}>
        <div className="modal-header">
          <h2>{title}</h2>
          <button type="button" className="icon-btn" onClick={onClose} aria-label={t("common.close")}>
            <FiX />
          </button>
        </div>
        <div className="modal-body">{children}</div>
        {footer && <div className="modal-footer">{footer}</div>}
      </div>
    </div>
  );
};

interface ConfirmModalProps {
  show: boolean;
  title?: string;
  body?: ReactNode;
  confirmLabel?: ReactNode;
  onConfirm: () => void;
  onCancel: () => void;
  danger?: boolean;
}

export const ConfirmModal = ({ show, title, body, confirmLabel, onConfirm, onCancel, danger = true }: ConfirmModalProps) => {
  const { t } = useI18n();
  return (
    <Modal
      show={show}
      title={title}
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="btn btn-secondary" onClick={onCancel}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="button" className={`btn ${danger ? "btn-danger" : "btn-primary"}`} onClick={onConfirm}>
            <FiCheck aria-hidden="true" /> {confirmLabel || t("common.confirm")}
          </button>
        </>
      }
    >
      <p>{body}</p>
    </Modal>
  );
};

// Pagination: with hrefOf(page) (storefront listings) every page is a real
// link search engines follow, a plain click still changes the page in place.
export const Pagination = ({ page, totalPages, onChange, hrefOf }: { page: number; totalPages?: number; onChange: (page: number) => void; hrefOf?: (page: number) => string }) => {
  const { t } = useI18n();
  if (!totalPages || totalPages <= 1) return null;
  const pages: number[] = [];
  const from = Math.max(1, page - 2);
  const to = Math.min(totalPages, page + 2);
  for (let p = from; p <= to; p++) pages.push(p);
  const go = (p: number, disabled: boolean, className: string, children: ReactNode, extra: Pick<ComponentPropsWithoutRef<"a">, "aria-label" | "aria-current" | "rel"> = {}) => {
    if (!hrefOf) {
      return (
        <button type="button" className={className} disabled={disabled} onClick={() => onChange(p)} aria-label={extra["aria-label"]} aria-current={extra["aria-current"]}>
          {children}
        </button>
      );
    }
    if (disabled) {
      const { rel: _rel, ...rest } = extra;
      return (
        <span className={`${className} is-disabled`} aria-disabled="true" {...rest}>
          {children}
        </span>
      );
    }
    return (
      <a
        href={hrefOf(p)}
        className={className}
        onClick={(e) => {
          // a new tab or window keeps the browser's behaviour
          if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
          e.preventDefault();
          onChange(p);
        }}
        {...extra}
      >
        {children}
      </a>
    );
  };
  return (
    <nav className="pagination" aria-label={t("common.pagination")}>
      {go(page - 1, page <= 1, "page-btn", <FiChevronLeft className="flip-rtl" />, { "aria-label": t("common.previous"), rel: hrefOf ? "prev" : undefined })}
      {from > 1 && (
        <>
          {go(1, false, "page-btn", 1)}
          {from > 2 && <span className="page-gap">…</span>}
        </>
      )}
      {pages.map((p) => (
        <Fragment key={p}>{go(p, false, `page-btn ${p === page ? "is-current" : ""}`, p, { "aria-current": p === page ? "page" : undefined })}</Fragment>
      ))}
      {to < totalPages && (
        <>
          {to < totalPages - 1 && <span className="page-gap">…</span>}
          {go(totalPages, false, "page-btn", totalPages)}
        </>
      )}
      {go(page + 1, page >= totalPages, "page-btn", <FiChevronRight className="flip-rtl" />, { "aria-label": t("common.next"), rel: hrefOf ? "next" : undefined })}
    </nav>
  );
};

export const Stars = ({ rating = 0, count }: { rating?: number | string | null; count?: number }) => {
  const { t } = useI18n();
  const r = Number(rating) || 0;
  const icons: ReactNode[] = [];
  for (let i = 1; i <= 5; i++) {
    if (r >= i) icons.push(<FaStar key={i} />);
    else if (r >= i - 0.5) icons.push(<FaStarHalfAlt key={i} className="flip-rtl" />);
    else icons.push(<FaRegStar key={i} />);
  }
  return (
    <span className="stars" title={t("product.ratedOutOf", { rating: r.toFixed(1) })}>
      <span aria-hidden="true">{icons}</span>
      <span className="sr-only">{t("product.ratedOutOf", { rating: r.toFixed(1) })}</span>
      {count !== undefined && <span className="stars-count">({count})</span>}
    </span>
  );
};

// StarInput is a radio group: keyboard navigable with arrow keys.
export const StarInput = ({ value, onChange, required }: { value: number; onChange: (value: number) => void; required?: boolean }) => {
  const { t } = useI18n();
  const name = useId();
  return (
    <fieldset className="star-input">
      <legend className="field-label">
        {t("reviews.yourRating")}
        {required && <span className="required" aria-hidden="true"> *</span>}
      </legend>
      {[1, 2, 3, 4, 5].map((n) => (
        <label key={n} className={n <= value ? "is-on" : ""}>
          <input type="radio" name={name} value={n} checked={value === n} onChange={() => onChange(n)} required={required} />
          <FaStar aria-hidden="true" />
          <span className="sr-only">{t("reviews.stars", { n })}</span>
        </label>
      ))}
    </fieldset>
  );
};

export interface Tab<T extends string = string> {
  id: T;
  label: ReactNode;
  count?: number;
}

export const Tabs = <T extends string>({ tabs, active, onChange, className = "" }: { tabs: Tab<T>[]; active?: string; onChange: (id: T) => void; className?: string }) => (
  <div className={`tabs ${className}`} role="tablist">
    {tabs.map((tab) => (
      <button
        key={tab.id}
        type="button"
        role="tab"
        aria-selected={active === tab.id}
        className={`tab ${active === tab.id ? "is-active" : ""}`}
        onClick={() => onChange(tab.id)}
      >
        {tab.label}
        {tab.count !== undefined && <span className="tab-count">{tab.count}</span>}
      </button>
    ))}
  </div>
);

export const StatusBadge = ({ status, label }: { status?: string; label?: ReactNode }) => <span className={`badge badge-${status}`}>{label || status}</span>;

const HEX6 = /^#[0-9a-f]{6}$/i;

interface ColorFieldProps {
  label?: ReactNode;
  value?: string | null;
  placeholder?: string;
  onChange: (value: string) => void;
  overridden?: boolean;
  ariaLabel?: string;
  children?: ReactNode;
}

// ColorField is a color picker beside its #rrggbb text (Appearance, tags):
// empty = the placeholder's color; children go after the text (reset...).
export const ColorField = ({ label, value, placeholder, onChange, overridden, ariaLabel, children }: ColorFieldProps) => {
  const id = useId();
  const own = (value || "").trim();
  const shown = own || placeholder || "#000000";
  return (
    <div className={`color-field ${overridden ?? own ? "is-overridden" : ""}`}>
      <input type="color" aria-label={ariaLabel || (typeof label === "string" ? label : undefined)} value={HEX6.test(shown) ? shown : "#000000"} onChange={(e) => onChange(e.target.value)} />
      <div className="color-field-main">
        <label htmlFor={id}>{label}</label>
        <div className="row">
          <input id={id} className="input input-sm mono" value={value || ""} placeholder={placeholder || ""} onChange={(e) => onChange(e.target.value)} spellCheck={false} />
          {children}
        </div>
      </div>
    </div>
  );
};

// textOn is black or white, whichever reads better on a background color.
export const textOn = (hex?: string | null) => {
  if (!HEX6.test(hex || "")) return "#fff";
  const n = parseInt((hex || "").slice(1), 16);
  const lum = (0.299 * (n >> 16) + 0.587 * ((n >> 8) & 255) + 0.114 * (n & 255)) / 255;
  return lum > 0.62 ? "#111" : "#fff";
};

type Tag = Pick<TermRef, "name"> & Partial<TermRef>;

// TagBadge is one of the shop's tags in its color; with "to" it's a link to
// the tag's page (its products, pages and blog posts).
export const TagBadge = ({ tag, to, onClick, active }: { tag: Tag; to?: string; onClick?: () => void; active?: boolean }) => {
  const style: CSSProperties = { background: tag.color || "var(--c-primary)", color: textOn(tag.color) };
  const Icon = tagIcon(tag.icon);
  const label = (
    <>
      {Icon && <Icon aria-hidden="true" className="tag-badge-icon" />}
      {tag.name}
    </>
  );
  const cls = `tag-badge ${active === false ? "is-off" : active ? "is-active" : ""}`;
  if (to) {
    return (
      <Link to={to} className={cls} style={style}>
        {label}
      </Link>
    );
  }
  if (onClick) {
    return (
      <button type="button" className={cls} style={style} onClick={onClick} aria-pressed={active}>
        {label}
      </button>
    );
  }
  return (
    <span className={cls} style={style}>
      {label}
    </span>
  );
};

// TagBadges is a row of them (nothing when empty).
export const TagBadges = <T extends Tag>({ tags, linkOf, className = "" }: { tags?: T[] | null; linkOf?: (tag: T) => string; className?: string }) =>
  tags?.length ? (
    <div className={`tag-badges ${className}`}>
      {tags.map((x) => (
        <TagBadge key={x.id} tag={x} to={linkOf ? linkOf(x) : undefined} />
      ))}
    </div>
  ) : null;
