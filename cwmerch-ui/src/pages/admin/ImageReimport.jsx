import { useCallback, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiCheck, FiCheckSquare, FiDownloadCloud, FiRefreshCw } from "react-icons/fi";
import { api, normalizePaged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { ErrorBox, Pagination, SelectField, Spinner } from "../../components/ui";

const SOURCES = ["", "appearance", "attachment", "content"];
const SOURCE_BADGE = { appearance: "processing", attachment: "pending", content: "on-hold" };

// editLink: where the image is used, as a back-office link when there is one.
const editLink = (where) => {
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

// ImageReimport lists every image still served by the former WordPress (the
// appearance's, the media library's, the ones written in the content) and
// copies them into the database, one by one or all at once.
const ImageReimport = () => {
  const { t, errMsg } = useI18n();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [source, setSource] = useState("");
  const [rows, setRows] = useState({}); // url -> {busy, to, error}
  const [job, setJob] = useState(null);
  // Selection: the checked rows (key -> item), or every image the current
  // filter lists ("all matching", across pages).
  const [selected, setSelected] = useState({});
  const [allMatching, setAllMatching] = useState(false);
  const timer = useRef(null);
  const { data, loading, error, reload } = useAsync(
    async () => {
      const { data: d } = await api.get("/v1/admin/media/db-import/items", {
        params: { page, perPage: 25, search: search || undefined, source: source || undefined },
      });
      if (d.job) setJob(d.job);
      return { ...normalizePaged(d.page, page, 25), matching: d.page?.total || 0, counts: d.counts || {}, total: d.total || 0 };
    },
    [page, search, source],
    { items: [], totalPages: 1, counts: {}, total: 0 }
  );

  const poll = useCallback(() => {
    clearTimeout(timer.current);
    api
      .get("/v1/admin/media/db-import")
      .then(({ data: d }) => {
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
    if (job?.status === "running" && !timer.current) poll();
  }, [job?.status, poll]);

  const running = job?.status === "running";

  const importAll = async () => {
    try {
      const { data: d } = await api.post("/v1/admin/media/db-import", {});
      setJob(d);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const keyOf = (it) => `${it.source}|${it.where}|${it.url}`;
  const selectedCount = allMatching ? data.matching : Object.keys(selected).length;
  const pageAllSelected = data.items.length > 0 && data.items.every((it) => allMatching || selected[keyOf(it)]);
  const clearSelection = () => {
    setSelected({});
    setAllMatching(false);
  };
  const toggleOne = (it) => {
    if (allMatching) {
      // Leaving "all matching": keep this page's rows but the unticked one.
      const next = {};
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
        ? { filter: { source, search } }
        : { items: Object.values(selected).map((it) => ({ source: it.source, where: it.where, url: it.url })) };
      const { data: d } = await api.post("/v1/admin/media/db-import", body);
      setJob(d);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const importOne = async (it) => {
    setRows((r) => ({ ...r, [it.url]: { busy: true } }));
    try {
      const { data: res } = await api.post("/v1/admin/media/db-import/one", { source: it.source, where: it.where, url: it.url });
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
        <button type="button" className="btn btn-primary btn-sm" onClick={importAll} disabled={running || data.total === 0}>
          <FiDownloadCloud aria-hidden="true" /> {running ? t("appearance.importing") : t("imageReimport.importAll")}
        </button>
      </PageHead>
      <p className="muted small">{t("imageReimport.hint")}</p>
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
            {t("appearance.importProgress", { done: job.done || 0, total: job.total || 0, imported: job.imported || 0, failed: job.failed || 0 })}{" "}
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
        <button type="button" className="btn btn-secondary btn-sm" onClick={reload} disabled={loading}>
          <FiRefreshCw aria-hidden="true" /> {t("imageReimport.refresh")}
        </button>
      </div>
      {selectedCount > 0 && (
        <p className="notice row wrap">
          <span>{allMatching ? t("imageReimport.allMatchingSelected", { n: data.matching }) : t("imageReimport.selectedCount", { n: selectedCount })}</span>
          {!allMatching && pageAllSelected && data.matching > data.items.length && (
            <button type="button" className="link-btn" onClick={() => setAllMatching(true)}>
              {t("imageReimport.selectAllMatching", { n: data.matching })}
            </button>
          )}
          <button type="button" className="link-btn" onClick={clearSelection}>
            {t("imageReimport.clearSelection")}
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
                const shown = st.to || it.url;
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
                        <img src={shown} alt="" loading="lazy" style={{ width: 56, height: 56, objectFit: "contain" }} />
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
                      {st.error && <div className="text-danger">{st.error}</div>}
                    </td>
                    <td className="row-actions">
                      {st.to ? (
                        <span className="badge badge-completed">
                          <FiCheck aria-hidden="true" /> {t("imageReimport.imported")}
                        </span>
                      ) : (
                        <button type="button" className="btn btn-secondary btn-sm" onClick={() => importOne(it)} disabled={st.busy || running}>
                          <FiDownloadCloud aria-hidden="true" /> {st.busy ? t("appearance.importing") : t("imageReimport.importOne")}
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
    </div>
  );
};

export default ImageReimport;
