import { useCallback } from "react";
import { type Vars, useI18n } from "../i18n/I18nContext";
import { useShop } from "../context/ShopContext";

// The shop issues invoices, or purchase orders instead (invoicing setting
// "documentType"): useDocT is t() with the invoice wording ("invoice.*",
// "admin.nav.invoices") switched to the purchase order one when it does.
export const useDocT = () => {
  const { t } = useI18n();
  const { settings } = useShop();
  const po = settings?.invoiceDocument === "purchase_order";
  return useCallback(
    (key: string, vars?: Vars) => {
      if (!po) return t(key, vars);
      if (key === "admin.nav.invoices") return t("admin.nav.purchaseOrders", vars);
      return t(key.startsWith("invoice.") ? `purchaseOrder.${key.slice(8)}` : key, vars);
    },
    [t, po]
  );
};
