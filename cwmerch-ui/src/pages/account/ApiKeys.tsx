import { type FormEvent, useState } from "react";
import { toast } from "react-toastify";
import { FiCopy, FiExternalLink, FiPlus, FiTrash2 } from "react-icons/fi";
import { api, apiUrl, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { ConfirmModal, Empty, ErrorBox, Modal, Spinner, TextField } from "../../components/ui";
import DatePicker, { isoOf } from "../../components/DatePicker";
import type { ApiKey, ApiKeyCreated } from "../../api/types";

// ApiKeys: long-term API keys (X-Api-Key). Ported from cwclock: the plaintext
// token is shown once, right after creation. The assistant's temporary
// ai-agent-* keys (one per question, deleted once answered) are listed too, with
// a badge and their expiration date and time; deleting one revokes the
// assistant's access, even mid-answer.
const ApiKeys = () => {
  const { t, errMsg, formatDate, formatDateTime } = useI18n();
  const { data: keys, loading, error, reload } = useAsync(async () => asArray((await api.get<ApiKey[]>("/v1/users/me/api-keys")).data), [], []);
  const [form, setForm] = useState({ description: "", expiresAt: "" });
  const [created, setCreated] = useState<null | string>(null);
  const [deleting, setDeleting] = useState<null | ApiKey>(null);
  const [busy, setBusy] = useState(false);
  const [formError, setFormError] = useState<null | string>(null);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setFormError(null);
    try {
      const { data } = await api.post<ApiKeyCreated>("/v1/users/me/api-keys", {
        description: form.description.trim(),
        // the end of the chosen day where the user is (not in UTC: in Tunisia or
        // France, 23:59:59Z is already the next day)
        expiresAt: form.expiresAt ? new Date(`${form.expiresAt}T23:59:59`).toISOString() : null,
      });
      setCreated(data.token);
      setForm({ description: "", expiresAt: "" });
      reload();
    } catch (err) {
      setFormError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    const k = deleting;
    if (!k) return;
    setDeleting(null);
    try {
      await api.delete(`/v1/users/me/api-keys/${k.id}`);
      toast.success(t("apiKeys.deleted"));
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const copy = (text: null | string) =>
    navigator.clipboard?.writeText(text || "").then(
      () => toast.success(t("common.copied")),
      () => {}
    );

  return (
    <div className="stack-lg">
      <div className="section-head">
        <p className="muted">{t("apiKeys.intro")}</p>
        <a className="btn btn-secondary btn-sm" href={apiUrl()} target="_blank" rel="noopener noreferrer">
          <FiExternalLink aria-hidden="true" /> {t("apiKeys.openSwagger")}
        </a>
      </div>
      <form className="card stack" onSubmit={create}>
        <h2>{t("apiKeys.create")}</h2>
        <div className="form-grid">
          <TextField label={t("apiKeys.description")} value={form.description} onChange={(description) => setForm({ ...form, description })} required />
          <DatePicker
            label={t("apiKeys.expiresAt")}
            hint={t("apiKeys.expiresHint")}
            value={form.expiresAt}
            onChange={(expiresAt) => setForm({ ...form, expiresAt })}
            min={isoOf(new Date(Date.now() + 86400000))}
            placeholder={t("apiKeys.never")}
          />
        </div>
        <ErrorBox error={formError} />
        <div>
          <button type="submit" className="btn btn-primary" disabled={busy || !form.description.trim()}>
            <FiPlus aria-hidden="true" /> {t("common.create")}
          </button>
        </div>
      </form>
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : keys.length === 0 ? (
        <Empty title={t("apiKeys.empty")} />
      ) : (
        <ul className="plain-list">
          {keys.map((k) => (
            <li key={k.id} className="list-row">
              <span>
                <strong>{k.description}</strong>{" "}
                {k.aiAgent && (
                  <>
                    <span className="badge badge-ai-agent" title={t("apiKeys.aiAgentHint")}>
                      {t("apiKeys.aiAgent")}
                    </span>{" "}
                  </>
                )}
                <span className="muted small">
                  {k.expiresAt
                    ? t("apiKeys.expiresOn", { date: k.aiAgent ? formatDateTime(k.expiresAt) : formatDate(k.expiresAt) })
                    : t("apiKeys.never")}
                </span>
              </span>
              <button type="button" className="icon-btn danger" onClick={() => setDeleting(k)} aria-label={t("apiKeys.deleteNamed", { name: k.description })}>
                <FiTrash2 />
              </button>
            </li>
          ))}
        </ul>
      )}
      <Modal show={!!created} title={t("apiKeys.createdTitle")} onClose={() => setCreated(null)}>
        <p className="notice notice-info">{t("apiKeys.createdWarning")}</p>
        <div className="token-box">
          <code>{created}</code>
          <button type="button" className="icon-btn" onClick={() => copy(created)} aria-label={t("common.copy")}>
            <FiCopy />
          </button>
        </div>
      </Modal>
      <ConfirmModal
        show={!!deleting}
        title={t("apiKeys.deleteTitle")}
        body={deleting ? t("apiKeys.deleteBody", { name: deleting.description }) : ""}
        confirmLabel={t("common.delete")}
        onConfirm={remove}
        onCancel={() => setDeleting(null)}
      />
    </div>
  );
};

export default ApiKeys;
