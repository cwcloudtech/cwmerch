import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiCopy, FiEdit2, FiExternalLink, FiFolder, FiFolderPlus, FiSave, FiTrash2, FiUploadCloud } from "react-icons/fi";
import { api, normalizePaged, type Paged } from "../../api/client";
import { useI18n, type Vars } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, Field, FilterField, Modal, Pagination, SelectField, Spinner, TextField, Toggle } from "../../components/ui";
import ModelViewer from "../../components/ModelViewer";
import { MediaGrid, MediaThumb, UploadZone, folderOptions, formatBytes, useMediaFolders } from "../../components/MediaPicker";
import type { MediaDetail, MediaFacet, MediaFacets, MediaItem, MediaUse, Term } from "../../api/types";

const PER_PAGE = 40;
const SORTS = ["newest", "oldest", "name", "name-desc"];

// usageLink is where an image is shown, as a back-office link.
const usageLink = (u: MediaUse) => {
  switch (u.kind) {
    case "product":
      return `/admin/products/${u.id}`;
    case "page":
    case "post":
      return `/admin/content/${u.id}`;
    case "category":
      return "/admin/categories";
    case "tag":
      return "/admin/tags";
    case "appearance":
      return "/admin/appearance";
    case "settings":
      return "/admin/settings";
    default:
      return null;
  }
};

// The type filter: PNG, JPEG/JPG, GIF, SVG and 3D models always offered
// (with their MIME type), the other types found in the library after them.
const MAIN_TYPES = [
  { value: "png", label: "PNG", mime: "image/png" },
  { value: "jpeg", label: "JPEG / JPG", mime: "image/jpeg" },
  { value: "gif", label: "GIF", mime: "image/gif" },
  { value: "svg", label: "SVG", mime: "image/svg+xml" },
  { value: "glb", label: "GLB 3D", mime: "model/gltf-binary" },
];
const typeOptions = (t: (key: string, vars?: Vars) => string, found: MediaFacet[]) => {
  const count = (v: string) => found.find((f) => f.value === v)?.count ?? 0;
  return [
    { value: "", label: t("media.allTypes") },
    ...MAIN_TYPES.map((m) => ({ value: m.value, label: `${m.label} — ${m.mime} (${count(m.value)})` })),
    ...found.filter((f) => !MAIN_TYPES.some((m) => m.value === f.value)).map((f) => ({ value: f.value, label: `${f.value.toUpperCase()} (${f.count})` })),
  ];
};

// MediaDetails is an image's window: preview, file, type, dimensions,
// weight, date, address, title, alternative text, folders, where it is
// shown, delete (only when nothing shows it).
interface MediaDetailsProps {
  id: number | null;
  folders: Term[];
  onClose: () => void;
  onChanged: () => void;
}

