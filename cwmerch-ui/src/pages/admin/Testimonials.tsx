import { type FormEvent, useState } from "react";
import { toast } from "react-toastify";
import { FaStar } from "react-icons/fa";
import { FiArrowDown, FiArrowUp, FiEdit2, FiMaximize2, FiPlus, FiSave, FiTrash2, FiX } from "react-icons/fi";
import { api, EMPTY_PAGE, normalizePaged, type Paged } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { PageHead, SearchBox } from "../../components/admin";
import { ConfirmModal, ErrorBox, Modal, Pagination, SelectField, Spinner, TextArea, TextField, Toggle } from "../../components/ui";
import type { Testimonial } from "../../api/types";

// Testimonials: the customers' testimonials about the shop (not the product
// reviews), shown by the home page's "testimonials" section while displayed.
// /v1/admin/testimonials is paginated; the order is the section's.

const FILTERS = ["", "true", "false"];
const EMPTY = { id: 0, text: "", author: "", rating: 0, displayed: true };
const EXCERPT = 140;

const excerpt = (s: string) => (s.length > EXCERPT ? `${s.slice(0, EXCERPT).trimEnd()}…` : s);

// RatingStars: n stars out of 5 (nothing when there is no rating).
export const RatingStars = ({ rating, className = "" }: { rating: number; className?: string }) => {
  const { t } = useI18n();
  const n = Number(rating) || 0;
  if (!n) return null;
  return (
    <span className={`rating-stars ${className}`} title={t("admin.testimonials.ratingOf", { n })}>
      <span aria-hidden="true">
        {[1, 2, 3, 4, 5].map((i) => (
          <FaStar key={i} className={i <= n ? "is-on" : "is-off"} />
        ))}
      </span>
      <span className="sr-only">{t("admin.testimonials.ratingOf", { n })}</span>
    </span>
  );
};

interface TestimonialModalProps {
  testimonial: Testimonial | { id: number; text: string; author: string; rating: number; displayed: boolean };
  onClose: () => void;
  onSaved: () => void;
}

