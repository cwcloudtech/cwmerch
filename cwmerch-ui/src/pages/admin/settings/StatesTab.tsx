import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiPlus, FiSave, FiTrash2 } from "react-icons/fi";
import { api } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useI18n } from "../../../i18n/I18nContext";
import { useShop } from "../../../context/ShopContext";
import { ErrorBox, SelectField, Spinner } from "../../../components/ui";
import { useAllCountries } from "../useAllCountries";
import type { State, StateCountry } from "../../../api/types";

type StateRow = State & { _id: string; postcodesText: string };

let seq = 0;
const withKeys = (states: State[]): StateRow[] => (states || []).map((s) => ({ ...s, _id: `s${++seq}`, postcodesText: (s.postcodes || []).join(", ") }));
const withoutKeys = (states: StateRow[]) =>
  states.map(({ _id, postcodesText, ...s }) => ({
    ...s,
    postcodes: postcodesText
      .split(",")
      .map((p) => p.trim())
      .filter(Boolean),
  }));

// Settings > Regions: the decision table of the states of each country
// (cwmerch_states): the select of the address forms, the delivery
// restriction by state and the state deduced from the postcode.
const StatesTab = () => {
  const { t, errMsg } = useI18n();
  const { reload } = useShop();
  const all = useAllCountries();
  const { data: list, loading, error, reload: reloadList } = useAsync(async () => (await api.get<{ countries: StateCountry[] }>("/v1/admin/states/")).data.countries || [], [], []);
  const [country, setCountry] = useState("");
  const [states, setStates] = useState<StateRow[] | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!country) return;
    setStates(null);
    api
      .get<{ country: string; states: State[] }>(`/v1/admin/states/${country}`)
      .then(({ data }) => setStates(withKeys(data.states)))
      .catch((err) => toast.error(errMsg(err)));
  }, [country, errMsg]);

  if (loading) return <Spinner />;

  const counts = Object.fromEntries((list || []).map((c) => [c.country, c.count]));
  const options = [...all]
    .sort((a, b) => (counts[b.code] ? 1 : 0) - (counts[a.code] ? 1 : 0) || a.name.localeCompare(b.name))
    .map((c) => ({ value: c.code, label: counts[c.code] ? `${c.name} (${counts[c.code]})` : c.name }));
  const set = (i: number, k: string) => (v: any) => setStates((ss) => ss && ss.map((s, j) => (j === i ? { ...s, [k]: v } : s)));
  const move = (i: number, d: number) =>
    setStates((ss) => {
      if (!ss) return ss;
      const out = [...ss];
      [out[i], out[i + d]] = [out[i + d], out[i]];
      return out;
    });

  const save = async () => {
    setBusy(true);
    try {
      const { data } = await api.put<{ country: string; states: State[] }>(`/v1/admin/states/${country}`, { states: withoutKeys(states || []) });
      setStates(withKeys(data.states));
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
    <div className="stack states-admin">
      <p className="muted">{t("states.intro")}</p>
      <ErrorBox error={error} />
      <SelectField label={t("states.country")} value={country} onChange={setCountry} options={options} placeholder={t("states.pickCountry")} />
      {country && !states && <Spinner />}
      {country && states && (
        <>
          {states.length === 0 && <p className="muted">{t("states.none")}</p>}
          <div className="table-wrap">
            <table className="table states-table">
              <thead>
                <tr>
                  <th>{t("states.code")}</th>
                  <th>{t("states.name")}</th>
                  <th>{t("states.region")}</th>
                  <th>{t("states.postcodes")}</th>
                  <th />
                </tr>
              </thead>
              <tbody>
                {states.map((s, i) => (
                  <tr key={s._id}>
                    <td>
                      <input className="input" aria-label={t("states.code")} value={s.code} maxLength={64} onChange={(e) => set(i, "code")(e.target.value)} />
                    </td>
                    <td>
                      <input className="input" aria-label={t("states.name")} value={s.name} maxLength={191} onChange={(e) => set(i, "name")(e.target.value)} />
                    </td>
                    <td>
                      <input className="input" aria-label={t("states.region")} value={s.region || ""} maxLength={191} onChange={(e) => set(i, "region")(e.target.value)} />
                    </td>
                    <td>
                      <input className="input" aria-label={t("states.postcodes")} value={s.postcodesText} onChange={(e) => set(i, "postcodesText")(e.target.value)} />
                    </td>
                    <td className="nowrap">
                      <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                        <FiArrowUp aria-hidden="true" />
                      </button>
                      <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={i === states.length - 1} aria-label={t("common.moveDown")}>
                        <FiArrowDown aria-hidden="true" />
                      </button>
                      <button type="button" className="icon-btn danger" onClick={() => setStates((ss) => ss && ss.filter((_, j) => j !== i))} aria-label={t("common.delete")}>
                        <FiTrash2 aria-hidden="true" />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="row wrap">
            <button type="button" className="btn btn-secondary" onClick={() => setStates((ss) => ss && [...ss, ...withKeys([{ code: "", name: "", region: ss.at(-1)?.region || "", postcodes: [] }])])} disabled={busy}>
              <FiPlus aria-hidden="true" /> {t("states.add")}
            </button>
            <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
              <FiSave aria-hidden="true" /> {t("common.saveChanges")}
            </button>
          </div>
          <p className="muted small">{t("states.hint")}</p>
        </>
      )}
    </div>
  );
};

export default StatesTab;
