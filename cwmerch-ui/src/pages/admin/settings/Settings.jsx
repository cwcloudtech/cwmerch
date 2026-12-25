import { NavLink, useParams } from "react-router-dom";
import AnalyticsTab from "./AnalyticsTab";
import CWCloudTab from "./CWCloudTab";
import PermalinksTab from "./PermalinksTab";
import { useI18n } from "../../../i18n/I18nContext";
import { PageHead } from "../../../components/admin";
import OptionsTab from "./OptionsTab";
import TaxTab from "./TaxTab";
import ShippingTab from "./ShippingTab";
import PaymentsTab from "./PaymentsTab";
import EmailsTab from "./EmailsTab";
import ProductFieldsTab from "./ProductFieldsTab";
import SwatchesTab from "./SwatchesTab";
import CheckoutFieldsTab from "./CheckoutFieldsTab";
import StatesTab from "./StatesTab";
import CurrenciesTab from "./CurrenciesTab";
import ShopTab from "./ShopTab";
import InvoicingTab from "./InvoicingTab";
import InfrastructureTab from "./InfrastructureTab";
import { useAuth } from "../../../context/AuthContext";

export const OPTION_TABS = ["general", "products", "accounts", "advanced"];
const TABS = [OPTION_TABS[0], "shop", OPTION_TABS[1], "productFields", "swatches", "tax", "shipping", "states", "currencies", "payments", "checkoutFields", "invoicing", OPTION_TABS[2], "emails", "cwcloud", "analytics", "permalinks", OPTION_TABS[3]];

const Settings = () => {
  const { tab: rawTab } = useParams();
  const tab = rawTab || "general";
  const { t } = useI18n();
  const { isSuperuser } = useAuth();
  // the infrastructure (S3: secrets) is for administrators only
  const tabs = isSuperuser ? [...TABS, "infrastructure"] : TABS;
  return (
    <div className="stack-lg">
      <PageHead title={t("admin.nav.settings")} />
      <nav className="tabs tabs-scroll" aria-label={t("admin.nav.settings")}>
        {tabs.map((x) => (
          <NavLink key={x} to={`/admin/settings/${x}`} className={({ isActive }) => `tab ${isActive || (x === "general" && !rawTab) ? "is-active" : ""}`}>
            {t(`settings.tabs.${x}`)}
          </NavLink>
        ))}
      </nav>
      {OPTION_TABS.includes(tab) && <OptionsTab group={tab} />}
      {tab === "productFields" && <ProductFieldsTab />}
      {tab === "swatches" && <SwatchesTab />}
      {tab === "checkoutFields" && <CheckoutFieldsTab />}
      {tab === "states" && <StatesTab />}
      {tab === "currencies" && <CurrenciesTab />}
      {tab === "tax" && <TaxTab />}
      {tab === "shipping" && <ShippingTab />}
      {tab === "payments" && <PaymentsTab />}
      {tab === "emails" && <EmailsTab />}
      {tab === "shop" && <ShopTab />}
      {tab === "invoicing" && <InvoicingTab />}
      {tab === "cwcloud" && <CWCloudTab />}
      {tab === "analytics" && <AnalyticsTab />}
      {tab === "permalinks" && <PermalinksTab />}
      {tab === "infrastructure" && isSuperuser && <InfrastructureTab />}
    </div>
  );
};

export default Settings;
