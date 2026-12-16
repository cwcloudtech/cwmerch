import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiBox, FiCheck, FiImage, FiUploadCloud } from "react-icons/fi";
import { api, asArray, normalizePaged } from "../api/client";
import { useI18n } from "../i18n/I18nContext";
import { uploadMedia } from "./admin";
import { FilterField, Modal, Pagination, SelectField, Spinner, Tabs } from "./ui";

// The media library's shared pieces (since 1.4.154): the picker every image
// field and the editors open ("Media library" to reuse an image already
// uploaded, "Upload" for new ones, several at once), its grid and its
// upload zone, also used by the Media library page.

export const formatBytes = (n) => {
  if (!n) return "";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10 * 1024 ? 1 : 0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
};

// uploadFiles uploads images 3 at a time, in a folder (0: none); onItem(i,
// state) follows each one ({status: "uploading"|"done"|"error", item, error}).
export const uploadFiles = async (files, { folder = 0, onItem } = {}) => {
  const out = new Array(files.length);
  let next = 0;
  const worker = async () => {
    while (next < files.length) {
      const i = next++;
      onItem?.(i, { status: "uploading" });
      try {
        const fd = new FormData();
        fd.append("file", files[i]);
        if (folder) fd.append("folder", String(folder));
        const { data } = folder ? await api.post("/v1/admin/media", fd, { headers: { "Content-Type": "multipart/form-data" } }) : { data: await uploadMedia(api, files[i]) };
        out[i] = data;
        onItem?.(i, { status: "done", item: data });
      } catch (error) {
        onItem?.(i, { status: "error", error });
      }
    }
  };
  await Promise.all([worker(), worker(), worker()]);
  return out.filter(Boolean);
};

// MediaThumb is an image's square preview (an icon when it can't be loaded).
export const MediaThumb = ({ item }) => {
  const [broken, setBroken] = useState(false);
  const src = item?.model ? item.poster : item?.src;
  useEffect(() => setBroken(false), [src]);
  if (item?.model) {
    // a 3D model: its preview image (or a box) with the "3D" badge of the product pages
    return (
      <span className="media-thumb-model">
        {src && !broken ? (
          <img src={src} alt={item.alt || ""} loading="lazy" onError={() => setBroken(true)} />
        ) : (
          <FiBox aria-hidden="true" className="media-thumb-model-icon" />
        )}
        <span className="thumb-badge">3D</span>
      </span>
    );
  }
  if (broken || !item?.src) {
    return (
      <span className="media-thumb-broken" role="img" aria-label={item?.name || ""}>
        <FiImage aria-hidden="true" />
      </span>
    );
  }
  return <img src={item.src} alt={item.alt || ""} loading="lazy" onError={() => setBroken(true)} />;
};

// MediaGrid shows images as tiles; onToggle selects one, onOpen opens it.
export const MediaGrid = ({ items, selected = [], onToggle, onOpen, selectable }) => {
  const { t } = useI18n();
  const isSel = (id) => selected.some((s) => s.id === id);
  return (
    <ul className="media-grid">
      {items.map((it) => (
        <li key={it.id} className={`media-tile ${isSel(it.id) ? "is-selected" : ""}`}>
          <button
            type="button"
            className="media-tile-img"
            onClick={() => (onOpen ? onOpen(it) : onToggle?.(it))}
            title={it.name}
            aria-label={onOpen ? t("media.open", { name: it.name }) : t("media.select", { name: it.name })}
            aria-pressed={!onOpen ? isSel(it.id) : undefined}
          >
            <MediaThumb item={it} />
          </button>
          {selectable && (
            <label className="media-tile-check" title={t("media.select", { name: it.name })}>
              <input type="checkbox" checked={isSel(it.id)} onChange={() => onToggle?.(it)} aria-label={t("media.select", { name: it.name })} />
            </label>
          )}
          {!selectable && isSel(it.id) && (
            <span className="media-tile-badge" aria-hidden="true">
              <FiCheck />
            </span>
          )}
          <span className="media-tile-name" title={it.name}>
            {it.name}
          </span>
          <span className="media-tile-meta">
            {[it.width && it.height ? `${it.width}×${it.height}` : "", formatBytes(it.size)].filter(Boolean).join(" · ")}
          </span>
        </li>
      ))}
    </ul>
  );
};

