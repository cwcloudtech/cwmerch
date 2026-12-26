import { type FormEvent, useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "react-toastify";
import { FiExternalLink, FiSave } from "react-icons/fi";
import { api } from "../../api/client";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead } from "../../components/admin";
import { ErrorBox, Spinner, Tabs, TextField, Toggle } from "../../components/ui";
import { ContentList, ContentSettings } from "./ContentList";
import RichTextEditor from "../../components/RichTextEditor";
import type { ShopPage } from "../../api/types";

// OwnPages: the shop's own pages (about us, terms of service), each turned on or
// off and written with the rich text / HTML editor; an enabled page is
// served at /<slug> and linked from the storefront's footer.
const OwnPages = () => {
  const { t, errMsg } = useI18n();
  const { reload: reloadShop } = useShop();
  const [pages, setPages] = useState<null | ShopPage[]>(null);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api
      .get<ShopPage[]>("/v1/admin/pages")
      .then(({ data }) => setPages(data))
      .catch(setError);
  }, []);
  if (!pages) return error ? <ErrorBox error={error} /> : <Spinner />;
  const set = (slug: string, k: string) => (v: any) => setPages((ps) => ps && ps.map((p) => (p.slug === slug ? { ...p, [k]: v } : p)));
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const { data } = await api.put<ShopPage[]>("/v1/admin/pages", pages);
      setPages(data);
      reloadShop(); // the footer links follow
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="stack-lg" onSubmit={save}>
      <p className="muted">{t("pages.subtitle")}</p>
      {pages.map((p) => (
        <section key={p.slug} className="card stack">
          <div className="row-between">
            <h2>{t(`pages.defaults.${p.slug}`)}</h2>
            {p.enabled && (
              <Link to={`/${p.slug}`} target="_blank" rel="noopener" className="btn btn-secondary btn-sm">
                <FiExternalLink aria-hidden="true" /> {t("pages.view")}
              </Link>
            )}
          </div>
          <Toggle checked={!!p.enabled} onChange={set(p.slug, "enabled")} label={t("pages.enabled")} hint={t("pages.enabledHint", { path: `/${p.slug}` })} />
          <Toggle checked={!p.hideFooter} onChange={(on) => set(p.slug, "hideFooter")(!on)} label={t("content.showInFooter")} />
          <TextField label={t("pages.title")} value={p.title || ""} onChange={set(p.slug, "title")} placeholder={t(`pages.defaults.${p.slug}`)} maxLength={200} />
          <RichTextEditor label={t("pages.content")} value={p.content || ""} onChange={set(p.slug, "content")} minHeight={260} />
        </section>
      ))}
      <div className="row">
        <button type="submit" className="btn btn-primary" disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
    </form>
  );
};

// Pages: WordPress' pages, cwmerch's own (about, terms) and their settings.
const TABS = ["pages", "own", "settings"];

const Pages = () => {
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const asked = params.get("tab") || "";
  const tab = TABS.includes(asked) ? asked : "pages";
  return (
    <div className="stack-lg">
      <PageHead title={t("admin.nav.pages")} subtitle={t("content.pagesSubtitle")} />
      <Tabs tabs={TABS.map((id) => ({ id, label: t(`content.tabs.${id}`) }))} active={tab} onChange={(id) => setParams({ tab: id })} />
      {tab === "pages" && <ContentList type="page" />}
      {tab === "own" && <OwnPages />}
      {tab === "settings" && <ContentSettings type="page" />}
    </div>
  );
};

export default Pages;
