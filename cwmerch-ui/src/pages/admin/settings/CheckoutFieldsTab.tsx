import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiPlus, FiSave, FiTrash2 } from "react-icons/fi";
import { api } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useI18n } from "../../../i18n/I18nContext";
import { useShop } from "../../../context/ShopContext";
import { ErrorBox, SelectField, Spinner, TextField, Toggle } from "../../../components/ui";
import type { AddressField, CheckoutField, CheckoutFieldsResponse } from "../../../api/types";

type FieldRow = CheckoutField & { _id: string; _auto: boolean };

// the email and the country are always asked for and required
const LOCKED = ["email", "country"];

let seq = 0;
const withKeys = (fields: CheckoutField[] | undefined) => (fields || []).map((f) => ({ ...f, _id: `c${++seq}`, _auto: false }));
const withoutKeys = (fields: FieldRow[]) => fields.map(({ _id, _auto, ...f }) => ({ ...f, maxLength: Number(f.maxLength) || 0 }));

// keyOf turns a title into a meta key ("Message à joindre" -> message_a_joindre).
const keyOf = (label: string) =>
  label
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "_")
    .replace(/^_+|_+$/g, "")
    .slice(0, 40);

// AddressLayoutEditor edits one address layout ([{key, label, required,
// hidden}], in order). The delivery address has no email field.
const AddressLayoutEditor = ({ list, onChange, shipping = false }: { list: AddressField[]; onChange: (list: AddressField[]) => void; shipping?: boolean }) => {
  const { t } = useI18n();
  const setAddr = (i: number, k: string) => (v: any) =>
    onChange(
      list.map((f, j) => {
        if (j !== i) return f;
        const out = { ...f, [k]: v };
        if (k === "hidden" && v) out.required = false;
        return out;
      })
    );
  const moveAddr = (i: number, d: number) => {
    const out = [...list];
    [out[i], out[i + d]] = [out[i + d], out[i]];
    onChange(out);
  };
  return (
    <ul className={`plain-list stack-sm address-fields-admin${shipping ? " address-fields-admin-shipping" : ""}`}>
      {list.map((f, i) =>
        shipping && f.key === "email" ? null : (
          <li key={f.key} className={`card address-field-row address-field-row-${f.key}`}>
            <div className="row wrap">
              <strong className="address-field-name">{t(`address.${f.key}`)}</strong>
              <TextField className="grow" label={t("checkoutFields.addressLabel")} placeholder={t(`address.${f.key}`)} value={f.label || ""} onChange={setAddr(i, "label")} maxLength={120} />
              <Toggle checked={!f.hidden} onChange={(v) => setAddr(i, "hidden")(!v)} label={t("checkoutFields.shown")} disabled={LOCKED.includes(f.key)} />
              <Toggle checked={!!f.required} onChange={setAddr(i, "required")} label={t("checkoutFields.required")} disabled={LOCKED.includes(f.key) || f.hidden} />
              <button type="button" className="icon-btn" onClick={() => moveAddr(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                <FiArrowUp aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn" onClick={() => moveAddr(i, 1)} disabled={i === list.length - 1} aria-label={t("common.moveDown")}>
                <FiArrowDown aria-hidden="true" />
              </button>
            </div>
            {LOCKED.includes(f.key) && <p className="muted small">{t(shipping ? "checkoutFields.countryLockedHint" : "checkoutFields.lockedHint")}</p>}
            {f.key === "state" && <p className="muted small">{t("checkoutFields.stateHint")}</p>}
            {f.key === "phone" && <p className="muted small">{t("checkoutFields.phoneHint")}</p>}
          </li>
        )
      )}
    </ul>
  );
};

// Settings > Checkout fields: extra fields of the checkout form ("Message to
// go with the bouquet"…), saved with the order and shown in the back office,
// the customer's order, the emails and the invoice / purchase order.
const CheckoutFieldsTab = () => {
  const { t, errMsg } = useI18n();
  const { reload } = useShop();
  const { data, loading, error } = useAsync(async () => (await api.get<CheckoutFieldsResponse>("/v1/admin/checkout-fields/")).data, [], null);
  const [fields, setFields] = useState<{ _id: string; _auto: boolean; key: string; label: string; placeholder?: string; type: string; required: boolean; maxLength: number }[] | { _id: string; _auto: boolean; key: string; label: string; placeholder: string; type: string; required: boolean; maxLength: number }[]>([]);
  const [address, setAddress] = useState<AddressField[]>([]);
  // the delivery address's own layout (null = the same as the billing one)
  const [shippingAddress, setShippingAddress] = useState<null | AddressField[]>(null);
  const [phoneValidation, setPhoneValidation] = useState("basic");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!data) return;
    setFields(withKeys(data.fields));
    setAddress(data.address || []);
    setShippingAddress(data.shippingAddress || null);
    setPhoneValidation(data.phoneValidation || "basic");
  }, [data]);

  if (loading) return <Spinner />;

  const set = (i: number, k: string) => (v: any) =>
    setFields((fs) =>
      fs.map((f, j) => {
        if (j !== i) return f;
        const out = { ...f, [k]: v };
        // a new field's key follows its title until it is typed by hand
        if (k === "label" && f._auto) out.key = keyOf(v);
        if (k === "key") out._auto = false;
        return out;
      })
    );
  const move = (i: number, d: number) =>
    setFields((fs) => {
      const out = [...fs];
      [out[i], out[i + d]] = [out[i + d], out[i]];
      return out;
    });
  const add = () => setFields((fs) => [...fs, { _id: `c${++seq}`, _auto: true, key: "", label: "", placeholder: "", type: "textarea", required: false, maxLength: 500 }]);

  const save = async () => {
    setBusy(true);
    try {
      const res = await api.put<CheckoutFieldsResponse>("/v1/admin/checkout-fields/", { fields: withoutKeys(fields), address, shippingAddress: shippingAddress || [], phoneValidation });
      setFields(withKeys(res.data.fields));
      setAddress(res.data.address || []);
      setShippingAddress(res.data.shippingAddress || null);
      setPhoneValidation(res.data.phoneValidation || "basic");
      reload?.();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack checkout-fields-admin">
      <ErrorBox error={error} />
      <section className="stack">
        <h3>{t("checkoutFields.addressTitle")}</h3>
        <p className="muted">{t("checkoutFields.addressIntro")}</p>
        <h4>{t(shippingAddress ? "checkoutFields.billingTitle" : "checkoutFields.bothTitle")}</h4>
        <AddressLayoutEditor list={address} onChange={setAddress} />
        <Toggle
          checked={!!shippingAddress}
          onChange={(v) => setShippingAddress(v ? address.map((f) => ({ ...f })) : null)}
          label={t("checkoutFields.ownShipping")}
          hint={t("checkoutFields.ownShippingHint")}
        />
        {shippingAddress && (
          <>
            <h4>{t("checkoutFields.shippingTitle")}</h4>
            <AddressLayoutEditor list={shippingAddress} onChange={setShippingAddress} shipping />
          </>
        )}
        <SelectField
          label={t("checkoutFields.phoneValidation")}
          hint={t(`checkoutFields.phoneValidations.${phoneValidation}Hint`)}
          value={phoneValidation}
          onChange={setPhoneValidation}
          options={["basic", "international"].map((x) => ({ value: x, label: t(`checkoutFields.phoneValidations.${x}`) }))}
        />
        <p className="muted small">{t("checkoutFields.cssHint")}</p>
      </section>
      <h3>{t("checkoutFields.extraTitle")}</h3>
      <p className="muted">{t("checkoutFields.intro")}</p>
      {fields.length === 0 && <p className="muted">{t("checkoutFields.none")}</p>}
      <ul className="plain-list stack">
        {fields.map((f, i) => (
          <li key={f._id} className="card checkout-field-row">
            <div className="form-grid">
              <TextField label={t("checkoutFields.label")} value={f.label} onChange={set(i, "label")} maxLength={120} required />
              <TextField label={t("checkoutFields.placeholder")} value={f.placeholder || ""} onChange={set(i, "placeholder")} maxLength={200} />
              <SelectField
                label={t("checkoutFields.type")}
                value={f.type}
                onChange={set(i, "type")}
                options={["textarea", "text"].map((x) => ({ value: x, label: t(`checkoutFields.types.${x}`) }))}
              />
              <TextField label={t("checkoutFields.maxLength")} type="number" min={1} max={2000} value={String(f.maxLength || "")} onChange={set(i, "maxLength")} />
              <TextField label={t("checkoutFields.key")} hint={t("checkoutFields.keyHint")} value={f.key} onChange={set(i, "key")} maxLength={64} required />
            </div>
            <div className="row wrap">
              <Toggle checked={!!f.required} onChange={set(i, "required")} label={t("checkoutFields.required")} />
              <span className="spacer" />
              <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                <FiArrowUp aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={i === fields.length - 1} aria-label={t("common.moveDown")}>
                <FiArrowDown aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn danger" onClick={() => setFields((fs) => fs.filter((_, j) => j !== i))} aria-label={t("common.delete")}>
                <FiTrash2 aria-hidden="true" />
              </button>
            </div>
          </li>
        ))}
      </ul>
      <div className="row wrap">
        <button type="button" className="btn btn-secondary" onClick={add} disabled={busy}>
          <FiPlus aria-hidden="true" /> {t("checkoutFields.add")}
        </button>
        <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
      <p className="muted small">{t("checkoutFields.invoiceHint")}</p>
    </div>
  );
};

export default CheckoutFieldsTab;
