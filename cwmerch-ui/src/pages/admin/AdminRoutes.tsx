import { Navigate, Route, Routes } from "react-router-dom";
import AdminLayout from "../../layouts/AdminLayout";
import Assistant from "../ai/Assistant";
import Dashboard from "./Dashboard";
import Orders from "./Orders";
import OrderDetail from "./OrderDetail";
import Invoices from "./Invoices";
import Products from "./Products";
import ProductEditor from "./ProductEditor";
import { Attributes, AttributeTerms, Categories, Tags } from "./Taxonomies";
import { CouponEditor, Coupons } from "./Coupons";
import Announcements from "./Announcements";
import Testimonials from "./Testimonials";
import Newsletter from "./newsletter/Newsletter";
import NewsletterCampaign from "./newsletter/NewsletterCampaign";
import Seo from "./Seo";
import { CustomerDetail, Customers } from "./Customers";
import Reviews from "./Reviews";
import Reports from "./Reports";
import Accounting from "./Accounting";
import Appearance from "./Appearance";
import Settings from "./settings/Settings";
import { Audit, SuperuserOnly, Users } from "./Superuser";
import IpManagement from "./IpManagement";
import CloneData from "./CloneData";
import SearchReplace from "./SearchReplace";
import ImageReimport from "./ImageReimport";
import MediaLibrary from "./MediaLibrary";
import ShopifyImport from "./ShopifyImport";
import PrestashopImport from "./PrestashopImport";
import OdooImport from "./OdooImport";
import MagentoImport from "./MagentoImport";
import WooImport from "./WooImport";
import Pages from "./Pages";
import Blog from "./Blog";
import ContentEdit from "./ContentEdit";
import NotFound from "../shop/NotFound";
import CategoryVisibility from "./CategoryVisibility";

const AdminRoutes = () => (
  <Routes>
    <Route element={<AdminLayout />}>
      <Route index element={<Dashboard />} />
      <Route path="orders" element={<Orders />} />
      <Route path="orders/:id" element={<OrderDetail />} />
      <Route path="invoices" element={<Invoices />} />
      <Route path="products" element={<Products />} />
      <Route path="products/new" element={<ProductEditor />} />
      <Route path="products/:id" element={<ProductEditor />} />
      <Route path="categories" element={<Categories />} />
      <Route path="category-visibility" element={<CategoryVisibility />} />
      <Route path="tags" element={<Tags />} />
      <Route path="attributes" element={<Attributes />} />
      <Route path="attributes/:id/terms" element={<AttributeTerms />} />
      <Route path="reviews" element={<Reviews />} />
      <Route path="announcements" element={<Announcements />} />
      <Route path="testimonials" element={<Testimonials />} />
      <Route path="newsletter" element={<Newsletter />} />
      <Route path="newsletter/campaigns/:id" element={<NewsletterCampaign />} />
      <Route path="seo" element={<Seo />} />
      <Route path="coupons" element={<Coupons />} />
      <Route path="coupons/new" element={<CouponEditor />} />
      <Route path="coupons/:id" element={<CouponEditor />} />
      <Route path="customers" element={<Customers />} />
      <Route path="customers/:id" element={<CustomerDetail />} />
      <Route path="reports" element={<Reports />} />
      <Route path="accounting" element={<Accounting />} />
      <Route path="appearance" element={<Appearance />} />
      <Route path="media" element={<MediaLibrary />} />
      <Route path="media/reimport" element={<ImageReimport />} />
      <Route path="image-reimport" element={<Navigate to="/admin/media/reimport" replace />} />
      <Route path="shopify-import" element={<ShopifyImport />} />
      <Route path="prestashop-import" element={<PrestashopImport />} />
      <Route path="odoo-import" element={<OdooImport />} />
      <Route path="magento-import" element={<MagentoImport />} />
      <Route path="woocommerce-import" element={<WooImport />} />
      <Route path="pages" element={<Pages />} />
      <Route path="blog" element={<Blog />} />
      <Route path="content/:id" element={<ContentEdit />} />
      <Route path="settings" element={<Settings />} />
      <Route path="settings/:tab" element={<Settings />} />
      <Route path="assistant" element={<Assistant />} />
      <Route
        path="users"
        element={
          <SuperuserOnly>
            <Users />
          </SuperuserOnly>
        }
      />
      <Route
        path="audit"
        element={
          <SuperuserOnly>
            <Audit />
          </SuperuserOnly>
        }
      />
      <Route
        path="ip-bans"
        element={
          <IpManagement />
        }
      />
      <Route
        path="clone"
        element={
          <SuperuserOnly>
            <CloneData />
          </SuperuserOnly>
        }
      />
      <Route
        path="search-replace"
        element={
          <SuperuserOnly>
            <SearchReplace />
          </SuperuserOnly>
        }
      />
      <Route path="*" element={<NotFound />} />
    </Route>
  </Routes>
);

export default AdminRoutes;
