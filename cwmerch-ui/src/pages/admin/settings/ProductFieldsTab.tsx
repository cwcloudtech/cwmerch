import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiPlus, FiRefreshCw, FiSave, FiTrash2 } from "react-icons/fi";
import { api } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useI18n } from "../../../i18n/I18nContext";
import { ConfirmModal, ErrorBox, SelectField, Spinner, TextField, Toggle } from "../../../components/ui";
import type { ProductField, ProductFieldsSync } from "../../../api/types";

// a field not saved yet has no id
type NewField = Omit<ProductField, "id" | "position"> & Partial<Pick<ProductField, "id" | "position">>;
type FieldRow = NewField & { _id: string; choicesText: string };

const TYPES = ["text", "textarea", "html", "number", "choice"];

let seq = 0;
const withKeys = (fields: NewField[]): FieldRow[] => (fields || []).map((f) => ({ ...f, _id: `f${++seq}`, choicesText: (f.choices || []).join(", ") }));
const withoutKeys = (fields: FieldRow[]) =>
  fields.map(({ _id, choicesText, ...f }) => ({
    ...f,
    choices: f.type === "choice" ? choicesText.split(",").map((c) => c.trim()).filter(Boolean) : [],
  }));

// Settings > Product fields: the extra fields of the product pages
// ("Utilisation", "Ingrédients"…). Values are entered on each product.
const ProductFieldsTab = () => {
  const { t, errMsg } = useI18n();
  const { data, loading, error } = useAsync(async () => (await api.get<{ fields: ProductField[] }>("/v1/admin/product-fields/")).data, [], null);
  const [fields, setFields] = useState<FieldRow[]>([]);
  const [busy, setBusy] = useState(false);
  const [confirmSync, setConfirmSync] = useState(false);
  const [report, setReport] = useState<null | ProductFieldsSync>(null);

  useEffect(() => {
    if (data) setFields(withKeys(data.fields));
  }, [data]);

  if (loading) return <Spinner />;

  const set = (i: number, k: string) => (v: any) => setFields((fs) => fs.map((f, j) => (j === i ? { ...f, [k]: v } : f)));
  const move = (i: number, d: number) =>
    setFields((fs) => {
      const out = [...fs];
      [out[i], out[i + d]] = [out[i + d], out[i]];
      return out;
    });
  const add = (key = "") =>
    setFields((fs) => [...fs, ...withKeys([{ key, label: "", type: "text", placement: "details", visible: true, source: "manual", choices: [] }])]);

  const save = async () => {
    setBusy(true);
    try {
      const res = await api.put<{ fields: ProductField[] }>("/v1/admin/product-fields/", { fields: withoutKeys(fields) });
      setFields(withKeys(res.data.fields));
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const sync = async () => {
    setConfirmSync(false);
    setBusy(true);
    try {
      const res = await api.post<ProductFieldsSync>("/v1/admin/product-fields/sync-divi");
      setReport(res.data);
      setFields(withKeys(res.data.fields));
      toast.success(t("productFields.synced", { count: res.data.fields.length }));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const otherKeys = Object.entries(report?.otherKeys || {}).filter(([k]) => !fields.some((f) => f.key === k));

  return (
    <div className="stack product-fields-admin">
      <p className="muted">{t("productFields.intro")}</p>
      <ErrorBox error={error} />
      <div className="row wrap product-field-actions">
        <button type="button" className="btn btn-secondary" onClick={() => add()} disabled={busy}>
          <FiPlus aria-hidden="true" /> {t("productFields.add")}
        </button>
        <button type="button" className="btn btn-secondary" onClick={() => setConfirmSync(true)} disabled={busy}>
          <FiRefreshCw aria-hidden="true" /> {t("productFields.syncDivi")}
        </button>
      </div>

      {report && (
        <div className="card stack">
          <p>
            {report.diviLayout ? t("productFields.reportLayout", { layout: report.diviLayout }) : t("productFields.reportNoLayout")}{" "}
            {t("productFields.reportAcf", { count: report.acfFields })}
          </p>
          <ul className="plain-list">
            {report.fields.map((f) => (
              <li key={f.key}>
                <strong>{f.label}</strong> <code>{f.key}</code> — {t("productFields.reportValues", { count: report.values?.[f.key] || 0 })}
                {!f.visible && <span className="muted"> ({t("productFields.hidden")})</span>}
              </li>
            ))}
          </ul>
          {otherKeys.length > 0 && (
            <div>
              <p className="muted">{t("productFields.otherKeys")}</p>
              <ul className="plain-list">
                {otherKeys.map(([k, n]) => (
                  <li key={k}>
                    <code>{k}</code> — {t("productFields.reportValues", { count: n })}{" "}
                    <button type="button" className="link-btn" onClick={() => add(k)}>
                      {t("productFields.addThis")}
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      )}

      {fields.length === 0 && <p className="muted">{t("productFields.empty")}</p>}
      <ul className="plain-list stack">
        {fields.map((f, i) => (
          <li key={f._id} className="card product-field-row">
            <div className="form-grid">
              <TextField label={t("productFields.label")} value={f.label} onChange={set(i, "label")} maxLength={120} />
              <TextField label={t("productFields.key")} hint={t("productFields.keyHint")} value={f.key} onChange={set(i, "key")} maxLength={64} required />
              <SelectField label={t("productFields.type")} value={f.type} onChange={set(i, "type")} options={TYPES.map((x) => ({ value: x, label: t(`productFields.types.${x}`) }))} />
              <SelectField
                label={t("productFields.placement")}
                value={f.placement}
                onChange={set(i, "placement")}
                options={["details", "accordion", "additional", "summary"].map((x) => ({ value: x, label: t(`productFields.placements.${x}`) }))}
              />
              <SelectField
                label={t("productFields.unitField")}
                hint={t("productFields.unitFieldHint")}
                value={f.unitField || ""}
                onChange={set(i, "unitField")}
                options={[
                  { value: "", label: t("productFields.unitNone") },
                  ...fields.filter((o) => o.key && o.key !== f.key && !o.unitField).map((o) => ({ value: o.key, label: o.label || o.key })),
                ]}
              />
              {f.type === "choice" && <TextField label={t("productFields.choices")} hint={t("productFields.choicesHint")} value={f.choicesText} onChange={set(i, "choicesText")} />}
            </div>
            <div className="row wrap product-field-actions">
              <Toggle checked={!!f.visible} onChange={set(i, "visible")} label={t("productFields.visible")} />
              {(f.placement === "accordion" || f.placement === "additional") && <Toggle checked={!!f.open} onChange={set(i, "open")} label={t("productFields.open")} />}
              {f.source !== "manual" && <span className="badge">{t(`productFields.sources.${f.source}`)}</span>}
              <span className="spacer" />
              <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                <FiArrowUp aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={i === fields.length - 1} aria-label={t("common.moveDown")}>
                <FiArrowDown aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn danger" onClick={() => setFields((fs) => fs.filter((_, j) => j !== i))} aria-label={t("common.delete")}>
                <FiTrash2 aria-hidden="true" />
              </button>
            </div>
          </li>
        ))}
      </ul>
      <div>
        <button type="button" className="btn btn-primary" onClick={save} disabled={busy}>
          <FiSave aria-hidden="true" /> {t("common.saveChanges")}
        </button>
      </div>
      <p className="muted small">{t("productFields.deleteHint")}</p>

      <ConfirmModal
        show={confirmSync}
        title={t("productFields.syncDivi")}
        body={t("productFields.syncConfirm")}
        confirmLabel={t("productFields.syncDivi")}
        onConfirm={sync}
        onCancel={() => setConfirmSync(false)}
      />
    </div>
  );
};

export default ProductFieldsTab;
