import MonthCalendar from "./MonthCalendar";
import { useI18n } from "../i18n/I18nContext";
import type { PublicDeliveryCalendar } from "../api/types";

// DeliveryDatePicker: the checkout's delivery calendar, only the days the
// shop offers (settings.deliveryCalendar.dates) can be picked.
interface DeliveryDatePickerProps {
  calendar: PublicDeliveryCalendar;
  value: string;
  onChange: (value: string | ((prevState: string) => string)) => void;
}

const DeliveryDatePicker = ({ calendar, value, onChange }: DeliveryDatePickerProps) => {
  const { t, formatDate } = useI18n();
  const dates = calendar?.dates || [];
  const label = calendar?.label || t("checkout.deliveryDate");
  const offered = new Set(dates);
  return (
    <section className="card checkout-delivery-date">
      <h2>
        {label}
        {calendar.required ? <span className="required" aria-hidden="true"> *</span> : <span className="muted small"> ({t("checkout.optional")})</span>}
      </h2>
      {dates.length === 0 ? (
        <p className="muted">{t("checkout.noDeliveryDate")}</p>
      ) : (
        <>
          <MonthCalendar
            from={dates[0]}
            to={dates[dates.length - 1]}
            value={value}
            label={label}
            disabled={(d) => !offered.has(d)}
            dayClass={(d) => (offered.has(d) ? "is-available" : "")}
            onPick={(d) => onChange(value === d && !calendar.required ? "" : d)}
          />
          <p className="small checkout-delivery-date-chosen" aria-live="polite">
            {value ? (
              <>
                {t("checkout.deliveryDateChosen")} <strong>{formatDate(`${value}T00:00:00`, { weekday: "long", day: "numeric", month: "long", year: "numeric" })}</strong>
              </>
            ) : (
              <span className="muted">{t("checkout.pickDeliveryDate")}</span>
            )}
          </p>
        </>
      )}
    </section>
  );
};

export default DeliveryDatePicker;
