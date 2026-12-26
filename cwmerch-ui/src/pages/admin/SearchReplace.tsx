import { type FormEvent, Fragment, useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiChevronDown, FiChevronRight, FiSearch, FiSquare } from "react-icons/fi";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ConfirmModal, ErrorBox, Spinner, TextField, Toggle } from "../../components/ui";
import type { SearchreplaceJob, Table } from "../../api/types";

const STATUS_BADGE: Record<string, string> = { done: "completed", running: "processing", pending: "pending", skipped: "on-hold", failed: "failed" };

const Report = ({ job }: { job: SearchreplaceJob }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const tables = job.tables || [];
  const done = tables.filter((x) => x.status !== "pending" && x.status !== "running").length;
  const pct = tables.length ? Math.round((done / tables.length) * 100) : 0;
  return (
    <section className="card stack">
      <div className="row-between">
        <h2>{job.dryRun ? t("searchReplace.dryRunReport") : t("searchReplace.report")}</h2>
        <span className={`badge badge-${STATUS_BADGE[job.status] || "pending"}`}>{t(`searchReplace.status.${job.status}`)}</span>
      </div>
      <p className="small">
        <code>{job.search}</code> → <code>{job.replace || "∅"}</code>
        {job.caseInsensitive && <span className="muted"> · {t("searchReplace.caseInsensitive")}</span>}
        {job.replaceGuids && <span className="muted"> · GUID</span>}
      </p>
      {job.status === "running" && (
        <div className="progress" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
          <div className="progress-bar" style={{ width: `${pct}%` }} />
        </div>
      )}
      <p>
        {t(job.dryRun ? "searchReplace.summaryDry" : "searchReplace.summary", {
          cells: job.changedCells || 0,
          rows: job.changedRows || 0,
          occurrences: job.occurrences || 0,
        })}
      </p>
      {job.error && <ErrorBox error={job.error} />}
      <div className="table-wrap">
        <table className="table admin-table table-compact">
          <thead>
            <tr>
              <th scope="col">{t("searchReplace.table")}</th>
              <th scope="col">{t("searchReplace.statusLabel")}</th>
              <th scope="col" className="num">
                {t("searchReplace.scanned")}
              </th>
              <th scope="col" className="num">
                {t("searchReplace.changedRows")}
              </th>
              <th scope="col" className="num">
                {t("searchReplace.changedCells")}
              </th>
              <th scope="col" className="num">
                {t("searchReplace.occurrences")}
              </th>
              <th scope="col">
                <span className="sr-only">{t("searchReplace.details")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {tables.map((tb) => (
              <Fragment key={tb.table}>
                <tr>
                  <td>
                    <code>{tb.table}</code>
                  </td>
                  <td>
                    <span className={`badge badge-${STATUS_BADGE[tb.status] || "pending"}`}>{t(`searchReplace.status.${tb.status}`)}</span>
                    {tb.reason && <span className="muted small"> {tb.reason}</span>}
                    {tb.unsafe > 0 && <span className="text-danger small"> {t("searchReplace.unsafe", { n: tb.unsafe })}</span>}
                  </td>
                  <td className="num">
                    {tb.scanned || 0} / {tb.rows || 0}
                  </td>
                  <td className="num">{tb.changedRows || 0}</td>
                  <td className="num">{tb.changedCells || 0}</td>
                  <td className="num">{tb.occurrences || 0}</td>
                  <td>
                    {tb.samples?.length > 0 && (
                      <button type="button" className="link-btn small" aria-expanded={!!open[tb.table]} onClick={() => setOpen((o) => ({ ...o, [tb.table]: !o[tb.table] }))}>
                        {open[tb.table] ? <FiChevronDown aria-hidden="true" /> : <FiChevronRight aria-hidden="true" />} {t("searchReplace.details")}
                      </button>
                    )}
                  </td>
                </tr>
                {open[tb.table] && (
                  <tr>
                    <td colSpan={7}>
                      <ul className="sr-samples">
                        {tb.samples.map((s, i) => (
                          <li key={i}>
                            <span className="muted small">
                              {s.key} · <code>{s.column}</code>
                            </span>
                            <del>{s.before}</del>
                            <ins>{s.after}</ins>
                          </li>
                        ))}
                      </ul>
                      {tb.changedCells > tb.samples.length && <p className="muted small">{t("searchReplace.moreChanges", { n: tb.changedCells - tb.samples.length })}</p>}
                    </td>
                  </tr>
                )}
              </Fragment>
            ))}
          </tbody>
        </table>
      </div>
    </section>
  );
};

const SearchReplace = () => {
  const { t, errMsg } = useI18n();
  const [tables, setTables] = useState<null | Table[]>(null);
  const [job, setJob] = useState<null | SearchreplaceJob>(null);
  const [error, setError] = useState<any>(null);
  const [form, setForm] = useState<{ search: string; replace: string; tables: string[]; caseInsensitive: boolean; replaceGuids: boolean; dryRun: boolean; batchSize: number }>({ search: "", replace: "", tables: [], caseInsensitive: false, replaceGuids: false, dryRun: true, batchSize: 1000 });
  const [confirm, setConfirm] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const set = (k: string) => (v: any) => setForm((f) => ({ ...f, [k]: v }));

  const poll = useCallback(() => {
    clearTimeout(timer.current);
    api
      .get<SearchreplaceJob>("/v1/admin/search-replace/job")
      .then(({ data }) => {
        setJob(data);
        if (data.status === "running") timer.current = setTimeout(poll, 700);
      })
      .catch(() => {});
  }, []);

  useEffect(() => {
    api
      .get<{ tables: Table[]; job: SearchreplaceJob | null }>("/v1/admin/search-replace")
      .then(({ data }) => {
        setTables(data.tables || []);
        setJob(data.job);
        if (data.job?.status === "running") poll();
      })
      .catch(setError);
    return () => clearTimeout(timer.current);
  }, [poll]);

  if (!tables) return error ? <ErrorBox error={error} /> : <Spinner />;
  const running = job?.status === "running";
  const all = form.tables.length === tables.length;
  const toggle = (name: string) => set("tables")(form.tables.includes(name) ? form.tables.filter((x) => x !== name) : [...form.tables, name]);

  const start = async () => {
    setConfirm(false);
    try {
      const { data } = await api.post<SearchreplaceJob>("/v1/admin/search-replace", { ...form, batchSize: Number(form.batchSize) || 1000, confirm: !form.dryRun });
      setJob(data);
      poll();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (form.dryRun) start();
    else setConfirm(true);
  };

  return (
    <div className="stack-lg">
      <PageHead title={t("admin.nav.searchReplace")} subtitle={t("searchReplace.subtitle")} />
      <p className="notice notice-warning">{t("searchReplace.backupWarning")}</p>
      <form className="card stack" onSubmit={submit}>
        <div className="form-grid">
          <TextField label={t("searchReplace.search")} value={form.search} onChange={set("search")} required placeholder="http://old-domain.example" />
          <TextField label={t("searchReplace.replace")} value={form.replace} onChange={set("replace")} placeholder="https://new-domain.example" />
        </div>
        <fieldset className="fieldset stack">
          <legend>{t("searchReplace.tables")}</legend>
          <div className="row wrap">
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => set("tables")(all ? [] : tables.map((x) => x.name))}>
              <FiSquare aria-hidden="true" /> {all ? t("searchReplace.selectNone") : t("searchReplace.selectAll")}
            </button>
            <span className="muted small">{t("searchReplace.selected", { n: form.tables.length, total: tables.length })}</span>
          </div>
          <div className="sr-tables">
            {tables.map((tb) => (
              <label key={tb.name} className={`chip ${form.tables.includes(tb.name) ? "is-active" : ""}`}>
                <input type="checkbox" className="sr-only" checked={form.tables.includes(tb.name)} onChange={() => toggle(tb.name)} />
                <code>{tb.table}</code> <span className="muted small">~{tb.rows}</span>
              </label>
            ))}
          </div>
        </fieldset>
        <Toggle checked={form.caseInsensitive} onChange={set("caseInsensitive")} label={t("searchReplace.caseInsensitive")} hint={t("searchReplace.caseInsensitiveHint")} />
        <Toggle checked={form.replaceGuids} onChange={set("replaceGuids")} label={t("searchReplace.replaceGuids")} hint={t("searchReplace.replaceGuidsHint")} />
        <Toggle checked={form.dryRun} onChange={set("dryRun")} label={t("searchReplace.dryRun")} hint={t("searchReplace.dryRunHint")} />
        <TextField label={t("searchReplace.batchSize")} hint={t("searchReplace.batchSizeHint")} type="number" min="100" max="20000" step="100" value={form.batchSize} onChange={set("batchSize")} />
        <div className="row">
          <button type="submit" className={`btn ${form.dryRun ? "btn-primary" : "btn-danger"}`} disabled={running || !form.search || form.tables.length === 0}>
            <FiSearch aria-hidden="true" /> {form.dryRun ? t("searchReplace.runDry") : t("searchReplace.run")}
          </button>
          {running && <span className="muted small">{t("searchReplace.running")}</span>}
        </div>
      </form>
      {job && <Report job={job} />}
      <ConfirmModal
        show={confirm}
        title={t("searchReplace.confirmTitle")}
        body={t("searchReplace.confirmBody", { search: form.search, replace: form.replace || "∅", n: form.tables.length })}
        confirmLabel={t("searchReplace.run")}
        onConfirm={start}
        onCancel={() => setConfirm(false)}
      />
    </div>
  );
};

export default SearchReplace;
