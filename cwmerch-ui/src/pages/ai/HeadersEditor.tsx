import { useEffect, useState } from "react";
import { FiCheck, FiEdit2, FiPlus, FiTrash2, FiX } from "react-icons/fi";
import { useI18n } from "../../i18n/I18nContext";
import { ErrorBox, Modal, TextField } from "../../components/ui";

export interface HeaderDraft {
  name: string;
  value?: string;
  hasValue?: boolean;
}

// The extra HTTP headers of an AI subscription (global/ai-instruct-3), with the
// user experience of CWCloud's external adapters (HttpHeadersTable +
// HttpHeaderModal): a collapsible section holding a datatable (title bar with
// an add icon, #, name, value, edit/delete), each row added or edited in a
// small modal validated with the API's rules. Values are write-only: a stored
// one shows masked and editing it with a blank value keeps it.

// MAX_HEADERS mirrors the API's cap on a subscription's extra headers.
export const MAX_HEADERS = 20;

// RESERVED_HEADERS are set by the API itself and can't be overridden.
const RESERVED_HEADERS = ["authorization", "x-api-key", "x-goog-api-key", "anthropic-version", "content-type", "accept", "x-auth-token"];

// An RFC 7230 token.
const HEADER_NAME = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;

const MASK = "••••••";

// validateHeader returns the i18n key of what's wrong with a row (the API's
// rules), "" when it can be kept. index is the edited row (-1 when adding).
export const validateHeader = ({ name, value }: HeaderDraft, headers: HeaderDraft[], index: number, stored?: HeaderDraft | null) => {
  const n = (name || "").trim();
  if (!n || !HEADER_NAME.test(n)) return "ai.headersTable.invalidName";
  if (RESERVED_HEADERS.includes(n.toLowerCase())) return "ai.headersTable.reserved";
  if (headers.some((h, i) => i !== index && h.name.trim().toLowerCase() === n.toLowerCase())) return "ai.headersTable.duplicate";
  if (/[\r\n]/.test(value || "")) return "ai.headersTable.lineBreak";
  if (index < 0 && headers.length >= MAX_HEADERS) return "ai.headersTable.tooMany";
  // A stored value is kept by name: renamed, it must be typed again.
  if (stored && !value && n.toLowerCase() !== stored.name.trim().toLowerCase()) return "ai.headersTable.renameNeedsValue";
  return "";
};

// HeaderModal adds or edits one header.
interface HeaderModalProps {
  show: boolean;
  row: HeaderDraft | null;
  onApply: (header: HeaderDraft) => void;
  onCancel: () => void;
  validate: (header: HeaderDraft) => string;
}

const HeaderModal = ({ show, row, onApply, onCancel, validate }: HeaderModalProps) => {
  const { t } = useI18n();
  const [name, setName] = useState("");
  const [value, setValue] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    if (!show) return;
    setName(row?.name || "");
    setValue("");
    setError("");
  }, [show]); // eslint-disable-line react-hooks/exhaustive-deps
  const keeps = !!row && (row.hasValue || !!row.value);
  const apply = () => {
    const problem = validate({ name, value });
    if (problem) return setError(t(problem, { n: MAX_HEADERS }));
    onApply({ name: name.trim(), value });
  };
  return (
    <Modal
      show={show}
      title={row ? t("ai.headersTable.edit") : t("ai.addHeader")}
      onClose={onCancel}
      footer={
        <>
          <button type="button" className="btn btn-secondary" onClick={onCancel}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={apply}>
            <FiCheck aria-hidden="true" /> {t("common.ok")}
          </button>
        </>
      }
    >
      {/* Not a <form>: this modal sits inside the subscription form. Enter applies it. */}
      <div
        className="stack"
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            apply();
          }
        }}
      >
        <TextField label={t("ai.headerName")} value={name} onChange={setName} placeholder="X-Api-Key" autoComplete="off" spellCheck={false} />
        <TextField
          label={t("ai.headerValue")}
          type="password"
          autoComplete="new-password"
          value={value}
          onChange={setValue}
          placeholder={keeps ? t("ai.headerValueKeep") : ""}
        />
        <ErrorBox error={error} />
      </div>
    </Modal>
  );
};

