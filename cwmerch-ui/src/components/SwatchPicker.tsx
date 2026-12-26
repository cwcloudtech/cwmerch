import { useId } from "react";
import { useI18n } from "../i18n/I18nContext";

// swatchBackground: one shade, or two halves for a two-tone.
const swatchBackground = (colors: string[]) => (colors.length > 1 ? `linear-gradient(135deg, ${colors[0]} 50%, ${colors[1]} 50%)` : colors[0]);

// Swatch is a round sample of a color.
export const Swatch = ({ colors }: { colors: string[] }) => <span className="swatch-dot" style={{ background: swatchBackground(colors) }} aria-hidden="true" />;

// SwatchPicker chooses a product's option among its colors (native radio
// buttons: arrow keys, screen readers). An option without a shade is a button
// with its name. One that doesn't go with the other choices is crossed out
// but can still be picked: the page then says the combination doesn't exist.
interface SwatchPickerProps {
  label: string;
  options: string[];
  swatches: { [x: string]: string[] };
  value: string;
  onChange: (option: string) => void;
  isAvailable: (option: string) => boolean;
}

const SwatchPicker = ({ label, options, swatches, value, onChange, isAvailable }: SwatchPickerProps) => {
  const { t } = useI18n();
  const name = useId();
  return (
    <fieldset className="swatch-picker">
      <legend className="field-label">
        {label}
        {value ? <span className="swatch-value"> : {value}</span> : <span className="sr-only"> ({t("product.chooseOption")})</span>}
      </legend>
      <div className="swatch-options">
        {options.map((o) => {
          const colors = swatches[o];
          const available = isAvailable(o);
          return (
            <label key={o} className={`swatch ${colors ? "" : "swatch-text"} ${value === o ? "is-active" : ""} ${available ? "" : "is-unavailable"}`} title={available ? o : `${o} – ${t("product.optionUnavailable")}`}>
              <input type="radio" className="sr-only" name={name} value={o} checked={value === o} onChange={() => onChange(o)} />
              {colors ? (
                <>
                  <Swatch colors={colors} />
                  <span className="sr-only">{o}</span>
                </>
              ) : (
                o
              )}
              {!available && <span className="sr-only"> – {t("product.optionUnavailable")}</span>}
            </label>
          );
        })}
      </div>
    </fieldset>
  );
};

export default SwatchPicker;
