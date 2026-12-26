import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiPlus, FiSave, FiTrash2 } from "react-icons/fi";
import { api } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useI18n } from "../../../i18n/I18nContext";
import { useShop } from "../../../context/ShopContext";
import { ErrorBox, SelectField, Spinner } from "../../../components/ui";
import type { CurrencyLabelSet } from "../../../api/types";

let seq = 0;
const keyed = (labels: string[]) => (labels || []).map((v) => ({ v, id: `l${++seq}` }));

// Settings > Currencies: the decision table of the currency labels
// (cwmerch_currency_labels): the ways an amount may show its currency, offered
// in Settings > Shop > Currency display.
const CurrenciesTab = () => {
  const { t, errMsg } = useI18n();
  const { settings, reload } = useShop();
  const { data, loading, error, reload: reloadList } = useAsync(async () => (await api.get<{ currencies: CurrencyLabelSet[]; shopCurrency: string }>("/v1/admin/currencies")).data, [], null);
  const [code, setCode] = useState("");
  const [other, setOther] = useState("");
  const [labels, setLabels] = useState<null | { v: string; id: string }[]>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!code && settings.currency) setCode(settings.currency);
  }, [code, settings.currency]);
  useEffect(() => {
    if (!code) return;
    setLabels(null);
    api
      .get<CurrencyLabelSet>(`/v1/admin/currencies/${code}`)
      .then(({ data: d }) => setLabels(keyed(d.labels)))
      .catch((err) => toast.error(errMsg(err)));
  }, [code, errMsg]);

  if (loading || !data) return <Spinner />;
  const currencies = data.currencies || [];
  const options = currencies.map((c) => ({ value: c.currency, label: `${c.currency} (${c.labels.join(", ")})` }));
  if (code && !currencies.some((c) => c.currency === code)) options.push({ value: code, label: code });
  const move = (i: number, d: number) =>
    setLabels((ls) => {
      if (!ls) return ls;
      const out = [...ls];
      [out[i], out[i + d]] = [out[i + d], out[i]];
      return out;
    });

  const save = async () => {
    setBusy(true);
    try {
      const { data: d } = await api.put<CurrencyLabelSet>(`/v1/admin/currencies/${code}`, { labels: (labels || []).map((l) => l.v) });
      setLabels(keyed(d.labels));
      reloadList();
      reload?.();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="stack currencies-admin">
      <p className="muted">{t("currencies.intro")}</p>
      <ErrorBox error={error} />
      <div className="row wrap currency-pick">
        <SelectField label={t("currencies.currency")} value={code} onChange={setCode} options={options} />
        <form
          className="row"
          onSubmit={(e) => {
            e.preventDefault();
            const c = other.trim().toUpperCase();
            if (/^[A-Z]{3}$/.test(c)) {
              setCode(c);
              setOther("");
            }
          }}
        >
          <input className="input currency-other" value={other} onChange={(e) => setOther(e.target.value)} maxLength={3} placeholder="XYZ" aria-label={t("currencies.otherCode")} />
          <button type="submit" className="btn btn-secondary">
            {t("currencies.open")}
          </button>
        </form>
      </div>
      {code && !labels && <Spinner />}
      {code && labels && (
        <>
          <ul className="currency-labels">
            {labels.map((l, i) => (
              <li key={l.id} className="row">
                <input
                  className="input"
                  aria-label={t("currencies.label")}
                  value={l.v}
                  maxLength={32}
                  onChange={(e) => setLabels((ls) => ls && ls.map((x, j) => (j === i ? { ...x, v: e.target.value } : x)))}
                />
                <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                  <FiArrowUp aria-hidden="true" />
                </button>
                <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={i === labels.length - 1} aria-label={t("common.moveDown")}>
                  <FiArrowDown aria-hidden="true" />
                </button>
                <button type="button" className="icon-btn danger" onClick={() => setLabels((ls) => ls && ls.filter((_, j) => j !== i))} aria-label={t("common.delete")}>
                  <FiTrash2 aria-hidden="true" />
                </button>
              </li>
            ))}
          </ul>
          <div className="row wrap">
            <button type="button" className="btn btn-secondary" onClick={() => setLabels((ls) => ls && [...ls, ...keyed([""])])} disabled={busy}>
              <FiPlus aria-hidden="true" /> {t("currencies.add")}
            </button>
            <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
              <FiSave aria-hidden="true" /> {t("common.saveChanges")}
            </button>
          </div>
          <p className="muted small">{t("currencies.hint")}</p>
        </>
      )}
    </div>
  );
};

export default CurrenciesTab;
