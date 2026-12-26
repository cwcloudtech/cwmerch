import { useAsync } from "../../lib/useAsync";
import { api } from "../../api/client";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { useSeo } from "../../lib/seo";
import { Spinner } from "../../components/ui";
import ContentPage from "./ContentPage";
import type { ShopPage } from "../../api/types";

// ShopPage is one of the shop's own pages (about us, terms of service),
// written in the back office (Pages) and shown when it is enabled.
const ShopPage = ({ slug }: { slug: string }) => {
  const { shopName } = useShop();
  const { t } = useI18n();
  const { data: page, loading, error } = useAsync(async () => (await api.get<ShopPage>(`/v1/shop/pages/${slug}`)).data, [slug]);
  const title = page?.title || t(`pages.defaults.${slug}`);
  useSeo({ title: page ? `${title} – ${shopName}` : shopName, description: page?.content, server: true });
  if (loading) return <Spinner />;
  // not enabled: WordPress may have a page at this address
  if (error || !page) return <ContentPage />;
  return (
    <article className="container shop-page">
      <h1>{title}</h1>
      <div className="rich-content" dangerouslySetInnerHTML={{ __html: page.content }} />
    </article>
  );
};

export default ShopPage;
