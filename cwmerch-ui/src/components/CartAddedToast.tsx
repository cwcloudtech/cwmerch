import { Link } from "react-router-dom";
import { type Id, toast } from "react-toastify";
import { FiArrowRight } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";

// CartAddedToast is the notice after a product is added to the cart: the
// message, a "Checkout" button straight to the checkout (the shop's primary
// colour) and "Continue shopping", which closes it.
interface CartAddedToastProps {
  message: string;
  closeToast: () => void;
}

const CartAddedToast = ({ message, closeToast }: CartAddedToastProps) => {
  const { t } = useI18n();
  return (
    <div className="cart-added">
      <p className="cart-added-message">{message}</p>
      <div className="cart-added-actions">
        <Link to="/checkout" className="btn btn-primary cart-added-checkout" onClick={closeToast}>
          <FiArrowRight aria-hidden="true" /> {t("cart.checkoutNow")}
        </Link>
        <button type="button" className="btn btn-secondary cart-added-continue" onClick={closeToast}>
          {t("cart.continueShopping")}
        </button>
      </div>
    </div>
  );
};

// notifyAdded shows it, one at a time: a new addition replaces the previous notice.
let lastId: Id | null = null;
export const notifyAdded = (message: string) => {
  if (lastId) toast.dismiss(lastId);
  lastId = toast.success(({ closeToast }) => <CartAddedToast message={message} closeToast={closeToast} />, {
    theme: "light",
    autoClose: 8000,
    closeOnClick: false,
    className: "cart-added-toast",
  });
  return lastId;
};

export default CartAddedToast;
