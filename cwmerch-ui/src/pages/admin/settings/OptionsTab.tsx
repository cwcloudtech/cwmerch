import { type FormEvent, useEffect, useMemo, useState } from "react";
import { toast } from "react-toastify";
import { api } from "../../../api/client";
import { useShop } from "../../../context/ShopContext";
import { useI18n } from "../../../i18n/I18nContext";
import { ErrorBox, Field, Spinner, Toggle } from "../../../components/ui";
import TimezoneSelect from "../../../components/TimezoneSelect";
import { useAllCountries } from "../useAllCountries";
import { MultiSelect, Select } from "../../../components/Select";
import { FiSave } from "react-icons/fi";
import type { Country, SettingField } from "../../../api/types";

interface Settings {
  options: Record<string, any>;
  fields: SettingField[];
}
// a field of the form, with the headings and hints the UI adds
type FormField = SettingField & { description?: string; section?: string };

let cached: Settings | null = null;

// choicesOf accepts {value: label} or [{value, label}] or [value].
const choicesOf = (choices: any) => {
  if (!choices) return [];
  if (Array.isArray(choices)) return choices.map((c) => (typeof c === "object" ? { value: String(c.value ?? c.code ?? c.id), label: c.label ?? c.name ?? String(c.value) } : { value: String(c), label: String(c) }));
  return Object.entries(choices).map(([value, label]) => ({ value, label: String(label) }));
};

// A WooCommerce checkbox option is stored as "yes"/"no"; keep that wire type.
const isOn = (v: any) => v === true || v === "yes" || v === "1" || v === 1;
const toWire = (original: any, on: boolean) => (typeof original === "boolean" ? on : on ? "yes" : "no");

// Options explained in the UI's languages (the others keep WooCommerce's labels).
const TRANSLATED: Record<string, { label: string; hint: string; choices?: string }> = {
  timezone_string: { label: "settings.timezone", hint: "settings.fieldHints.timezone" },
  blogdescription: { label: "seo.vars.sitedesc", hint: "settings.fieldHints.blogdescription" },
  cwmerch_related_count: { label: "settings.relatedCount", hint: "settings.fieldHints.relatedCount" },
  cwmerch_catalog_sorts: { label: "settings.catalogSorts", hint: "settings.fieldHints.catalogSorts", choices: "shop.sort" },
  woocommerce_default_catalog_orderby: { label: "settings.defaultSort", hint: "settings.fieldHints.defaultSort", choices: "shop.sort" },
};

