import { Fragment, type ReactNode, useEffect } from "react";
import { useShop } from "../context/ShopContext";
import { useI18n } from "../i18n/I18nContext";
import { Field, TextField } from "./ui";
import { Select } from "./Select";
import type { Address, AddressField, Country, State } from "../api/types";

// The standard fields in their usual order, and those required by default
// (the shop's layout, Settings > Checkout fields, may change both).
const DEFAULT_ORDER = ["firstName", "lastName", "company", "country", "address1", "address2", "postcode", "city", "state", "email", "phone"];
const DEFAULT_REQUIRED = ["firstName", "lastName", "country", "address1", "postcode", "city", "email"];

export const EMPTY_ADDRESS: Address = {
  firstName: "",
  lastName: "",
  company: "",
  address1: "",
  address2: "",
  city: "",
  state: "",
  postcode: "",
  country: "",
  email: "",
  phone: "",
};

// AddressForm edits an Address. `countries` defaults to the shop's selling
// countries ([{code, name, states}]); the state becomes a select when the
// country has states.
// phoneRequired / phoneHint / phoneError: checkout with phone confirmation.
// allowedStates: "<country>:<code>" the shop delivers to (the delivery
// address of the checkout); a country with none listed is not restricted.
// layout: the shop's address fields ([{key, label, required, hidden}], in
// order; the checkout). Each field has the classes address-field and
// address-field-<key>, the form address-form and address-form-<idPrefix>.
interface AddressFormProps {
  value: Partial<Address> | null;
  onChange: (value: Address) => void;
  withEmail?: boolean;
  countries?: Country[];
  required?: boolean;
  idPrefix?: string;
  phoneRequired?: boolean;
  phoneHint?: ReactNode;
  phoneError?: ReactNode;
  allowedStates?: string[];
  layout?: AddressField[];
}