// HeadersEditor is the collapsible "Headers" section of the subscription form.
// onModal tells the parent a header modal is open (so Escape closes it, not the form).
const HeadersEditor = ({ headers, onChange, onModal }: { headers: HeaderDraft[]; onChange: (headers: HeaderDraft[]) => void; onModal: (open: boolean) => void }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(headers.length > 0);
  const [editing, setEditing] = useState<null | number>(null); // null: closed, -1: adding, i: editing row i
  useEffect(() => onModal?.(editing !== null), [editing]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => () => onModal?.(false), []); // eslint-disable-line react-hooks/exhaustive-deps

  const row = editing !== null && editing >= 0 ? headers[editing] : null;
  const storedRow = row && row.hasValue && !row.value ? row : null;
  const add = () => {
    setOpen(true);
    setEditing(-1);
  };
  const apply = ({ name, value }: HeaderDraft) => {
    if (editing === null || editing < 0) onChange([...headers, { name, value, hasValue: false }]);
    else
      onChange(
        headers.map((h, i) =>
          i === editing ? (value ? { name, value, hasValue: false } : { ...h, name }) : h,
        ),
      );
    setEditing(null);
  };

  return (
    <details className="fieldset headers-editor" open={open} onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary>
        {t("ai.headers")} {headers.length > 0 && <span className="badge">{headers.length}</span>}
      </summary>
      <p className="muted small">{t("ai.headersHint")}</p>
      <div className="data-table">
        <div className="data-table-bar">
          <span>{t("ai.headers")}</span>
          <button
            type="button"
            className="icon-btn"
            onClick={add}
            disabled={headers.length >= MAX_HEADERS}
            aria-label={t("ai.addHeader")}
            title={headers.length >= MAX_HEADERS ? t("ai.headersTable.tooMany", { n: MAX_HEADERS }) : t("ai.addHeader")}
          >
            <FiPlus />
          </button>
        </div>
        <div className="table-wrap">
          <table className="table">
            <thead>
              <tr>
                <th>#</th>
                <th>{t("ai.headerName")}</th>
                <th>{t("ai.headerValue")}</th>
                {headers.length > 0 && <th className="num">{t("common.actions")}</th>}
              </tr>
            </thead>
            <tbody>
              {headers.length === 0 ? (
                <tr>
                  <td colSpan={3} className="muted data-table-empty">
                    {t("ai.headersTable.empty")}
                  </td>
                </tr>
              ) : (
                headers.map((h, i) => (
                  <tr key={`${h.name}-${i}`}>
                    <td>{i + 1}</td>
                    <td dir="ltr">
                      <code>{h.name}</code>
                    </td>
                    <td>{h.value || h.hasValue ? <span className="mono">{MASK}</span> : <span className="muted">—</span>}</td>
                    <td className="num">
                      <span className="row-actions">
                        <button type="button" className="icon-btn" onClick={() => setEditing(i)} aria-label={t("common.edit")} title={t("common.edit")}>
                          <FiEdit2 />
                        </button>
                        <button type="button" className="icon-btn danger" onClick={() => onChange(headers.filter((_, j) => j !== i))} aria-label={t("ai.removeHeader")} title={t("ai.removeHeader")}>
                          <FiTrash2 />
                        </button>
                      </span>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
      <HeaderModal
        show={editing !== null}
        row={row}
        onApply={apply}
        onCancel={() => setEditing(null)}
        validate={(candidate) => validateHeader(candidate, headers, editing ?? -1, storedRow)}
      />
    </details>
  );
};

export default HeadersEditor;
