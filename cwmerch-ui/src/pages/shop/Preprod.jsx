import { Link, Outlet, useLocation } from "react-router-dom";
import { FiLock, FiLogOut } from "react-icons/fi";
import { useShop } from "../../context/ShopContext";
import { useAuth } from "../../context/AuthContext";
import { useI18n } from "../../i18n/I18nContext";
import { useSeo } from "../../lib/seo";
import Login from "../account/Login";
import PreprodBadge from "../../components/PreprodBadge";

// Signed out, these pages still work in preprod mode (signing in, a forgotten
// password, an e-mail confirmation, the return from an identity provider).
const OPEN_SIGNED_OUT = /^\/(?:forgot-password|reset-password|confirm-email|oidc\/callback)\/?$/;

// Preprod replaces every storefront page while the shop is in preprod mode
// (GET /v1/shop/settings preprod:true) for whoever is not one of its
// administrators: signed out, the sign-in screen; any other account, a 403.
const Preprod = () => {
  const { appearance, shopName } = useShop();
  const { user, logout } = useAuth();
  const { t } = useI18n();
  const { pathname } = useLocation();
  useSeo({ title: `${shopName} – ${t("preprod.title")}`, noindex: true });
  const logo = appearance?.logo?.src;
  if (!user && OPEN_SIGNED_OUT.test(pathname)) return <Outlet />;
  return (
    <div className="container preprod-page">
      <div className="preprod-brand">
        <span className="ppd-logo">
          {logo ? <img src={logo} alt={shopName} className="shop-closed-logo" /> : <img src="/cwmerch-logo-small.png" alt="cwmerch" className="shop-closed-logo" width="1229" height="590" />}
          <PreprodBadge />
        </span>
        <p className="shop-closed-badge">
          <FiLock aria-hidden="true" /> {t("preprod.badge")}
        </p>
      </div>
      {!user ? (
        <>
          <p className="muted center">{t("preprod.signIn")}</p>
          <Login inline />
        </>
      ) : (
        <div className="card shop-closed-card stack" role="alert">
          <h1>{t("preprod.forbiddenTitle")}</h1>
          <p>{t("preprod.forbidden")}</p>
          <div className="row center wrap">
            <Link to="/my-account" className="btn btn-secondary" onClick={(e) => (e.preventDefault(), logout())}>
              <FiLogOut aria-hidden="true" /> {t("preprod.switchAccount")}
            </Link>
          </div>
        </div>
      )}
    </div>
  );
};

export default Preprod;
