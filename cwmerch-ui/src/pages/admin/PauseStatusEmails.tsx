import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { Toggle } from "../../components/ui";
import type { ShopConfig } from "../../api/types";

// usePauseStatusEmails reads and switches the shop setting "pauseStatusEmails":
// a status changed in the back office sends no email to the customer.
export const usePauseStatusEmails = () => {
  const { t, errMsg } = useI18n();
  const [paused, setPaused] = useState<null | boolean>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let alive = true;
    api
      .get<ShopConfig>("/v1/admin/shop-config")
      .then(({ data }) => alive && setPaused(!!data?.pauseStatusEmails))
      .catch(() => alive && setPaused(null));
    return () => {
      alive = false;
    };
  }, []);
  const toggle = async (on: boolean) => {
    setBusy(true);
    try {
      // a partial update: only this switch changes
      const { data } = await api.put<ShopConfig>("/v1/admin/shop-config", { pauseStatusEmails: on });
      setPaused(!!data?.pauseStatusEmails);
      toast.success(t(on ? "pauseStatusEmails.on" : "pauseStatusEmails.off"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return { paused, busy, toggle };
};

// PauseStatusEmailsToggle is the switch with its advice.
export const PauseStatusEmailsToggle = () => {
  const { t } = useI18n();
  const { paused, busy, toggle } = usePauseStatusEmails();
  if (paused === null) return null;
  return (
    <div className="pause-status-emails">
      <Toggle checked={paused} onChange={toggle} disabled={busy} label={t("pauseStatusEmails.label")} hint={t("pauseStatusEmails.hint")} />
    </div>
  );
};

// PauseStatusEmailsBar sits above the orders list: the switch, highlighted
// as a warning while the customers get no status emails.
export const PauseStatusEmailsBar = () => {
  const { t } = useI18n();
  const { paused, busy, toggle } = usePauseStatusEmails();
  if (paused === null) return null;
  return (
    <div className={`pause-status-emails-bar ${paused ? "notice notice-warning" : "card"}`}>
      <Toggle checked={paused} onChange={toggle} disabled={busy} label={t("pauseStatusEmails.label")} hint={t(paused ? "pauseStatusEmails.banner" : "pauseStatusEmails.hint")} />
    </div>
  );
};
