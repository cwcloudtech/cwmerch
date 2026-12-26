import type { Draft } from "../../../lib/util";
import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiSave, FiX } from "react-icons/fi";
import { api } from "../../../api/client";
import { useI18n } from "../../../i18n/I18nContext";
import { useShop } from "../../../context/ShopContext";
import { TextField, Toggle } from "../../../components/ui";
import MonthCalendar, { ymd } from "../../../components/MonthCalendar";
import type { DeliveryCalendar, DeliveryCalendarSettings } from "../../../api/types";

const WEEKDAYS = [1, 2, 3, 4, 5, 6, 0];

// DeliveryCalendarCard (Settings > Shipping): the delivery date the customer
// picks at checkout: closed weekdays, same day cut-off, booking horizon and
// days opened or closed exceptionally (a click in the calendar). No quota.
const DeliveryCalendarCard = () => {
  const { t, locale, errMsg, formatDate } = useI18n();
  const { reload } = useShop();
  const [cal, setCal] = useState<Draft<DeliveryCalendar> | null>(null);
  const [meta, setMeta] = useState<{ today: string; available: string[] }>({ today: "", available: [] });
  const [busy, setBusy] = useState(false);
  const apply = (data: DeliveryCalendarSettings) => {
    setCal({ ...data.calendar, minDays: data.calendar.minDays || 0 });
    setMeta({ today: data.today, available: data.available || [] });
  };
  useEffect(() => {
    api.get<DeliveryCalendarSettings>("/v1/admin/delivery-calendar").then(({ data }) => apply(data)).catch(() => {});
  }, []);
  if (!cal) return null;

  const intl = locale === "ar" ? "ar-TN" : locale;
  const set = (k: string) => (v: any) => setCal((c) => c && { ...c, [k]: v });
  const closedDay = (d: string) => cal.closedWeekdays.includes(new Date(`${d}T00:00:00Z`).getUTCDay());
  const toggleWeekday = (w: number, on: boolean) => set("closedWeekdays")(on ? cal.closedWeekdays.filter((x) => x !== w) : [...cal.closedWeekdays, w]);
  // a click flips the day against its default (its weekday): open ↔ closed
  const pick = (d: string) =>
    setCal((c) => {
      if (!c) return c;
      const open = c.openDates.filter((x) => x !== d);
      const closed = c.closedDates.filter((x) => x !== d);
      const wasException = open.length !== c.openDates.length || closed.length !== c.closedDates.length;
      if (wasException) return { ...c, openDates: open, closedDates: closed };
      return closedDay(d) ? { ...c, openDates: [...open, d].sort() } : { ...c, closedDates: [...closed, d].sort() };
    });
  const isOpen = (d: string) => cal.openDates.includes(d) || (!closedDay(d) && !cal.closedDates.includes(d));
  const today = meta.today || ymd(new Date());
  const last = ymd(new Date(Date.parse(`${today}T00:00:00Z`) + (Number(cal.maxDays) || 60) * 86400000));
  const long = (d: string) => formatDate(`${d}T00:00:00`, { weekday: "short", day: "numeric", month: "short", year: "numeric" });

  const save = async () => {
    setBusy(true);
    try {
      const { data } = await api.put<DeliveryCalendarSettings>("/v1/admin/delivery-calendar", { ...cal, minDays: Number(cal.minDays) || 0, maxDays: Number(cal.maxDays) || 60 });
      apply(data);
      reload?.();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="card stack delivery-calendar-card">
      <h2>{t("deliveryCalendar.title")}</h2>
      <p className="muted small">{t("deliveryCalendar.intro")}</p>
      <Toggle checked={cal.enabled} onChange={set("enabled")} label={t("deliveryCalendar.enabled")} />
      <Toggle checked={cal.required} onChange={set("required")} label={t("deliveryCalendar.required")} disabled={!cal.enabled} />
      <TextField label={t("deliveryCalendar.label")} hint={t("deliveryCalendar.labelHint")} value={cal.label} onChange={set("label")} maxLength={100} />
      <fieldset className="delivery-weekdays">
        <legend>{t("deliveryCalendar.weekdays")}</legend>
        {WEEKDAYS.map((w) => (
          <label key={w} className="delivery-check">
            <input type="checkbox" checked={!cal.closedWeekdays.includes(w)} onChange={(e) => toggleWeekday(w, e.target.checked)} />
            <span>{new Date(Date.UTC(2024, 0, w === 0 ? 7 : w)).toLocaleDateString(intl, { weekday: "long", timeZone: "UTC" })}</span>
          </label>
        ))}
      </fieldset>
      <div className="form-grid">
        <TextField
          label={t("deliveryCalendar.cutoff")}
          hint={t("deliveryCalendar.cutoffHint")}
          type="time"
          value={cal.sameDayCutoff}
          onChange={set("sameDayCutoff")}
        />
        <TextField label={t("deliveryCalendar.minDays")} hint={t("deliveryCalendar.minDaysHint")} type="number" min={0} max={60} value={String(cal.minDays)} onChange={set("minDays")} />
        <TextField label={t("deliveryCalendar.maxDays")} hint={t("deliveryCalendar.maxDaysHint")} type="number" min={1} max={366} value={String(cal.maxDays)} onChange={set("maxDays")} />
      </div>
      <div>
        <h3>{t("deliveryCalendar.exceptions")}</h3>
        <p className="muted small">{t("deliveryCalendar.exceptionsHint")}</p>
        <MonthCalendar
          from={today}
          to={last}
          label={t("deliveryCalendar.exceptions")}
          disabled={(d) => d < today || d > last}
          dayClass={(d) =>
            `${isOpen(d) ? "is-available" : "is-closed"} ${cal.openDates.includes(d) || cal.closedDates.includes(d) ? "is-exception" : ""}`
          }
          title={(d) => (cal.openDates.includes(d) ? t("deliveryCalendar.openException") : cal.closedDates.includes(d) ? t("deliveryCalendar.closedException") : undefined)}
          onPick={pick}
        />
        <div className="delivery-exceptions small">
          {cal.openDates.map((d) => (
            <span key={d} className="badge badge-completed">
              {t("deliveryCalendar.openOn", { date: long(d) })}{" "}
              <button type="button" className="icon-btn" onClick={() => pick(d)} aria-label={t("common.delete")}>
                <FiX aria-hidden="true" />
              </button>
            </span>
          ))}
          {cal.closedDates.map((d) => (
            <span key={d} className="badge badge-cancelled">
              {t("deliveryCalendar.closedOn", { date: long(d) })}{" "}
              <button type="button" className="icon-btn" onClick={() => pick(d)} aria-label={t("common.delete")}>
                <FiX aria-hidden="true" />
              </button>
            </span>
          ))}
        </div>
      </div>
      {cal.enabled && meta.available.length > 0 && <p className="muted small">{t("deliveryCalendar.nextDay", { date: long(meta.available[0]) })}</p>}
      <div>
        <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </section>
  );
};

export default DeliveryCalendarCard;