// UploadZone drops or picks images (several at once) and uploads them.
export const UploadZone = ({ folder = 0, multiple = true, onUploaded }) => {
  const { t, errMsg } = useI18n();
  const [drag, setDrag] = useState(false);
  const [rows, setRows] = useState([]); // {name, status, error}
  const busy = rows.some((r) => r.status === "uploading" || r.status === "waiting");
  const start = async (list) => {
    const files = list.filter((f) => f.type.startsWith("image/") || /\.(ico|svg|avif|webp)$/i.test(f.name));
    if (files.length < list.length) toast.warn(t("media.notImages", { count: list.length - files.length }));
    if (!files.length) return;
    const pick = multiple ? files : files.slice(0, 1);
    setRows(pick.map((f) => ({ name: f.name, status: "waiting" })));
    const done = await uploadFiles(pick, {
      folder,
      onItem: (i, st) => setRows((rs) => rs.map((r, k) => (k === i ? { ...r, status: st.status, error: st.error ? errMsg(st.error) : "" } : r))),
    });
    if (done.length) onUploaded?.(done);
  };
  return (
    <div className="media-upload">
      <label
        className={`dropzone ${drag ? "is-dragging" : ""} ${busy ? "is-busy" : ""}`}
        onDragOver={(e) => {
          e.preventDefault();
          setDrag(true);
        }}
        onDragLeave={() => setDrag(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDrag(false);
          if (!busy) start(Array.from(e.dataTransfer.files || []));
        }}
      >
        <input
          type="file"
          accept="image/*,.ico,.svg,.avif,.webp"
          multiple={multiple}
          className="sr-only"
          disabled={busy}
          onChange={(e) => {
            const files = Array.from(e.target.files || []);
            e.target.value = "";
            start(files);
          }}
        />
        <FiUploadCloud className="dropzone-icon" aria-hidden="true" />
        <strong>{multiple ? t("media.dropMany") : t("media.dropOne")}</strong>
        <span className="muted small">{t("media.dropHint")}</span>
      </label>
      {rows.length > 0 && (
        <ul className="media-upload-list">
          {rows.map((r, i) => (
            <li key={i} className={`media-upload-row is-${r.status}`}>
              <span className="media-upload-name">{r.name}</span>
              <span className="small">{r.status === "error" ? r.error : t(`media.status.${r.status}`)}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
};

// useMediaFolders loads the folders (for the filters and the picker).
export const useMediaFolders = () => {
  const [folders, setFolders] = useState([]);
  const reload = useCallback(
    () =>
      api
        .get("/v1/admin/media/folders")
        .then(({ data }) => setFolders(asArray(data)))
        .catch(() => setFolders([])),
    [],
  );
  useEffect(() => {
    reload();
  }, [reload]);
  return [folders, reload];
};

// folderOptions are the folder filter's choices.
export const folderOptions = (t, folders, { all = true } = {}) => [
  ...(all ? [{ value: "", label: t("media.allFolders") }] : []),
  { value: "none", label: t("media.noFolder") },
  ...folders.map((f) => ({ value: String(f.id), label: `${f.name} (${f.count || 0})` })),
];

const PER_PAGE = 30;

// MediaPicker is the "choose an image" window: the library (search, folder)
// or an upload. onPick gets the chosen images ({id, src, name, alt, width,
// height...}), one unless multiple.
export const MediaPicker = ({ show, onClose, onPick, multiple = false, title }) => {
  const { t, errMsg } = useI18n();
  const [tab, setTab] = useState("library");
  const [search, setSearch] = useState("");
  const [folder, setFolder] = useState("");
  const [page, setPage] = useState(1);
  const [res, setRes] = useState(null);
  const [loading, setLoading] = useState(false);
  const [selected, setSelected] = useState([]);
  const [folders] = useMediaFolders();
  const seq = useRef(0);
  useEffect(() => {
    if (!show) return;
    setSelected([]);
    setTab("library");
  }, [show]);
  useEffect(() => {
    if (!show || tab !== "library") return;
    const id = ++seq.current;
    setLoading(true);
    api
      .get("/v1/admin/media/", { params: { search, folder, page, perPage: PER_PAGE } })
      .then(({ data }) => id === seq.current && setRes(normalizePaged(data, page, PER_PAGE)))
      .catch((err) => id === seq.current && toast.error(errMsg(err)))
      .finally(() => id === seq.current && setLoading(false));
  }, [show, tab, search, folder, page, errMsg]);
  const toggle = (it) =>
    setSelected((sel) => (sel.some((s) => s.id === it.id) ? sel.filter((s) => s.id !== it.id) : multiple ? [...sel, it] : [it]));
  const pick = (items) => {
    if (!items.length) return;
    onPick(multiple ? items : items.slice(0, 1));
    onClose();
  };
  return (
    <Modal
      show={show}
      wide
      title={title || (multiple ? t("media.pickMany") : t("media.pickOne"))}
      onClose={onClose}
      footer={
        tab === "library" && (
          <>
            <span className="muted small grow">{selected.length > 0 && t("media.selected", { count: selected.length })}</span>
            <button type="button" className="btn btn-secondary" onClick={onClose}>
              {t("common.cancel")}
            </button>
            <button type="button" className="btn btn-primary" disabled={!selected.length} onClick={() => pick(selected)}>
              {multiple ? t("media.insertMany", { count: selected.length }) : t("media.insert")}
            </button>
          </>
        )
      }
    >
      <Tabs
        tabs={[
          { id: "library", label: t("media.title") },
          { id: "upload", label: t("media.upload") },
        ]}
        active={tab}
        onChange={setTab}
      />
      {tab === "upload" ? (
        <UploadZone folder={folder && folder !== "none" ? Number(folder) : 0} multiple={multiple} onUploaded={(items) => pick(items)} />
      ) : (
        <div className="media-picker">
          <div className="media-filters">
            <FilterField
              label={t("media.search")}
              placeholder={t("media.searchHint")}
              value={search}
              onChange={(v) => {
                setSearch(v);
                setPage(1);
              }}
              className="grow"
            />
            {folders.length > 0 && (
              <SelectField
                label={t("media.folder")}
                value={folder}
                onChange={(v) => {
                  setFolder(v);
                  setPage(1);
                }}
                options={folderOptions(t, folders)}
              />
            )}
          </div>
          {loading && !res ? (
            <Spinner />
          ) : res?.items.length ? (
            <>
              <MediaGrid items={res.items} selected={selected} onToggle={toggle} />
              <Pagination page={res.page} totalPages={res.totalPages} onChange={setPage} />
            </>
          ) : (
            <p className="muted">{t("media.empty")}</p>
          )}
        </div>
      )}
    </Modal>
  );
};

// MediaButton opens the picker from an image field.
export const MediaButton = ({ label, multiple, onPick, disabled, className = "btn btn-secondary btn-sm", title }) => {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" className={className} onClick={() => setOpen(true)} disabled={disabled}>
        <FiImage aria-hidden="true" /> {label}
      </button>
      <MediaPicker show={open} onClose={() => setOpen(false)} onPick={onPick} multiple={multiple} title={title} />
    </>
  );
};

// useMediaPicker opens the picker from code (an editor's image button):
// const [pickMedia, picker] = useMediaPicker(); ... const [img] = await
// pickMedia(); ... render {picker}. Resolves [] when closed.
export const useMediaPicker = () => {
  const [state, setState] = useState(null); // {multiple, resolve}
  const pickMedia = useCallback(
    (opts = {}) =>
      new Promise((resolve) => {
        setState({ multiple: !!opts.multiple, title: opts.title, resolve });
      }),
    [],
  );
  const picked = useRef(false);
  const element = (
    <MediaPicker
      show={!!state}
      multiple={state?.multiple}
      title={state?.title}
      onPick={(items) => {
        picked.current = true;
        state?.resolve(items);
      }}
      onClose={() => {
        if (!picked.current) state?.resolve([]);
        picked.current = false;
        setState(null);
      }}
    />
  );
  return [pickMedia, element];
};
