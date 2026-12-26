import { useMemo, useState } from "react";
import { FiChevronLeft, FiChevronRight } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";

// Days are "2026-12-24" strings (no timezone: calendar days).
export const ymd = (d: Date) => `${d.getUTCFullYear()}-${String(d.getUTCMonth() + 1).padStart(2, "0")}-${String(d.getUTCDate()).padStart(2, "0")}`;
const parse = (s: string) => new Date(`${s}T00:00:00Z`);
const monthKey = (s: string) => s.slice(0, 7);

// MonthCalendar is a month grid (weeks start on Monday). from/to: the months
// that can be shown ("2026-12-01"…); disabled(day), dayClass(day),
// title(day): per day; onPick(day) on a click.
interface MonthCalendarProps {
  from: string;
  to: string;
  value?: string;
  onPick: (day: string) => void;
  disabled?: (day: string) => boolean;
  dayClass?: (day: string) => string;
  title?: (day: string) => string | undefined;
  label: string;
  className?: string;
}

const MonthCalendar = ({ from, to, value, onPick, disabled = () => false, dayClass = () => "", title = () => undefined, label, className = "" }: MonthCalendarProps) => {
  const { locale, t } = useI18n();
  const [month, setMonth] = useState<string>(monthKey(value || from));
  const intl = locale === "ar" ? "ar-TN" : locale;
  const weekdays = useMemo(
    () => Array.from({ length: 7 }, (_, i) => new Date(Date.UTC(2024, 0, 1 + i)).toLocaleDateString(intl, { weekday: "short", timeZone: "UTC" })),
    [intl]
  );
  const first = parse(`${month}-01`);
  const offset = (first.getUTCDay() + 6) % 7;
  const days = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  const cells = [...Array(offset).fill(null), ...Array.from({ length: days }, (_, i) => `${month}-${String(i + 1).padStart(2, "0")}`)];
  const shift = (n: number) => setMonth(ymd(new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + n, 1))).slice(0, 7));
  const canPrev = month > monthKey(from);
  const canNext = month < monthKey(to);
  return (
    <div className={`month-calendar ${className}`} role="group" aria-label={label}>
      <div className="month-calendar-head">
        <button type="button" className="icon-btn" onClick={() => shift(-1)} disabled={!canPrev} aria-label={t("calendar.previousMonth")}>
          <FiChevronLeft aria-hidden="true" />
        </button>
        <strong aria-live="polite">{first.toLocaleDateString(intl, { month: "long", year: "numeric", timeZone: "UTC" })}</strong>
        <button type="button" className="icon-btn" onClick={() => shift(1)} disabled={!canNext} aria-label={t("calendar.nextMonth")}>
          <FiChevronRight aria-hidden="true" />
        </button>
      </div>
      <div className="month-calendar-grid">
        {weekdays.map((w) => (
          <span key={w} className="month-calendar-weekday" aria-hidden="true">
            {w}
          </span>
        ))}
        {cells.map((d, i) =>
          d ? (
            <button
              key={d}
              type="button"
              className={`month-calendar-day ${value === d ? "is-selected" : ""} ${dayClass(d)}`}
              disabled={disabled(d)}
              aria-pressed={value === d}
              aria-label={parse(d).toLocaleDateString(intl, { weekday: "long", day: "numeric", month: "long", timeZone: "UTC" })}
              title={title(d)}
              onClick={() => onPick?.(d)}
            >
              {Number(d.slice(8))}
            </button>
          ) : (
            <span key={`e${i}`} />
          )
        )}
      </div>
    </div>
  );
};

export default MonthCalendar;