const OptionField = ({ field: raw, value, onChange, countries }: { field: FormField; value: any; onChange: (value: any) => void; countries: Country[] }) => {
  const { t } = useI18n();
  const tr = TRANSLATED[raw.name];
  const field = tr ? { ...raw, label: t(tr.label), description: raw.description || t(tr.hint) } : raw;
  // choices in the storefront's wording (tr.choices: their i18n prefix), in the field's order
  const choices = tr?.choices
    ? ["menu_order", "popularity", "rating", "date", "price", "price-desc"].filter((v) => field.choices?.[v]).map((v) => ({ value: v, label: t(`${tr.choices}.${v}`) }))
    : choicesOf(field.choices);
  const countryChoices = useMemo(() => {
    if (choices.length) return choices;
    const out: { value: string; label: string }[] = [];
    countries.forEach((c) => {
      if (c.states?.length) c.states.forEach((s) => out.push({ value: `${c.code}:${s.code}`, label: `${c.name} — ${s.name}` }));
      else out.push({ value: c.code, label: c.name });
    });
    return out;
  }, [choices, countries]);

  switch (field.type) {
    case "checkbox":
      return <Toggle checked={isOn(value)} onChange={(on) => onChange(toWire(value, on))} label={field.label} hint={field.description} />;
    case "textarea":
      return (
        <Field label={field.label} hint={field.description}>
          {(id) => <textarea id={id} className="input" rows={4} value={value ?? ""} onChange={(e) => onChange(e.target.value)} />}
        </Field>
      );
    case "timezone":
      return (
        <Field label={field.label} hint={field.description}>
          {(id) => <TimezoneSelect id={id} value={value} onChange={onChange} />}
        </Field>
      );
    case "number":
      return (
        <Field label={field.label} hint={field.description}>
          {(id) => <input id={id} className="input" type="number" value={value ?? ""} onChange={(e) => onChange(e.target.value)} />}
        </Field>
      );
    case "select":
    case "country":
    case "single_select_country":
      return (
        <Field label={field.label} hint={field.description}>
          {(id) => (
            <Select id={id} className="input" value={value ?? ""} onChange={(v) => onChange(v)}>
              <option value="">{t("settings.choose")}</option>
              {(field.type === "select" ? choices : countryChoices).map((c) => (
                <option key={c.value} value={c.value}>
                  {c.label}
                </option>
              ))}
            </Select>
          )}
        </Field>
      );
    case "multiselect":
    case "multi_select_countries": {
      const list = Array.isArray(value) ? value.map(String) : [];
      const opts = choices.length ? choices : countries.map((c) => ({ value: c.code, label: c.name }));
      return (
        <Field label={field.label} hint={field.description}>
          {(id) => (
            <MultiSelect id={id} className="input" value={list} onChange={(v) => onChange(v)}>
              {opts.map((c) => (
                <option key={c.value} value={c.value}>
                  {c.label}
                </option>
              ))}
            </MultiSelect>
          )}
        </Field>
      );
    }
    default:
      return (
        <Field label={field.label} hint={field.description}>
          {(id) => <input id={id} className="input" type="text" value={value ?? ""} onChange={(e) => onChange(e.target.value)} />}
        </Field>
      );
  }
};

// OptionsTab renders one settings group from GET /v1/admin/settings fields metadata.
const OptionsTab = ({ group }: { group: string }) => {
  const { t, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const countries = useAllCountries();
  const [data, setData] = useState<Settings | null>(cached);
  const [draft, setDraft] = useState<Record<string, any>>({});
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .get<Settings>("/v1/admin/settings")
      .then(({ data: d }) => {
        cached = d;
        setData(d);
      })
      .catch(setError);
  }, []);

  useEffect(() => setDraft({}), [group]);

  if (!data) return error ? <ErrorBox error={error} /> : <Spinner />;
  const fields: FormField[] = (data.fields || []).filter((f) => (f.group || "general") === group);
  const value = (name: string) => (name in draft ? draft[name] : data.options?.[name]);
  const dirty = Object.keys(draft).length > 0;

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const { data: saved } = await api.put<Settings>("/v1/admin/settings", { options: draft });
      const next = saved?.options ? { ...data, ...saved } : { ...data, options: { ...data.options, ...draft } };
      cached = next;
      setData(next);
      setDraft({});
      toast.success(t("admin.saved"));
      reloadShop();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  // Group consecutive fields under their optional `section` heading.
  const sections: { name: string; fields: FormField[] }[] = [];
  fields.forEach((f) => {
    const name = f.section || "";
    const last = sections[sections.length - 1];
    if (last && last.name === name) last.fields.push(f);
    else sections.push({ name, fields: [f] });
  });

  return (
    <form className="stack-lg" onSubmit={save}>
      {fields.length === 0 && <p className="muted">{t("settings.noFields")}</p>}
      {sections.map((s, i) => (
        <section key={i} className="card stack settings-section">
          {s.name && <h2>{s.name}</h2>}
          {s.fields.map((f) => (
            <OptionField key={f.name} field={f} value={value(f.name)} countries={countries} onChange={(v) => setDraft((d) => ({ ...d, [f.name]: v }))} />
          ))}
        </section>
      ))}
      {fields.length > 0 && (
        <div className="sticky-save">
          <button type="submit" className="btn btn-primary" disabled={busy || !dirty}>
            <FiSave aria-hidden="true" /> {t("common.saveChanges")}
          </button>
        </div>
      )}
    </form>
  );
};

export default OptionsTab;
