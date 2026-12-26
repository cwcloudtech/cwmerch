import { useEffect, useState } from "react";
import { toast } from "react-toastify";
import { api } from "../api/client";
import { ORDER_STATUSES } from "../lib/util";
import { useI18n } from "../i18n/I18nContext";
import { Select } from "./Select";
import type { Order } from "../api/types";

// OrderStatusSelect changes an order's status in place (the customer gets the
// same emails as from the order's page).
const OrderStatusSelect = ({ order, onChanged }: { order: Pick<Order, "id" | "number" | "status">; onChanged?: (value: Order) => void }) => {
  const { t, errMsg } = useI18n();
  const [status, setStatus] = useState(order.status);
  const [busy, setBusy] = useState(false);
  useEffect(() => setStatus(order.status), [order.status]);
  const change = async (next: string) => {
    if (!next || next === status) return;
    const before = status;
    setStatus(next);
    setBusy(true);
    try {
      const { data } = await api.patch<Order>(`/v1/admin/orders/${order.id}`, { status: next });
      setStatus(data.status);
      toast.success(t("admin.orders.statusChanged", { number: order.number || order.id, status: t(`status.${data.status}`) }));
      onChanged?.(data);
    } catch (err) {
      setStatus(before);
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  return (
    <span className={`status-select status-select-${status}`}>
      <Select className="input input-sm" value={status} onChange={change} disabled={busy} aria-label={t("admin.orders.statusOf", { number: order.number || order.id })}>
        {(ORDER_STATUSES.includes(status) ? ORDER_STATUSES : [status, ...ORDER_STATUSES]).map((s) => (
          <option key={s} value={s}>
            {t(`status.${s}`)}
          </option>
        ))}
      </Select>
    </span>
  );
};

export default OrderStatusSelect;
