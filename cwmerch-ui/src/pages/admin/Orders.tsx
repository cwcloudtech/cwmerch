import { useState } from "react";
import { useSearchParams } from "react-router-dom";
import { FiSliders, FiX } from "react-icons/fi";
import { api, EMPTY_PAGE, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { ORDER_STATUSES } from "../../lib/util";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { ErrorBox, Pagination, Spinner, Tabs } from "../../components/ui";
import DatePicker from "../../components/DatePicker";
import { OrdersTable } from "./Dashboard";
import { PauseStatusEmailsBar } from "./PauseStatusEmails";
import type { Order } from "../../api/types";

const DATES = ["from", "to", "deliveryFrom", "deliveryTo"];

const Orders = () => {
  const { t } = useI18n();
  const [params, setParams] = useSearchParams();
  const status = params.get("status") || "";
  const search = params.get("search") || "";
  const dates = Object.fromEntries(DATES.map((k) => [k, params.get(k) || ""]));
  const filtered = DATES.some((k) => dates[k]);
  const [advanced, setAdvanced] = useState(filtered);
  const page = Number(params.get("page")) || 1;
  const { data, loading, error, reload } = useAsync(
    async () => normalizePaged((await api.get<Paged<Order>>("/v1/admin/orders", { params: { status: status || undefined, search: search || undefined, ...Object.fromEntries(DATES.map((k) => [k, dates[k] || undefined])), page, perPage: 20 } })).data, page),
    [status, search, page, ...DATES.map((k) => dates[k])],
    EMPTY_PAGE
  );
  const update = (changes: { status: string } | { search: string } | { [x: string]: string } | { [k: string]: string } | { page: string }) => {
    const next = new URLSearchParams(params);
    Object.entries(changes).forEach(([k, v]) => (v ? next.set(k, v) : next.delete(k)));
    if (!("page" in changes)) next.delete("page");
    setParams(next);
  };
  return (
    <div className="stack">
      <PageHead title={t("admin.nav.orders")} />
      <PauseStatusEmailsBar />
      <div className="toolbar">
        <Tabs
          className="tabs-scroll"
          tabs={[{ id: "", label: t("common.all") }, ...ORDER_STATUSES.map((s) => ({ id: s, label: t(`status.${s}`) }))]}
          active={status}
          onChange={(s) => update({ status: s })}
        />
        <div className="row wrap">
          <SearchBox value={search} onSearch={(s) => update({ search: s })} placeholder={t("admin.orders.search")} />
          <button type="button" className="btn btn-secondary btn-sm" aria-expanded={advanced} onClick={() => setAdvanced((x) => !x)}>
            <FiSliders aria-hidden="true" /> {t("admin.orders.advanced")}
          </button>
        </div>
      </div>
      {advanced && (
        <section className="card stack">
          <div className="two-col">
            {[
              ["orderDates", "from", "to"],
              ["deliveryDates", "deliveryFrom", "deliveryTo"],
            ].map(([key, a, b]) => (
              <fieldset key={key} className="fieldset">
                <legend>{t(`admin.orders.${key}`)}</legend>
                <div className="form-grid">
                  <DatePicker label={t("admin.orders.between")} value={dates[a]} onChange={(v) => update({ [a]: v, ...(v && dates[b] && dates[b] < v ? { [b]: v } : {}) })} presets={false} />
                  <DatePicker label={t("admin.orders.and")} value={dates[b]} min={dates[a] || undefined} onChange={(v) => update({ [b]: v })} presets={false} />
                </div>
              </fieldset>
            ))}
          </div>
          <div className="row wrap">
            <span className="muted small">{t("admin.orders.found", { count: data.total })}</span>
            {filtered && (
              <button type="button" className="link-btn small" onClick={() => update(Object.fromEntries(DATES.map((k) => [k, ""])))}>
                <FiX aria-hidden="true" /> {t("admin.orders.clearFilters")}
              </button>
            )}
          </div>
        </section>
      )}
      <ErrorBox error={error} />
      {loading ? <Spinner /> : <OrdersTable orders={data.items} onChanged={status ? reload : undefined} />}
      <Pagination page={page} totalPages={data.totalPages} onChange={(p) => update({ page: String(p) })} />
    </div>
  );
};

export default Orders;
