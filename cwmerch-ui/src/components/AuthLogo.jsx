import { useShop } from "../context/ShopContext";
import ShopLogo from "./ShopLogo";
import PreprodBadge from "./PreprodBadge";

// AuthLogo heads the sign-in / register / password pages: the shop's own logo
// (a spinner while it loads), the cwmerch logo only when the shop has none.
const AuthLogo = () => {
  const { shopName } = useShop();
  return (
    <div className="auth-logo">
      <ShopLogo alt={shopName} imgClassName="" defaultClassName="" />
      <PreprodBadge />
    </div>
  );
};

export default AuthLogo;
