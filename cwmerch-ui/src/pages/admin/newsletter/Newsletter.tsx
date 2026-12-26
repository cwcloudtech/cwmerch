import { type ChangeEvent, type FormEvent, useEffect, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { toast } from "react-toastify";
import {
  FiCopy,
  FiEdit2,
  FiPause,
  FiPlay,
  FiPlus,
  FiRefreshCw,
  FiRotateCcw,
  FiSave,
  FiSlash,
  FiTrash2,
  FiUpload,
  FiUploadCloud,
  FiX,
} from "react-icons/fi";
import { api, EMPTY_PAGE, normalizePaged, type Paged } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useI18n, type Vars } from "../../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../../components/admin";
import { ColorField, ConfirmModal, ErrorBox, Modal, Pagination, SelectField, Spinner, StatusBadge, Tabs, TextArea, TextField, Toggle } from "../../../components/ui";
import type { Campaign, List, NewsletterImportResult, SettingsView, Subscriber, SubscriberInput, SyncResult } from "../../../api/types";

// Newsletter: the email campaigns (sent spaced out by the API's job), the
// mailing lists (the customers' one is automatic), their subscribers and
// the send limits. /v1/admin/newsletter.

const BASE = "/v1/admin/newsletter";
const TABS = ["campaigns", "lists", "subscribers", "settings"];
const BADGES: Record<string, string> = { draft: "pending", scheduled: "on-hold", sending: "processing", paused: "on-hold", sent: "completed", cancelled: "cancelled" };

export const CampaignBadge = ({ status }: { status: string }) => {
  const { t } = useI18n();
  return <StatusBadge status={BADGES[status] || "pending"} label={t(`newsletter.status.${status}`)} />;
};

// listName: the built-in lists have a translated name.
export const listName = (t: (key: string, vars?: Vars) => string, l: Pick<List, "systemKey" | "name">) => (l.systemKey ? t(`newsletter.lists.system.${l.systemKey}`) : l.name);

// sendMinutes is the API's estimate (newsletter.Settings.Minutes) on the
// limits being typed.
const sendMinutes = (count: number, limits: SettingsView) => {
  const [perMinute, perHour, perDay] = [limits.perMinute, limits.perHour, limits.perDay].map((v) => Math.max(1, Number(v) || 1));
  const days = Math.floor((count - 1) / perDay);
  const today = count - days * perDay;
  const hours = Math.floor((today - 1) / perHour);
  return days * 1440 + hours * 60 + Math.ceil((today - hours * perHour) / perMinute);
};

export const duration = (t: (key: string, vars?: Vars) => string, minutes: number) => {
  const m = Math.max(1, Math.round(minutes));
  if (m < 90) return t("newsletter.minutes", { n: m });
  if (m < 48 * 60) return t("newsletter.hours", { n: Math.round(m / 60) });
  return t("newsletter.days", { n: Math.round(m / 1440) });
};

// a campaign, or a new one not saved yet
export type CampaignDraft = Pick<Campaign, "id" | "name" | "subject" | "preheader" | "heading" | "body" | "lists" | "status" | "attachments"> & Partial<Campaign>;

// Progress: how much of a started campaign is sent.
interface CampaignProgressProps {
  campaign: CampaignDraft;
}

export const CampaignProgress = ({ campaign }: CampaignProgressProps) => {
  const { t } = useI18n();
  const s = campaign.stats;
  if (!s?.recipients) return <span className="muted">—</span>;
  const done = s.sent + s.failed + s.skipped;
  const pct = Math.round((done / s.recipients) * 100);
  return (
    <div className="newsletter-progress">
      <div className="progress" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct}>
        <div className="progress-bar" style={{ width: `${pct}%` }} />
      </div>
      <span className="small">
        {t("newsletter.progress", { sent: s.sent, total: s.recipients })}
        {s.failed > 0 && ` · ${t("newsletter.failedCount", { n: s.failed })}`}
        {!!s.etaMinutes && ` · ${t("newsletter.eta", { duration: duration(t, s.etaMinutes) })}`}
      </span>
    </div>
  );
};

