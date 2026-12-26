import { type FormEvent, useCallback, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiEdit2, FiExternalLink, FiPlus, FiSave, FiTrash2 } from "react-icons/fi";
import { api, EMPTY_PAGE, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { ConfirmModal, ErrorBox, FilterField, Pagination, SelectField, Spinner, TextArea, TextField, Toggle } from "../../components/ui";
import type { Content, ContentSettingsResponse } from "../../api/types";

const STATUSES = ["", "publish", "draft", "pending", "private"];
const BADGE: Record<string, string> = { publish: "completed", draft: "pending", pending: "on-hold", private: "on-hold", future: "processing" };
const without = (l: number[], id: number) => l.filter((x) => x !== id);

// ContentList lists WordPress' pages (type "page") or blog posts ("post").
export const ContentList = ({ type }: { type: string }) => {
  const { t, errMsg, formatDate } = useI18n();
  const { reload: reloadShop } = useShop();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [deleting, setDeleting] = useState<null | Content>(null);
  const { data, loading, error, reload } = useAsync(
    async () => normalizePaged((await api.get<Paged<Content>>("/v1/admin/content", { params: { type, page, perPage: 20, search: search || undefined, status: status || undefined } })).data, page),
    [type, page, search, status],
    EMPTY_PAGE
  );
  const { data: set, setData: setSet } = useAsync(async () => (await api.get<ContentSettingsResponse>("/v1/admin/content-settings")).data, []);
  const pages = type === "page";
  const setPublic = async (c: Content, on: boolean) => {
    try {
      await api.put<Content>(`/v1/admin/content/${c.id}`, { public: on });
      toast.success(t("admin.saved"));
      reload();
      reloadShop();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const saveSet = async (patch: { hiddenPages: number[] } | { footerPages: number[] }) => {
    try {
      const { data: s } = await api.put<ContentSettingsResponse>("/v1/admin/content-settings", patch);
      setSet(s);
      reloadShop();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const filter = useCallback((s: string) => {
    setSearch(s.trim());
    setPage(1);
  }, []);
  return (
    <div className="stack">
      <FilterField value={search} onChange={filter} label={t("content.filterLabel")} placeholder={t(`content.filterPlaceholder.${type}`)} />
      <div className="toolbar">
        <div className="row wrap" style={{ alignItems: "flex-end" }}>
          <SelectField
            label={t("content.status")}
            value={status}
            onChange={(v) => {
              setStatus(v);
              setPage(1);
            }}
            options={STATUSES.map((s) => ({ value: s, label: s ? t(`productStatus.${s}`) : t("common.all") }))}
          />
          <Link to={`/admin/content/new?type=${type}`} className="btn btn-primary btn-field">
            <FiPlus aria-hidden="true" /> {t(`content.add.${type}`)}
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
                <th scope="col">{t("content.title")}</th>
                <th scope="col">{t("content.status")}</th>
                <th scope="col">{t("content.public")}</th>
                {pages ? (
                  <>
                    <th scope="col">{t("content.inMenu")}</th>
                    <th scope="col">{t("content.inFooter")}</th>
                  </>
                ) : (
                  <th scope="col">{t("content.categories")}</th>
                )}
                <th scope="col">{pages ? t("content.updated") : t("content.published")}</th>
                <th scope="col">
                  <span className="sr-only">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((c) => {
                const live = c.status === "publish" && !c.reserved && !c.empty && !c.locked && !c.hidden;
                return (
                  <tr key={c.id}>
                    <td>
                      {c.reserved ? <strong>{c.title}</strong> : <Link to={`/admin/content/${c.id}`}>{c.title || `#${c.id}`}</Link>}
                      <div className="small muted" dir="ltr">
                        {decodeURI(c.path)}
                      </div>
                    </td>
                    <td>
                      <span className={`badge badge-${BADGE[c.status] || "pending"}`}>{c.status === "future" ? t("content.scheduled") : t(`productStatus.${c.status}`)}</span>{" "}
                      {c.reserved && (
                        <span className="badge badge-cancelled" title={t("content.reservedHint")}>
                          {t("content.reserved")}
                        </span>
                      )}
                      {!c.reserved && c.empty && (
                        <span className="badge badge-cancelled" title={t("content.emptyHint")}>
                          {t("content.empty")}
                        </span>
                      )}
                      {c.locked && <span className="badge badge-cancelled">{t("content.locked")}</span>}
                    </td>
                    <td>
                      {!c.reserved && !c.locked && (
                        <Toggle checked={c.status === "publish" && !c.hidden} onChange={(on) => setPublic(c, on)} label={<span className="sr-only">{`${t("content.public")} – ${c.title}`}</span>} />
                      )}
                    </td>
                    {pages ? (
                      <>
                        <td>
                          {live && set && (
                            <Toggle
                              checked={!set.hiddenPages.includes(c.id)}
                              onChange={(on) => saveSet({ hiddenPages: on ? without(set.hiddenPages, c.id) : [...set.hiddenPages, c.id] })}
                              label={<span className="sr-only">{`${t("content.inMenu")} – ${c.title}`}</span>}
                            />
                          )}
                        </td>
                        <td>
                          {live && set && (
                            <Toggle
                              checked={set.footerPages.includes(c.id)}
                              onChange={(on) => saveSet({ footerPages: on ? [...set.footerPages, c.id] : without(set.footerPages, c.id) })}
                              label={<span className="sr-only">{`${t("content.inFooter")} – ${c.title}`}</span>}
                            />
                          )}
                        </td>
                      </>
                    ) : (
                      <td className="small">{c.categories.map((x) => x.name).join(", ") || "—"}</td>
                    )}
                    <td className="small">{formatDate(pages ? c.updatedAt : c.publishedAt)}</td>
                    <td className="row-actions">
                      {live && (
                        <a className="icon-btn" href={c.path} target="_blank" rel="noreferrer" aria-label={t("seo.viewPage")} title={t("seo.viewPage")}>
                          <FiExternalLink />
                        </a>
                      )}
                      {!c.reserved && (
                        <>
                          <Link className="icon-btn" to={`/admin/content/${c.id}`} aria-label={t("common.edit")} title={t("common.edit")}>
                            <FiEdit2 />
                          </Link>
                          <button type="button" className="icon-btn danger" onClick={() => setDeleting(c)} aria-label={t("common.delete")} title={t("common.delete")}>
                            <FiTrash2 />
                          </button>
                        </>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{search ? t("content.noMatch", { q: search }) : t(`content.none.${type}`)}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      <ConfirmModal
        show={!!deleting}
        title={t("common.delete")}
        body={t("content.deleteBody", { title: deleting?.title || "" })}
        confirmLabel={t("common.delete")}
        onConfirm={async () => {
          const c = deleting;
          if (!c) return;
          setDeleting(null);
          try {
            await api.delete(`/v1/admin/content/${c.id}`);
            toast.success(t("admin.deleted"));
            reload();
            reloadShop();
          } catch (err) {
            toast.error(errMsg(err));
          }
        }}
        onCancel={() => setDeleting(null)}
      />
    </div>
  );
};

// ContentSettings: which of the pages and the blog the shop shows, their names.
export const ContentSettings = ({ type }: { type: string }) => {
  const { t, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const { data: s, error, setData } = useAsync(async () => (await api.get<ContentSettingsResponse>("/v1/admin/content-settings")).data, []);
  const [busy, setBusy] = useState(false);
  if (!s) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (k: string) => (v: any) => setData({ ...s, [k]: v });
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const body = type === "page" ? { pagesEnabled: s.pagesEnabled, pagesTitle: s.pagesTitle } : { blogEnabled: s.blogEnabled, blogTitle: s.blogTitle, blogIntro: s.blogIntro };
      setData((await api.put<ContentSettingsResponse>("/v1/admin/content-settings", body)).data);
      reloadShop();
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="card stack" onSubmit={save}>
      {type === "page" ? (
        <>
          <Toggle checked={s.pagesEnabled} onChange={set("pagesEnabled")} label={t("content.pagesEnabled")} hint={t("content.pagesEnabledHint")} />
          <TextField label={t("content.pagesTitle")} value={s.pagesTitle} onChange={set("pagesTitle")} placeholder={t("nav.pages")} maxLength={100} />
        </>
      ) : (
        <>
          <Toggle checked={s.blogEnabled} onChange={set("blogEnabled")} label={t("content.blogEnabled")} hint={t("content.blogEnabledHint", { path: s.blogPath })} />
          <TextField label={t("content.blogTitle")} value={s.blogTitle} onChange={set("blogTitle")} placeholder="Blog" hint={t("content.blogTitleHint")} maxLength={100} />
          <TextArea label={t("content.blogIntro")} value={s.blogIntro} onChange={set("blogIntro")} rows={3} />
        </>
      )}
      <div className="row">
        <button type="submit" className="btn btn-primary" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </form>
  );
};
