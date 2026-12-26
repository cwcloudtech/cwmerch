import { useEffect } from "react";
import { toast } from "react-toastify";
import { FiCopy, FiFileText, FiPhone } from "react-icons/fi";
import { useLocation, useParams, useSearchParams } from "react-router-dom";
import { api } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { trackPurchase } from "../../lib/analytics";
import { useSeo } from "../../lib/seo";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import OrderDetails from "../../components/OrderDetails";
import { ErrorBox, Spinner, StatusBadge } from "../../components/ui";
import { PayNowButton } from "./Payment";
import type { BankAccount, Order, ReceivedOrder } from "../../api/types";

// PaymentInstructions renders the gateway's instructions: plain text, or an
// object carrying {instructions, accounts:[...]} for direct bank transfer.
export const PaymentInstructions = ({ value }: { value: any }) => {
  const { t } = useI18n();
  if (!value) return null;
  if (typeof value === "string") {
    return (
      <section className="card payment-instructions">
        <h2>{t("checkout.paymentInstructions")}</h2>
        <p className="pre-line">{value}</p>
      </section>
    );
  }
  const accounts = value.accounts || [];
  return (
    <section className="card payment-instructions">
      <h2>{value.title || t("checkout.paymentInstructions")}</h2>
      {value.instructions && <p className="pre-line">{value.instructions}</p>}
      {accounts.map((a: BankAccount, i: number) => (
        <dl key={i} className="bank-account">
          {a.accountName && (
            <>
              <dt>{t("payments.accountName")}</dt>
              <dd>{a.accountName}</dd>
            </>
          )}
          {a.bankName && (
            <>
              <dt>{t("payments.bankName")}</dt>
              <dd>{a.bankName}</dd>
            </>
          )}
          {a.accountNumber && (
            <>
              <dt>{t("payments.accountNumber")}</dt>
              <dd>{a.accountNumber}</dd>
            </>
          )}
          {a.sortCode && (
            <>
              <dt>{t("payments.sortCode")}</dt>
              <dd>{a.sortCode}</dd>
            </>
          )}
          {a.iban && (
            <>
              <dt>IBAN</dt>
              <dd>{a.iban}</dd>
            </>
          )}
          {a.bic && (
            <>
              <dt>BIC</dt>
              <dd>{a.bic}</dd>
            </>
          )}
        </dl>
      ))}
    </section>
  );
};

// PhoneConfirmation: no payment partner — the order number to keep and the
// phone number the shop will call to confirm the order.
export const PhoneConfirmation = ({ orderNumber, phone, message }: { orderNumber: string; phone: string; message: string }) => {
  const { t } = useI18n();
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(String(orderNumber));
      toast.success(t("phoneConfirm.copied"));
    } catch {
      /* clipboard unavailable: the number stays selectable */
    }
  };
  return (
    <section className="card phone-confirmation stack" aria-labelledby="phone-confirmation-title">
      <h2 id="phone-confirmation-title">{t("phoneConfirm.orderNumber")}</h2>
      <div className="order-number-big">
        <output aria-live="polite">{orderNumber}</output>
        <button type="button" className="btn btn-secondary btn-sm" onClick={copy} aria-label={t("phoneConfirm.copy")} title={t("phoneConfirm.copy")}>
          <FiCopy aria-hidden="true" /> {t("phoneConfirm.copy")}
        </button>
      </div>
      <p className="phone-confirmation-msg">
        <FiPhone aria-hidden="true" /> {message || (phone ? t("phoneConfirm.willCall", { phone }) : t("phoneConfirm.willCallNoPhone"))}
      </p>
      <p className="small muted">{t("phoneConfirm.keepNumber")}</p>
    </section>
  );
};

// fillOrderMessage fills the placeholders of the shop's "Order received" text.
export const fillOrderMessage = (text: string, values: Record<string, string>) => text.replace(/\{(order_number|delivery_date|customer_first_name|phone)\}/g, (_, k) => values[k] ?? "");