const TestimonialModal = ({ testimonial, onClose, onSaved }: TestimonialModalProps) => {
  const { t, errMsg } = useI18n();
  const isNew = !testimonial.id;
  const [v, setV] = useState({ ...EMPTY, ...testimonial });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<any>(null);
  const set = (k: string) => (x: any) => setV((o) => ({ ...o, [k]: x }));

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    try {
      const body = { text: v.text, author: v.author, rating: Number(v.rating) || 0, displayed: !!v.displayed };
      if (isNew) await api.post<Testimonial>("/v1/admin/testimonials", body);
      else await api.put<Testimonial>(`/v1/admin/testimonials/${v.id}`, body);
      toast.success(t("admin.saved"));
      onSaved();
    } catch (err) {
      setError(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal show wide title={isNew ? t("admin.testimonials.add") : t("admin.testimonials.edit")} onClose={onClose}>
      <form className="stack" onSubmit={save}>
        <TextArea label={t("admin.testimonials.text")} value={v.text} onChange={set("text")} rows={8} required maxLength={5000} />
        <div className="form-grid">
          <TextField label={t("admin.testimonials.author")} hint={t("admin.testimonials.authorHint")} value={v.author} onChange={set("author")} maxLength={120} />
          <SelectField
            label={t("admin.testimonials.rating")}
            value={String(v.rating || 0)}
            onChange={(x) => set("rating")(Number(x))}
            options={[0, 5, 4, 3, 2, 1].map((n) => ({ value: String(n), label: n ? `${"★".repeat(n)} (${n}/5)` : t("admin.testimonials.noRating") }))}
          />
        </div>
        <Toggle checked={!!v.displayed} onChange={set("displayed")} label={t("admin.testimonials.displayed")} hint={t("admin.testimonials.displayedHint")} />
        <ErrorBox error={error} />
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="submit" className="btn btn-primary" disabled={busy || !v.text.trim()}>
            <FiSave aria-hidden="true" /> {isNew ? t("admin.testimonials.create") : t("common.saveChanges")}
          </button>
        </div>
      </form>
    </Modal>
  );
};

// ReadModal: the whole testimonial, as it reads.
interface ReadModalProps {
  testimonial: Testimonial;
  onClose: () => void;
  onEdit: () => void;
}

const ReadModal = ({ testimonial, onClose, onEdit }: ReadModalProps) => {
  const { t } = useI18n();
  return (
    <Modal show wide title={t("admin.testimonials.read")} onClose={onClose}>
      <div className="stack testimonial-read">
        <RatingStars rating={testimonial.rating} />
        <p className="testimonial-read-text" dir="auto">
          {testimonial.text}
        </p>
        {testimonial.author && <p className="muted">— {testimonial.author}</p>}
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.close")}
          </button>
          <button type="button" className="btn btn-primary" onClick={onEdit}>
            <FiEdit2 aria-hidden="true" /> {t("common.edit")}
          </button>
        </div>
      </div>
    </Modal>
  );
};

const Testimonials = () => {
  const { t, errMsg, formatDateTime } = useI18n();
  const [page, setPage] = useState(1);
  const [search, setSearch] = useState("");
  const [displayed, setDisplayed] = useState("");
  const [editing, setEditing] = useState<null | { id: number; text: string; author: string; rating: number; displayed: boolean } | Testimonial>(null);
  const [reading, setReading] = useState<null | Testimonial>(null);
  const [deleting, setDeleting] = useState<null | Testimonial>(null);
  const { data, loading, error, reload } = useAsync(
    async () =>
      normalizePaged(
        (await api.get<Paged<Testimonial>>("/v1/admin/testimonials", { params: { page, perPage: 20, search: search || undefined, displayed: displayed || undefined } })).data,
        page
      ),
    [page, search, displayed],
    EMPTY_PAGE
  );
  // the order can only be changed on the whole list
  const filtered = !!(search || displayed);

  const act = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    }
  };
  const setShown = (x: Testimonial, on: boolean) => act(() => api.put<Testimonial>(`/v1/admin/testimonials/${x.id}/displayed`, { displayed: on }));
  const move = (x: Testimonial, direction: string) => act(() => api.post(`/v1/admin/testimonials/${x.id}/move`, { direction }));
  const first = (page - 1) * 20;

  return (
    <div className="stack">
      <PageHead title={t("admin.nav.testimonials")} subtitle={t("admin.testimonials.subtitle")} />
      <div className="toolbar">
        <SelectField
          label={t("admin.testimonials.show")}
          value={displayed}
          onChange={(v) => {
            setDisplayed(v);
            setPage(1);
          }}
          options={FILTERS.map((s) => ({ value: s, label: t(`admin.testimonials.filters.${s || "all"}`) }))}
        />
        <div className="row wrap">
          <SearchBox
            value={search}
            onSearch={(s) => {
              setSearch(s);
              setPage(1);
            }}
          />
          <button type="button" className="btn btn-primary btn-sm btn-field-sm" onClick={() => setEditing(EMPTY)}>
            <FiPlus aria-hidden="true" /> {t("admin.testimonials.add")}
          </button>
        </div>
      </div>
      <ErrorBox error={error} />
      {loading ? (
        <Spinner />
      ) : (
        <div className="table-wrap">
          <table className="table admin-table testimonials-table">
            <thead>
              <tr>
                <th scope="col" className="num">
                  #
                </th>
                <th scope="col">{t("admin.testimonials.text")}</th>
                <th scope="col">{t("admin.testimonials.author")}</th>
                <th scope="col">{t("admin.testimonials.rating")}</th>
                <th scope="col">{t("admin.testimonials.displayed")}</th>
                <th scope="col">{t("admin.testimonials.updated")}</th>
                <th scope="col">
                  <span className="sr-only">{t("common.actions")}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {data.items.map((x, i) => (
                <tr key={x.id}>
                  <td className="num">{filtered ? "—" : first + i + 1}</td>
                  <td className="testimonial-cell">
                    <span dir="auto">{excerpt(x.text)}</span>{" "}
                    {excerpt(x.text) !== x.text && (
                      <button type="button" className="link-btn small" onClick={() => setReading(x)}>
                        <FiMaximize2 aria-hidden="true" /> {t("admin.testimonials.readAll")}
                      </button>
                    )}
                  </td>
                  <td>{x.author || "—"}</td>
                  <td>{x.rating ? <RatingStars rating={x.rating} /> : "—"}</td>
                  <td>
                    <Toggle checked={x.displayed} onChange={(on) => setShown(x, on)} label={<span className="sr-only">{t("admin.testimonials.displayed")}</span>} />
                  </td>
                  <td className="small">{formatDateTime(x.updatedAt)}</td>
                  <td className="row-actions">
                    <button
                      type="button"
                      className="icon-btn"
                      onClick={() => move(x, "up")}
                      disabled={filtered || first + i === 0}
                      aria-label={t("common.moveUp")}
                      title={filtered ? t("admin.testimonials.orderFiltered") : t("common.moveUp")}
                    >
                      <FiArrowUp />
                    </button>
                    <button
                      type="button"
                      className="icon-btn"
                      onClick={() => move(x, "down")}
                      disabled={filtered || first + i === data.total - 1}
                      aria-label={t("common.moveDown")}
                      title={filtered ? t("admin.testimonials.orderFiltered") : t("common.moveDown")}
                    >
                      <FiArrowDown />
                    </button>
                    <button type="button" className="icon-btn" onClick={() => setEditing(x)} aria-label={t("common.edit")} title={t("common.edit")}>
                      <FiEdit2 />
                    </button>
                    <button type="button" className="icon-btn danger" onClick={() => setDeleting(x)} aria-label={t("common.delete")} title={t("common.delete")}>
                      <FiTrash2 />
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.items.length === 0 && <p className="muted">{t("admin.testimonials.none")}</p>}
        </div>
      )}
      <Pagination page={page} totalPages={data.totalPages} onChange={setPage} />
      {reading && (
        <ReadModal
          testimonial={reading}
          onClose={() => setReading(null)}
          onEdit={() => {
            setEditing(reading);
            setReading(null);
          }}
        />
      )}
      {editing && (
        <TestimonialModal
          testimonial={editing}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            reload();
          }}
        />
      )}
      <ConfirmModal
        show={!!deleting}
        title={t("common.delete")}
        body={t("admin.testimonials.deleteBody", { author: deleting?.author || excerpt(deleting?.text || "").slice(0, 40) })}
        confirmLabel={t("common.delete")}
        onConfirm={async () => {
          const x = deleting;
          if (!x) return;
          setDeleting(null);
          try {
            await api.delete(`/v1/admin/testimonials/${x.id}`);
            toast.success(t("admin.deleted"));
            reload();
          } catch (err) {
            toast.error(errMsg(err));
          }
        }}
        onCancel={() => setDeleting(null)}
      />
    </div>
  );
};

export default Testimonials;
