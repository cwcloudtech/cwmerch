import { useState } from "react";
import { Link } from "react-router-dom";
import { toast } from "react-toastify";
import { FiPlus } from "react-icons/fi";
import { api, asArray } from "../api/client";
import { useAsync } from "../lib/useAsync";
import { useI18n } from "../i18n/I18nContext";
import { TagBadge } from "./ui";
import type { Term, TermRef } from "../api/types";

// TagPicker chooses some of the shop's tags (Products > Tags), shown in their
// colors: a click adds or removes one; a new one can be created here (it gets
// a color at random). value and onChange are lists of {id, name, slug, color}.
const TagPicker = ({ value = [], onChange, label, hint }: { value?: TermRef[]; onChange: (tags: TermRef[]) => void; label?: string; hint: string }) => {
  const { t, errMsg } = useI18n();
  const { data: all, reload } = useAsync(async () => asArray((await api.get<Term[]>("/v1/admin/tags", { params: { perPage: 500 } })).data), [], []);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const chosen = new Set(value.map((x) => x.id));
  const toggle = (tag: Term) => onChange(chosen.has(tag.id) ? value.filter((x) => x.id !== tag.id) : [...value, tag]);

  const create = async () => {
    const n = name.trim();
    if (!n) return;
    const existing = all.find((x) => x.name.toLowerCase() === n.toLowerCase());
    if (existing) {
      if (!chosen.has(existing.id)) onChange([...value, existing]);
      setName("");
      return;
    }
    setBusy(true);
    try {
      const { data } = await api.post<Term>("/v1/admin/tags", { name: n });
      onChange([...value, data]);
      setName("");
      reload();
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <fieldset className="fieldset tag-picker">
      <legend>{label || t("tags.title")}</legend>
      {hint && <p className="hint">{hint}</p>}
      <div className="tag-badges">
        {all.map((x) => (
          <TagBadge key={x.id} tag={x} active={chosen.has(x.id)} onClick={() => toggle(x)} />
        ))}
        {all.length === 0 && <span className="muted small">{t("tags.none")}</span>}
      </div>
      <div className="row">
        <input
          className="input input-sm"
          value={name}
          placeholder={t("tags.newPlaceholder")}
          aria-label={t("tags.new")}
          onChange={(e) => setName(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              create();
            }
          }}
        />
        <button type="button" className="btn btn-secondary btn-sm" onClick={create} disabled={busy || !name.trim()}>
          <FiPlus aria-hidden="true" /> {t("tags.add")}
        </button>
      </div>
      <Link to="/admin/tags" className="small">
        {t("tags.manage")}
      </Link>
    </fieldset>
  );
};

export default TagPicker;
