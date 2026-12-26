import { type FormEvent, useState } from "react";
import { toast } from "react-toastify";
import { FiEdit2, FiEye, FiEyeOff, FiPlus, FiSave, FiTrash2, FiX } from "react-icons/fi";
import { api, EMPTY_PAGE, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { stripHtml } from "../../lib/util";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { ConfirmModal, ErrorBox, Modal, Pagination, SelectField, Spinner, TextField, Toggle } from "../../components/ui";
import RichTextEditor from "../../components/RichTextEditor";
import { AnnouncementPreview } from "../../components/AnnouncementBanner";
import { ImageField } from "../../components/seo/SeoPanel";
import type { AnnouncementLayout, ShopAnnouncement } from "../../api/types";

const STATUSES = ["", "active", "scheduled", "expired", "disabled"];

const statusOf = (a: ShopAnnouncement) => (!a.enabled ? "disabled" : a.expired ? "expired" : a.scheduled ? "scheduled" : "active");
const STATUS_BADGE: Record<string, string> = { active: "completed", scheduled: "processing", expired: "failed", disabled: "pending" };

// The layout fields (1.5.12) sent with every save.
const LAYOUT: (keyof AnnouncementLayout)[] = ["popup", "display", "image", "imageAlt", "imagePosition", "buttonText", "buttonLink", "height", "heightMobile", "width", "widthMobile", "padding", "paddingMobile", "gap", "delay"];
const NUMBERS = ["height", "heightMobile", "width", "widthMobile", "padding", "paddingMobile", "gap", "delay"];

// body is what the API gets for an announcement (also the table's switches).
const bodyOf = (a: Partial<ShopAnnouncement>, startsAt: string | null = a.startsAt || null, expiresAt: string | null = a.expiresAt || null) => {
  const body: Record<string, any> = {
    title: a.title,
    content: a.content,
    enabled: !!a.enabled,
    placement: a.placement,
    background: a.background || "",
    dismissible: !!a.dismissible,
    position: Number(a.position) || 0,
    startsAt,
    expiresAt,
  };
  LAYOUT.forEach((k) => {
    body[k] = NUMBERS.includes(k) ? Number(a[k]) || 0 : k === "popup" ? !!a[k] : a[k] || "";
  });
  return body;
};

// datetime-local value (local time) <-> ISO (UTC) for the API.
const pad = (n: number) => String(n).padStart(2, "0");
const toLocalInput = (iso: string | null | undefined) => {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
const fromLocalInput = (v: string) => (v ? new Date(v).toISOString() : null);

const EMPTY = {
  id: 0,
  title: "",
  content: "",
  enabled: true,
  placement: "home",
  background: "",
  dismissible: true,
  position: 0,
  startsAt: null,
  expiresAt: null,
  popup: false,
  display: "card",
  image: "",
  imageAlt: "",
  imagePosition: "start",
  buttonText: "",
  buttonLink: "",
  height: 0,
  heightMobile: 0,
  width: 0,
  widthMobile: 0,
  padding: 0,
  paddingMobile: 0,
  gap: 0,
  delay: 0,
};

// SizeField is a size in pixels (empty = the default).
interface SizeFieldProps {
  label: string;
  hint: string;
  value: number;
  onChange: (v: number) => void;
  placeholder?: string;
}

const SizeField = ({ label, hint, value, onChange, placeholder }: SizeFieldProps) => (
  <TextField label={label} hint={hint} type="number" min="0" value={Number(value) > 0 ? value : ""} placeholder={placeholder} onChange={(v) => onChange(v === "" ? 0 : Number(v))} />
);

interface AnnouncementModalProps {
  announcement: Partial<ShopAnnouncement>;
  onClose: () => void;
  onSaved: () => void;
}

const AnnouncementModal = ({ announcement, onClose, onSaved }: AnnouncementModalProps) => {
  const { t, errMsg } = useI18n();
  const isNew = !announcement.id;
  const [a, setA] = useState({ ...EMPTY, ...announcement });
  const [expires, setExpires] = useState(toLocalInput(announcement.expiresAt));
  const [starts, setStarts] = useState(toLocalInput(announcement.startsAt));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  const set = (k: string) => (v: any) => setA((x) => ({ ...x, [k]: v }));
  const customBg = !!a.background;

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const body = bodyOf(a, fromLocalInput(starts), fromLocalInput(expires));
      if (isNew) await api.post<ShopAnnouncement>("/v1/admin/announcements", body);
      else await api.put<ShopAnnouncement>(`/v1/admin/announcements/${a.id}`, body);
      toast.success(t("admin.saved"));
      onSaved();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal show wide title={isNew ? t("admin.announcements.add") : t("admin.announcements.edit")} onClose={onClose}>
      <form className="stack" onSubmit={save}>
        <TextField label={t("admin.announcements.title")} hint={t("admin.announcements.titleHint")} value={a.title} onChange={set("title")} />
        <RichTextEditor label={t("admin.announcements.content")} value={a.content} onChange={set("content")} minHeight={180} />
        <div className="form-grid">
          <SelectField
            label={t("admin.announcements.placement")}
            value={a.placement}
            onChange={set("placement")}
            options={["home", "all"].map((x) => ({ value: x, label: t(`admin.announcements.placements.${x}`) }))}
          />
          <TextField
            label={t("admin.announcements.startsAt")}
            hint={t("admin.announcements.startsHint")}
            type="datetime-local"
            value={starts}
            onChange={setStarts}
          />
          <TextField
            label={t("admin.announcements.expiresAt")}
            hint={t("admin.announcements.expiresHint")}
            type="datetime-local"
            value={expires}
            onChange={setExpires}
          />
          <SelectField
            label={t("admin.announcements.background")}
            value={customBg ? "custom" : "theme"}
            onChange={(v) => set("background")(v === "custom" ? a.background || "#0a7fae" : "")}
            options={[
              { value: "theme", label: t("admin.announcements.bgTheme") },
              { value: "custom", label: t("admin.announcements.bgCustom") },
            ]}
          />
          {customBg && <TextField label={t("admin.announcements.color")} type="color" value={a.background} onChange={set("background")} />}
          <TextField label={t("admin.announcements.position")} hint={t("admin.announcements.positionHint")} type="number" value={a.position} onChange={set("position")} />
        </div>
        <div className="row wrap">
          <Toggle checked={!!a.enabled} onChange={set("enabled")} label={t("admin.announcements.enabled")} />
          <Toggle checked={!!a.dismissible} onChange={set("dismissible")} label={t("admin.announcements.dismissible")} hint={a.popup ? t("admin.announcements.dismissiblePopupHint") : undefined} />
        </div>
        <fieldset className="fieldset stack">
          <legend>{t("admin.announcements.layout")}</legend>
          <div className="form-grid">
            <SelectField
              label={t("admin.announcements.displayMode")}
              value={a.popup ? "popup" : a.display}
              onChange={(v) => setA((x) => (v === "popup" ? { ...x, popup: true } : { ...x, popup: false, display: v }))}
              options={["card", "banner", "popup"].map((x) => ({ value: x, label: t(`admin.announcements.displays.${x}`) }))}
              hint={t(`admin.announcements.displayHints.${a.popup ? "popup" : a.display}`)}
            />
            {a.popup && (
              <TextField label={t("admin.announcements.delay")} hint={t("admin.announcements.delayHint")} type="number" min="0" max="600" value={a.delay} onChange={(v) => set("delay")(Number(v) || 0)} />
            )}
          </div>
          <ImageField label={t("admin.announcements.image")} hint={t("admin.announcements.imageHint")} value={a.image} onChange={set("image")} />
          {a.image && (
            <div className="form-grid">
              <SelectField
                label={t("admin.announcements.imagePosition")}
                value={a.imagePosition}
                onChange={set("imagePosition")}
                options={["start", "end", "top", "background"].map((x) => ({ value: x, label: t(`admin.announcements.imagePositions.${x}`) }))}
              />
              <TextField label={t("admin.announcements.imageAlt")} hint={t("admin.announcements.imageAltHint")} value={a.imageAlt} onChange={set("imageAlt")} />
            </div>
          )}
          <div className="form-grid">
            <TextField label={t("admin.announcements.buttonText")} hint={t("admin.announcements.buttonHint")} value={a.buttonText} onChange={set("buttonText")} />
            <TextField label={t("admin.announcements.buttonLink")} placeholder="/categorie/promotions" value={a.buttonLink} onChange={set("buttonLink")} />
          </div>
          <div className="form-grid">
            {a.popup ? (
              <>
                <SizeField label={t("admin.announcements.width")} hint={t("admin.announcements.widthHint")} placeholder="560" value={a.width} onChange={set("width")} />
                <SizeField label={t("admin.announcements.widthMobile")} hint={t("admin.announcements.mobileHint")} value={a.widthMobile} onChange={set("widthMobile")} />
              </>
            ) : (
              a.display === "banner" && (
                <>
                  <SizeField label={t("admin.announcements.height")} hint={t("admin.announcements.heightHint")} value={a.height} onChange={set("height")} />
                  <SizeField label={t("admin.announcements.heightMobile")} hint={t("admin.announcements.mobileHint")} value={a.heightMobile} onChange={set("heightMobile")} />
                </>
              )
            )}
            <SizeField label={t("admin.announcements.padding")} hint={t("admin.announcements.sizeHint")} value={a.padding} onChange={set("padding")} />
            <SizeField label={t("admin.announcements.paddingMobile")} hint={t("admin.announcements.mobileHint")} value={a.paddingMobile} onChange={set("paddingMobile")} />
            <SizeField label={t("admin.announcements.gap")} hint={t("admin.announcements.sizeHint")} value={a.gap} onChange={set("gap")} />
          </div>
        </fieldset>
        {(stripHtml(a.content) || a.image || a.buttonText) && (
          <fieldset className="fieldset stack">
            <legend>{t("admin.announcements.preview")}</legend>
            <AnnouncementPreview announcement={a} />
          </fieldset>
        )}
        <ErrorBox error={error} />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || (!stripHtml(a.content) && !/<img/i.test(a.content) && !a.image && !a.buttonText)}>
            <FiSave aria-hidden="true" /> {isNew ? t("admin.announcements.create") : t("common.saveChanges")}
          </button>
        </div>
      </form>
    </Modal>
  );
};

