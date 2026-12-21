import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { toast } from "react-toastify";
import { FiArrowLeft, FiCopy, FiDownload, FiEye, FiPaperclip, FiSave, FiSend, FiTrash2, FiX } from "react-icons/fi";
import { api, downloadFile, normalizePaged } from "../../../api/client";
import { useAuth } from "../../../context/AuthContext";
import { useAsync } from "../../../lib/useAsync";
import { useI18n } from "../../../i18n/I18nContext";
import { PageHead, UploadButton } from "../../../components/admin";
import { formatBytes } from "../../../components/MediaPicker";
import RichTextEditor from "../../../components/RichTextEditor";
import { ErrorBox, Modal, Pagination, SelectField, Spinner, TextField } from "../../../components/ui";
import { CampaignBadge, CampaignProgress, ListChoice, duration, listName } from "./Newsletter";

// One campaign: its content while it hasn't started, then its progress and
// the emails that failed. /v1/admin/newsletter/campaigns.

const BASE = "/v1/admin/newsletter";
const EMPTY = { id: 0, name: "", subject: "", preheader: "", heading: "", body: "", lists: [], status: "draft", attachments: [] };
// what the API accepts (newsletter/attachments.go): the limits every email
// provider takes
const MAX_FILES = 5;
const MAX_BYTES = 7 * 1024 * 1024;
const FILE_TYPES = ".pdf,.doc,.docx,.odt,.rtf,.txt,.xls,.xlsx,.ods,.csv,.ppt,.pptx,.jpg,.jpeg,.png,.gif,.ics,.zip,.mp3,.mp4";
const totalSize = (files) => files.reduce((n, f) => n + f.size, 0);
const TAGS = ["first_name", "last_name", "email", "site_title", "site_url"];

const content = ({ name, subject, preheader, heading, body, lists }) => ({ name, subject, preheader, heading, body, lists });

const PreviewModal = ({ campaign, onClose }) => {
  const { t, errMsg } = useI18n();
  const { data, loading, error } = useAsync(async () => (await api.get(`${BASE}/campaigns/${campaign.id}/preview`)).data, [campaign.id]);
  return (
    <Modal show wide title={t("newsletter.preview")} onClose={onClose}>
      {loading ? (
        <Spinner />
      ) : error ? (
        <ErrorBox error={errMsg(error)} />
      ) : (
        <div className="stack">
          <p dir="auto">
            <strong>{data.subject}</strong>
          </p>
          <iframe title={t("newsletter.preview")} className="newsletter-preview" sandbox="" srcDoc={data.html} />
        </div>
      )}
    </Modal>
  );
};

const TestModal = ({ campaign, onClose }) => {
  const { t, errMsg } = useI18n();
  const { user } = useAuth();
  const [email, setEmail] = useState(user?.email || "");
  const [busy, setBusy] = useState(false);
  const send = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      const { data } = await api.post(`${BASE}/campaigns/${campaign.id}/test`, { email });
      toast.success(t("newsletter.testSent", { email, transport: t(`newsletter.transports.${data.transport}`) }));
      onClose();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal show title={t("newsletter.test")} onClose={onClose}>
      <form className="stack" onSubmit={send}>
        <TextField type="email" label={t("newsletter.testTo")} value={email} onChange={setEmail} required />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy}>
            <FiSend aria-hidden="true" /> {t("newsletter.test")}
          </button>
        </div>
      </form>
    </Modal>
  );
};

