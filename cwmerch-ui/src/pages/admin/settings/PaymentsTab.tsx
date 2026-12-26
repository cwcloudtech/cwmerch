import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiPlus, FiSave, FiTrash2, FiX } from "react-icons/fi";
import { api, asArray } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useShop } from "../../../context/ShopContext";
import { useI18n } from "../../../i18n/I18nContext";
import { ErrorBox, Spinner, TextArea, TextField, Toggle } from "../../../components/ui";
import OnlinePayments from "./OnlinePayments";
import { ONLINE_PROVIDERS } from "../../../lib/payment";
import type { Gateway, ShopConfig } from "../../../api/types";

const ACCOUNT_FIELDS = ["accountName", "accountNumber", "bankName", "sortCode", "iban", "bic"];
const LONG = ["description", "instructions"];
const isYesNo = (v: string) => v === "yes" || v === "no";

const Gateway = ({ gateway, onSaved }: { gateway: Gateway; onSaved: () => void }) => {
  const { t, errMsg } = useI18n();
  const [enabled, setEnabled] = useState(!!gateway.enabled);
  const [settings, setSettings] = useState({ ...(gateway.settings || {}) });
  const [accounts, setAccounts] = useState(asArray(gateway.accounts ?? gateway.settings?.accounts));
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    setEnabled(!!gateway.enabled);
    setSettings({ ...(gateway.settings || {}) });
    setAccounts(asArray(gateway.accounts ?? gateway.settings?.accounts));
  }, [gateway]);

  const save = async (next = {}) => {
    setBusy(true);
    try {
      const { accounts: _a, ...rest } = settings;
      const body = { enabled, settings: rest, ...(gateway.id === "bacs" ? { accounts } : {}), ...next };
      await api.put<Gateway>(`/v1/admin/payment-gateways/${gateway.id}`, body);
      toast.success(t("admin.saved"));
      onSaved();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const keys = Object.keys(settings).filter((k) => k !== "accounts" && k !== "enabled" && typeof settings[k] !== "object");

  return (
    <section className="card stack">
      <div className="section-head">
        <div>
          <h2>{gateway.title || gateway.id}</h2>
          <p className="muted small">{gateway.description}</p>
        </div>
        <div className="row">
          <Toggle
            checked={enabled}
            disabled={busy}
            onChange={(on) => {
              setEnabled(on);
              save({ enabled: on });
            }}
            label={enabled ? t("payments.enabled") : t("payments.disabled")}
          />
          <button type="button" className="btn btn-secondary btn-sm" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            <FiX aria-hidden="true" /> {open ? t("common.close") : t("payments.manage")}
          </button>
        </div>
      </div>
      {open && (
        <form
          className="stack"
          onSubmit={(e) => {
            e.preventDefault();
            save();
          }}
        >
          {keys.map((k) =>
            isYesNo(settings[k]) ? (
              <Toggle key={k} checked={settings[k] === "yes"} onChange={(on) => setSettings({ ...settings, [k]: on ? "yes" : "no" })} label={t(`payments.fields.${k}`) !== `payments.fields.${k}` ? t(`payments.fields.${k}`) : k} />
            ) : LONG.includes(k) ? (
              <TextArea key={k} label={t(`payments.fields.${k}`)} value={settings[k]} onChange={(v) => setSettings({ ...settings, [k]: v })} rows={3} />
            ) : (
              <TextField key={k} label={t(`payments.fields.${k}`) !== `payments.fields.${k}` ? t(`payments.fields.${k}`) : k} value={settings[k]} onChange={(v) => setSettings({ ...settings, [k]: v })} />
            )
          )}
          {gateway.id === "bacs" && (
            <fieldset className="fieldset stack">
              <legend>{t("payments.accounts")}</legend>
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      {ACCOUNT_FIELDS.map((f) => (
                        <th key={f} scope="col">
                          {t(`payments.${f}`)}
                        </th>
                      ))}
                      <th scope="col">
                        <span className="sr-only">{t("common.actions")}</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {accounts.map((a, i) => (
                      <tr key={i}>
                        {ACCOUNT_FIELDS.map((f) => (
                          <td key={f}>
                            <input
                              className="input input-sm"
                              aria-label={t(`payments.${f}`)}
                              value={a[f] || ""}
                              onChange={(e) => setAccounts(accounts.map((x, j) => (j === i ? { ...x, [f]: e.target.value } : x)))}
                            />
                          </td>
                        ))}
                        <td>
                          <button type="button" className="icon-btn danger" onClick={() => setAccounts(accounts.filter((_, j) => j !== i))} aria-label={t("common.remove")}>
                            <FiTrash2 />
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div>
                <button type="button" className="btn btn-secondary btn-sm" onClick={() => setAccounts([...accounts, {}])}>
                  <FiPlus aria-hidden="true" /> {t("payments.addAccount")}
                </button>
              </div>
            </fieldset>
          )}
          <div>
            <button type="submit" className="btn btn-primary" disabled={busy}>
              <FiSave aria-hidden="true" /> {t("common.saveChanges")}
            </button>
          </div>
        </form>
      )}
    </section>
  );
};

// PaymentOrder sets the order of the payment methods offered at checkout
// (online ones included); the first one is preselected.
const PaymentOrder = () => {
  const { t } = useI18n();
  const { settings, reload: reloadShop } = useShop();
  const offered = settings.paymentGateways || [];
  const [list, setList] = useState(offered);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  useEffect(() => setList(settings.paymentGateways || []), [settings.paymentGateways]);
  if (offered.length < 2) return null;
  const move = (i: number, d: number) =>
    setList((l) => {
      const n = [...l];
      [n[i], n[i + d]] = [n[i + d], n[i]];
      return n;
    });
  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.put<ShopConfig>("/v1/admin/shop-config", { paymentOrder: list.map((g) => g.id) });
      toast.success(t("admin.saved"));
      reloadShop();
    } catch (err) {
      setError(err);
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="card stack payment-order">
      <h2>{t("payments.orderTitle")}</h2>
      <p className="small muted">{t("payments.orderHint")}</p>
      <ErrorBox error={error} />
      <ol className="payment-order-list">
        {list.map((g, i) => (
          <li key={g.id} className={`payment-order-item payment-order-${g.id}`}>
            <span className="payment-order-title">
              {g.title || g.id}
              {i === 0 && <span className="badge badge-completed"> {t("payments.orderDefault")}</span>}
            </span>
            <span className="payment-order-moves">
              <button type="button" className="btn btn-secondary btn-sm" disabled={i === 0} onClick={() => move(i, -1)} aria-label={t("payments.orderUp", { name: g.title || g.id })}>
                <FiArrowUp aria-hidden="true" />
              </button>
              <button type="button" className="btn btn-secondary btn-sm" disabled={i === list.length - 1} onClick={() => move(i, 1)} aria-label={t("payments.orderDown", { name: g.title || g.id })}>
                <FiArrowDown aria-hidden="true" />
              </button>
            </span>
          </li>
        ))}
      </ol>
      <div>
        <button type="button" className="btn btn-primary" disabled={busy} onClick={save}>
          <FiSave aria-hidden="true" /> {t("common.save")}
        </button>
      </div>
    </section>
  );
};

const PaymentsTab = () => {
  const { t } = useI18n();
  const { reload: reloadShop } = useShop();
  const { data, loading, error, reload } = useAsync(async () => asArray((await api.get<Gateway[]>("/v1/admin/payment-gateways")).data), [], []);
  if (loading) return <Spinner />;
  const offline = data.filter((g) => !ONLINE_PROVIDERS.includes(g.id));
  return (
    <div className="stack-lg">
      <PaymentOrder />
      <h2>{t("payments.offlineTitle")}</h2>
      <ErrorBox error={error} />
      {[...offline]
        .sort((a, b) => (a.order || 0) - (b.order || 0))
        .map((g) => (
          <Gateway
            key={g.id}
            gateway={g}
            onSaved={() => {
              reload();
              reloadShop();
            }}
          />
        ))}
      <OnlinePayments onSaved={reloadShop} />
    </div>
  );
};

export default PaymentsTab;