const Announcements = () => {
  const { t, errMsg, formatDateTime } = useI18n();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [editing, setEditing] = useState<Partial<ShopAnnouncement> | null>(null);
  const [deleting, setDeleting] = useState<null | ShopAnnouncement>(null);
  const { data, loading, error, reload } = useAsync(
    async () =>
      normalizePaged(
        (await api.get<Paged<ShopAnnouncement>>("/v1/admin/announcements", { params: { page, perPage: 20, search: search || undefined, status: status || undefined } })).data,
        page
      ),
    [page, search, status],
    EMPTY_PAGE
  );

  const toggle = async (a: ShopAnnouncement, key: "enabled" | "popup" = "enabled") => {
    try {
      await api.put<ShopAnnouncement>(`/v1/admin/announcements/${a.id}`, bodyOf({ ...a, [key]: !a[key] }));
      toast.success(t("admin.saved"));
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <div className="stack">
      <PageHead title={t("admin.nav.announcements")} subtitle={t("admin.announcements.subtitle")} />
      <div className="toolbar">
        <SelectField
          label={t("admin.announcements.status")}
          value={status}
          onChange={(v) => {
            setStatus(v);
            setPage(1);
          }}
          options={STATUSES.map((s) => ({ value: s, label: t(s ? `admin.announcements.statuses.${s}` : "admin.announcements.allStatuses") }))}
        />
        <div className="row wrap">
          <SearchBox
            value={search}
            onSearch={(s) => {
              setSearch(s);
              setPage(1);
            }}
          />
          <button type="button" className="btn btn-primary btn-sm btn-field-sm" onClick={() => setEditing(EMPTY)}>
            <FiPlus aria-hidden="true" /> {t("admin.announcements.add")}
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
                <th scope="col">{t("admin.announcements.title")}</th>
                <th scope="col">{t("admin.announcements.status")}</th>
                <th scope="col">{t("admin.announcements.placement")}</th>
                <th scope="col">{t("admin.announcements.modal")}</th>
                <th scope="col" className="num">
                  {t("admin.announcements.position")}
                </th>
                <th scope="col">{t("admin.announcements.expiresAt")}</th>
                <th scope="col">{t("admin.announcements.updated")}</th>
                <th scope="col">
                  <span className="sr-only">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((a) => {
                const st = statusOf(a);
                return (
                  <tr key={a.id}>
                    <td>
                      <button type="button" className="link-btn" onClick={() => setEditing(a)}>
                        {a.title || stripHtml(a.content).slice(0, 80)}
                      </button>
                    </td>
                    <td>
                      <span className={`badge badge-${STATUS_BADGE[st]}`}>{t(`admin.announcements.statuses.${st}`)}</span>
                    </td>
                    <td>{t(`admin.announcements.placements.${a.placement}`)}</td>
                    <td>
                      <Toggle checked={!!a.popup} onChange={() => toggle(a, "popup")} label={<span className="sr-only">{t("admin.announcements.modalFor", { title: a.title })}</span>} />
                    </td>
                    <td className="num">{a.position}</td>
                    <td className="small">{a.expiresAt ? formatDateTime(a.expiresAt) : "—"}</td>
                    <td className="small">{formatDateTime(a.updatedAt)}</td>
                    <td className="row-actions">
                      <button type="button" className="icon-btn" onClick={() => setEditing(a)} aria-label={t("common.edit")} title={t("common.edit")}>
                        <FiEdit2 />
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        onClick={() => toggle(a)}
                        aria-label={a.enabled ? t("admin.announcements.disable") : t("admin.announcements.enable")}
                        title={a.enabled ? t("admin.announcements.disable") : t("admin.announcements.enable")}
                      >
                        {a.enabled ? <FiEyeOff /> : <FiEye />}
                      </button>
                      <button type="button" className="icon-btn danger" onClick={() => setDeleting(a)} aria-label={t("common.delete")} title={t("common.delete")}>
                        <FiTrash2 />
                      </button>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{t("admin.announcements.none")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      {editing && (
        <AnnouncementModal
          announcement={editing}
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
        body={t("admin.announcements.deleteBody", { title: deleting?.title || "" })}
        confirmLabel={t("common.delete")}
        onConfirm={async () => {
          const a = deleting;
          if (!a) return;
          setDeleting(null);
          try {
            await api.delete(`/v1/admin/announcements/${a.id}`);
            toast.success(t("admin.deleted"));
            reload();
          } catch (err) {
            toast.error(errMsg(err));
          }
        }}
        onCancel={() => setDeleting(null)}
      />
    </div>
  );
};

export default Announcements;
