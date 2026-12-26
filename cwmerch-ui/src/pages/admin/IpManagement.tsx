import { type ReactNode, useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiCopy, FiRotateCcw, FiShield, FiSlash, FiUnlock, FiUsers, FiX } from "react-icons/fi";
import { api, EMPTY_PAGE } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox, SummaryCards } from "../../components/admin";
import { ConfirmModal, ErrorBox, Modal, Pagination, Spinner, TextField } from "../../components/ui";
import GeoTag from "../../components/GeoTag";
import type { IpMember, IpStats, IpSummary } from "../../api/types";

const SOURCE_BADGE: Record<string, string> = { visit: "pending", order: "completed", review: "on-hold", audit: "processing" };

const memberName = (m: IpMember) => [m.firstName, m.lastName].filter(Boolean).join(" ") || m.name || m.handle || m.email;

// MembersModal: the accounts seen behind an address, with how (visit, order,
// review, audit trail), each linking to the customer.
const MembersModal = ({ row, onClose }: { row: IpSummary; onClose: () => void }) => {
  const { t } = useI18n();
  return (
    <Modal show wide title={t("ips.membersOf", { ip: row.ip })} onClose={onClose}>
      {row.geo && (
        <p>
          <GeoTag geo={row.geo} showIp={false} />
        </p>
      )}
      <div className="table-wrap">
        <table className="table">
          <thead>
            <tr>
              <th scope="col">{t("ips.firstName")}</th>
              <th scope="col">{t("ips.lastName")}</th>
              <th scope="col">{t("ips.email")}</th>
              <th scope="col">{t("ips.seenVia")}</th>
              <th scope="col">
                <span className="sr-only">{t("common.actions")}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {row.members.map((m) => (
              <tr key={m.id}>
                <td>{m.firstName || "—"}</td>
                <td>
                  {m.lastName || "—"} {m.admin && <span className="badge badge-processing">{t("ips.admin")}</span>}
                </td>
                <td className="small">{m.email ? <a href={`mailto:${m.email}`}>{m.email}</a> : "—"}</td>
                <td>
                  {(m.sources || []).map((s) => (
                    <span key={s} className={`badge badge-${SOURCE_BADGE[s] || "pending"}`}>
                      {t(`ips.sources.${s}`)}
                    </span>
                  ))}
                </td>
                <td>
                  <Link to={`/admin/customers/${m.id}`} onClick={onClose}>
                    {t("ips.viewUser")}
                  </Link>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Modal>
  );
};

const SORTS: Record<string, (r: IpSummary) => string | number> = {
  ip: (r: IpSummary) => r.ip,
  lastSeen: (r: IpSummary) => r.lastSeen || "",
  bannedAt: (r: IpSummary) => r.bannedAt || "",
  count: (r: IpSummary) => r.count || 0,
};

// IpManagement: every address seen (visits, orders, reviews, audit trail) with
// its users, location and ban state; banning/unbanning (the ban guard refuses
// a banned address on every endpoint).
const IpManagement = () => {
  const { t, errMsg, formatDateTime } = useI18n();
  const [page, setPage] = useState(1);
  const [term, setTerm] = useState("");
  const [sort, setSort] = useState<{ key: string | null; dir: string }>({ key: null, dir: "asc" });
  const [banning, setBanning] = useState<{ ip: string; motif: string } | null>(null); // {ip, motif}
  const [unbanning, setUnbanning] = useState<string | null>(null);
  const [members, setMembers] = useState<IpSummary | null>(null);
  const { data, loading, error, reload } = useAsync(
    async () => {
      // The API pages from 0 and tells whether a next page exists.
      const { data: d } = await api.get<{ results: IpSummary[]; hasNext: boolean }>("/v1/admin/ip-bans/", { params: { page: page - 1, term: term || undefined } });
      return { ...EMPTY_PAGE, items: d.results || [], page, totalPages: d.hasNext ? page + 1 : page };
    },
    [page, term],
    EMPTY_PAGE
  );
  const { data: stats, reload: reloadStats } = useAsync(async () => (await api.get<IpStats>("/v1/admin/ip-bans/stats")).data, [], { total: 0, banned: 0 });

  const rows = useMemo(() => {
    if (!sort.key) return data.items;
    const get = SORTS[sort.key];
    const dir = sort.dir === "asc" ? 1 : -1;
    return [...data.items].sort((a, b) => (get(a) < get(b) ? -dir : get(a) > get(b) ? dir : 0));
  }, [data.items, sort]);

  const put = async (body: Record<string, unknown>) => {
    try {
      await api.put("/v1/admin/ip-bans/", body);
      toast.success(body.action === "ban" ? t("ips.bannedToast") : t("ips.unbannedToast"));
      reload();
      reloadStats();
      return true;
    } catch (err) {
      toast.error(errMsg(err));
      return false;
    }
  };

  const copy = async (ip: string) => {
    try {
      await navigator.clipboard.writeText(ip);
      toast.success(t("ips.copied"));
    } catch {
      /* clipboard unavailable */
    }
  };

  const SortTh = ({ k, children, className }: { k: string; children?: ReactNode; className?: string }) => (
    <th scope="col" className={className} aria-sort={sort.key === k ? (sort.dir === "asc" ? "ascending" : "descending") : "none"}>
      <button
        type="button"
        className="link-btn"
        onClick={() => setSort((s) => (s.key === k ? { key: k, dir: s.dir === "asc" ? "desc" : "asc" } : { key: k, dir: "asc" }))}
      >
        {children} {sort.key === k && (sort.dir === "asc" ? <FiArrowUp aria-hidden="true" /> : <FiArrowDown aria-hidden="true" />)}
      </button>
    </th>
  );

  return (
    <div className="stack">
      <PageHead title={t("admin.nav.ipBans")} subtitle={t("ips.intro")}>
        <button type="button" className="btn btn-danger btn-sm" onClick={() => setBanning({ ip: "", motif: "" })}>
          <FiSlash aria-hidden="true" /> {t("ips.banAddress")}
        </button>
      </PageHead>
      <SummaryCards
        cards={[
          { label: t("ips.total"), value: stats?.total ?? 0 },
          { label: t("ips.bannedCount"), value: stats?.banned ?? 0 },
        ]}
      />
      <div className="toolbar">
        <SearchBox
          value={term}
          onSearch={(s) => {
            setTerm(s);
            setPage(1);
          }}
          placeholder={t("ips.filter")}
        />
        {term && (
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={() => {
              setTerm("");
              setPage(1);
            }}
          >
            <FiRotateCcw aria-hidden="true" /> {t("ips.reset")}
          </button>
        )}
      </div>
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : (
        <div className="table-wrap">
          <table className="table admin-table">
            <thead>
              <tr>
                <SortTh k="ip">{t("ips.address")}</SortTh>
                <th scope="col">{t("ips.members")}</th>
                <th scope="col">{t("ips.location")}</th>
                <SortTh k="count" className="num">
                  {t("ips.count")}
                </SortTh>
                <SortTh k="lastSeen">{t("ips.lastSeen")}</SortTh>
                <SortTh k="bannedAt">{t("ips.bannedAt")}</SortTh>
                <th scope="col">{t("ips.motif")}</th>
                <th scope="col">{t("common.actions")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.ip}>
                  <td className="nowrap">
                    <code>{r.ip}</code>{" "}
                    <button type="button" className="icon-btn" onClick={() => copy(r.ip)} aria-label={t("ips.copy")} title={t("ips.copy")}>
                      <FiCopy />
                    </button>
                  </td>
                  <td className="small">
                    {r.members?.length ? (
                      <button type="button" className="link-btn" onClick={() => setMembers(r)}>
                        <FiUsers aria-hidden="true" />{" "}
                        {r.members.length === 1 ? memberName(r.members[0]) : t("ips.membersCount", { n: r.members.length })}
                      </button>
                    ) : (
                      <span className="muted">{t("ips.anonymous")}</span>
                    )}
                  </td>
                  <td className="small">{r.geo ? <GeoTag geo={r.geo} showIp={false} /> : "—"}</td>
                  <td className="num">{r.count ?? 0}</td>
                  <td className="small">{r.lastSeen ? formatDateTime(r.lastSeen) : "—"}</td>
                  <td className="small">
                    {r.banned ? (
                      <>
                        <span className="badge badge-failed">{t("ips.banned")}</span> {r.bannedAt ? formatDateTime(r.bannedAt) : ""}
                      </>
                    ) : (
                      "—"
                    )}
                  </td>
                  <td className="small">{r.reason || "—"}</td>
                  <td>
                    {r.banned ? (
                      <button type="button" className="btn btn-secondary btn-sm" onClick={() => setUnbanning(r.ip)}>
                        <FiUnlock aria-hidden="true" /> {t("ips.unban")}
                      </button>
                    ) : r.protected ? (
                      <span className="muted small" title={t("ips.protectedHint")}>
                        <FiShield aria-hidden="true" /> {t("ips.protected")}
                      </span>
                    ) : (
                      <button type="button" className="btn btn-danger btn-sm" onClick={() => setBanning({ ip: r.ip, motif: "" })}>
                        <FiSlash aria-hidden="true" /> {t("ips.ban")}
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {rows.length === 0 && <p className="muted">{t("ips.none")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      {members && <MembersModal row={members} onClose={() => setMembers(null)} />}
      <Modal show={!!banning} title={t("ips.banAddress")} onClose={() => setBanning(null)}>
        {banning && (
          <form
            className="stack"
            onSubmit={async (e) => {
              e.preventDefault();
              if (await put({ ip: banning.ip.trim(), action: "ban", motif: banning.motif.trim() })) setBanning(null);
            }}
          >
            <TextField label={t("ips.address")} value={banning.ip} onChange={(ip) => setBanning({ ...banning, ip })} required />
            <TextField label={t("ips.motif")} value={banning.motif} onChange={(motif) => setBanning({ ...banning, motif })} />
            <div className="row end">
              <button type="button" className="btn btn-secondary" onClick={() => setBanning(null)}>
                <FiX aria-hidden="true" /> {t("common.cancel")}
              </button>
              <button type="submit" className="btn btn-danger" disabled={!banning.ip.trim()}>
                <FiSlash aria-hidden="true" /> {t("ips.ban")}
              </button>
            </div>
          </form>
        )}
      </Modal>
      <ConfirmModal
        show={!!unbanning}
        title={t("ips.unban")}
        body={t("ips.unbanBody", { ip: unbanning || "" })}
        confirmLabel={t("ips.unban")}
        danger={false}
        onConfirm={() => {
          const ip = unbanning;
          setUnbanning(null);
          put({ ip, action: "unban" });
        }}
        onCancel={() => setUnbanning(null)}
      />
    </div>
  );
};

export default IpManagement;
