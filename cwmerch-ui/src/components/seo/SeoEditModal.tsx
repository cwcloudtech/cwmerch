import type { SEOMeta } from "../../api/types";
import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { api } from "../../api/client";
import { useI18n } from "../../i18n/I18nContext";
import { ErrorBox, Modal, Spinner } from "../ui";
import SeoPanel, { EMPTY_SEO } from "./SeoPanel";
import { FiSave, FiX } from "react-icons/fi";

const TAXONOMY: Record<string, string> = { category: "product_cat", tag: "product_tag", post_category: "post_category", post_tag: "post_tag" };
const endpointOf = (kind: string, id: number) => {
  if (kind === "product") return `/v1/admin/seo/products/${id}`;
  if (kind === "page" || kind === "post") return `/v1/admin/seo/content/${id}`;
  return `/v1/admin/seo/terms/${TAXONOMY[kind]}/${id}`;
};

// SeoEditModal edits a product's, page's, article's or term's SEO data on its own (the SEO
// overview, the categories and tags screens).
interface SeoEditModalProps {
  kind: string;
  id: number;
  name: string;
  onClose: () => void;
  onSaved: () => void;
}

const SeoEditModal = ({ kind, id, name, onClose, onSaved }: SeoEditModalProps) => {
  const { t, locale, errMsg } = useI18n();
  const [meta, setMeta] = useState<SEOMeta | null>(null);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api
      .get(endpointOf(kind, id), { params: { lng: locale } })
      .then(({ data }) => setMeta({ ...EMPTY_SEO, ...data.meta }))
      .catch(setError);
  }, [kind, id, locale]);
  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      await api.put(endpointOf(kind, id), meta, { params: { lng: locale } });
      toast.success(t("admin.saved"));
      onSaved?.();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Modal show wide title={t("seo.editTitle", { name })} onClose={onClose}>
      <div className="stack">
        <ErrorBox error={error} />
        {meta ? <SeoPanel kind={kind} id={id} meta={meta} onChange={setMeta} /> : !error && <Spinner />}
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={save} disabled={busy || !meta}>
            <FiSave aria-hidden="true" /> {t("common.saveChanges")}
          </button>
        </div>
      </div>
    </Modal>
  );
};

export default SeoEditModal;