const Campaigns = () => {
  const { t, errMsg, formatDateTime } = useI18n();
  const navigate = useNavigate();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [confirm, setConfirm] = useState<null | { c: Campaign; action: string }>(null);
  const { data, loading, error, reload, setData } = useAsync(
    async () => normalizePaged((await api.get<Paged<Campaign>>(`${BASE}/campaigns`, { params: { page, perPage: 20, search: search || undefined, status: status || undefined } })).data, page),
    [page, search, status],
    EMPTY_PAGE
  );
  // a sending campaign moves by itself: follow it without blinking
  const live = data.items.some((c) => c.status === "sending" || c.status === "scheduled");
  useEffect(() => {
    if (!live) return undefined;
    const id = setInterval(async () => {
      try {
        const res = await api.get<Paged<Campaign>>(`${BASE}/campaigns`, { params: { page, perPage: 20, search: search || undefined, status: status || undefined } });
        setData(normalizePaged(res.data, page));
      } catch {
        // the next tick tries again
      }
    }, 10000);
    return () => clearInterval(id);
  }, [live, page, search, status, setData]);

  const act = async <T,>(fn: () => Promise<T>, message?: string) => {
    try {
      const res = await fn();
      if (message) toast.success(message);
      reload();
      return res;
    } catch (err) {
      toast.error(errMsg(err));
      return null;
    }
  };
  const run = (c: Campaign, action: string) => act(() => api.post<Campaign>(`${BASE}/campaigns/${c.id}/${action}`), t("admin.saved"));

  return (
    <>
      <div className="toolbar">
        <SelectField
          label={t("newsletter.statusFilter")}
          value={status}
          onChange={(v) => {
            setStatus(v);
            setPage(1);
          }}
          options={["", "draft", "scheduled", "sending", "paused", "sent", "cancelled"].map((s) => ({ value: s, label: s ? t(`newsletter.status.${s}`) : t("newsletter.all") }))}
        />
        <div className="row wrap">
          <SearchBox
            value={search}
            onSearch={(s) => {
              setSearch(s);
              setPage(1);
            }}
          />
          <Link to="/admin/newsletter/campaigns/new" className="btn btn-primary btn-sm btn-field-sm">
            <FiPlus aria-hidden="true" /> {t("newsletter.newCampaign")}
          </Link>
        </div>
      </div>
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : (
        <div className="table-wrap">
          <table className="table admin-table">
            <thead>
              <tr>
                <th scope="col">{t("newsletter.campaign")}</th>
                <th scope="col">{t("newsletter.statusLabel")}</th>
                <th scope="col">{t("newsletter.sending")}</th>
                <th scope="col">{t("newsletter.when")}</th>
                <th scope="col">
                  <span className="sr-only">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((c) => (
                <tr key={c.id}>
                  <td>
                    <Link to={`/admin/newsletter/campaigns/${c.id}`} dir="auto">
                      <strong>{c.name || c.subject || t("newsletter.untitled")}</strong>
                    </Link>
                    {c.name && c.subject && c.name !== c.subject && (
                      <div className="small muted" dir="auto">
                        {c.subject}
                      </div>
                    )}
                  </td>
                  <td>
                    <CampaignBadge status={c.status} />
                  </td>
                  <td>
                    <CampaignProgress campaign={c} />
                  </td>
                  <td className="small">
                    {c.finishedAt || c.startedAt || c.scheduledAt ? formatDateTime(c.finishedAt || c.startedAt || c.scheduledAt) : formatDateTime(c.updatedAt)}
                  </td>
                  <td className="row-actions">
                    {(c.status === "draft" || c.status === "scheduled") && (
                      <Link className="icon-btn" to={`/admin/newsletter/campaigns/${c.id}`} aria-label={t("common.edit")} title={t("common.edit")}>
                        <FiEdit2 />
                      </Link>
                    )}
                    {(c.status === "sending" || c.status === "scheduled") && (
                      <button type="button" className="icon-btn" onClick={() => run(c, "pause")} aria-label={t("newsletter.pause")} title={t("newsletter.pause")}>
                        <FiPause />
                      </button>
                    )}
                    {c.status === "paused" && (
                      <button type="button" className="icon-btn" onClick={() => run(c, "resume")} aria-label={t("newsletter.resume")} title={t("newsletter.resume")}>
                        <FiPlay />
                      </button>
                    )}
                    {c.stats?.failed > 0 && ["sent", "sending", "paused"].includes(c.status) && (
                      <button type="button" className="icon-btn" onClick={() => run(c, "retry")} aria-label={t("newsletter.retry")} title={t("newsletter.retry")}>
                        <FiRotateCcw />
                      </button>
                    )}
                    <button
                      type="button"
                      className="icon-btn"
                      onClick={async () => {
                        const res = await act(() => api.post<Campaign>(`${BASE}/campaigns/${c.id}/duplicate`));
                        if (res) navigate(`/admin/newsletter/campaigns/${res.data.id}`);
                      }}
                      aria-label={t("newsletter.duplicate")}
                      title={t("newsletter.duplicate")}
                    >
                      <FiCopy />
                    </button>
                    {["sending", "scheduled", "paused"].includes(c.status) ? (
                      <button type="button" className="icon-btn danger" onClick={() => setConfirm({ c, action: "cancel" })} aria-label={t("newsletter.cancel")} title={t("newsletter.cancel")}>
                        <FiSlash />
                      </button>
                    ) : (
                      <button type="button" className="icon-btn danger" onClick={() => setConfirm({ c, action: "delete" })} aria-label={t("common.delete")} title={t("common.delete")}>
                        <FiTrash2 />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{t("newsletter.noCampaign")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      <ConfirmModal
        show={!!confirm}
        title={confirm?.action === "cancel" ? t("newsletter.cancel") : t("common.delete")}
        body={t(confirm?.action === "cancel" ? "newsletter.cancelBody" : "newsletter.deleteBody", { name: confirm?.c.name || confirm?.c.subject || "" })}
        confirmLabel={confirm?.action === "cancel" ? t("newsletter.cancel") : t("common.delete")}
        onConfirm={() => {
          if (!confirm) return;
          const { c, action } = confirm;
          setConfirm(null);
          if (action === "cancel") run(c, "cancel");
          else act(() => api.delete(`${BASE}/campaigns/${c.id}`), t("admin.deleted"));
        }}
        onCancel={() => setConfirm(null)}
      />
    </>
  );
};

interface ListModalProps {
  list: Partial<List>;
  onClose: () => void;
  onSaved: () => void;
}

const ListModal = ({ list, onClose, onSaved }: ListModalProps) => {
  const { t, errMsg } = useI18n();
  const [v, setV] = useState({ name: list.name || "", description: list.description || "" });
  const [error, setError] = useState<any>(null);
  const save = async (e: FormEvent) => {
    e.preventDefault();
    try {
      if (list.id) await api.put<List>(`${BASE}/lists/${list.id}`, v);
      else await api.post<List>(`${BASE}/lists`, v);
      toast.success(t("admin.saved"));
      onSaved();
    } catch (err) {
      setError(errMsg(err));
    }
  };
  return (
    <Modal show title={list.id ? t("newsletter.lists.edit") : t("newsletter.lists.add")} onClose={onClose}>
      <form className="stack" onSubmit={save}>
        <TextField label={t("newsletter.lists.name")} value={v.name} onChange={(x) => setV((o) => ({ ...o, name: x }))} required maxLength={190} />
        <TextField label={t("newsletter.lists.description")} value={v.description} onChange={(x) => setV((o) => ({ ...o, description: x }))} maxLength={500} />
        <ErrorBox error={error} />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={!v.name.trim()}>
            <FiSave aria-hidden="true" /> {t("common.save")}
          </button>
        </div>
      </form>
    </Modal>
  );
};

interface ListsProps {
  lists: List[];
  loading: boolean;
  error: unknown;
  reload: () => void;
  onShow: (id: number) => void;
}

const Lists = ({ lists, loading, error, reload, onShow }: ListsProps) => {
  const { t, errMsg } = useI18n();
  const [editing, setEditing] = useState<null | Partial<List>>(null);
  const [deleting, setDeleting] = useState<null | List>(null);
  const [syncing, setSyncing] = useState(false);
  const sync = async () => {
    setSyncing(true);
    try {
      const { data } = await api.post<SyncResult>(`${BASE}/lists/sync-customers`);
      toast.success(t("newsletter.lists.synced", { added: data.added, total: data.customers }));
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setSyncing(false);
    }
  };
  if (loading) return <Spinner />;
  return (
    <>
      <div className="toolbar">
        <p className="muted">{t("newsletter.lists.intro")}</p>
        <button type="button" className="btn btn-primary btn-sm" onClick={() => setEditing({})}>
          <FiPlus aria-hidden="true" /> {t("newsletter.lists.add")}
        </button>
      </div>
      <ErrorBox error={error} />
      <div className="table-wrap">
        <table className="table admin-table">
          <thead>
            <tr>
              <th scope="col">{t("newsletter.lists.name")}</th>
              <th scope="col" className="num">
                {t("newsletter.lists.subscribed")}
              </th>
              <th scope="col" className="num">
                {t("newsletter.lists.members")}
              </th>
              <th scope="col">
                <span className="sr-only">{t("common.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {lists.map((l) => (
              <tr key={l.id}>
                <td>
                  <button type="button" className="link-btn" onClick={() => onShow(l.id)}>
                    <strong dir="auto">{listName(t, l)}</strong>
                  </button>
                  <div className="small muted" dir="auto">
                    {l.systemKey ? t(`newsletter.lists.systemHint.${l.systemKey}`) : l.description}
                  </div>
                </td>
                <td className="num">{l.subscribed}</td>
                <td className="num">{l.members}</td>
                <td className="row-actions">
                  {l.systemKey === "customers" && (
                    <button type="button" className="icon-btn" onClick={sync} disabled={syncing} aria-label={t("newsletter.lists.sync")} title={t("newsletter.lists.sync")}>
                      <FiRefreshCw className={syncing ? "is-spinning" : ""} />
                    </button>
                  )}
                  {!l.systemKey && (
                    <>
                      <button type="button" className="icon-btn" onClick={() => setEditing(l)} aria-label={t("common.edit")} title={t("common.edit")}>
                        <FiEdit2 />
                      </button>
                      <button type="button" className="icon-btn danger" onClick={() => setDeleting(l)} aria-label={t("common.delete")} title={t("common.delete")}>
                        <FiTrash2 />
                      </button>
                    </>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editing && (
        <ListModal
          list={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            reload();
          }}
        />
      )}
      <ConfirmModal
        show={!!deleting}
        title={t("common.delete")}
        body={t("newsletter.lists.deleteBody", { name: deleting?.name || "" })}
        confirmLabel={t("common.delete")}
        onConfirm={async () => {
          const l = deleting;
          if (!l) return;
          setDeleting(null);
          try {
            await api.delete(`${BASE}/lists/${l.id}`);
            toast.success(t("admin.deleted"));
            reload();
          } catch (err) {
            toast.error(errMsg(err));
          }
        }}
        onCancel={() => setDeleting(null)}
      />
    </>
  );
};

// ListChoice: check the lists (the automatic customers one can be excluded).
interface ListChoiceProps {
  lists: List[];
  value: number[];
  onChange: (ids: number[]) => void;
  label: string;
  manual?: boolean;
}

export const ListChoice = ({ lists, value, onChange, label, manual }: ListChoiceProps) => {
  const { t } = useI18n();
  return (
    <fieldset className="newsletter-lists">
      <legend>{label}</legend>
      {lists
        .filter((l) => !manual || l.systemKey !== "customers")
        .map((l) => (
          <label key={l.id} className="check-row">
            <input type="checkbox" checked={value.includes(l.id)} onChange={(e) => onChange(e.target.checked ? [...value, l.id] : value.filter((id) => id !== l.id))} />{" "}
            <span dir="auto">{listName(t, l)}</span> <span className="muted small">({l.subscribed})</span>
          </label>
        ))}
    </fieldset>
  );
};

interface SubscriberModalProps {
  subscriber: Subscriber | { lists: number[] };
  lists: List[];
  onClose: () => void;
  onSaved: () => void;
}

const SubscriberModal = ({ subscriber, lists, onClose, onSaved }: SubscriberModalProps) => {
  const { t, errMsg } = useI18n();
  const [v, setV] = useState<Partial<Subscriber> & Omit<SubscriberInput, "id">>({ email: "", firstName: "", lastName: "", status: "subscribed", ...subscriber });
  const [error, setError] = useState<any>(null);
  const set = (k: string) => (x: any) => setV((o) => ({ ...o, [k]: x }));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    const body = { email: v.email, firstName: v.firstName, lastName: v.lastName, status: v.status, lists: v.lists };
    try {
      if (v.id) await api.put<Subscriber>(`${BASE}/subscribers/${v.id}`, body);
      else await api.post<Subscriber>(`${BASE}/subscribers`, body);
      toast.success(t("admin.saved"));
      onSaved();
    } catch (err) {
      setError(errMsg(err));
    }
  };
  return (
    <Modal show title={v.id ? t("newsletter.subscribers.edit") : t("newsletter.subscribers.add")} onClose={onClose}>
      <form className="stack" onSubmit={save}>
        <TextField type="email" label={t("newsletter.subscribers.email")} value={v.email} onChange={set("email")} required />
        <div className="form-grid">
          <TextField label={t("newsletter.subscribers.firstName")} value={v.firstName} onChange={set("firstName")} />
          <TextField label={t("newsletter.subscribers.lastName")} value={v.lastName} onChange={set("lastName")} />
        </div>
        <SelectField
          label={t("newsletter.statusLabel")}
          value={v.status}
          onChange={set("status")}
          options={["subscribed", "unsubscribed", "bounced"].map((s) => ({ value: s, label: t(`newsletter.subscribers.status.${s}`) }))}
        />
        <ListChoice manual label={t("newsletter.lists.title")} lists={lists} value={v.lists} onChange={set("lists")} />
        <ErrorBox error={error} />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" className="btn btn-primary">
            <FiSave aria-hidden="true" /> {t("common.save")}
          </button>
        </div>
      </form>
    </Modal>
  );
};

// MAX_IMPORT_BYTES mirrors the API's cap on an uploaded list file (8 MB).
const MAX_IMPORT_BYTES = 8 * 1024 * 1024;
const IMPORT_ACCEPT = ".csv,.tsv,.txt,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";

const ImportModal = ({ lists, onClose, onSaved }: { lists: List[]; onClose: () => void; onSaved: () => void }) => {
  const { t, errMsg } = useI18n();
  const manual = lists.filter((l) => l.systemKey !== "customers");
  const [list, setList] = useState(String(manual[0]?.id || ""));
  const [text, setText] = useState("");
  const [result, setResult] = useState<null | NewsletterImportResult>(null);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const { data } = await api.post<NewsletterImportResult>(`${BASE}/subscribers/import`, { list: Number(list), text });
      setResult(data);
      onSaved();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  const pickFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (fileRef.current) fileRef.current.value = "";
    if (!file) return;
    if (!list) {
      setError(t("newsletter.subscribers.importNeedsList"));
      return;
    }
    if (file.size > MAX_IMPORT_BYTES) {
      setError(t("errors.importTooLarge"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const form = new FormData();
      form.append("file", file);
      form.append("list", String(Number(list)));
      const { data } = await api.post<NewsletterImportResult>(`${BASE}/subscribers/import-file`, form, { headers: { "Content-Type": "multipart/form-data" } });
      setResult(data);
      onSaved();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal show wide title={t("newsletter.subscribers.import")} onClose={onClose}>
      <form className="stack" onSubmit={save}>
        <SelectField label={t("newsletter.subscribers.importList")} value={list} onChange={setList} options={manual.map((l) => ({ value: String(l.id), label: listName(t, l) }))} />
        <TextArea label={t("newsletter.subscribers.importText")} hint={t("newsletter.subscribers.importHint")} rows={10} value={text} onChange={setText} />
        <p className="small muted">{t("newsletter.subscribers.importFileHint")}</p>
        <input ref={fileRef} type="file" accept={IMPORT_ACCEPT} style={{ display: "none" }} onChange={pickFile} />
        <p className="small muted">{t("newsletter.subscribers.importConsent")}</p>
        {result && (
          <div className="notice">
            {t("newsletter.subscribers.imported", { added: result.added, updated: result.updated || 0, existing: result.existing })}
            {result.invalid?.length > 0 && (
              <>
                <br />
                {t("newsletter.subscribers.invalid", { n: result.invalid.length })} {result.invalid.slice(0, 10).join(" · ")}
              </>
            )}
          </div>
        )}
        <ErrorBox error={error} />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.close")}
          </button>
          <button type="button" className="btn btn-secondary" disabled={busy || !list} onClick={() => fileRef.current?.click()}>
            <FiUploadCloud aria-hidden="true" /> {t("newsletter.subscribers.importFile")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !text.trim() || !list}>
            <FiUpload aria-hidden="true" /> {t("newsletter.subscribers.importAction")}
          </button>
        </div>
      </form>
    </Modal>
  );
};

const SUB_BADGES: Record<string, string> = { subscribed: "completed", unsubscribed: "pending", bounced: "failed" };

const Subscribers = ({ lists, list, setList, reloadLists }: { lists: List[]; list: number; setList: (l: number) => void; reloadLists: () => void }) => {
  const { t, errMsg, formatDateTime } = useI18n();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [editing, setEditing] = useState<null | { lists: number[] } | Subscriber>(null);
  const [importing, setImporting] = useState(false);
  const [deleting, setDeleting] = useState<null | Subscriber>(null);
  const { data, loading, error, reload } = useAsync(
    async () =>
      normalizePaged(
        (await api.get<Paged<Subscriber>>(`${BASE}/subscribers`, { params: { page, perPage: 20, search: search || undefined, status: status || undefined, list: list || undefined } })).data,
        page
      ),
    [page, search, status, list],
    EMPTY_PAGE
  );
  const byId = Object.fromEntries(lists.map((l) => [l.id, l]));
  const saved = () => {
    reload();
    reloadLists();
  };
  return (
    <>
      <div className="toolbar">
        <div className="row wrap">
          <SelectField
            label={t("newsletter.lists.title")}
            value={String(list || "")}
            onChange={(v) => {
              setList(v ? Number(v) : 0);
              setPage(1);
            }}
            options={[{ value: "", label: t("newsletter.all") }, ...lists.map((l) => ({ value: String(l.id), label: `${listName(t, l)} (${l.members})` }))]}
          />
          <SelectField
            label={t("newsletter.statusLabel")}
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={["", "subscribed", "unsubscribed", "bounced"].map((s) => ({ value: s, label: s ? t(`newsletter.subscribers.status.${s}`) : t("newsletter.all") }))}
          />
        </div>
        <div className="row wrap">
          <SearchBox
            value={search}
            onSearch={(s) => {
              setSearch(s);
              setPage(1);
            }}
          />
          <button type="button" className="btn btn-secondary btn-sm btn-field-sm" onClick={() => setImporting(true)}>
            <FiUpload aria-hidden="true" /> {t("newsletter.subscribers.import")}
          </button>
          <button type="button" className="btn btn-primary btn-sm btn-field-sm" onClick={() => setEditing({ lists: list && byId[list]?.systemKey !== "customers" ? [list] : [] })}>
            <FiPlus aria-hidden="true" /> {t("newsletter.subscribers.add")}
          </button>
        </div>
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
                <th scope="col">{t("newsletter.subscribers.name")}</th>
                <th scope="col">{t("newsletter.statusLabel")}</th>
                <th scope="col">{t("newsletter.lists.title")}</th>
                <th scope="col">{t("newsletter.subscribers.since")}</th>
                <th scope="col">
                  <span className="sr-only">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((x) => (
                <tr key={x.id}>
                  <td>{x.email}</td>
                  <td dir="auto">{[x.firstName, x.lastName].filter(Boolean).join(" ") || "—"}</td>
                  <td>
                    <StatusBadge status={SUB_BADGES[x.status]} label={t(`newsletter.subscribers.status.${x.status}`)} />
                  </td>
                  <td className="small">{x.lists.map((id) => byId[id] && listName(t, byId[id])).filter(Boolean).join(", ") || "—"}</td>
                  <td className="small">{formatDateTime(x.createdAt)}</td>
                  <td className="row-actions">
                    <button type="button" className="icon-btn" onClick={() => setEditing(x)} aria-label={t("common.edit")} title={t("common.edit")}>
                      <FiEdit2 />
                    </button>
                    <button type="button" className="icon-btn danger" onClick={() => setDeleting(x)} aria-label={t("common.delete")} title={t("common.delete")}>
                      <FiTrash2 />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{t("newsletter.subscribers.none")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      {editing && (
        <SubscriberModal
          subscriber={editing}
          lists={lists}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            saved();
          }}
        />
      )}
      {importing && <ImportModal lists={lists} onClose={() => setImporting(false)} onSaved={saved} />}
      <ConfirmModal
        show={!!deleting}
        title={t("common.delete")}
        body={t("newsletter.subscribers.deleteBody", { email: deleting?.email || "" })}
        confirmLabel={t("common.delete")}
        onConfirm={async () => {
          const x = deleting;
          if (!x) return;
          setDeleting(null);
          try {
            await api.delete(`${BASE}/subscribers/${x.id}`);
            toast.success(t("admin.deleted"));
            saved();
          } catch (err) {
            toast.error(errMsg(err));
          }
        }}
        onCancel={() => setDeleting(null)}
      />
    </>
  );
};

const NumberField = ({ label, hint, value, onChange }: { label: string; hint?: string; value: number; onChange: (x: number | string) => void }) => <TextField type="number" min={1} label={label} hint={hint} value={value} onChange={(v) => onChange(v === "" ? "" : Number(v))} />;

const SettingsTab = () => {
  const { t, errMsg } = useI18n();
  const { data, loading, error, setData } = useAsync(async () => (await api.get<SettingsView>(`${BASE}/settings`)).data, []);
  const [busy, setBusy] = useState(false);
  if (loading || !data) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (k: string) => (x: any) => setData((o) => o && { ...o, [k]: x });
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const { perMinute, perHour, perDay, fromEmail, replyTo, footer, bannerColor, syncCustomers, formEnabled } = data;
      const res = await api.put<SettingsView>(`${BASE}/settings`, { perMinute, perHour, perDay, fromEmail, replyTo, footer, bannerColor, syncCustomers, formEnabled });
      setData(res.data);
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="stack" onSubmit={save}>
      <p>
        {data.transport ? t("newsletter.settings.transport", { transport: t(`newsletter.transports.${data.transport}`) }) : <strong>{t("newsletter.noTransport")}</strong>}{" "}
        <Link to="/admin/settings/cwcloud">{t("newsletter.settings.configure")}</Link>
      </p>
      <fieldset className="fieldset stack">
        <legend>{t("newsletter.settings.limits")}</legend>
        <p className="muted small">{t("newsletter.settings.limitsHint")}</p>
        <div className="form-grid">
          <NumberField label={t("newsletter.settings.perMinute")} value={data.perMinute} onChange={set("perMinute")} />
          <NumberField label={t("newsletter.settings.perHour")} value={data.perHour} onChange={set("perHour")} />
          <NumberField label={t("newsletter.settings.perDay")} value={data.perDay} onChange={set("perDay")} />
        </div>
        <p className="small">{t("newsletter.settings.rate", { duration: duration(t, sendMinutes(1000, data)) })}</p>
      </fieldset>
      <div className="form-grid">
        <TextField type="email" label={t("newsletter.settings.fromEmail")} hint={t("newsletter.settings.fromEmailHint", { email: data.shopFrom || "—" })} value={data.fromEmail} onChange={set("fromEmail")} />
        <TextField type="email" label={t("newsletter.settings.replyTo")} value={data.replyTo} onChange={set("replyTo")} />
      </div>
      <ColorField label={t("newsletter.settings.bannerColor")} value={data.bannerColor} placeholder={data.shopColor} onChange={set("bannerColor")} overridden={!!data.bannerColor} />
      <p className="small muted">{t("newsletter.settings.bannerColorHint")}</p>
      <TextArea label={t("newsletter.settings.footer")} hint={t("newsletter.settings.footerHint")} rows={3} value={data.footer} onChange={set("footer")} />
      <Toggle checked={!!data.syncCustomers} onChange={set("syncCustomers")} label={t("newsletter.settings.syncCustomers")} hint={t("newsletter.settings.syncCustomersHint")} />
      <Toggle checked={!!data.formEnabled} onChange={set("formEnabled")} label={t("newsletter.settings.formEnabled")} hint={t("newsletter.settings.formEnabledHint")} />
      <div className="row end">
        <button type="submit" className="btn btn-primary" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </form>
  );
};

const Newsletter = () => {
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const asked = params.get("tab") || "";
  const tab = TABS.includes(asked) ? asked : "campaigns";
  const list = Number(params.get("list")) || 0;
  const go = (next: string, l = 0) => setParams({ ...(next !== "campaigns" ? { tab: next } : {}), ...(l ? { list: String(l) } : {}) }, { replace: true });
  const lists = useAsync(async () => (await api.get<List[]>(`${BASE}/lists`)).data || [], [], []);
  return (
    <div className="stack newsletter-admin">
      <PageHead title={t("admin.nav.newsletter")} subtitle={t("newsletter.subtitle")} />
      <Tabs tabs={TABS.map((id) => ({ id, label: t(`newsletter.tabs.${id}`) }))} active={tab} onChange={(id) => go(id)} />
      {tab === "campaigns" && <Campaigns />}
      {tab === "lists" && <Lists lists={lists.data} loading={lists.loading} error={lists.error} reload={lists.reload} onShow={(id) => go("subscribers", id)} />}
      {tab === "subscribers" && <Subscribers lists={lists.data} list={list} setList={(l) => go("subscribers", l)} reloadLists={lists.reload} />}
      {tab === "settings" && <SettingsTab />}
    </div>
  );
};

export default Newsletter;
