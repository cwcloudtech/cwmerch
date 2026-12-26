import { useState } from "react";
import { useI18n } from "../i18n/I18nContext";
import { TAG_ICONS, tagIcon } from "../lib/tagIcons";

// TagIconPicker chooses a tag badge's icon among the curated Font Awesome
// ones (lib/tagIcons), with a search by word (French or English); "" = none.
const TagIconPicker = ({ value, onChange, color, label }: { value: string; onChange: (icon: string) => void; color?: string; label?: string }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const Current = tagIcon(value);
  const words = q.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const shown = TAG_ICONS.filter(([name, , w]) => words.every((x) => w.includes(x) || name.toLowerCase().includes(x)));
  const pick = (name: string) => {
    onChange(name);
    setOpen(false);
  };
  return (
    <div className="field tag-icon-picker">
      <span className="field-label">{label || t("tags.icon")}</span>
      <div className="row">
        <span className="tag-icon-current" style={{ background: color || "var(--c-primary)" }} aria-hidden="true">
          {Current ? <Current /> : null}
        </span>
        <button type="button" className="btn btn-secondary btn-sm" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {value ? t("tags.changeIcon") : t("tags.chooseIcon")}
        </button>
        {value && (
          <button type="button" className="link-btn small" onClick={() => onChange("")}>
            {t("tags.noIcon")}
          </button>
        )}
      </div>
      {open && (
        <div className="tag-icon-panel">
          <input className="input input-sm" type="search" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("tags.searchIcon")} aria-label={t("tags.searchIcon")} autoFocus />
          <div className="tag-icon-grid" role="listbox" aria-label={t("tags.icon")}>
            {shown.map(([name, Icon, w]) => (
              <button
                key={name}
                type="button"
                role="option"
                aria-selected={value === name}
                className={`icon-btn ${value === name ? "is-active" : ""}`}
                title={w.split(" ").slice(0, 3).join(", ")}
                aria-label={w.split(" ")[0]}
                onClick={() => pick(name)}
              >
                <Icon />
              </button>
            ))}
            {shown.length === 0 && <span className="muted small">{t("tags.noIconFound")}</span>}
          </div>
        </div>
      )}
    </div>
  );
};

export default TagIconPicker;
