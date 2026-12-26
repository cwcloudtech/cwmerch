import { type FormEvent, useEffect, useState } from "react";
import { Link, Navigate, useNavigate } from "react-router-dom";
import { toast } from "react-toastify";
import { api } from "../../api/client";
import { useCart } from "../../context/CartContext";
import { useShop } from "../../context/ShopContext";
import { useAuth } from "../../context/AuthContext";
import { useI18n } from "../../i18n/I18nContext";
import { trackCheckout } from "../../lib/analytics";
import { useSeo } from "../../lib/seo";
import DeliveryDatePicker from "../../components/DeliveryDatePicker";
import AddressForm, { EMPTY_ADDRESS } from "../../components/AddressForm";
import { ErrorBox, TextArea, TextField, Toggle } from "../../components/ui";
import { CartNotices, CartTotals, FreeShippingProgress, ShippingRates } from "./Cart";
import { paymentReturnPath } from "../../lib/payment";
import { NEW_PASSWORD } from "../../lib/password";
import { FiCheckCircle, FiCopy } from "react-icons/fi";
import type { Address, AddressesPayload, CheckoutResponse } from "../../api/types";

// PHONE_RE: 8 to 15 digits, with + . - ( ) and spaces allowed (as the API checks).
const PHONE_CHARS = /^[+\d.\-()\s]+$/;
export const validPhone = (phone: string) => {
  const v = String(phone || "").trim();
  if (!PHONE_CHARS.test(v)) return false;
  const digits = v.replace(/\D/g, "").length;
  return digits >= 8 && digits <= 15;
};

