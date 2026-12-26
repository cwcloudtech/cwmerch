import { useSearchParams } from "react-router-dom";
import { useI18n } from "../../i18n/I18nContext";
import { useShop } from "../../context/ShopContext";
import { PageHead } from "../../components/admin";
import { Tabs } from "../../components/ui";
import { ContentList, ContentSettings } from "./ContentList";
import { TermManager } from "./Taxonomies";

// Blog: WordPress' posts, their categories and tags.
const TABS = ["posts", "categories", "tags", "settings"];

const Blog = () => {
  const { t } = useI18n();
  const { reload } = useShop();
  const [params, setParams] = useSearchParams();
  const asked = params.get("tab") || "";
  const tab = TABS.includes(asked) ? asked : "posts";
  return (
    <div className="stack-lg">
      <PageHead title={t("admin.nav.blog")} subtitle={t("content.blogSubtitle")} />
      <Tabs tabs={TABS.map((id) => ({ id, label: t(`content.tabs.${id}`) }))} active={tab} onChange={(id) => setParams({ tab: id })} />
      {tab === "posts" && <ContentList type="post" />}
      {tab === "categories" && <TermManager key="c" title={t("content.tabs.categories")} endpoint="/v1/admin/blog-categories" withParent seoKind="post_category" onChanged={reload} />}
      {tab === "tags" && <TermManager key="t" title={t("content.tabs.tags")} endpoint="/v1/admin/blog-tags" seoKind="post_tag" />}
      {tab === "settings" && <ContentSettings type="post" />}
    </div>
  );
};

export default Blog;
