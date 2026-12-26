import { type FormEvent, useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { toast } from "react-toastify";
import { FiArrowLeft, FiEdit2, FiFileText, FiPlus, FiRotateCcw, FiSave, FiSend, FiTrash2, FiX } from "react-icons/fi";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { ORDER_STATUSES } from "../../lib/util";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { useDocT } from "../../lib/documents";
import DatePicker from "../../components/DatePicker";
import AddressForm, { AddressView } from "../../components/AddressForm";
import { OrderTotals } from "../../components/OrderDetails";
import { PageHead } from "../../components/admin";
import { useAllCountries } from "./useAllCountries";
import { InvoiceActions, NumberModal, useInvoiceActions } from "./Invoices";
import { ConfirmModal, ErrorBox, Modal, Spinner, StatusBadge, TextArea, TextField, Toggle } from "../../components/ui";
import GeoTag from "../../components/GeoTag";
import { PauseStatusEmailsToggle } from "./PauseStatusEmails";
import { Select } from "../../components/Select";
import type { Invoice, LineItem, Order, OrderNote, OrderUpdate, Refund } from "../../api/types";

const EMAIL_TYPES = ["customer_invoice", "new_order", "customer_processing_order", "customer_completed_order"];

const Notes = ({ orderId }: { orderId: number }) => {
  const { t, errMsg, formatDateTime } = useI18n();
  const { data: notes, reload } = useAsync(async () => asArray((await api.get<OrderNote[]>(`/v1/admin/orders/${orderId}/notes`)).data), [orderId], []);
  const [note, setNote] = useState("");
  const [customerNote, setCustomerNote] = useState(false);
  const add = async (e: FormEvent) => {
    e.preventDefault();
    try {
      await api.post(`/v1/admin/orders/${orderId}/notes`, { note, customerNote });
      setNote("");
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const remove = async (id: number) => {
    try {
      await api.delete(`/v1/admin/orders/${orderId}/notes/${id}`);
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  return (
    <section className="card stack">
      <h2>{t("admin.orders.notes")}</h2>
      <ul className="order-notes">
        {notes.map((n) => (
          <li key={n.id} className={n.customerNote ? "is-customer" : !n.author ? "is-system" : ""}>
            <div className="note-body pre-line">{n.note}</div>
            <div className="note-meta small muted">
              {formatDateTime(n.createdAt)} {n.author && `· ${n.author}`} {n.customerNote && `· ${t("admin.orders.toCustomer")}`}
              <button type="button" className="icon-btn danger" onClick={() => remove(n.id)} aria-label={t("common.delete")}>
                <FiTrash2 />
              </button>
            </div>
          </li>
        ))}
        {notes.length === 0 && <li className="muted small">{t("admin.orders.noNotes")}</li>}
      </ul>
      <form className="stack" onSubmit={add}>
        <TextArea label={t("admin.orders.addNote")} value={note} onChange={setNote} rows={3} required />
        <Toggle checked={customerNote} onChange={setCustomerNote} label={t("admin.orders.noteToCustomer")} />
        <div>
          <button type="submit" className="btn btn-secondary btn-sm" disabled={!note.trim()}>
            <FiPlus aria-hidden="true" /> {t("common.add")}
          </button>
        </div>
      </form>
    </section>
  );
};

// InvoiceBox: GET /v1/admin/orders/{id}/invoice (404 → "Generate invoice").
const InvoiceBox = ({ orderId }: { orderId: number }) => {
  const { errMsg, formatDate } = useI18n();
  const t = useDocT();
  const actions = useInvoiceActions();
  const [busy, setBusy] = useState(false);
  const [number, setNumber] = useState(""); // typed by hand (empty: the next one)
  const [editing, setEditing] = useState<null | Invoice>(null);
  const { data: invoice, loading, error, setData } = useAsync(async () => {
    try {
      return (await api.get<Invoice>(`/v1/admin/orders/${orderId}/invoice`)).data;
    } catch (err) {
      if (err?.response?.status === 404) return null;
      throw err;
    }
  }, [orderId]);
  const generate = async () => {
    setBusy(true);
    try {
      const { data } = await api.post<Invoice>(`/v1/admin/orders/${orderId}/invoice`, number.trim() ? { number: number.trim() } : {});
      setData(data);
      toast.success(t("invoice.generated"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="card stack">
      <h2>{t("invoice.title")}</h2>
      {loading ? (
        <Spinner />
      ) : error ? (
        <ErrorBox error={error} />
      ) : invoice ? (
        <>
          <p>
            <strong>{invoice.number}</strong> <span className="muted small">· {formatDate(invoice.issuedAt)}</span>
          </p>
          <InvoiceActions invoice={invoice} actions={actions} labels onEditNumber={setEditing} />
          {editing && (
            <NumberModal
              invoice={editing}
              onClose={() => setEditing(null)}
              onDone={(inv) => {
                setEditing(null);
                setData(inv);
              }}
            />
          )}
        </>
      ) : (
        <>
          <p className="muted small">{t("invoice.noInvoice")}</p>
          <div className="row wrap">
            <input
              className="input input-sm w-md"
              value={number}
              onChange={(e) => setNumber(e.target.value)}
              maxLength={64}
              placeholder={t("invoice.manualNumber")}
              aria-label={t("invoice.manualNumber")}
              title={t("invoice.manualNumberHint")}
            />
            <button type="button" className="btn btn-secondary btn-sm" onClick={generate} disabled={busy}>
              <FiFileText aria-hidden="true" /> {t("invoice.generate")}
            </button>
          </div>
        </>
      )}
    </section>
  );
};

interface RefundModalProps {
  order: Order;
  show: boolean;
  onClose: () => void;
  onDone: () => void;
}

const RefundModal = ({ order, show, onClose, onDone }: RefundModalProps) => {
  const { t, errMsg } = useI18n();
  const { money } = useShop();
  const [lines, setLines] = useState<Record<number, number>>({});
  const [amount, setAmount] = useState("");
  const [reason, setReason] = useState("");
  const [restock, setRestock] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);

  useEffect(() => {
    if (show) {
      setLines({});
      setAmount("");
      setReason("");
      setError(null);
    }
  }, [show]);

  const unit = (l: LineItem) => (Number(l.total || 0) + Number(l.totalTax || 0)) / (Number(l.quantity) || 1);
  const setLineQty = (l: LineItem, q: string) => {
    const next = { ...lines, [l.id]: Math.max(0, Math.min(Number(l.quantity), Number(q) || 0)) };
    setLines(next);
    const sum = (order.lineItems || []).reduce((s, x) => s + (next[x.id] || 0) * unit(x), 0);
    setAmount(sum ? sum.toFixed(2) : "");
  };
  const max = Number(order.total || 0) - Number(order.totalRefunded || 0);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      await api.post<{ order: Order; refund: Refund }>(`/v1/admin/orders/${order.id}/refunds`, {
        amount: Number(amount),
        reason,
        restock,
        lineItems: (order.lineItems || [])
          .filter((l) => lines[l.id] > 0)
          .map((l) => ({ id: l.id, quantity: lines[l.id], refundTotal: Number((lines[l.id] * unit(l)).toFixed(2)) })),
      });
      toast.success(t("admin.orders.refunded"));
      onDone();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal show={show} title={t("admin.orders.refund")} onClose={onClose} wide>
      <form className="stack" onSubmit={submit}>
        <table className="table">
          <thead>
            <tr>
              <th scope="col">{t("cart.product")}</th>
              <th scope="col" className="num">
                {t("cart.price")}
              </th>
              <th scope="col">{t("admin.orders.refundQty")}</th>
            </tr>
          </thead>
          <tbody>
            {(order.lineItems || []).map((l) => (
              <tr key={l.id}>
                <td>
                  {l.name} × {l.quantity}
                </td>
                <td className="num">{money(unit(l))}</td>
                <td>
                  <input
                    className="input qty-input"
                    type="number"
                    min="0"
                    max={l.quantity}
                    value={lines[l.id] || 0}
                    onChange={(e) => setLineQty(l, e.target.value)}
                    aria-label={t("product.quantityFor", { name: l.name })}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
        <Toggle checked={restock} onChange={setRestock} label={t("admin.orders.restock")} />
        <div className="form-grid">
          <TextField label={t("admin.orders.refundAmount")} hint={t("admin.orders.refundMax", { max: money(max) })} type="number" step="0.01" min="0.01" max={max} value={amount} onChange={setAmount} required />
          <TextField label={t("admin.orders.refundReason")} value={reason} onChange={setReason} />
        </div>
        <ErrorBox error={error} />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" className="btn btn-danger" disabled={busy || !Number(amount)}>
            <FiRotateCcw aria-hidden="true" /> {t("admin.orders.refundButton", { amount: money(Number(amount) || 0) })}
          </button>
        </div>
      </form>
    </Modal>
  );
};

const OrderDetail = () => {
  const { id } = useParams();
  const { t, errMsg, formatDateTime } = useI18n();
  const { money } = useShop();
  const countries = useAllCountries();
  const { data: order, loading, error, reload, setData } = useAsync(async () => (await api.get<Order>(`/v1/admin/orders/${id}`)).data, [id]);
  const [status, setStatus] = useState("");
  const [editing, setEditing] = useState<null | string>(null);
  const [draft, setDraft] = useState<Record<string, any> | null>(null);
  const [refundOpen, setRefundOpen] = useState(false);
  const [emailType, setEmailType] = useState(EMAIL_TYPES[0]);
  const [deleting, setDeleting] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (order) setStatus(order.status);
  }, [order]);

  if (loading) return <Spinner />;
  if (error || !order) return <ErrorBox error={error} />;

  const save = async (body: Partial<OrderUpdate>) => {
    setBusy(true);
    try {
      const { data } = await api.put<Order>(`/v1/admin/orders/${id}`, body);
      if (data?.id) setData(data);
      else reload();
      toast.success(t("admin.saved"));
      return true;
    } catch (err) {
      toast.error(errMsg(err));
      return false;
    } finally {
      setBusy(false);
    }
  };

  const sendEmail = async () => {
    try {
      await api.post<{ sent: boolean }>(`/v1/admin/orders/${id}/emails`, { type: emailType });
      toast.success(t("admin.orders.emailSent"));
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  const remove = async () => {
    setDeleting(false);
    try {
      await api.delete(`/v1/admin/orders/${id}`);
      toast.success(t("admin.deleted"));
      window.history.back();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };

  return (
    <div className="stack-lg">
      <PageHead title={t("admin.orders.title", { number: order.number || order.id })} subtitle={`${order.importRef ? `${t("order.importRef", { number: order.importRef })} · ` : ""}${t("admin.orders.paidVia", { method: order.paymentMethodTitle || order.paymentMethod || "—" })} · ${formatDateTime(order.createdAt)}`}>
        <Link to="/admin/orders" className="btn btn-secondary btn-sm">
          <FiArrowLeft aria-hidden="true" /> {t("common.back")}
        </Link>
      </PageHead>
      <div className="admin-columns">
        <div className="stack-lg">
          <section className="card">
            <div className="form-grid">
              <div className="field">
                <label className="field-label" htmlFor="order-status">
                  {t("order.status")}
                </label>
                <div className="row">
                  <Select id="order-status" className="input" value={status} onChange={(v) => setStatus(v)}>
                    {ORDER_STATUSES.map((s) => (
                      <option key={s} value={s}>
                        {t(`status.${s}`)}
                      </option>
                    ))}
                  </Select>
                  <button type="button" className="btn btn-primary" disabled={busy || status === order.status} onClick={() => save({ status })}>
                    <FiSave aria-hidden="true" /> {t("common.update")}
                  </button>
                </div>
                <PauseStatusEmailsToggle />
              </div>
              <div className="field">
                <span className="field-label">{t("admin.orders.customer")}</span>
                {order.customerId ? <Link to={`/admin/customers/${order.customerId}`}>{t("admin.orders.viewCustomer", { id: order.customerId })}</Link> : <span className="muted">{t("admin.orders.guest")}</span>}
                {order.customerIpAddress && (
                  <span className="small muted">
                    IP <GeoTag ip={order.customerIpAddress} geo={order.customerIpGeo} />
                  </span>
                )}
              </div>
            </div>
            <div className="mt">
              <DatePicker label={t("order.deliveryDate")} hint={t("admin.orders.deliveryHint")} value={order.deliveryDate || ""} onChange={(deliveryDate) => save({ deliveryDate })} presets={false} />
            </div>
            <div className="two-col mt">
              {(["billing", "shipping"] as const).map((kind) => (
                <section key={kind}>
                  <div className="section-head">
                    <h3>{t(`address.${kind}`)}</h3>
                    {editing !== kind && (
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={() => {
                          setEditing(kind);
                          setDraft(order[kind] || {});
                        }}
                      >
                        <FiEdit2 aria-hidden="true" /> {t("common.edit")}
                      </button>
                    )}
                  </div>
                  {editing === kind ? (
                    <form
                      className="stack"
                      onSubmit={async (e) => {
                        e.preventDefault();
                        if (await save({ [kind]: draft })) setEditing(null);
                      }}
                    >
                      <AddressForm value={draft} onChange={setDraft} withEmail={kind === "billing"} countries={countries} required={false} idPrefix={kind} />
                      <div className="row">
                        <button type="submit" className="btn btn-primary btn-sm" disabled={busy}>
                          <FiSave aria-hidden="true" /> {t("common.save")}
                        </button>
                        <button type="button" className="btn btn-secondary btn-sm" onClick={() => setEditing(null)}>
                          <FiX aria-hidden="true" /> {t("common.cancel")}
                        </button>
                      </div>
                    </form>
                  ) : (
                    <AddressView address={order[kind]} />
                  )}
                </section>
              ))}
            </div>
            {order.customerNote && (
              <p className="mt">
                <strong>{t("checkout.orderNotes")}:</strong> {order.customerNote}
              </p>
            )}
            <OrderFields order={order} save={save} busy={busy} />
          </section>

          <section className="card">
            <h2>{t("admin.orders.items")}</h2>
            {order.priceOnRequest && (
              <div className="notice notice-warning stack" role="note">
                <p>
                  <strong>{t("priceOnRequest.adminTitle")}</strong> — {t("priceOnRequest.adminText", { phone: order.billing?.phone || "" })}
                </p>
                <ul>
                  {[...new Map((order.lineItems || []).filter((l) => l.noPrice).map((l) => [l.productId, l])).values()].map((l) => (
                    <li key={l.productId}>
                      {l.name} — <Link to={`/admin/products/${l.productId}`}>{t("priceOnRequest.setPrice")}</Link>
                    </li>
                  ))}
                </ul>
              </div>
            )}
            <div className="table-wrap">
              <table className="table">
                <thead>
                  <tr>
                    <th scope="col">{t("cart.product")}</th>
                    <th scope="col">{t("product.sku")}</th>
                    <th scope="col" className="num">
                      {t("cart.quantity")}
                    </th>
                    <th scope="col" className="num">
                      {t("cart.total")}
                    </th>
                    <th scope="col" className="num">
                      {t("admin.orders.tax")}
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {(order.lineItems || []).map((l) => (
                    <tr key={l.id}>
                      <td>
                        <Link to={`/admin/products/${l.productId}`}>{l.name}</Link>
                        {(l.meta || []).length > 0 && <div className="small muted">{l.meta.map((m) => `${m.key}: ${m.value}`).join(", ")}</div>}
                      </td>
                      <td>{l.sku}</td>
                      <td className="num">{l.quantity}</td>
                      <td className="num">
                        {l.noPrice && !Number(l.total) ? (
                          <span className="badge badge-hold small">{t("priceOnRequest.noPriceBadge")}</span>
                        ) : (
                          <>
                            {Number(l.subtotal) !== Number(l.total) && <del className="muted small">{money(l.subtotal)} </del>}
                            {money(l.total)}
                          </>
                        )}
                      </td>
                      <td className="num">{money(l.totalTax)}</td>
                    </tr>
                  ))}
                  {(order.shippingLines || []).map((s) => (
                    <tr key={`s${s.id}`}>
                      <td colSpan={3}>{s.methodTitle}</td>
                      <td className="num">{money(s.total)}</td>
                      <td className="num">{money(s.totalTax)}</td>
                    </tr>
                  ))}
                  {(order.feeLines || []).map((f, i) => (
                    <tr key={`f${f.id || i}`}>
                      <td colSpan={3}>{f.name || t("order.fee")}</td>
                      <td className="num">{money(f.total)}</td>
                      <td className="num">{money(f.totalTax)}</td>
                    </tr>
                  ))}
                  {(order.couponLines || []).map((c) => (
                    <tr key={`c${c.id}`}>
                      <td colSpan={3}>{t("cart.coupon", { code: c.code })}</td>
                      <td className="num">-{money(c.discount)}</td>
                      <td className="num">-{money(c.discountTax)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <OrderTotals order={order} />
            <div className="row end">
              <button type="button" className="btn btn-secondary" onClick={() => setRefundOpen(true)} disabled={Number(order.total) - Number(order.totalRefunded || 0) <= 0}>
                <FiRotateCcw aria-hidden="true" /> {t("admin.orders.refund")}
              </button>
            </div>
          </section>
        </div>

        <aside className="stack-lg">
          <section className="card stack">
            <h2>{t("admin.orders.actions")}</h2>
            <div className="field">
              <label className="field-label" htmlFor="email-type">
                {t("admin.orders.resendEmail")}
              </label>
              <Select id="email-type" className="input" value={emailType} onChange={(v) => setEmailType(v)}>
                {EMAIL_TYPES.map((e) => (
                  <option key={e} value={e}>
                    {t(`admin.orders.emailType.${e}`)}
                  </option>
                ))}
              </Select>
            </div>
            <div className="row wrap order-actions-row">
              <button type="button" className="btn btn-secondary btn-sm" onClick={sendEmail}>
                <FiSend aria-hidden="true" /> {t("admin.orders.send")}
              </button>
              <button type="button" className="link-btn danger" onClick={() => setDeleting(true)}>
                <FiTrash2 aria-hidden="true" /> {t("admin.orders.delete")}
              </button>
              <StatusBadge status={order.status} label={t(`status.${order.status}`)} />
            </div>
          </section>
          <InvoiceBox orderId={order.id} />
          <Notes orderId={order.id} />
        </aside>
      </div>
      <RefundModal
        order={order}
        show={refundOpen}
        onClose={() => setRefundOpen(false)}
        onDone={() => {
          setRefundOpen(false);
          reload();
        }}
      />
      <ConfirmModal show={deleting} title={t("admin.orders.delete")} body={t("admin.orders.deleteBody")} onConfirm={remove} onCancel={() => setDeleting(false)} confirmLabel={t("common.delete")} />
    </div>
  );
};

// OrderFields shows (and edits) the shop's extra checkout fields of an order
// ("Message to go with the bouquet"...), the defined ones first.
const OrderFields = ({ order, save, busy }: { order: Order; save: (body: Partial<OrderUpdate>) => Promise<boolean>; busy: boolean }) => {
  const { t } = useI18n();
  const { settings } = useShop();
  const [draft, setDraft] = useState<null | { [k: string]: string; }>(null);
  const values = Object.fromEntries((order.fields || []).map((f) => [f.key, f.value]));
  const defs = settings?.checkoutFields || [];
  const shown = [...defs, ...(order.fields || []).filter((f) => !defs.some((d) => d.key === f.key))];
  if (shown.length === 0) return null;
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    await save({ fields: draft || {} });
    setDraft(null);
  };
  if (draft) {
    return (
      <form className="order-fields mt" onSubmit={submit}>
        {defs.map((f) =>
          f.type === "textarea" ? (
            <TextArea key={f.key} label={f.label} value={draft[f.key] || ""} rows={4} maxLength={f.maxLength || undefined} onChange={(v) => setDraft((d) => d && { ...d, [f.key]: v })} />
          ) : (
            <TextField key={f.key} label={f.label} value={draft[f.key] || ""} maxLength={f.maxLength || undefined} onChange={(v) => setDraft((d) => d && { ...d, [f.key]: v })} />
          )
        )}
        <div className="row">
          <button type="submit" className="btn btn-primary btn-sm" disabled={busy}>
            <FiSave aria-hidden="true" /> {t("common.save")}
          </button>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => setDraft(null)}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
        </div>
      </form>
    );
  }
  return (
    <div className="order-fields mt">
      {shown.map((f) => (
        <div key={f.key} className={`order-field order-field-${f.key}`}>
          <strong>{f.label}:</strong>{" "}
          {values[f.key] ? <span className="order-field-value">{values[f.key]}</span> : <span className="muted">{t("checkoutFields.empty")}</span>}
        </div>
      ))}
      {defs.length > 0 && (
        <button type="button" className="btn btn-secondary btn-sm mt" onClick={() => setDraft(Object.fromEntries(defs.map((f) => [f.key, values[f.key] || ""])))}>
          <FiEdit2 aria-hidden="true" /> {t("checkoutFields.edit")}
        </button>
      )}
    </div>
  );
};

export default OrderDetail;