const Checkout = () => {
  const { items, coupons, cart, pricing, setCustomer, setShippingMethod, estimate, clear } = useCart();
  const { settings, money, cartIncl, shopName, registrationEnabled, countries } = useShop();
  const { user, loginWithToken } = useAuth();
  const { t, errMsg } = useI18n();
  const navigate = useNavigate();
  const [billing, setBilling] = useState<Address>({ ...EMPTY_ADDRESS, country: (settings.defaultCountry || "").split(":")[0] });
  const [shipping, setShipping] = useState<Address>({ ...EMPTY_ADDRESS, country: (settings.defaultCountry || "").split(":")[0] });
  const [shipChoice, setShipToDifferent] = useState(false);
  // the shop may always ask for the delivery address (when something is shipped)
  const askShipping = !!settings.requireShippingAddress && cart?.needsShipping !== false;
  const shipToDifferent = askShipping || shipChoice;
  // ... and ask for it first (the billing address then comes after it)
  const shippingFirst = askShipping && !!settings.shippingAddressFirst;
  const [paymentMethod, setPaymentMethod] = useState("");
  const [customerNote, setCustomerNote] = useState("");
  // the shop's extra checkout fields ("Message to go with the bouquet"...)
  const checkoutFields = settings.checkoutFields || [];
  const [fields, setFields] = useState<Record<string, string>>({});
  const [deliveryDate, setDeliveryDate] = useState("");
  const calendar = settings.deliveryCalendar;
  const askDate = !!calendar?.enabled && cart?.needsShipping !== false;
  const [createAccount, setCreateAccount] = useState(false);
  const [accountPassword, setAccountPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  const [phoneError, setPhoneError] = useState("");
  const [shipPhoneError, setShipPhoneError] = useState("");
  useSeo({ title: `${t("checkout.title")} – ${shopName}`, noindex: true });

  // Prefill from the account's saved addresses.
  useEffect(() => {
    if (!user) return;
    api
      .get<AddressesPayload>("/v1/users/me/addresses")
      .then(({ data }) => {
        if (data?.billing) setBilling((b) => ({ ...b, ...Object.fromEntries(Object.entries(data.billing).filter(([, v]) => v)) }));
        if (data?.shipping) setShipping((s) => ({ ...s, ...Object.fromEntries(Object.entries(data.shipping).filter(([, v]) => v)) }));
        if (!data?.billing?.email && user.email) setBilling((b) => ({ ...b, email: b.email || user.email }));
      })
      .catch(() => {});
  }, [user]);

  // The shop settings may arrive after mount: default empty countries then.
  useEffect(() => {
    if (!settings.defaultCountry) return;
    const country = settings.defaultCountry.split(":")[0];
    setBilling((b) => (b.country ? b : { ...b, country }));
    setShipping((s) => (s.country ? s : { ...s, country }));
  }, [settings.defaultCountry]);

  useEffect(() => {
    // The first enabled method is preselected (phone confirmation or not:
    // the call confirms the order, the method says how it is paid).
    const gws = settings.paymentGateways || [];
    if (!paymentMethod && gws.length) setPaymentMethod(gws[0].id);
  }, [settings.paymentGateways, paymentMethod]);

  // once, when the cart is priced
  const priced = !!cart?.items?.length;
  useEffect(() => {
    if (priced) trackCheckout(cart, settings.currency);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [priced]);

  // Re-price with the destination so shipping rates and taxes follow the address.
  const dest = shipToDifferent ? shipping : billing;
  useEffect(() => {
    const handle = setTimeout(() => setCustomer({ country: dest.country, state: dest.state, postcode: dest.postcode, city: dest.city }), 400);
    return () => clearTimeout(handle);
  }, [dest.country, dest.state, dest.postcode, dest.city, setCustomer]);

  if (items.length === 0) return <Navigate to="/cart" replace />;

  // a product without a price: no payment now, the shop calls back with the price
  const priceOnRequest = !!cart?.priceOnRequest;
  const phoneConfirmation = !!settings.phoneConfirmation || priceOnRequest;
  const gateways = priceOnRequest ? [] : settings.paymentGateways || [];
  const signupAllowed = settings.signupAtCheckout && registrationEnabled;
  const guestBlocked = !user && !settings.guestCheckout && !(signupAllowed && createAccount);

  const placeOrder = async (e: FormEvent) => {
    e.preventDefault();
    setError(null);
    if (guestBlocked) {
      setError(t("checkout.loginRequired"));
      return;
    }
    if (phoneConfirmation && !validPhone(billing.phone)) {
      setPhoneError(billing.phone?.trim() ? t("phoneConfirm.invalidPhone") : t("errors.phoneRequired"));
      document.getElementById("billing-phone-error")?.scrollIntoView({ behavior: "smooth", block: "center" });
      return;
    }
    // A payment method is chosen whenever the shop has one (with phone
    // confirmation and none, the payment is agreed on the phone).
    if (askDate && calendar.required && !deliveryDate) {
      setError(t("errors.deliveryDateRequired"));
      document.querySelector(".checkout-delivery-date")?.scrollIntoView({ behavior: "smooth", block: "center" });
      return;
    }
    if (!paymentMethod && gateways.length) {
      setError(t("checkout.choosePayment"));
      return;
    }
    setBusy(true);
    try {
      const body = {
        items,
        coupons,
        ...(cart?.chosenShippingMethod || estimate.shippingMethod ? { shippingMethod: cart?.chosenShippingMethod || estimate.shippingMethod } : {}),
        billing,
        shipping: shipToDifferent ? shipping : { ...billing, email: undefined },
        shipToDifferentAddress: shipToDifferent,
        paymentMethod: priceOnRequest ? "" : paymentMethod,
        customerNote,
        fields,
        ...(askDate && deliveryDate ? { deliveryDate } : {}),
        createAccount: !user && createAccount,
        accountPassword: !user && createAccount ? accountPassword : "",
      };
      const { data } = await api.post<CheckoutResponse>("/v1/shop/checkout", body);
      if (data.confirmation) {
        if (data.token && !user) {
          try {
            await loginWithToken(data.token);
          } catch {
            /* the order is placed even if the auto-login fails */
          }
        }
        const placed = data.order || data;
        clear();
        toast.success(t("checkout.placed"));
        navigate(`/checkout/order-received/${placed.id}?key=${encodeURIComponent(placed.orderKey || "")}`, {
          replace: true,
          state: { order: placed, confirmation: data.confirmation, paymentInstructions: data.paymentInstructions },
        });
        return;
      }
      const order = data.order || data;
      if (data.token && !user) {
        try {
          await loginWithToken(data.token);
        } catch {
          /* the order is placed even if the auto-login fails */
        }
      }
      clear();
      toast.success(t("checkout.placed"));
      if (data.payment) {
        // Online gateway: the order is pending until the provider confirms it.
        navigate(paymentReturnPath(order.id, order.orderKey), { replace: true, state: { payment: data.payment, order } });
        return;
      }
      navigate(`/checkout/order-received/${order.id}?key=${encodeURIComponent(order.orderKey || "")}`, {
        replace: true,
        state: { order, paymentInstructions: data.paymentInstructions },
      });
    } catch (err) {
      const code = err?.response?.data?.i18n_code;
      if (["errors.phoneRequired", "errors.invalidPhone"].includes(code)) setPhoneError(errMsg(err));
      if (["errors.shippingPhoneRequired", "errors.invalidShippingPhone"].includes(code)) setShipPhoneError(errMsg(err));
      setError(errMsg(err));
      window.scrollTo({ top: 0, behavior: "smooth" });
    } finally {
      setBusy(false);
    }
  };

  // The copy buttons copy the other address, but keep a phone already typed:
  // the customer's and the recipient's numbers are often different.
  const billingSection = (
    <section className="card">
      {shippingFirst ? (
        <div className="section-head">
          <h2>{t("checkout.billingDetails")}</h2>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setBilling((b) => ({ ...b, ...shipping, email: b.email, phone: b.phone?.trim() ? b.phone : shipping.phone }))}>
            <FiCopy aria-hidden="true" /> {t("checkout.copyShipping")}
          </button>
        </div>
      ) : (
        <h2>{t("checkout.billingDetails")}</h2>
      )}
      <AddressForm
        value={billing}
        onChange={(b) => {
          setBilling(b);
          if (phoneError && b.phone !== billing.phone) setPhoneError("");
        }}
        withEmail
        idPrefix="billing"
        allowedStates={shipToDifferent ? undefined : settings.deliveryStates}
        phoneRequired={phoneConfirmation}
        phoneHint={[phoneConfirmation && t("phoneConfirm.phoneHint"), settings.phoneValidation === "international" && t("checkout.phoneIntlHint")].filter(Boolean).join(" ") || undefined}
        phoneError={phoneError}
        layout={settings.addressFields}
      />
    </section>
  );
  // the delivery address offers the countries the shop ships to
  const shipCountries = (settings.shipToCountries || []).length ? countries.filter((c) => settings.shipToCountries.includes(c.code)) : undefined;
  const shippingSection = cart?.needsShipping !== false && (
    <section className="card checkout-shipping">
      {askShipping ? (
        <div className="section-head">
          <h2>{t("checkout.shippingDetails")}</h2>
          {!shippingFirst && (
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => setShipping((s) => ({ ...s, ...billing, email: undefined, phone: s.phone?.trim() ? s.phone : billing.phone }))}>
              <FiCopy aria-hidden="true" /> {t("checkout.copyBilling")}
            </button>
          )}
        </div>
      ) : (
        <Toggle checked={shipToDifferent} onChange={setShipToDifferent} label={t("checkout.shipToDifferent")} />
      )}
      {settings.deliveryNotice && <p className="checkout-delivery-notice">{settings.deliveryNotice}</p>}
      {shipToDifferent && (
        <div className="mt">
          <AddressForm
            value={shipping}
            onChange={(v) => {
              if (shipPhoneError && v.phone !== shipping.phone) setShipPhoneError("");
              setShipping(v);
            }}
            idPrefix="shipping"
            allowedStates={settings.deliveryStates}
            countries={shipCountries}
            layout={settings.shippingAddressFields || settings.addressFields}
            phoneHint={settings.phoneValidation === "international" ? t("checkout.phoneIntlHint") : undefined}
            phoneError={shipPhoneError}
          />
        </div>
      )}
    </section>
  );
  return (
    <div className="container checkout-page">
      <h1>{t("checkout.title")}</h1>
      {!user && (
        <p className="notice notice-info">
          {t("checkout.returning")} <Link to="/my-account?redirect=/checkout">{t("checkout.clickToLogin")}</Link>
        </p>
      )}
      <CartNotices notices={cart?.notices} />
      <ErrorBox error={error} />
      <form className="checkout-layout" onSubmit={placeOrder}>
        <div className="stack-lg">
          {shippingFirst && shippingSection}
          {billingSection}
          {!shippingFirst && shippingSection}
          {!user && signupAllowed && (
            <section className="card">
              <Toggle checked={createAccount} onChange={setCreateAccount} label={t("checkout.createAccount")} />
              {createAccount && (
                <TextField label={t("auth.password")} hint={t("auth.passwordRules")} type="password" value={accountPassword} onChange={setAccountPassword} required {...NEW_PASSWORD} />
              )}
            </section>
          )}
          {guestBlocked && (
            <p className="notice notice-error" role="alert">
              {t("checkout.loginRequired")} <Link to="/my-account?redirect=/checkout">{t("nav.signIn")}</Link>
            </p>
          )}
          {askDate && <DeliveryDatePicker calendar={calendar} value={deliveryDate} onChange={setDeliveryDate} />}
          {checkoutFields.length > 0 && (
            <section className="card checkout-fields">
              {checkoutFields.map((f) => {
                const props = {
                  label: f.label,
                  required: f.required,
                  value: fields[f.key] || "",
                  onChange: (v: string) => setFields((o) => ({ ...o, [f.key]: v })),
                  placeholder: f.placeholder || undefined,
                  maxLength: f.maxLength || undefined,
                  className: `checkout-field checkout-field-${f.key}`,
                };
                return f.type === "textarea" ? <TextArea key={f.key} {...props} rows={4} /> : <TextField key={f.key} {...props} />;
              })}
            </section>
          )}
          <section className="card">
            <TextArea label={t("checkout.orderNotes")} value={customerNote} onChange={setCustomerNote} rows={3} placeholder={t("checkout.orderNotesPlaceholder")} />
          </section>
        </div>
        <aside className="card checkout-review" aria-busy={pricing}>
          <h2>{t("checkout.yourOrder")}</h2>
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("cart.product")}</th>
                <th scope="col" className="num">
                  {t("cart.subtotal")}
                </th>
              </tr>
            </thead>
            <tbody>
              {(cart?.items || []).map((l) => (
                <tr key={l.key}>
                  <td>
                    {l.name} <strong>× {l.quantity}</strong>
                    {(l.attributes || []).length > 0 && <div className="small muted">{l.attributes.map((a) => `${a.name}: ${a.option}`).join(", ")}</div>}
                  </td>
                  <td className="num">
                    {l.noPrice ? <span className="muted small">{t("priceOnRequest.price")}</span> : money(Number(l.subtotal || 0) + (cartIncl ? Number(l.subtotalTax || 0) : 0))}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <FreeShippingProgress cart={cart} />
          <CartTotals cart={cart} showShipping={false} />
          {cart?.needsShipping && (
            <section>
              <h3>{t("cart.shippingMethod")}</h3>
              <ShippingRates cart={cart} onChange={setShippingMethod} name="checkout-shipping" />
            </section>
          )}
          {cart?.needsShipping && Number(cart?.shippingTotal) > 0 && (
            <p className="small muted">
              {t("cart.shipping")}: {money(Number(cart.shippingTotal) + (cartIncl ? Number(cart.shippingTax || 0) : 0))}
            </p>
          )}
          {priceOnRequest ? (
            <p className="notice notice-warning small" role="note">
              {t("priceOnRequest.checkoutNotice")}
            </p>
          ) : (
            phoneConfirmation && <p className="notice notice-info small">{t("phoneConfirm.checkoutNotice")}</p>
          )}
          {!(phoneConfirmation && gateways.length === 0) && (
          <section>
            <h3>{t("checkout.paymentMethod")}</h3>
            {gateways.length === 0 ? (
              <p className="muted small">{t("checkout.noPayment")}</p>
            ) : (
              <fieldset className="radio-list">
                <legend className="sr-only">{t("checkout.paymentMethod")}</legend>
                {gateways.map((g) => (
                  <div key={g.id} className="payment-method">
                    <label className="radio-row">
                      <input type="radio" name="payment" value={g.id} checked={paymentMethod === g.id} onChange={() => setPaymentMethod(g.id)} />
                      <span>{g.title}</span>
                      {g.type === "online" && <span className="badge badge-online small">{t("checkout.onlinePayment")}</span>}
                    </label>
                    {paymentMethod === g.id && g.description && <p className="payment-desc small">{g.description}</p>}
                  </div>
                ))}
              </fieldset>
            )}
          </section>
          )}
          {/* translate="no": a browser taking "Commander" for English turns it into "Commandant" */}
          <button type="submit" className="btn btn-primary btn-lg btn-block" translate="no" disabled={busy || pricing || guestBlocked}>
            <FiCheckCircle aria-hidden="true" /> {busy ? t("checkout.placing") : t("checkout.placeOrder")}
          </button>
        </aside>
      </form>
    </div>
  );
};

export default Checkout;
