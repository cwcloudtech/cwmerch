import { type DragEvent as ReactDragEvent, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiChevronsUp, FiMove, FiRotateCcw, FiSave, FiX } from "react-icons/fi";
import { api } from "../api/client";
import { useI18n } from "../i18n/I18nContext";
import { ErrorBox, Modal, Spinner } from "./ui";
import type { CategoryProductOrder, OrderedProduct, Term } from "../api/types";

// moveItem puts the item at `from` before the one at `to` (the length: last).
const moveItem = (list: OrderedProduct[], from: number, to: number) => {
  if (from === to || from + 1 === to) return list;
  const next = [...list];
  const [item] = next.splice(from, 1);
  next.splice(to > from ? to - 1 : to, 0, item);
  return next;
};

// ProductOrderModal: the order of one category's products, by drag and drop or
// with the buttons (touch screens, keyboard).
const ProductOrderModal = ({ category, onClose }: { category: Pick<Term, "id" | "name">; onClose: () => void }) => {
  const { t, errMsg } = useI18n();
  const [products, setProducts] = useState<null | OrderedProduct[]>(null);
  const [custom, setCustom] = useState(false);
  const [error, setError] = useState<any>(null);
  const [busy, setBusy] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [drag, setDrag] = useState<{ from: number; to: number | null } | null>(null);
  const url = `/v1/admin/categories/${category.id}/product-order`;

  const show = (data: CategoryProductOrder) => {
    setProducts(data.products);
    setCustom(data.custom);
    setDirty(false);
  };

  useEffect(() => {
    let active = true;
    api
      .get(url)
      .then((r) => active && show(r.data))
      .catch((err) => active && setError(errMsg(err)));
    return () => {
      active = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [url]);

  const move = (from: number, to: number) => {
    if (!products) return;
    const next = moveItem(products, from, to);
    if (next === products) return;
    setProducts(next);
    setDirty(true);
  };

  const save = async (productIds: number[]) => {
    setBusy(true);
    setError(null);
    try {
      const { data } = await api.put(url, { productIds });
      toast.success(t(productIds.length ? "admin.saved" : "admin.productOrder.resetDone"));
      if (productIds.length) onClose();
      else show(data);
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  const dropAt = (e: ReactDragEvent<HTMLLIElement>, i: number) => {
    const r = e.currentTarget.getBoundingClientRect();
    return e.clientY > r.top + r.height / 2 ? i + 1 : i;
  };

  return (
    <Modal
      show
      wide
      title={`${t("admin.productOrder.title")} — ${category.name}`}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => products && save(products.map((p) => p.id))} disabled={busy || !dirty}>
            <FiSave aria-hidden="true" /> {t("common.save")}
          </button>
        </>
      }
    >
      <div className="stack">
        <p className="muted small">{t("admin.productOrder.hint")}</p>
        <ErrorBox error={error} />
        {!products && !error && <Spinner />}
        {products?.length === 0 && <p className="muted">{t("admin.productOrder.empty")}</p>}
        {custom && (
          <div>
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => save([])} disabled={busy}>
              <FiRotateCcw aria-hidden="true" /> {t("admin.productOrder.reset")}
            </button>
          </div>
        )}
        {products && products.length > 0 && (
          <ol
            className="product-order"
            onDragOver={(e) => drag && e.preventDefault()}
            onDrop={(e) => {
              e.preventDefault();
              if (drag?.to != null) move(drag.from, drag.to);
              setDrag(null);
            }}
          >
            {products.map((p, i) => (
              <li
                key={p.id}
                className={`product-order-row ${drag?.from === i ? "is-dragging" : ""} ${drag?.to === i ? "drop-before" : ""} ${drag?.to === products.length && i === products.length - 1 ? "drop-after" : ""}`}
                draggable
                onDragStart={(e) => {
                  e.dataTransfer.effectAllowed = "move";
                  e.dataTransfer.setData("text/plain", String(p.id));
                  setDrag({ from: i, to: null });
                }}
                onDragOver={(e) => {
                  if (!drag) return;
                  e.preventDefault();
                  const to = dropAt(e, i);
                  if (to !== drag.to) setDrag({ ...drag, to });
                }}
                onDragEnd={() => setDrag(null)}
              >
                <span className="drag-handle" aria-hidden="true">
                  <FiMove />
                </span>
                <span className="product-order-num">{i + 1}</span>
                {p.image?.src ? <img src={p.image.src} alt="" width="36" height="36" className="thumb-sm" draggable={false} /> : <span className="img-placeholder thumb-sm" />}
                <span className="product-order-name">
                  <strong>{p.name}</strong>
                  {p.status !== "publish" && <span className="muted small"> — {t(`productStatus.${p.status}`)}</span>}
                  {p.stockStatus === "outofstock" && <span className="muted small"> — {t("stock.outofstock")}</span>}
                </span>
                <span className="row-actions">
                  <button type="button" className="icon-btn" onClick={() => move(i, 0)} disabled={i === 0} aria-label={`${t("admin.productOrder.first")} : ${p.name}`} title={t("admin.productOrder.first")}>
                    <FiChevronsUp />
                  </button>
                  <button type="button" className="icon-btn" onClick={() => move(i, i - 1)} disabled={i === 0} aria-label={`${t("common.moveUp")} : ${p.name}`} title={t("common.moveUp")}>
                    <FiArrowUp />
                  </button>
                  <button type="button" className="icon-btn" onClick={() => move(i, i + 2)} disabled={i === products.length - 1} aria-label={`${t("common.moveDown")} : ${p.name}`} title={t("common.moveDown")}>
                    <FiArrowDown />
                  </button>
                </span>
              </li>
            ))}
          </ol>
        )}
      </div>
    </Modal>
  );
};

export default ProductOrderModal;