const SendModal = ({ campaign, lists, onClose, onSent }) => {
  const { t, errMsg } = useI18n();
  const [at, setAt] = useState("");
  const [busy, setBusy] = useState(false);
  const { data, loading, error } = useAsync(async () => {
    const [audience, settings] = await Promise.all([api.get(`${BASE}/audience`, { params: { lists: campaign.lists.join(",") } }), api.get(`${BASE}/settings`)]);
    return { ...settings.data, ...audience.data };
  }, [campaign.id]);
  const send = async () => {
    setBusy(true);
    try {
      const { data: c } = await api.post(`${BASE}/campaigns/${campaign.id}/send`, at ? { at: new Date(at).toISOString() } : {});
      toast.success(at ? t("newsletter.scheduledDone") : t("newsletter.startedDone"));
      onSent(c);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal show title={t("newsletter.sendTitle")} onClose={onClose}>
      {loading ? (
        <Spinner />
      ) : error ? (
        <ErrorBox error={errMsg(error)} />
      ) : (
        <div className="stack">
          {!data.transport && <p className="notice notice-warning">{t("newsletter.noTransport")}</p>}
          <p>
            {t("newsletter.sendBody", {
              subject: campaign.subject,
              lists: lists
                .filter((l) => campaign.lists.includes(l.id))
                .map((l) => listName(t, l))
                .join(", "),
              n: data.recipients,
            })}
          </p>
          {campaign.attachments?.length > 0 && (
            <p>{t("newsletter.sendAttachments", { files: campaign.attachments.map((f) => f.filename).join(", "), size: formatBytes(totalSize(campaign.attachments)) })}</p>
          )}
          <p className="muted">{t("newsletter.sendSpread", { duration: duration(t, data.minutes) })}</p>
          <TextField type="datetime-local" label={t("newsletter.sendAt")} hint={t("newsletter.sendAtHint")} value={at} onChange={setAt} />
          <div className="row end">
            <button type="button" className="btn btn-secondary" onClick={onClose}>
              <FiX aria-hidden="true" /> {t("common.cancel")}
            </button>
            <button type="button" className="btn btn-primary" onClick={send} disabled={busy || !data.transport || !data.recipients}>
              <FiSend aria-hidden="true" /> {at ? t("newsletter.schedule") : t("newsletter.sendNow")}
            </button>
          </div>
        </div>
      )}
    </Modal>
  );
};

const Recipients = ({ campaign }) => {
  const { t, formatDateTime } = useI18n();
  const [status, setStatus] = useState(campaign.stats?.failed ? "failed" : "");
  const [page, setPage] = useState(1);
  const { data, loading, error } = useAsync(
    async () => normalizePaged((await api.get(`${BASE}/campaigns/${campaign.id}/recipients`, { params: { status: status || undefined, page, perPage: 20 } })).data, page),
    [campaign.id, status, page],
    { items: [], totalPages: 1, total: 0 }
  );
  return (
    <section className="stack">
      <div className="toolbar">
        <h2>{t("newsletter.recipients")}</h2>
        <SelectField
          label={t("newsletter.statusLabel")}
          value={status}
          onChange={(v) => {
            setStatus(v);
            setPage(1);
          }}
          options={["", "pending", "sent", "failed", "skipped"].map((s) => ({ value: s, label: s ? t(`newsletter.queue.${s}`) : t("newsletter.all") }))}
        />
      </div>
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : (
        <div className="table-wrap">
          <table className="table admin-table">
            <thead>
              <tr>
                <th scope="col">{t("newsletter.subscribers.email")}</th>
                <th scope="col">{t("newsletter.statusLabel")}</th>
                <th scope="col">{t("newsletter.when")}</th>
                <th scope="col">{t("newsletter.error")}</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((r) => (
                <tr key={r.id}>
                  <td>{r.email}</td>
                  <td>{t(`newsletter.queue.${r.status}`)}</td>
                  <td className="small">{r.attemptedAt ? formatDateTime(r.attemptedAt) : "—"}</td>
                  <td className="small">{r.error || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{t("newsletter.noRecipient")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
    </section>
  );
};

// Attachments: the files every email of the campaign carries; read-only
// (onAdd omitted) once the campaign has started.
const Attachments = ({ campaign, busy, onAdd, onRemove }) => {
  const { t, errMsg } = useI18n();
  const files = campaign.attachments || [];
  if (!onAdd && !files.length) return null;
  const download = async (f) => {
    try {
      await downloadFile(`${BASE}/campaigns/${campaign.id}/attachments/${f.id}`, { fallbackName: f.filename });
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  return (
    <fieldset className="newsletter-files">
      <legend>{t("newsletter.attachments")}</legend>
      {files.length > 0 && (
        <ul>
          {files.map((f) => (
            <li key={f.id}>
              <FiPaperclip aria-hidden="true" />
              <span className="newsletter-file-name" dir="auto">
                {f.filename}
              </span>
              <span className="muted small">{formatBytes(f.size)}</span>
              <button type="button" className="btn btn-secondary btn-sm" onClick={() => download(f)} aria-label={t("newsletter.attachmentDownload", { name: f.filename })}>
                <FiDownload aria-hidden="true" />
              </button>
              {onRemove && (
                <button type="button" className="btn btn-secondary btn-sm" disabled={busy} onClick={() => onRemove(f)} aria-label={t("newsletter.attachmentRemove", { name: f.filename })}>
                  <FiTrash2 aria-hidden="true" />
                </button>
              )}
            </li>
          ))}
        </ul>
      )}
      {onAdd && (
        <>
          <div>
            <UploadButton
              multiple
              accept={FILE_TYPES}
              disabled={busy || files.length >= MAX_FILES}
              onFiles={onAdd}
              label={
                <>
                  <FiPaperclip aria-hidden="true" /> {busy ? t("newsletter.attachmentsUploading") : t("newsletter.attachmentsAdd")}
                </>
              }
            />
          </div>
          <p className="muted small">{t("newsletter.attachmentsHint", { files: MAX_FILES, size: MAX_BYTES / 1024 / 1024 })}</p>
        </>
      )}
    </fieldset>
  );
};

const NewsletterCampaign = () => {
  const { t, errMsg, formatDateTime } = useI18n();
  const { id } = useParams();
  const isNew = !id || id === "new";
  const navigate = useNavigate();
  const [c, setC] = useState(EMPTY);
  const [saved, setSaved] = useState(EMPTY);
  const [modal, setModal] = useState(null);
  const [busy, setBusy] = useState(false);
  const lists = useAsync(async () => (await api.get(`${BASE}/lists`)).data || [], [], []);
  const { data, loading, error } = useAsync(async () => (isNew ? EMPTY : (await api.get(`${BASE}/campaigns/${id}`)).data), [id], null);
  useEffect(() => {
    if (data) {
      setC(data);
      setSaved(data);
    }
  }, [data]);

  if (loading || !data) return error ? <ErrorBox error={error} /> : <Spinner />;
  const editable = c.status === "draft" || c.status === "scheduled" || (c.status === "paused" && !c.startedAt);
  const set = (k) => (x) => setC((o) => ({ ...o, [k]: x }));
  const dirty = JSON.stringify(c) !== JSON.stringify(saved);

  const save = async () => {
    setBusy(true);
    try {
      const body = content(c);
      const res = c.id ? await api.put(`${BASE}/campaigns/${c.id}`, body) : await api.post(`${BASE}/campaigns`, body);
      setC(res.data);
      setSaved(res.data);
      if (!c.id) navigate(`/admin/newsletter/campaigns/${res.data.id}`, { replace: true });
      return res.data;
    } catch (err) {
      toast.error(errMsg(err));
      return null;
    } finally {
      setBusy(false);
    }
  };
  // the files are saved at once; what is being typed stays as it is
  const setFiles = (attachments) => {
    setC((o) => ({ ...o, attachments }));
    setSaved((o) => ({ ...o, attachments }));
  };
  const addFiles = async (picked) => {
    const current = c.attachments || [];
    if (current.length + picked.length > MAX_FILES) {
      toast.error(t("errors.attachmentTooMany"));
      return;
    }
    if (totalSize(current) + totalSize(picked) > MAX_BYTES) {
      toast.error(t("errors.attachmentTooLarge"));
      return;
    }
    setBusy(true);
    let campaignId = c.id;
    try {
      // a new campaign is saved first: its files belong to it
      if (!campaignId) campaignId = (await api.post(`${BASE}/campaigns`, content(c))).data.id;
      for (const file of picked) {
        const form = new FormData();
        form.append("file", file);
        const { data: res } = await api.post(`${BASE}/campaigns/${campaignId}/attachments`, form, { headers: { "Content-Type": "multipart/form-data" } });
        if (c.id) setFiles(res.attachments);
      }
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
      if (!c.id && campaignId) navigate(`/admin/newsletter/campaigns/${campaignId}`, { replace: true });
    }
  };
  const removeFile = async (f) => {
    setBusy(true);
    try {
      setFiles((await api.delete(`${BASE}/campaigns/${c.id}/attachments/${f.id}`)).data.attachments);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  // preview, test and send work on the saved campaign
  const saveThen = async (next) => {
    const res = dirty || !c.id ? await save() : c;
    if (res) setModal(next);
  };

  return (
    <div className="stack newsletter-admin">
      <PageHead title={isNew ? t("newsletter.newCampaign") : c.name || c.subject || t("newsletter.untitled")} subtitle={!isNew && <CampaignBadge status={c.status} />}>
        <Link to="/admin/newsletter" className="btn btn-secondary btn-sm">
          <FiArrowLeft aria-hidden="true" /> {t("newsletter.tabs.campaigns")}
        </Link>
      </PageHead>
      {editable ? (
        <form
          className="stack"
          onSubmit={async (e) => {
            e.preventDefault();
            if (await save()) toast.success(t("admin.saved"));
          }}
        >
          {c.status === "scheduled" && <p className="notice">{t("newsletter.scheduledFor", { date: formatDateTime(c.scheduledAt) })}</p>}
          <div className="form-grid">
            <TextField label={t("newsletter.subject")} value={c.subject} onChange={set("subject")} required maxLength={255} hint={t("newsletter.subjectHint", { n: c.subject.length })} />
            <TextField label={t("newsletter.preheader")} value={c.preheader} onChange={set("preheader")} maxLength={255} hint={t("newsletter.preheaderHint")} />
            <TextField label={t("newsletter.heading")} value={c.heading} onChange={set("heading")} maxLength={255} hint={t("newsletter.headingHint")} />
            <TextField label={t("newsletter.name")} value={c.name} onChange={set("name")} maxLength={190} hint={t("newsletter.nameHint")} />
          </div>
          <ListChoice label={t("newsletter.recipientsLists")} lists={lists.data} value={c.lists} onChange={set("lists")} />
          <RichTextEditor key={c.id} label={t("newsletter.body")} hint={t("newsletter.bodyHint", { tags: TAGS.map((x) => `{${x}}`).join(", ") })} value={c.body} onChange={set("body")} minHeight={360} />
          <Attachments campaign={c} busy={busy} onAdd={addFiles} onRemove={removeFile} />
          <div className="row end wrap">
            <button type="submit" className="btn btn-secondary" disabled={busy}>
              <FiSave aria-hidden="true" /> {t("common.save")}
            </button>
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => saveThen("preview")}>
              <FiEye aria-hidden="true" /> {t("newsletter.preview")}
            </button>
            <button type="button" className="btn btn-secondary" disabled={busy || !c.subject.trim()} onClick={() => saveThen("test")}>
              {t("newsletter.test")}
            </button>
            <button type="button" className="btn btn-primary" disabled={busy || !c.subject.trim() || !c.body.trim() || !c.lists.length} onClick={() => saveThen("send")}>
              <FiSend aria-hidden="true" /> {t("newsletter.send")}
            </button>
          </div>
        </form>
      ) : (
        <>
          <CampaignProgress campaign={c} />
          <p className="muted">{t("newsletter.startedHint")}</p>
          <Attachments campaign={c} />
          <div className="row wrap">
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => setModal("preview")}>
              <FiEye aria-hidden="true" /> {t("newsletter.preview")}
            </button>
            <button
              type="button"
              className="btn btn-secondary btn-sm"
              onClick={async () => {
                try {
                  const res = await api.post(`${BASE}/campaigns/${c.id}/duplicate`);
                  navigate(`/admin/newsletter/campaigns/${res.data.id}`);
                } catch (err) {
                  toast.error(errMsg(err));
                }
              }}
            >
              <FiCopy aria-hidden="true" /> {t("newsletter.duplicate")}
            </button>
          </div>
          <Recipients campaign={c} />
        </>
      )}
      {modal === "preview" && <PreviewModal campaign={c} onClose={() => setModal(null)} />}
      {modal === "test" && <TestModal campaign={c} onClose={() => setModal(null)} />}
      {modal === "send" && (
        <SendModal
          campaign={c}
          lists={lists.data}
          onClose={() => setModal(null)}
          onSent={(sent) => {
            setModal(null);
            setC(sent);
            setSaved(sent);
            navigate("/admin/newsletter");
          }}
        />
      )}
    </div>
  );
};

export default NewsletterCampaign;
