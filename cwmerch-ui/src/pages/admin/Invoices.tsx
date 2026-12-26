import { type FormEvent, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { toast } from "react-toastify";
import { FiDownload, FiEdit2, FiFileText, FiMail, FiSave, FiSettings, FiX } from "react-icons/fi";
import { api, downloadFile, EMPTY_PAGE, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { formatMoney } from "../../lib/money";
import { useShop } from "../../context/ShopContext";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { Empty, ErrorBox, Field, Modal, Pagination, Spinner, Toggle } from "../../components/ui";
import { useDocT } from "../../lib/documents";
import type { Invoice } from "../../api/types";

// useInvoiceActions: download PDF / Markdown and email an invoice.
export const useInvoiceActions = () => {
  const { errMsg } = useI18n();
  const t = useDocT();
  const [busy, setBusy] = useState("");
  const run = async (key: string, fn: (() => Promise<string>) | (() => Promise<void>)) => {
    setBusy(key);
    try {
      await fn();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy("");
    }
  };
  return {
    busy,
    pdf: (inv: Invoice) => run(`pdf-${inv.id}`, () => downloadFile(`/v1/admin/invoices/${inv.id}/pdf`, { fallbackName: `facture-${inv.number || inv.id}.pdf` })),
    markdown: (inv: Invoice) => run(`md-${inv.id}`, () => downloadFile(`/v1/admin/invoices/${inv.id}/markdown`, { fallbackName: `facture-${inv.number || inv.id}.md` })),
    send: (inv: Invoice) =>
      run(`send-${inv.id}`, async () => {
        await api.post<{ sent: boolean }>(`/v1/admin/invoices/${inv.id}/send`, {});
        toast.success(t("invoice.sent"));
      }),
  };
};

interface InvoiceActionsProps {
  invoice: Invoice;
  actions: ReturnType<typeof useInvoiceActions>;
  labels?: boolean;
  onEditNumber: (invoice: Invoice) => void;
}

export const InvoiceActions = ({ invoice, actions, labels = false, onEditNumber }: InvoiceActionsProps) => {
  const t = useDocT();
  const { busy, pdf, markdown, send } = actions;
  const cls = labels ? "btn btn-secondary btn-sm" : "icon-btn";
  return (
    <div className="row-actions">
      <button type="button" className={cls} onClick={() => pdf(invoice)} disabled={!!busy} aria-label={t("invoice.downloadPdf")} title={t("invoice.downloadPdf")}>
        <FiDownload aria-hidden="true" /> {labels && t("invoice.downloadPdf")}
      </button>
      <button type="button" className={cls} onClick={() => markdown(invoice)} disabled={!!busy} aria-label={t("invoice.downloadMarkdown")} title={t("invoice.downloadMarkdown")}>
        <FiFileText aria-hidden="true" /> {labels && t("invoice.downloadMarkdown")}
      </button>
      <button type="button" className={cls} onClick={() => send(invoice)} disabled={!!busy} aria-label={t("invoice.send")} title={t("invoice.send")}>
        <FiMail aria-hidden="true" /> {labels && t("invoice.send")}
      </button>
      {onEditNumber && (
        <button type="button" className={cls} onClick={() => onEditNumber(invoice)} disabled={!!busy} aria-label={t("invoice.editNumber")} title={t("invoice.editNumber")}>
          <FiEdit2 aria-hidden="true" /> {labels && t("invoice.editNumber")}
        </button>
      )}
    </div>
  );
};

// NumberModal changes a document's number (PUT /v1/admin/invoices/{id}/number):
// refused when another document has it; the customer can be emailed the
// document "cancelling and replacing" the previous one.
interface NumberModalProps {
  invoice: Invoice | null;
  onClose: () => void;
  onDone: (inv: Invoice) => void;
}

export const NumberModal = ({ invoice, onClose, onDone }: NumberModalProps) => {
  const { errMsg } = useI18n();
  const t = useDocT();
  const [number, setNumber] = useState<string>(invoice?.number || "");
  const [notify, setNotify] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  if (!invoice) return null;
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      const { data } = await api.put<{ invoice: Invoice; previousNumber: string; sent: boolean }>(`/v1/admin/invoices/${invoice.id}/number`, { number, notify });
      toast.success(data.sent ? t("invoice.numberChangedSent", { number: data.invoice.number }) : t("invoice.numberChanged", { number: data.invoice.number }));
      onDone(data.invoice);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal
      show
      title={t("invoice.editNumber")}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" form="invoice-number-form" className="btn btn-primary" disabled={busy || !number.trim() || number.trim() === invoice.number}>
            <FiSave aria-hidden="true" /> {t("common.save")}
          </button>
        </>
      }
    >
      <form id="invoice-number-form" className="stack" onSubmit={save}>
        <Field label={t("invoice.number")} required>
          {(id) => <input id={id} className="input" value={number} onChange={(e) => setNumber(e.target.value)} maxLength={64} autoFocus required />}
        </Field>
        <p className="small muted">{t("invoice.numberHint", { number: invoice.number })}</p>
        <Toggle checked={notify} onChange={setNotify} label={t("invoice.notifyChange")} hint={t("invoice.notifyChangeHint", { number: invoice.number })} />
        {error && <p className="text-danger small">{error}</p>}
      </form>
    </Modal>
  );
};

