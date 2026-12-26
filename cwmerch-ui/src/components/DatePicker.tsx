import { type CSSProperties, type KeyboardEvent as ReactKeyboardEvent, useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { FiCalendar, FiChevronLeft, FiChevronRight, FiX } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";

// DatePicker picks a day ("YYYY-MM-DD", "" = none) in a calendar that opens
// under the field (the same panel as Select): month navigation, week days in
// the user's language, quick choices (in 30 days, 90 days, a year), days
// before min disabled, keyboard (arrows, Page Up/Down, Home/End, Enter,
// Escape) and right-to-left languages.

const pad = (n: number) => String(n).padStart(2, "0");
export const isoOf = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
const parse = (s: string | undefined) => {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s || "");
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : null;
};
const addDays = (d: Date, n: number) => new Date(d.getFullYear(), d.getMonth(), d.getDate() + n);
const addMonths = (d: Date, n: number) => {
  const last = new Date(d.getFullYear(), d.getMonth() + n + 1, 0).getDate();
  return new Date(d.getFullYear(), d.getMonth() + n, Math.min(d.getDate(), last));
};
// the theme's variables, copied onto the panel (it is rendered in <body>,
// outside the themed storefront / back office)
const THEME_VARS = ["--c-card", "--c-surface", "--c-border", "--c-text", "--c-muted", "--c-primary", "--c-primary-text", "--c-radius", "--c-bg", "--c-danger"];

// the first day of the week: Sunday in English, Saturday in Arabic, else Monday
const weekStart = (locale: string) => (locale === "en" ? 0 : locale === "ar" ? 6 : 1);

interface DatePickerProps {
  label: string;
  hint?: string;
  value: string;
  onChange: (expiresAt: string) => void;
  min?: string;
  placeholder?: string;
  clearable?: boolean;
  presets?: boolean;
  id?: string;
}