// OrderSummary is the order's main information, on top of the page.
const OrderSummary = ({ order }: { order: Order }) => {
  const { t, formatDate } = useI18n();
  const { money } = useShop();
  return (
    <dl className="card order-summary">
      <div>
        <dt>{t("orderSummary.number")}</dt>
        <dd>{order.number || order.id}</dd>
      </div>
      {order.createdAt && (
        <div>
          <dt>{t("orderSummary.date")}</dt>
          <dd>{formatDate(order.createdAt)}</dd>
        </div>
      )}
      {order.deliveryDate && (
        <div className="order-summary-delivery">
          <dt>{t("orderSummary.deliveryDate")}</dt>
          <dd>{formatDate(`${order.deliveryDate}T00:00:00`)}</dd>
        </div>
      )}
      {order.status && (
        <div>
          <dt>{t("order.status")}</dt>
          <dd>
            <StatusBadge status={order.status} label={t(`status.${order.status}`)} />
          </dd>
        </div>
      )}
      <div>
        <dt>{t("orderSummary.total")}</dt>
        <dd>{money(Number(order.total || 0))}</dd>
      </div>
      {order.paymentMethodTitle && (
        <div>
          <dt>{t("orderSummary.payment")}</dt>
          <dd>{order.paymentMethodTitle}</dd>
        </div>
      )}
    </dl>
  );
};

const OrderReceived = () => {
  const { id } = useParams();
  const [params] = useSearchParams();
  const location = useLocation();
  const { t, formatDate } = useI18n();
  const { shopName, settings } = useShop();
  const key = params.get("key") || "";
  useSeo({ title: `${t("checkout.orderReceived")} – ${shopName}`, noindex: true });
  const { data, loading, error } = useAsync(async () => (await api.get<ReceivedOrder>(`/v1/shop/orders/${id}`, { params: { key } })).data, [id, key]);
  const order = (data?.id ? data : null) || location.state?.order;
  // only when coming from the checkout (not a link opened again later)
  const placed = location.state?.order;
  useEffect(() => {
    if (placed) trackPurchase(placed);
  }, [placed]);
  const instructions = data?.paymentInstructions ?? location.state?.paymentInstructions;
  const confirmation =
    location.state?.confirmation ||
    (settings.phoneConfirmation && order?.status === "on-hold" && !order?.paymentMethod
      ? { orderNumber: order.number || order.id, phone: order.billing?.phone || "" }
      : null);
  const documentUrl = data?.documentUrl;
  // the shop's own text (Settings > Shop): replaces "We will call you…"
  const custom = order && settings.orderReceivedMessage
    ? fillOrderMessage(settings.orderReceivedMessage, {
        order_number: String(order.number || order.id),
        delivery_date: order.deliveryDate ? formatDate(`${order.deliveryDate}T00:00:00`) : "",
        customer_first_name: order.billing?.firstName || "",
        phone: confirmation?.phone || order.billing?.phone || "",
      })
    : "";
  return (
    <div className="container order-received">
      <h1>{t("checkout.orderReceived")}</h1>
      {loading && !order ? (
        <Spinner />
      ) : (
        <>
          {error && !order && <ErrorBox error={error} />}
          {order && (
            <>
              <p className="notice notice-success">{t("checkout.thankYou")}</p>
              {custom && !confirmation && <p className="order-received-message">{custom}</p>}
              {confirmation && <PhoneConfirmation orderNumber={confirmation.orderNumber || order.number || order.id} phone={confirmation.phone} message={custom || confirmation.message} />}
              <OrderSummary order={order} />
              {documentUrl && (
                <p className="order-received-document">
                  <a className="btn btn-secondary" href={documentUrl} target="_blank" rel="noopener noreferrer">
                    <FiFileText aria-hidden="true" /> {t(settings.invoiceDocument === "purchase_order" ? "orderSummary.purchaseOrder" : "orderSummary.invoice")}
                  </a>
                </p>
              )}
              <PayNowButton order={order} />
              <PaymentInstructions value={instructions} />
              <OrderDetails order={order} overview={false} />
            </>
          )}
        </>
      )}
    </div>
  );
};

export default OrderReceived;