// Invoices: GET /v1/admin/invoices (paged, searchable).
const Invoices = () => {
  const { formatDate } = useI18n();
  const t = useDocT();
  const [editing, setEditing] = useState<null | Invoice>(null);
  const { settings } = useShop();
  const [params, setParams] = useSearchParams();
  const search = params.get("search") || "";
  const page = Number(params.get("page")) || 1;
  const actions = useInvoiceActions();
  const { data, loading, error, reload } = useAsync(
    async () => normalizePaged((await api.get<Paged<Invoice>>("/v1/admin/invoices", { params: { search: search || undefined, page, perPage: 20 } })).data, page),
    [search, page],
    EMPTY_PAGE
  );
  const update = (changes: { search: string } | { page: string }) => {
    const next = new URLSearchParams(params);
    Object.entries(changes).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    if (!("page" in changes)) next.delete("page");
    setParams(next);
  };
  // Invoices carry their own currency: format with the shop's separators but that code.
  const money = (amount: number, currency: string) =>
    formatMoney(amount, currency && currency !== settings.currency ? { ...settings, currencySymbol: currency, currencyPosition: "right_space" } : settings);

  return (
    <div className="stack">
      <PageHead title={t("admin.nav.invoices")} subtitle={data.total ? t("invoice.count", { count: data.total }) : undefined} />
      <div className="toolbar">
        <span className="spacer" />
        <div className="row wrap">
          <SearchBox value={search} onSearch={(s) => update({ search: s })} placeholder={t("invoice.search")} />
          <Link to="/admin/settings/invoicing" className="btn btn-secondary btn-sm btn-field-sm">
            <FiSettings aria-hidden="true" /> {t("invoice.settings")}
          </Link>
        </div>
      </div>
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : data.items.length === 0 ? (
        <Empty title={t("invoice.none")} body={t("invoice.noneHint")} />
      ) : (
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th scope="col">{t("invoice.number")}</th>
                <th scope="col">{t("invoice.date")}</th>
                <th scope="col">{t("invoice.order")}</th>
                <th scope="col">{t("invoice.customer")}</th>
                <th scope="col" className="num">
                  {t("invoice.totalHT")}
                </th>
                <th scope="col" className="num">
                  {t("invoice.totalTax")}
                </th>
                <th scope="col" className="num">
                  {t("invoice.stamp")}
                </th>
                <th scope="col" className="num">
                  {t("invoice.totalTTC")}
                </th>
                <th scope="col">{t("invoice.currency")}</th>
                <th scope="col">
                  <span className="sr-only">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((inv) => (
                <tr key={inv.id}>
                  <td className="nowrap">
                    <strong>{inv.number}</strong>
                  </td>
                  <td className="nowrap">{formatDate(inv.issuedAt)}</td>
                  <td>{inv.orderId ? <Link to={`/admin/orders/${inv.orderId}`}>#{inv.orderId}</Link> : "—"}</td>
                  <td>
                    {inv.customer?.name || "—"}
                    {inv.customer?.email && <div className="small muted">{inv.customer.email}</div>}
                  </td>
                  <td className="num">{money(inv.totalHT, inv.currency)}</td>
                  <td className="num">{money(inv.totalTax, inv.currency)}</td>
                  <td className="num">{Number(inv.stamp) ? money(inv.stamp, inv.currency) : "—"}</td>
                  <td className="num">
                    <strong>{money(inv.totalTTC, inv.currency)}</strong>
                  </td>
                  <td>{inv.currency}</td>
                  <td>
                    <InvoiceActions invoice={inv} actions={actions} onEditNumber={setEditing} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={(p) => update({ page: String(p) })} />
      {editing && (
        <NumberModal
          invoice={editing}
          onClose={() => setEditing(null)}
          onDone={() => {
            setEditing(null);
            reload();
          }}
        />
      )}
    </div>
  );
};

export default Invoices;