const DatePicker = ({ label, hint, value, onChange, min, placeholder, clearable = true, presets = true, id: idProp }: DatePickerProps) => {
  const { t, locale } = useI18n();
  const autoId = useId();
  const id = idProp || autoId;
  const selected = parse(value);
  const minDate = parse(min);
  const today = useMemo(() => {
    const d = new Date();
    return new Date(d.getFullYear(), d.getMonth(), d.getDate());
  }, []);
  const [open, setOpen] = useState(false);
  const [focus, setFocus] = useState(selected || today); // the focused day
  const [pos, setPos] = useState<CSSProperties | null>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const intl = locale === "ar" ? "ar-TN" : locale === "fr" ? "fr-FR" : "en-GB";

  const disabled = (d: Date) => !!minDate && d < minDate;
  const place = () => {
    if (!trigger.current) return;
    const r = trigger.current.getBoundingClientRect();
    const width = 300;
    const left = Math.max(8, Math.min(r.left, window.innerWidth - width - 8));
    const below = window.innerHeight - r.bottom > 380;
    const cs = getComputedStyle(trigger.current);
    const vars: CSSProperties & Record<string, string> = { fontFamily: cs.fontFamily };
    THEME_VARS.forEach((v) => {
      const val = cs.getPropertyValue(v);
      if (val) vars[v] = val.trim();
    });
    setPos(below ? { ...vars, left, top: r.bottom + 4 } : { ...vars, left, bottom: window.innerHeight - r.top + 4 });
  };
  const show = () => {
    setFocus(selected || (minDate && minDate > today ? minDate : today));
    place();
    setOpen(true);
  };
  const close = (refocus = true) => {
    setOpen(false);
    if (refocus) trigger.current?.focus();
  };
  const pick = (d: Date) => {
    if (disabled(d)) return;
    onChange(isoOf(d));
    close();
  };

  useEffect(() => {
    if (!open) return undefined;
    const outside = (e: MouseEvent) => {
      if (!panel.current?.contains(e.target as Node) && !trigger.current?.contains(e.target as Node)) close(false);
    };
    const reflow = () => place();
    document.addEventListener("mousedown", outside);
    window.addEventListener("resize", reflow);
    window.addEventListener("scroll", reflow, true);
    return () => {
      document.removeEventListener("mousedown", outside);
      window.removeEventListener("resize", reflow);
      window.removeEventListener("scroll", reflow, true);
    };
  }, [open]);

  // keep the keyboard focus on the focused day
  useEffect(() => {
    if (open) panel.current?.querySelector<HTMLElement>(`[data-day="${isoOf(focus)}"]`)?.focus();
  }, [open, focus]);

  const onKey = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    const rtl = locale === "ar";
    const moves: Record<string, () => Date> = {
      ArrowLeft: () => addDays(focus, rtl ? 1 : -1),
      ArrowRight: () => addDays(focus, rtl ? -1 : 1),
      ArrowUp: () => addDays(focus, -7),
      ArrowDown: () => addDays(focus, 7),
      PageUp: () => addMonths(focus, e.shiftKey ? -12 : -1),
      PageDown: () => addMonths(focus, e.shiftKey ? 12 : 1),
      Home: () => addDays(focus, -((focus.getDay() - weekStart(locale) + 7) % 7)),
      End: () => addDays(focus, 6 - ((focus.getDay() - weekStart(locale) + 7) % 7)),
    };
    if (moves[e.key]) {
      e.preventDefault();
      setFocus(moves[e.key]());
    } else if (e.key === "Escape") {
      e.preventDefault();
      close();
    } else if (e.key === "Enter" || e.key === " ") {
      if ((e.target as HTMLElement)?.dataset?.day) {
        e.preventDefault();
        pick(focus);
      }
    }
  };

  // the month grid: 6 weeks from the week holding the 1st
  const first = new Date(focus.getFullYear(), focus.getMonth(), 1);
  const start = addDays(first, -((first.getDay() - weekStart(locale) + 7) % 7));
  const days = Array.from({ length: 42 }, (_, i) => addDays(start, i));
  const weekdays = Array.from({ length: 7 }, (_, i) =>
    new Intl.DateTimeFormat(intl, { weekday: "narrow" }).format(addDays(new Date(2024, 0, 7), weekStart(locale) + i))
  );
  const monthLabel = new Intl.DateTimeFormat(intl, { month: "long", year: "numeric" }).format(first);
  const shown = selected ? new Intl.DateTimeFormat(intl, { day: "numeric", month: "long", year: "numeric" }).format(selected) : "";
  const quick = [
    { key: "in30", date: addDays(today, 30) },
    { key: "in90", date: addDays(today, 90) },
    { key: "in1y", date: addMonths(today, 12) },
  ];

  return (
    <div className="field">
      {label && (
        <label htmlFor={id} className="field-label">
          {label}
        </label>
      )}
      <div className="datepicker">
        <button
          id={id}
          ref={trigger}
          type="button"
          className={`select-trigger datepicker-trigger ${shown ? "" : "is-placeholder"}`}
          aria-haspopup="dialog"
          aria-expanded={open}
          onClick={() => (open ? close() : show())}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" && !open) {
              e.preventDefault();
              show();
            }
          }}
        >
          <FiCalendar aria-hidden="true" className="datepicker-icon" />
          <span className="select-value">{shown || placeholder || t("datePicker.choose")}</span>
        </button>
        {clearable && value && (
          <button type="button" className="icon-btn datepicker-clear" onClick={() => onChange("")} aria-label={t("datePicker.clear")} title={t("datePicker.clear")}>
            <FiX />
          </button>
        )}
      </div>
      {hint && <p className="hint">{hint}</p>}
      {open &&
        pos &&
        createPortal(
          <div
            ref={panel}
            className="select-panel datepicker-panel"
            style={{ ...pos, width: 300 }}
            role="dialog"
            aria-modal="false"
            aria-label={label || t("datePicker.choose")}
            dir={locale === "ar" ? "rtl" : "ltr"}
            onKeyDown={onKey}
          >
            <div className="datepicker-head">
              <button type="button" className="icon-btn" onClick={() => setFocus(addMonths(focus, -1))} aria-label={t("datePicker.previousMonth")}>
                <FiChevronLeft className="flip-rtl" aria-hidden="true" />
              </button>
              <strong aria-live="polite">{monthLabel}</strong>
              <button type="button" className="icon-btn" onClick={() => setFocus(addMonths(focus, 1))} aria-label={t("datePicker.nextMonth")}>
                <FiChevronRight className="flip-rtl" aria-hidden="true" />
              </button>
            </div>
            <div className="datepicker-grid" role="grid">
              {weekdays.map((w, i) => (
                <span key={`w${i}`} className="datepicker-weekday" role="columnheader">
                  {w}
                </span>
              ))}
              {days.map((d) => {
                const iso = isoOf(d);
                const off = disabled(d);
                const classes = [
                  "datepicker-day",
                  d.getMonth() !== first.getMonth() ? "is-outside" : "",
                  iso === isoOf(today) ? "is-today" : "",
                  value === iso ? "is-selected" : "",
                ].join(" ");
                return (
                  <button
                    key={iso}
                    type="button"
                    role="gridcell"
                    data-day={iso}
                    className={classes}
                    disabled={off}
                    tabIndex={iso === isoOf(focus) ? 0 : -1}
                    aria-selected={value === iso}
                    aria-label={new Intl.DateTimeFormat(intl, { dateStyle: "full" }).format(d)}
                    onClick={() => pick(d)}
                  >
                    {d.getDate()}
                  </button>
                );
              })}
            </div>
            {presets && (
              <div className="datepicker-presets">
                {quick.map((q) => (
                  <button key={q.key} type="button" className="chip" disabled={disabled(q.date)} onClick={() => pick(q.date)}>
                    {t(`datePicker.${q.key}`)}
                  </button>
                ))}
                {clearable && (
                  <button
                    type="button"
                    className="chip"
                    onClick={() => {
                      onChange("");
                      close();
                    }}
                  >
                    {t("datePicker.none")}
                  </button>
                )}
              </div>
            )}
          </div>,
          document.body
        )}
    </div>
  );
};

export default DatePicker;
