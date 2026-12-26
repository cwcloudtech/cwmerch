import { useShop } from "../context/ShopContext";
import { useI18n } from "../i18n/I18nContext";

// PreprodBadge: a red "PPD" badge beside the logo while the shop is in
// preproduction mode (only its administrators see it), so no one mistakes it
// for the live shop.
const PreprodBadge = () => {
  const { settings } = useShop();
  const { t } = useI18n();
  if (!settings?.preprod) return null;
  return (
    <span className="ppd-badge" title={t("preprod.badge")} aria-label={t("preprod.badge")}>
      PPD
    </span>
  );
};

export default PreprodBadge;