const MediaDetails = ({ id, folders, onClose, onChanged }: MediaDetailsProps) => {
  const { t, errMsg, formatDateTime } = useI18n();
  const [item, setItem] = useState<null | MediaDetail>(null);
  const [error, setError] = useState<any>(null);
  const [form, setForm] = useState<{ title: string; alt: string; folders: number[] }>({ title: "", alt: "", folders: [] });
  const [natural, setNatural] = useState<null | { width: number; height: number }>(null);
  const [busy, setBusy] = useState(false);
  const [confirm, setConfirm] = useState(false);
  useEffect(() => {
    if (!id) return;
    setItem(null);
    setError(null);
    setNatural(null);
    api
      .get<MediaDetail>(`/v1/admin/media/${id}`)
      .then(({ data }) => {
        setItem(data);
        setForm({ title: data.name || "", alt: data.alt || "", folders: data.folders || [] });
      })
      .catch(setError);
  }, [id]);
  useEffect(() => {
    if (!item?.src || (item.width && item.height)) return;
    const img = new Image();
    img.onload = () => setNatural({ width: img.naturalWidth, height: img.naturalHeight });
    img.src = item.src;
  }, [item]);
  const save = async () => {
    setBusy(true);
    try {
      const { data } = await api.put<MediaItem>(`/v1/admin/media/${id}`, { title: form.title, alt: form.alt, folders: form.folders.map(Number) });
      setItem((it) => it && { ...it, ...data });
      toast.success(t("media.saved"));
      onChanged?.();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  const remove = async () => {
    setBusy(true);
    try {
      await api.delete(`/v1/admin/media/${id}`);
      toast.success(t("media.deleted"));
      onChanged?.();
      onClose();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
      setConfirm(false);
    }
  };
  const w = item?.width || natural?.width;
  const h = item?.height || natural?.height;
  const used = !!item?.usage?.length;
  return (
    <Modal
      show={!!id}
      wide
      title={item?.name || t("media.details")}
      onClose={onClose}
      footer={
        item && (
          <>
            <button
              type="button"
              className="btn btn-danger"
              onClick={() => setConfirm(true)}
              disabled={busy || used}
              title={used ? t("media.inUseHint") : undefined}
            >
              <FiTrash2 aria-hidden="true" /> {t(item?.model ? "media.deleteModel" : "media.delete")}
            </button>
            <span className="grow" />
            <button type="button" className="btn btn-secondary" onClick={onClose}>
              {t("common.close")}
            </button>
            <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
              <FiSave aria-hidden="true" /> {t("common.save")}
            </button>
          </>
        )
      }
    >
      <ErrorBox error={error} />
      {!item && !error && <Spinner />}
      {item && (
        <div className="media-details">
          <div className={`media-details-preview ${item.model ? "is-model" : ""}`}>
            {item.model ? <ModelViewer src={item.src || ""} poster={item.poster} alt={item.alt || item.name} ar={false} /> : <MediaThumb item={item} />}
          </div>
          <div className="media-details-info">
            <dl className="media-facts">
              <dt>{t("media.file")}</dt>
              <dd className="break">{item.file || "—"}</dd>
              <dt>{t("media.type")}</dt>
              <dd>{item.mime}</dd>
              {!item.model && (
                <>
                  <dt>{t("media.dimensions")}</dt>
                  <dd>{w && h ? `${w} × ${h} px` : "—"}</dd>
                </>
              )}
              <dt>{t("media.size")}</dt>
              <dd>{formatBytes(item.size) || "—"}</dd>
              <dt>{t("media.date")}</dt>
              <dd>{formatDateTime(item.date) || "—"}</dd>
              <dt>{t("media.address")}</dt>
              <dd className="media-address">
                <input className="input input-sm" readOnly value={item.src} onFocus={(e) => e.target.select()} aria-label={t("media.address")} />
                <button
                  type="button"
                  className="icon-btn"
                  title={t("media.copy")}
                  aria-label={t("media.copy")}
                  onClick={() => navigator.clipboard?.writeText(item.src).then(() => toast.success(t("media.copied")))}
                >
                  <FiCopy />
                </button>
                <a className="icon-btn" href={item.src} target="_blank" rel="noreferrer" title={t("media.openFile")} aria-label={t("media.openFile")}>
                  <FiExternalLink />
                </a>
              </dd>
            </dl>
            <TextField label={t("media.name")} value={form.title} onChange={(title) => setForm((f) => ({ ...f, title }))} maxLength={200} required />
            <TextField label={t("media.alt")} hint={t(item?.model ? "media.altHintModel" : "media.altHint")} value={form.alt} onChange={(alt) => setForm((f) => ({ ...f, alt }))} maxLength={250} />
            {folders.length > 0 && (
              // one folder per image: choosing another one moves it (never
              // in two folders at once)
              <SelectField
                label={t("media.folder")}
                value={form.folders.length ? String(form.folders[0]) : "none"}
                onChange={(v) => setForm((s) => ({ ...s, folders: v === "none" ? [] : [Number(v)] }))}
                options={folderOptions(t, folders, { all: false })}
              />
            )}
            <div className="media-usage">
              <span className="field-label">{t("media.usage")}</span>
              {used ? (
                <ul>
                  {item.usage.map((u, i) => {
                    const to = usageLink(u);
                    const label = `${t(`media.kinds.${u.kind}`)}${u.title ? ` « ${u.title} »` : ""}${u.role ? ` — ${t(`media.roles.${u.role}`)}` : ""}`;
                    return <li key={i}>{to ? <Link to={to}>{label}</Link> : label}</li>;
                  })}
                </ul>
              ) : (
                <p className="muted small">{t("media.unused")}</p>
              )}
            </div>
          </div>
        </div>
      )}
      <ConfirmModal
        show={confirm}
        title={t(item?.model ? "media.deleteModel" : "media.delete")}
        body={t("media.deleteConfirm", { name: item?.name || "" })}
        confirmLabel={t(item?.model ? "media.deleteModel" : "media.delete")}
        onConfirm={remove}
        onCancel={() => setConfirm(false)}
      />
    </Modal>
  );
};

// FolderManager creates, renames and deletes the folders.
const FolderManager = ({ show, folders, onClose, onChanged }: { show: boolean; folders: Term[]; onClose: () => void; onChanged: () => void }) => {
  const { t, errMsg } = useI18n();
  const [name, setName] = useState("");
  const [edit, setEdit] = useState<{ id: number; name: string } | null>(null); // {id, name}
  const [deleting, setDeleting] = useState<Term | null>(null);
  const run = async (fn: () => Promise<void>) => {
    try {
      await fn();
      onChanged();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  return (
    <Modal show={show} title={t("media.manageFolders")} onClose={onClose}>
      <form
        className="row align-end"
        onSubmit={(e) => {
          e.preventDefault();
          if (!name.trim()) return;
          run(async () => {
            await api.post<Term>("/v1/admin/media/folders", { name: name.trim() });
            setName("");
          });
        }}
      >
        <TextField label={t("media.newFolder")} value={name} onChange={setName} className="grow" maxLength={100} />
        <button type="submit" className="btn btn-primary" disabled={!name.trim()}>
          <FiFolderPlus aria-hidden="true" /> {t("media.addFolder")}
        </button>
      </form>
      <ul className="media-folder-list">
        {folders.map((f) =>
          edit && edit.id === f.id ? (
            <li key={f.id}>
              <form
                className="row grow"
                onSubmit={(e) => {
                  e.preventDefault();
                  run(async () => {
                    if (!edit) return;
                    await api.put<Term>(`/v1/admin/media/folders/${f.id}`, { name: edit.name });
                    setEdit(null);
                  });
                }}
              >
                <input className="input grow" value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} aria-label={t("media.name")} autoFocus />
                <button type="submit" className="btn btn-primary btn-sm">
                  {t("common.save")}
                </button>
                <button type="button" className="btn btn-secondary btn-sm" onClick={() => setEdit(null)}>
                  {t("common.cancel")}
                </button>
              </form>
            </li>
          ) : (
            <li key={f.id}>
              <FiFolder aria-hidden="true" /> <span className="grow">{f.name}</span>
              <span className="muted small">{t("media.count", { count: f.count || 0 })}</span>
              <Toggle
                label={t("media.hideFolder")}
                checked={!!f.hidden}
                onChange={(hidden) =>
                  run(async () => {
                    await api.put<Term>(`/v1/admin/media/folders/${f.id}`, { hidden });
                  })
                }
              />
              <button type="button" className="icon-btn" onClick={() => setEdit({ id: f.id, name: f.name })} aria-label={t("media.renameFolder", { name: f.name })}>
                <FiEdit2 />
              </button>
              <button type="button" className="icon-btn" onClick={() => setDeleting(f)} aria-label={t("media.deleteFolder", { name: f.name })}>
                <FiTrash2 />
              </button>
            </li>
          ),
        )}
        {!folders.length && <li className="muted small">{t("media.noFolders")}</li>}
      </ul>
      {folders.length > 0 && <p className="muted small">{t("media.hideFolderHint")}</p>}
      <ConfirmModal
        show={!!deleting}
        title={t("media.deleteFolder", { name: deleting?.name || "" })}
        body={t("media.deleteFolderConfirm")}
        confirmLabel={t("common.delete")}
        onConfirm={() =>
          run(async () => {
            if (!deleting) return;
            await api.delete(`/v1/admin/media/folders/${deleting.id}`);
            setDeleting(null);
          })
        }
        onCancel={() => setDeleting(null)}
      />
    </Modal>
  );
};

// MediaLibrary is the shop's images (WordPress' media library, shared with
// a WordPress still running): search, filters, folders, several uploads at
// once, details, where each one is shown, deletion of the unused ones.
const MediaLibrary = () => {
  const { t, errMsg } = useI18n();
  const [q, setQ] = useState({ search: "", from: "", to: "", type: "", folder: "", sort: "newest", page: 1 });
  const [res, setRes] = useState<null | Paged<MediaItem>>(null);
  const [error, setError] = useState<any>(null);
  const [loading, setLoading] = useState(true);
  const [facets, setFacets] = useState<null | MediaFacets>(null);
  const [folders, reloadFolders] = useMediaFolders();
  const [selected, setSelected] = useState<MediaItem[]>([]);
  const [open, setOpen] = useState<null | number>(null);
  const [showUpload, setShowUpload] = useState(false);
  const [showFolders, setShowFolders] = useState(false);
  const [moveTo, setMoveTo] = useState("");
  const seq = useRef(0);
  const set = (k: string) => (v: any) => setQ((s) => ({ ...s, [k]: v, page: k === "page" ? v : 1 }));
  const load = useCallback(() => {
    const id = ++seq.current;
    setLoading(true);
    api
      .get<Paged<MediaItem>>("/v1/admin/media/", { params: { search: q.search, from: q.from || undefined, to: q.to || undefined, type: q.type, folder: q.folder, sort: q.sort, page: q.page, perPage: PER_PAGE, models: 1 } })
      .then(({ data }) => {
        if (id !== seq.current) return;
        setRes(normalizePaged(data, q.page, PER_PAGE));
        setError(null);
      })
      .catch((err) => id === seq.current && setError(err))
      .finally(() => id === seq.current && setLoading(false));
  }, [q]);
  const loadFacets = useCallback(() => {
    api
      .get<MediaFacets>("/v1/admin/media/facets", { params: { models: 1 } })
      .then(({ data }) => setFacets(data))
      .catch(() => setFacets(null));
  }, []);
  useEffect(load, [load]);
  useEffect(loadFacets, [loadFacets]);
  const refresh = () => {
    load();
    loadFacets();
    reloadFolders();
  };
  const toggle = (it: MediaItem) => setSelected((sel) => (sel.some((s) => s.id === it.id) ? sel.filter((s) => s.id !== it.id) : [...sel, it]));
  const move = async () => {
    try {
      await api.put("/v1/admin/media/folder", { ids: selected.map((s) => s.id), folder: moveTo === "none" ? 0 : Number(moveTo) });
      toast.success(t("media.moved", { count: selected.length }));
      setSelected([]);
      setMoveTo("");
      refresh();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const currentFolder = Number(q.folder) || 0;
  return (
    <div>
      <PageHead title={t("media.title")} subtitle={facets ? t("media.total", { count: facets.total }) : undefined}>
        <Link className="btn btn-secondary" to="/admin/media/reimport">
          {t("admin.nav.imageReimport")}
        </Link>
        <button type="button" className="btn btn-secondary" onClick={() => setShowFolders(true)}>
          <FiFolder aria-hidden="true" /> {t("media.manageFolders")}
        </button>
        <button type="button" className="btn btn-primary" onClick={() => setShowUpload((v) => !v)} aria-expanded={showUpload}>
          <FiUploadCloud aria-hidden="true" /> {t("media.upload")}
        </button>
      </PageHead>
      {showUpload && (
        <div className="card media-upload-card">
          {currentFolder > 0 && <p className="muted small">{t("media.uploadInto", { name: folders.find((f) => f.id === currentFolder)?.name || "" })}</p>}
          <UploadZone
            folder={currentFolder}
            onUploaded={(items) => {
              toast.success(t("media.uploaded", { count: items.length }));
              refresh();
            }}
          />
        </div>
      )}
      <div className="media-filters">
        <FilterField label={t("media.search")} placeholder={t("media.searchHint")} value={q.search} onChange={set("search")} className="grow" />
        <SelectField
          label={t("media.folder")}
          value={q.folder}
          onChange={set("folder")}
          options={folderOptions(t, folders).map((o) =>
            o.value === "none" ? { ...o, label: `${o.label} (${facets?.folders?.find((f) => f.value === "none")?.count ?? 0})` } : o,
          )}
        />
        <Field label={t("range.from")} className="media-date">
          {(id) => <input id={id} className="input" type="date" value={q.from} max={q.to || undefined} onChange={(e) => set("from")(e.target.value)} />}
        </Field>
        <Field label={t("range.to")} className="media-date">
          {(id) => <input id={id} className="input" type="date" value={q.to} min={q.from || undefined} onChange={(e) => set("to")(e.target.value)} />}
        </Field>
        {(q.from || q.to) && (
          <button type="button" className="link-btn small media-dates-clear" onClick={() => setQ((x) => ({ ...x, from: "", to: "", page: 1 }))}>
            {t("media.allDates")}
          </button>
        )}
        <SelectField
          label={t("media.type")}
          value={q.type}
          onChange={set("type")}
          options={typeOptions(t, facets?.types || [])}
        />
        <SelectField label={t("media.sort")} value={q.sort} onChange={set("sort")} options={SORTS.map((s) => ({ value: s, label: t(`media.sorts.${s}`) }))} />
      </div>
      {selected.length > 0 && (
        <div className="media-bulk">
          <strong>{t("media.selected", { count: selected.length })}</strong>
          <SelectField
            label={t("media.moveTo")}
            value={moveTo}
            onChange={setMoveTo}
            placeholder={t("media.moveToPick")}
            options={folderOptions(t, folders, { all: false })}
          />
          <button type="button" className="btn btn-primary btn-sm" disabled={!moveTo} onClick={move}>
            {t("media.move")}
          </button>
          <button type="button" className="link-btn small" onClick={() => setSelected([])}>
            {t("media.clearSelection")}
          </button>
        </div>
      )}
      <ErrorBox error={error} />
      {loading && !res ? (
        <Spinner />
      ) : res?.items.length ? (
        <>
          <MediaGrid items={res.items} selected={selected} onToggle={toggle} onOpen={(it) => setOpen(it.id)} selectable />
          <Pagination page={res.page} totalPages={res.totalPages} onChange={set("page")} />
        </>
      ) : (
        <p className="muted">{t("media.empty")}</p>
      )}
      <MediaDetails id={open} folders={folders} onClose={() => setOpen(null)} onChanged={refresh} />
      <FolderManager show={showFolders} folders={folders} onClose={() => setShowFolders(false)} onChanged={refresh} />
    </div>
  );
};

export default MediaLibrary;