const AddressForm = ({ value, onChange, withEmail = false, countries: countriesProp, required = true, idPrefix = "addr", phoneRequired = false, phoneHint, phoneError, allowedStates, layout }: AddressFormProps) => {
  const { t } = useI18n();
  const shop = useShop();
  const countries = countriesProp || shop.countries;
  const a = { ...EMPTY_ADDRESS, ...(value || {}) };
  const country = countries.find((c) => c.code === a.country);
  const restricted = (allowedStates || []).filter((v) => v.startsWith(`${a.country}:`)).map((v) => v.slice(a.country.length + 1));
  const allStates = country?.states || [];
  const states = restricted.length > 0 ? allStates.filter((s) => restricted.includes(s.code)) : allStates;
  // only one country: it is set and cannot be changed
  const single = countries.length === 1 ? countries[0].code : "";
  useEffect(() => {
    if (single && a.country !== single) onChange({ ...a, country: single, state: "" });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [single, a.country]);
  const set = (key: string) => (v: any) => {
    const next = { ...a, [key]: v, ...(key === "country" ? { state: "" } : {}) };
    // the state follows the postcode when the country's states say how
    // (French departments...), unless it was chosen by hand
    if (key === "postcode") {
      const before = stateFromPostcode(allStates, a.postcode);
      const now = stateFromPostcode(allStates, v);
      if (now && (!a.state || a.state === before)) next.state = now;
    }
    onChange(next);
  };
  const regions = [...new Set(states.map((s) => s.region || ""))];
  const stateOption = (s: State) => (
    <option key={s.code} value={s.code}>
      {s.name}
    </option>
  );

  // the shop's layout (Settings > Checkout fields): order, shown, required,
  // title; without one, the usual order and requirements
  const conf: Record<string, AddressField> = {};
  (layout || []).forEach((f) => {
    conf[f.key] = f;
  });
  const order = layout?.length ? layout.map((f) => f.key) : DEFAULT_ORDER;
  const shown = (key: string) => !conf[key]?.hidden;
  const req = (key: string) => (conf[key] ? !!conf[key].required : DEFAULT_REQUIRED.includes(key)) && required;
  const label = (key: string, i18n: string) => conf[key]?.label || t(i18n);
  const cls = (key: string, extra = "") => `address-field address-field-${key}${extra ? ` ${extra}` : ""}`;
  // the delivery is limited to some states: the state is asked for and required
  const stateRequired = restricted.length > 0 || (!!conf.state?.required && required);

  const render: Record<string, () => ReactNode> = {
    firstName: () => <TextField className={cls("firstName")} label={label("firstName", "address.firstName")} value={a.firstName} onChange={set("firstName")} required={req("firstName")} autoComplete={`${idPrefix} given-name`} />,
    lastName: () => <TextField className={cls("lastName")} label={label("lastName", "address.lastName")} value={a.lastName} onChange={set("lastName")} required={req("lastName")} autoComplete={`${idPrefix} family-name`} />,
    company: () => <TextField className={cls("company", "span-2")} label={label("company", "address.company")} value={a.company} onChange={set("company")} required={req("company")} autoComplete={`${idPrefix} organization`} />,
    country: () => (
      <Field className={cls("country", "span-2")} label={label("country", "address.country")} required={required && !single}>
        {(id) =>
          single ? (
            // one country only: shown as is, nothing to choose
            <input id={id} className="input address-country-fixed" value={countries[0].name} readOnly />
          ) : (
          <Select id={id} className="input" value={a.country} onChange={(v) => set("country")(v)} required={required} autoComplete={`${idPrefix} country`}>
            <option value="">{t("address.selectCountry")}</option>
            {countries.map((c) => (
              <option key={c.code} value={c.code}>
                {c.name}
              </option>
            ))}
          </Select>
          )
        }
      </Field>
    ),
    address1: () => <TextField className={cls("address1", "span-2")} label={label("address1", "address.address1")} value={a.address1} onChange={set("address1")} required={req("address1")} autoComplete={`${idPrefix} address-line1`} />,
    address2: () => <TextField className={cls("address2", "span-2")} label={label("address2", "address.address2")} value={a.address2} onChange={set("address2")} required={req("address2")} autoComplete={`${idPrefix} address-line2`} />,
    postcode: () => <TextField className={cls("postcode")} label={label("postcode", "address.postcode")} value={a.postcode} onChange={set("postcode")} required={req("postcode")} autoComplete={`${idPrefix} postal-code`} />,
    city: () => <TextField className={cls("city")} label={label("city", "address.city")} value={a.city} onChange={set("city")} required={req("city")} autoComplete={`${idPrefix} address-level2`} />,
    state: () =>
      states.length > 0 ? (
        <Field className={cls("state", "span-2")} label={label("state", "address.state")} required={stateRequired}>
          {(id) => (
            <Select id={id} className="input" value={a.state} onChange={(v) => set("state")(v)} required={stateRequired}>
              <option value="">{t("address.selectState")}</option>
              {regions.length > 1 || regions[0]
                ? regions.map((r) => (
                    <optgroup key={r || "-"} label={r || t("address.otherStates")}>
                      {states.filter((s) => (s.region || "") === r).map(stateOption)}
                    </optgroup>
                  ))
                : states.map(stateOption)}
            </Select>
          )}
        </Field>
      ) : (
        !country?.hideState && <TextField className={cls("state", "span-2")} label={label("state", "address.state")} value={a.state} onChange={set("state")} />
      ),
    email: () =>
      withEmail && <TextField className={cls("email")} label={label("email", "address.email")} type="email" value={a.email} onChange={set("email")} required={required} autoComplete="email" />,
    // the billing phone sits beside the email; the delivery one (the
    // recipient's) takes the whole row — both show "required" and the
    // server's error under the field
    phone: () => (
      <>
        <TextField
          className={cls("phone", withEmail ? "" : "span-2")}
          label={label("phone", "address.phone")}
          type="tel"
          value={a.phone}
          onChange={set("phone")}
          autoComplete={withEmail ? "tel" : `${idPrefix} tel`}
          required={phoneRequired || req("phone")}
          hint={phoneError ? undefined : phoneHint}
          aria-invalid={phoneError ? true : undefined}
          aria-describedby={phoneError ? `${idPrefix}-phone-error` : undefined}
        />
        {phoneError && (
          <p id={`${idPrefix}-phone-error`} className="field-error address-field-phone-error span-2" role="alert">
            {phoneError}
          </p>
        )}
      </>
    ),
  };

  return (
    <div className={`form-grid address-form address-form-${idPrefix}`}>
      {order
        .filter((key) => render[key] && (shown(key) || (key === "state" && restricted.length > 0) || (key === "phone" && phoneRequired)))
        .map((key) => (
          <Fragment key={key}>{render[key]()}</Fragment>
        ))}
    </div>
  );
};

// stateFromPostcode is the state whose postcode prefix is the longest match.
export const stateFromPostcode = (states: State[], postcode: string) => {
  const pc = (postcode || "").replace(/\s/g, "").toUpperCase();
  let best = "";
  let len = 0;
  if (!pc) return "";
  for (const s of states || []) {
    for (const p of s.postcodes || []) {
      if (p.length > len && pc.startsWith(p)) {
        best = s.code;
        len = p.length;
      }
    }
  }
  return best;
};

export const AddressView = ({ address }: { address: Partial<Address> | null }) => {
  const { countryName, stateName } = useShop();
  const { t } = useI18n();
  const a = address || {};
  const lines = [
    [a.firstName, a.lastName].filter(Boolean).join(" "),
    a.company,
    a.address1,
    a.address2,
    [a.postcode, a.city].filter(Boolean).join(" "),
    stateName(a.country, a.state),
    countryName(a.country),
  ].filter(Boolean);
  if (lines.length === 0 && !a.email && !a.phone) return <p className="muted">{t("address.none")}</p>;
  return (
    <address className="address">
      {lines.map((l, i) => (
        <span key={i}>
          {l}
          <br />
        </span>
      ))}
      {a.email && (
        <span>
          <a href={`mailto:${a.email}`}>{a.email}</a>
          <br />
        </span>
      )}
      {a.phone && <span dir="ltr">{a.phone}</span>}
    </address>
  );
};

export default AddressForm;
