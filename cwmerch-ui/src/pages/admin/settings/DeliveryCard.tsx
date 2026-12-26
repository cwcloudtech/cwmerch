import { type ReactNode, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiSave } from "react-icons/fi";
import { api } from "../../../api/client";
import { useI18n } from "../../../i18n/I18nContext";
import { useShop } from "../../../context/ShopContext";
import { SelectField, TextField } from "../../../components/ui";
import type { Delivery } from "../../../api/types";

const Checkbox = ({ checked, onChange, label }: { checked: boolean; onChange: (on: boolean) => void; label: ReactNode | string }) => (
  <label className="delivery-check">
    <input type="checkbox" checked={!!checked} onChange={(e) => onChange(e.target.checked)} /> <span>{label}</span>
  </label>
);

// DeliveryCard (Settings > Shipping): deliver to some states only ("Greater
// Tunis": Tunis, Ariana, Ben Arous, La Manouba) and the notice shown under the
// checkout's delivery address. Stored by cwmerch (not in the WooCommerce
// zones), so a WordPress on the same database is not affected.
const DeliveryCard = () => {
  const { t, errMsg } = useI18n();
  const { countries, reload } = useShop();
  const withStates = (countries || []).filter((c) => (c.states || []).length > 0);
  const [delivery, setDelivery] = useState<null | { states: string[]; notice: string }>(null);
  const [country, setCountry] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .get<Delivery>("/v1/admin/delivery")
      .then(({ data }) => setDelivery({ states: data.states || [], notice: data.notice || "" }))
      .catch(() => setDelivery({ states: [], notice: "" }));
  }, []);
  // the country already restricted first, else the first one with states
  useEffect(() => {
    if (country || !delivery || !withStates.length) return;
    const restricted = withStates.find((c) => delivery.states.some((k) => k.startsWith(`${c.code}:`)));
    setCountry((restricted || withStates[0]).code);
  }, [country, delivery, withStates]);

  if (!delivery) return null;
  const current = withStates.find((c) => c.code === country);
  const has = (code: string) => delivery.states.includes(`${country}:${code}`);
  const toggle = (codes: string[], on: boolean) =>
    setDelivery((d) => {
      if (!d) return d;
      const keys = codes.map((c) => `${country}:${c}`);
      const rest = d.states.filter((k) => !keys.includes(k));
      return { ...d, states: on ? [...rest, ...keys] : rest };
    });
  const regions = current ? [...new Set(current.states.map((s) => s.region || ""))] : [];

  const save = async () => {
    setBusy(true);
    try {
      const { data } = await api.put<Delivery>("/v1/admin/delivery", delivery);
      setDelivery({ states: data.states || [], notice: data.notice || "" });
      reload?.();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const chosen = delivery.states.filter((k) => k.startsWith(`${country}:`)).length;
  return (
    <section className="card stack delivery-card">
      <h2>{t("delivery.title")}</h2>
      <p className="muted small">{t("delivery.intro")}</p>
      <TextField label={t("delivery.notice")} hint={t("delivery.noticeHint")} value={delivery.notice} onChange={(notice) => setDelivery((d) => d && { ...d, notice })} maxLength={500} />
      {withStates.length === 0 ? (
        <p className="muted">{t("delivery.noStates")}</p>
      ) : (
        <>
          <SelectField label={t("delivery.country")} value={country} onChange={setCountry} options={withStates.map((c) => ({ value: c.code, label: c.name }))} />
          <p className="muted small">{chosen ? t("delivery.restricted", { count: chosen }) : t("delivery.unrestricted")}</p>
          <div className="delivery-regions">
            {regions.map((r) => {
              const states = (current?.states || []).filter((s) => (s.region || "") === r);
              const all = states.every((s) => has(s.code));
              return (
                <fieldset key={r || "-"} className="delivery-region">
                  {r && <Checkbox checked={all} onChange={(on) => toggle(states.map((s) => s.code), on)} label={<strong>{r}</strong>} />}
                  <div className="delivery-states">
                    {states.map((s) => (
                      <Checkbox key={s.code} checked={has(s.code)} onChange={(on) => toggle([s.code], on)} label={s.name} />
                    ))}
                  </div>
                </fieldset>
              );
            })}
          </div>
        </>
      )}
      <div>
        <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </section>
  );
};

export default DeliveryCard;
