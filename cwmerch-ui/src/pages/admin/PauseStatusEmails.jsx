import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { Toggle } from "../../components/ui";

// usePauseStatusEmails reads and switches the shop setting "pauseStatusEmails":
// a status changed in the back office sends no email to the customer.
export const usePauseStatusEmails = () => {
  const { t, errMsg } = useI18n();
  const [paused, setPaused] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    let alive = true;
    api
      .get("/v1/admin/shop-config")
      .then(({ data }) => alive && setPaused(!!data?.pauseStatusEmails))
      .catch(() => alive && setPaused(null));
    return () => {
      alive = false;
    };
  }, []);
  const toggle = async (on) => {
    setBusy(true);
    try {
      // a partial update: only this switch changes
      const { data } = await api.put("/v1/admin/shop-config", { pauseStatusEmails: on });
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

// PauseStatusEmailsBanner reminds that the customers get no status emails.
export const PauseStatusEmailsBanner = () => {
  const { t } = useI18n();
  const { paused, busy, toggle } = usePauseStatusEmails();
  if (!paused) return null;
  return (
    <p className="notice notice-warning row wrap">
      <span>{t("pauseStatusEmails.banner")}</span>
      <button type="button" className="btn btn-secondary btn-sm" disabled={busy} onClick={() => toggle(false)}>
        {t("pauseStatusEmails.resume")}
      </button>
    </p>
  );
};
