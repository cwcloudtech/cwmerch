import { useState } from "react";
import { toast } from "react-toastify";
import { FiCopy } from "react-icons/fi";
import { FaWhatsapp } from "react-icons/fa6";
import { useI18n } from "../i18n/I18nContext";
import { useCurrentProduct } from "../lib/currentProduct";
import { Modal } from "./ui";

// WhatsAppButton: a floating button (above the visitor chat's when there is
// one) opening the shop's WhatsApp number, with a link to the mobile or
// desktop app (wa.me) and one to WhatsApp Web. The message is already
// written in the visitor's language; on a product's page, with its name and link.
const WhatsAppButton = ({ number, level = 0 }: { number: string; level?: number }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const product = useCurrentProduct();
  const digits = String(number).replace(/\D/g, "").replace(/^00/, "");
  if (!digits) return null;
  // not through t()'s variables: in Arabic they are wrapped in invisible
  // direction marks, which would end up in the link
  const message = product ? `${t("whatsapp.productMessage")} ${product.name} ${product.url}\n` : `${t("whatsapp.message")} `;
  const text = encodeURIComponent(message + t("whatsapp.thanks"));
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(number);
      toast.success(t("common.copied"));
    } catch {
      /* no clipboard access: the number can be selected */
    }
  };
  return (
    <>
      <button type="button" className="whatsapp-fab" style={{ bottom: 18 + level }} onClick={() => setOpen(true)} aria-label={t("whatsapp.title")} title={t("whatsapp.title")}>
        <FaWhatsapp aria-hidden="true" />
      </button>
      <Modal show={open} title={t("whatsapp.title")} onClose={() => setOpen(false)}>
        <div className="stack whatsapp-modal">
          <p>{t("whatsapp.intro")}</p>
          <p className="row whatsapp-number">
            <FaWhatsapp aria-hidden="true" />
            <bdi dir="ltr">{number}</bdi>
            <button type="button" className="icon-btn" onClick={copy} aria-label={t("common.copy")} title={t("common.copy")}>
              <FiCopy aria-hidden="true" />
            </button>
          </p>
          <a className="btn btn-whatsapp btn-block" href={`https://wa.me/${digits}?text=${text}`} target="_blank" rel="noopener noreferrer">
            <FaWhatsapp aria-hidden="true" /> {t("whatsapp.open")}
          </a>
          <a className="small" href={`https://web.whatsapp.com/send?phone=${digits}&text=${text}`} target="_blank" rel="noopener noreferrer">
            {t("whatsapp.web")}
          </a>
        </div>
      </Modal>
    </>
  );
};

export default WhatsAppButton;
