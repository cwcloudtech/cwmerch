import { useEffect, useRef, useState } from "react";
import { FiMinus, FiPlus } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";

// TYPING_DELAY_MS: a typed quantity is applied once the visitor pauses, so
// "12" reprices the cart once, not for "1" then "12".
const TYPING_DELAY_MS = 500;

// QuantityStepper is a quantity field with − and + buttons. A field emptied
// (or holding something invalid) while typing changes nothing: only a valid
// quantity, between min and max, is applied; on leaving the field, an empty
// or invalid value goes back to the current quantity, and one above the
// maximum becomes the maximum. Removing a cart line is the trash button's job.
interface QuantityStepperProps {
  id: string;
  label: string;
  value: number;
  onChange: (quantity: number) => void;
  min?: number;
  max?: number | null;
  disabled?: boolean;
}

const QuantityStepper = ({ id, label, value, onChange, min = 1, max, disabled }: QuantityStepperProps) => {
  const { t } = useI18n();
  const [draft, setDraft] = useState(String(value));
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const top = max && max > 0 ? max : Infinity;

  // the quantity changed elsewhere (another tab, the server's limits)
  useEffect(() => setDraft(String(value)), [value]);
  useEffect(() => () => clearTimeout(timer.current), []);

  const parse = (v: string) => (/^\d+$/.test(String(v).trim()) ? Number(v) : NaN);
  const apply = (q: number) => {
    clearTimeout(timer.current);
    setDraft(String(q));
    if (q !== value) onChange(q);
  };

  const type = (v: string) => {
    setDraft(v);
    clearTimeout(timer.current);
    const q = parse(v);
    if (q >= min && q <= top) timer.current = setTimeout(() => apply(q), TYPING_DELAY_MS);
  };

  const leave = () => {
    const q = parse(draft);
    if (Number.isNaN(q) || q < min) apply(value);
    else apply(Math.min(q, top));
  };

  return (
    <span className="qty-stepper">
      {label && (
        <label htmlFor={id} className="sr-only">
          {label}
        </label>
      )}
      <button type="button" className="qty-btn" onClick={() => apply(Math.max(min, value - 1))} disabled={disabled || value <= min} aria-label={t("cart.decrease")}>
        <FiMinus aria-hidden="true" />
      </button>
      <input
        id={id}
        className="input qty-input"
        type="number"
        inputMode="numeric"
        min={min}
        max={top === Infinity ? undefined : top}
        step="1"
        value={draft}
        disabled={disabled}
        onChange={(e) => type(e.target.value)}
        onBlur={leave}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            leave();
          }
        }}
      />
      <button type="button" className="qty-btn" onClick={() => apply(Math.min(top, value + 1))} disabled={disabled || value >= top} aria-label={t("cart.increase")}>
        <FiPlus aria-hidden="true" />
      </button>
    </span>
  );
};

export default QuantityStepper;
