import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiCheck, FiCheckSquare, FiDatabase, FiDownloadCloud, FiImage, FiRefreshCw, FiRepeat, FiSquare, FiUploadCloud } from "react-icons/fi";
import { api, EMPTY_PAGE, normalizePaged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { ErrorBox, Pagination, SelectField, Spinner, TextField, Toggle } from "../../components/ui";
import type { ImageImportItems, ImageImportStatus, ImportResult, MediaImportJob, MediaMoveJob, MediaStorageStatus, PendingImage } from "../../api/types";

const SOURCES = ["", "appearance", "attachment", "content", "other"];
const SOURCE_BADGE: Record<string, string> = { appearance: "processing", attachment: "pending", content: "on-hold", other: "completed" };

// editLink: where the image is used, as a back-office link when there is one.
const editLink = (where: string) => {
  const [kind, id] = (where || "").split(" ");
  switch (kind) {
    case "product":
    case "seo":
      return `/admin/products/${id}`;
    case "product_cat":
      return "/admin/categories";
    case "product_tag":
      return "/admin/tags";
    case "announcement":
      return "/admin/announcements";
    case "attachment":
      return null;
    default:
      return where?.startsWith("logo") || where?.startsWith("favicon") || where?.startsWith("banner") ? "/admin/appearance" : null;
  }
};

// Thumb is a row's preview: a default icon when the image can't be loaded
// (404, deleted file, site offline).
const Thumb = ({ src, title }: { src: string; title: string }) => {
  const [broken, setBroken] = useState(false);
  useEffect(() => setBroken(false), [src]);
  const box = { width: 56, height: 56 };
  if (broken || !src) {
    return (
      <span
        className="muted"
        title={title}
        role="img"
        aria-label={title}
        style={{ ...box, display: "inline-flex", alignItems: "center", justifyContent: "center", border: "1px dashed currentColor", borderRadius: 6, opacity: 0.7 }}
      >
        <FiImage size={24} aria-hidden="true" />
      </span>
    );
  }
  return <img src={src} alt="" loading="lazy" style={{ ...box, objectFit: "contain" }} onError={() => setBroken(true)} />;
};

// MediaStorage shows where the images' bytes are kept (database or S3: never
// on disk, cwmerch is stateless) and moves them all to one or the other.
const MediaStorage = () => {
  const { t, errMsg } = useI18n();
  const [st, setSt] = useState<null | MediaStorageStatus>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const load = useCallback(() => {
    clearTimeout(timer.current);
    api
      .get<MediaStorageStatus>("/v1/admin/media/storage")
      .then(({ data: d }) => {
        setSt(d);
        if (d.job?.status === "running") timer.current = setTimeout(load, 1000);
      })
      .catch(() => {});
  }, []);
  useEffect(() => {
    load();
    return () => clearTimeout(timer.current);
  }, [load]);
  if (!st) return null;
  const job = st.job;
  const running = job?.status === "running";
  const move = async (to: string) => {
    const n = to === "s3" ? st.counts.db : st.counts.s3;
    if (!window.confirm(t(to === "s3" ? "imageReimport.storage.confirmS3" : "imageReimport.storage.confirmDB", { n }))) return;
    try {
      await api.post<MediaMoveJob>("/v1/admin/media/storage", { to });
      load();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const convertWebP = async () => {
    if (!window.confirm(t("imageReimport.storage.confirmWebp", { n: st.counts.webp || 0 }))) return;
    try {
      await api.post<MediaMoveJob>("/v1/admin/media/storage/convert-webp");
      load();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  return (
    <section className="card stack">
      <h2>
        <FiDatabase aria-hidden="true" /> {t("imageReimport.storage.title")}
      </h2>
      <p className="muted small">{t("imageReimport.storage.hint")}</p>
      <p>
        {t("imageReimport.storage.current", { storage: t(`imageReimport.storage.names.${st.storage}`) })}{" "}
        {t("imageReimport.storage.counts", { db: st.counts.db || 0, s3: st.counts.s3 || 0 })}
      </p>
      <p className="small muted">
        {st.s3?.configured ? t("imageReimport.storage.bucket", { bucket: st.s3.bucket, endpoint: st.s3.endpoint || "AWS" }) : t("imageReimport.storage.notConfigured")}
      </p>
      <div className="row wrap">
        {st.s3?.configured && (
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => move("s3")} disabled={running || !st.counts.db}>
            <FiUploadCloud aria-hidden="true" /> {t("imageReimport.storage.moveToS3")}
          </button>
        )}
        {st.counts.webp > 0 && !(job?.to === "png" && job.status === "done" && (job.kept || 0) >= st.counts.webp) && (
          <button type="button" className="btn btn-secondary btn-sm" onClick={convertWebP} disabled={running}>
            <FiImage aria-hidden="true" /> {t("imageReimport.storage.convertWebp", { n: st.counts.webp })}
          </button>
        )}
        {(st.counts.s3 > 0 || running) && (
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => move("db")} disabled={running || !st.counts.s3}>
            <FiDatabase aria-hidden="true" /> {t("imageReimport.storage.moveToDB")}
          </button>
        )}
      </div>
      {job && (
        <p className="small">
          {job.to === "png"
            ? t("imageReimport.storage.webpProgress", { done: job.done || 0, total: job.total || 0, converted: job.converted || 0, kept: job.kept || 0, failed: job.failed || 0 })
            : t("imageReimport.storage.progress", { done: job.done || 0, total: job.total || 0, failed: job.failed || 0 })}{" "}
          {job.status === "done" && <span className="badge badge-completed">{t("appearance.importDone")}</span>}
          {job.status === "failed" && <span className="badge badge-failed">{job.error}</span>}
        </p>
      )}
      {!!job?.errors?.length && (
        <ul className="small">
          {job.errors.map((e, i) => (
            <li key={i}>
              <span className="muted">{e.field}</span> — {e.error}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
};

// ImageReimport lists every image still served from elsewhere (the former
// WordPress, Shopify, any address: the appearance's, the media library's, the
// ones written in the content) and copies them into the database, one by one
// or all at once; it can also download the imported ones again from their
// source as long as it is online.
const ImageReimport = () => {
  const { t, errMsg } = useI18n();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [source, setSource] = useState("");
  // Only the images not imported yet or whose import failed (off: the
  // imported ones too, to download them again from their source). "Import
  // all" follows it: off, it also downloads the imported ones again.
  const [onlyPending, setOnlyPending] = useState(true);
  const [rows, setRows] = useState<Record<string, { busy?: boolean; to?: string; error?: string }>>({}); // url -> {busy, to, error}
  const [job, setJob] = useState<null | MediaImportJob>(null);
  // Selection: the checked rows (key -> item), or every image the current
  // filter lists ("all matching", across pages).
  const [selected, setSelected] = useState<Record<string, PendingImage>>({});
  const [allMatching, setAllMatching] = useState(false);
  // The WordPress the uploads are downloaded from ("" = the detected one) and
  // the import status (detected WordPress, number of imported images).
  const [wordpressUrl, setWordpressUrl] = useState("");
  const [status, setStatus] = useState<null | ImageImportStatus>(null);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const { data, loading, error, reload } = useAsync(
    async () => {
      const { data: d } = await api.get<ImageImportItems>("/v1/admin/media/db-import/items", {
        params: { page, perPage: 25, search: search || undefined, source: source || undefined, withImported: onlyPending ? undefined : 1 },
      });
      if (d.job) setJob(d.job);
      return { ...normalizePaged(d.page, page, 25), matching: d.page?.total || 0, counts: d.counts || {}, total: d.total || 0 };
    },
    [page, search, source, onlyPending],
    { ...EMPTY_PAGE, matching: 0, counts: {} }
  );

  const poll = useCallback(() => {
    clearTimeout(timer.current);
    api
      .get<ImageImportStatus>("/v1/admin/media/db-import")
      .then(({ data: d }) => {
        setStatus(d);
        setJob(d.job);
        if (d.job?.status === "running") timer.current = setTimeout(poll, 1000);
        else {
          setRows({});
          setSelected({});
          setAllMatching(false);
          reload();
        }
      })
      .catch(() => {});
  }, [reload]);

  useEffect(() => () => clearTimeout(timer.current), []);
  useEffect(() => {
    api
      .get<ImageImportStatus>("/v1/admin/media/db-import")
      .then(({ data: d }) => setStatus(d))
      .catch(() => {});
  }, []);
  const wp = wordpressUrl.trim() ? { wordpressUrl: wordpressUrl.trim() } : {};
  useEffect(() => {
    if (job?.status === "running" && !timer.current) poll();
  }, [job?.status, poll]);

  const running = job?.status === "running";

  const importAll = async () => {
    try {
      const body = onlyPending ? { ...wp } : { filter: { withImported: true }, ...wp };
      const { data: d } = await api.post<MediaImportJob>("/v1/admin/media/db-import", body);
      setJob(d);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const importAllCount = onlyPending ? data.total : data.total + (status?.imported || 0);

  const refreshAll = async () => {
    if (!window.confirm(t("imageReimport.refreshConfirm", { n: status?.imported || 0 }))) return;
    try {
      const { data: d } = await api.post<MediaImportJob>("/v1/admin/media/db-import", { ...wp, force: true });
      setJob(d);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const keyOf = (it: PendingImage) => `${it.source}|${it.where}|${it.url}`;
  const selectedCount = allMatching ? data.matching : Object.keys(selected).length;
  const pageAllSelected = data.items.length > 0 && data.items.every((it) => allMatching || selected[keyOf(it)]);
  const clearSelection = () => {
    setSelected({});
    setAllMatching(false);
  };
  const toggleOne = (it: PendingImage) => {
    if (allMatching) {
      // Leaving "all matching": keep this page's rows but the unticked one.
      const next: Record<string, PendingImage> = {};
      data.items.forEach((x) => {
        if (keyOf(x) !== keyOf(it)) next[keyOf(x)] = x;
      });
      setAllMatching(false);
      setSelected(next);
      return;
    }
    setSelected((s) => {
      const next = { ...s };
      if (next[keyOf(it)]) delete next[keyOf(it)];
      else next[keyOf(it)] = it;
      return next;
    });
  };
  const togglePage = () => {
    if (pageAllSelected) {
      clearSelection();
      return;
    }
    setSelected((s) => {
      const next = { ...s };
      data.items.forEach((it) => {
        next[keyOf(it)] = it;
      });
      return next;
    });
  };

  const importSelection = async () => {
    try {
      const body = allMatching
        ? { filter: { source, search, withImported: !onlyPending }, ...wp }
        : { items: Object.values(selected).map((it) => ({ source: it.source, where: it.where, url: it.url, force: !!it.imported })), ...wp };
      const { data: d } = await api.post<MediaImportJob>("/v1/admin/media/db-import", body);
      setJob(d);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const importOne = async (it: PendingImage) => {
    setRows((r) => ({ ...r, [it.url]: { busy: true } }));
    try {
      const { data: res } = await api.post<ImportResult>("/v1/admin/media/db-import/one", { source: it.source, where: it.where, url: it.url, force: !!it.imported, ...wp });
      setRows((r) => ({ ...r, [it.url]: { to: res.to, error: res.error } }));
      if (res.error) toast.error(t("imageReimport.failed", { error: res.error }));
      else toast.success(t("imageReimport.done"));
    } catch (err) {
      setRows((r) => ({ ...r, [it.url]: { error: errMsg(err) } }));
      toast.error(errMsg(err));
    }
  };

  const pct = job?.total ? Math.round((job.done / job.total) * 100) : 0;

  return (
    <div className="stack">
      <PageHead title={t("admin.nav.imageReimport")} subtitle={t("imageReimport.subtitle")}>
        <button type="button" className="btn btn-secondary btn-sm" onClick={importSelection} disabled={running || selectedCount === 0}>
          <FiCheckSquare aria-hidden="true" /> {t("imageReimport.importSelection", { n: selectedCount })}
        </button>
        <button type="button" className="btn btn-secondary btn-sm" onClick={refreshAll} disabled={running || !status?.imported} title={t("imageReimport.refreshHint")}>
          <FiRepeat aria-hidden="true" /> {t("imageReimport.refreshAll", { n: status?.imported || 0 })}
        </button>
        <button type="button" className="btn btn-primary btn-sm" onClick={importAll} disabled={running || importAllCount === 0}>
          <FiDownloadCloud aria-hidden="true" /> {running ? t("appearance.importing") : t("imageReimport.importAll")}
        </button>
      </PageHead>
      <p className="muted small">{t("imageReimport.hint")}</p>
      <p className="muted small">{t("imageReimport.refreshHint")}</p>
      <TextField
        label={t("imageReimport.wordpressUrl")}
        type="url"
        value={wordpressUrl}
        onChange={setWordpressUrl}
        placeholder={status?.wordpressUrl || "https://"}
        hint={t("imageReimport.wordpressUrlHint", { detected: status?.wordpressUrl || t("imageReimport.noWordpress") })}
        disabled={running}
      />
      <p>
        {t("imageReimport.counts", {
          total: data.total,
          appearance: data.counts.appearance || 0,
          attachment: data.counts.attachment || 0,
          content: data.counts.content || 0,
        })}
      </p>
      {job && (
        <section className="card stack">
          {running && (
            <div className="progress" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
              <div className="progress-bar" style={{ width: `${pct}%` }} />
            </div>
          )}
          <p className="small">
            {t("appearance.importProgress", { done: job.done || 0, total: job.total || 0, imported: job.imported || 0, failed: job.failed || 0 })}
            {job.force && <> · {t("imageReimport.forceProgress", { refreshed: job.refreshed || 0, unchanged: job.unchanged || 0 })}</>}{" "}
            {job.status === "done" && <span className="badge badge-completed">{t("appearance.importDone")}</span>}
            {job.status === "failed" && <span className="badge badge-failed">{job.error}</span>}
          </p>
          {job.errors?.length > 0 && (
            <details>
              <summary className="small">{t("appearance.importErrors", { n: job.errors.length })}</summary>
              <ul className="small">
                {job.errors.map((e, i) => (
                  <li key={i}>
                    <span className="muted">{e.field}</span> · <code>{e.from}</code> — {e.error}
                  </li>
                ))}
              </ul>
            </details>
          )}
        </section>
      )}
      <div className="toolbar">
        <SelectField
          label={t("imageReimport.source")}
          value={source}
          onChange={(v) => {
            setSource(v);
            setPage(1);
            clearSelection();
          }}
          options={SOURCES.map((s) => ({ value: s, label: t(s ? `imageReimport.sources.${s}` : "imageReimport.allSources") }))}
        />
        <SearchBox
          value={search}
          onSearch={(s) => {
            setSearch(s);
            setPage(1);
            clearSelection();
          }}
        />
        <Toggle
          checked={onlyPending}
          onChange={(on) => {
            setOnlyPending(on);
            setPage(1);
            clearSelection();
          }}
          label={t("imageReimport.onlyPending")}
        />
        <button type="button" className="btn btn-secondary btn-sm" onClick={reload} disabled={loading}>
          <FiRefreshCw aria-hidden="true" /> {t("imageReimport.refresh")}
        </button>
      </div>
      {selectedCount > 0 && (
        <p className="notice row wrap">
          <span>{allMatching ? t("imageReimport.allMatchingSelected", { n: data.matching }) : t("imageReimport.selectedCount", { n: selectedCount })}</span>
          {!allMatching && pageAllSelected && data.matching > data.items.length && (
            <button type="button" className="link-btn" onClick={() => setAllMatching(true)}>
              <FiCheckSquare aria-hidden="true" /> {t("imageReimport.selectAllMatching", { n: data.matching })}
            </button>
          )}
          <button type="button" className="link-btn" onClick={clearSelection}>
            <FiSquare aria-hidden="true" /> {t("imageReimport.clearSelection")}
          </button>
        </p>
      )}
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : (
        <div className="table-wrap">
          <table className="table admin-table">
            <thead>
              <tr>
                <th scope="col" className="col-check">
                  <input type="checkbox" checked={pageAllSelected} onChange={togglePage} aria-label={t("imageReimport.selectPage")} title={t("imageReimport.selectPage")} />
                </th>
                <th scope="col">{t("imageReimport.preview")}</th>
                <th scope="col">{t("imageReimport.source")}</th>
                <th scope="col">{t("imageReimport.where")}</th>
                <th scope="col">{t("imageReimport.address")}</th>
                <th scope="col">{t("common.actions")}</th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((it) => {
                const st = rows[it.url] || {};
                const link = editLink(it.where);
                const shown = st.to || it.copy || it.url;
                return (
                  <tr key={`${it.source}|${it.where}|${it.url}`} className={allMatching || selected[keyOf(it)] ? "is-selected" : undefined}>
                    <td className="col-check">
                      <input
                        type="checkbox"
                        checked={allMatching || !!selected[keyOf(it)]}
                        onChange={() => toggleOne(it)}
                        disabled={!!st.to}
                        aria-label={t("imageReimport.selectOne", { url: it.url })}
                      />
                    </td>
                    <td>
                      <a href={shown} target="_blank" rel="noreferrer">
                        <Thumb src={shown} title={t("imageReimport.broken")} />
                      </a>
                    </td>
                    <td>
                      <span className={`badge badge-${SOURCE_BADGE[it.source] || "pending"}`}>{t(`imageReimport.sources.${it.source}`)}</span>
                    </td>
                    <td className="small">
                      {link ? <Link to={link}>{it.where}</Link> : it.where}
                      {it.detected && <span className="muted"> · {t("imageReimport.detected")}</span>}
                    </td>
                    <td className="small" style={{ wordBreak: "break-all" }}>
                      <code>{it.url}</code>
                      {st.to && (
                        <div className="text-success">
                          → <code>{st.to}</code>
                        </div>
                      )}
                      {!st.to && it.copy && (
                        <div className="muted">
                          → <code>{it.copy}</code>
                        </div>
                      )}
                      {(st.error || (!st.to && it.error)) && <div className="text-danger">{st.error || it.error}</div>}
                    </td>
                    <td className="row-actions">
                      {st.to ? (
                        <span className="badge badge-completed">
                          <FiCheck aria-hidden="true" /> {t("imageReimport.imported")}
                        </span>
                      ) : it.imported ? (
                        <>
                          <span className="badge badge-completed">
                            <FiCheck aria-hidden="true" /> {t("imageReimport.imported")}
                          </span>
                          <button type="button" className="btn btn-secondary btn-sm" onClick={() => importOne(it)} disabled={st.busy || running}>
                            <FiRepeat aria-hidden="true" /> {st.busy ? t("appearance.importing") : t("imageReimport.reimportOne")}
                          </button>
                        </>
                      ) : (
                        <button type="button" className="btn btn-secondary btn-sm" onClick={() => importOne(it)} disabled={st.busy || running}>
                          <FiDownloadCloud aria-hidden="true" /> {st.busy ? t("appearance.importing") : t(it.error ? "imageReimport.retryOne" : "imageReimport.importOne")}
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{t("imageReimport.none")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      <MediaStorage />
    </div>
  );
};

export default ImageReimport;
