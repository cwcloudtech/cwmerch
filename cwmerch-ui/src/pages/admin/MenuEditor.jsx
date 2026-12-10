import { useState } from "react";
import { FiArrowDown, FiArrowUp, FiChevronDown, FiChevronRight, FiCornerDownRight, FiPlus, FiRotateCcw, FiTrash2 } from "react-icons/fi";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import RefPicker from "../../components/RefPicker";
import { SelectField, TextField } from "../../components/ui";

// The main menu editor (Appearance > Main menu): entries in order, each
// opening a category, a tag, a page or a link, with one level of
// sub-entries. An empty menu is the automatic one.

let menuSeq = 0;
const newKey = () => `m${++menuSeq}`;

// keys of the form's own (_key, never sent) follow an entry that moves
export const menuWithKeys = (menu) =>
  (menu || []).map((it) => ({ ...it, _key: newKey(), children: (it.children || []).map((c) => ({ ...c, _key: newKey() })) }));
export const menuWithoutKeys = (menu) =>
  (menu || []).map(({ _key, children, ...it }) => ({
    ...it,
    ...(children?.length ? { children: children.map(({ _key: _k, children: _c, ...c }) => c) } : {}),
  }));

const move = (list, i, d) => {
  const j = i + d;
  if (j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[i], next[j]] = [next[j], next[i]];
  return next;
};

const EntryFields = ({ item, child, catOptions, tagOptions, onChange }) => {
  const { t } = useI18n();
  const [picking, setPicking] = useState(false);
  const types = ["category", "tag", "page", "link", ...(child ? [] : [""])];
  // the storefront shows the category's own name (not its path)
  const catName = catOptions.find((o) => o.value === String(item.id))?.name?.split(" › ").pop();
  const setType = (type) => onChange({ type, id: 0, slug: "", url: type === "link" ? "/" : "" });
  return (
    <div className="form-grid menu-entry-fields">
      <SelectField
        label={t("menu.type")}
        value={item.type || ""}
        onChange={setType}
        options={types.map((v) => ({ value: v, label: t(`menu.types.${v || "none"}`) }))}
      />
      <TextField
        label={t("menu.label")}
        value={item.label || ""}
        onChange={(label) => onChange({ label })}
        placeholder={item.type === "category" ? catName || "" : ""}
        hint={item.type === "category" ? t("menu.labelCategoryHint") : undefined}
        required={item.type !== "category"}
        maxLength={80}
      />
      {item.type === "category" && (
        <SelectField
          label={t("menu.category")}
          value={item.id ? String(item.id) : ""}
          onChange={(v) => onChange({ id: Number(v) })}
          options={catOptions}
          placeholder={t("menu.chooseCategory")}
          required
        />
      )}
      {item.type === "tag" && (
        <SelectField label={t("menu.tag")} value={item.slug || ""} onChange={(slug) => onChange({ slug })} options={tagOptions} placeholder={t("menu.chooseTag")} required />
      )}
      {item.type === "link" && (
        <TextField label={t("menu.url")} value={item.url || ""} onChange={(url) => onChange({ url })} hint={t("menu.urlHint")} required />
      )}
      {item.type === "page" && (
        <div className="field">
          <span className="field-label">{t("menu.page")}</span>
          <div className="row wrap">
            <code className="small">{item.url || "—"}</code>
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => setPicking((p) => !p)}>
              {t("menu.choosePage")}
            </button>
          </div>
          {picking && (
            <RefPicker
              kind="page"
              onPick={(p) => {
                onChange({ id: p.id, url: p.path, label: item.label || p.name });
                setPicking(false);
              }}
            />
          )}
        </div>
      )}
      {!child && !item.type && <p className="muted small menu-entry-hint">{t("menu.noneHint")}</p>}
    </div>
  );
};

const entrySummary = (item, catOptions, t) => {
  if (item.label) return item.label;
  if (item.type === "category") return catOptions.find((o) => o.value === String(item.id))?.name?.split(" › ").pop() || t("menu.types.category");
  return t(`menu.types.${item.type || "none"}`);
};

const MenuEditor = ({ menu, onChange, catOptions, productCats }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(() => new Set());
  const { data: tags } = useAsync(async () => asArray((await api.get("/v1/admin/tags/")).data), [], []);
  const tagOptions = (tags || []).map((x) => ({ value: x.slug, label: `${x.name} (${x.count ?? 0})` }));
  const items = menu || [];
  const setItem = (i, patch) => onChange(items.map((x, j) => (j === i ? { ...x, ...patch } : x)));
  const setChildren = (i, children) => setItem(i, { children });
  const toggle = (key) =>
    setOpen((o) => {
      const next = new Set(o);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  const add = () => {
    const it = { type: "category", id: 0, label: "", children: [], _key: newKey() };
    onChange([...items, it]);
    setOpen((o) => new Set(o).add(it._key));
  };
  // the automatic menu as a starting point: home, shop, the top-level
  // categories with their sub-categories, contact
  const fromAutomatic = () => {
    const cats = (productCats || []).filter((c) => c.slug !== "uncategorized" && Number(c.count || 0) > 0);
    const top = cats.filter((c) => !Number(c.parent));
    onChange(
      menuWithKeys([
        { type: "link", label: t("nav.home"), url: "/" },
        { type: "link", label: t("nav.shop"), url: "/shop" },
        ...top.map((c) => ({
          type: "category",
          id: c.id,
          label: "",
          children: cats.filter((x) => Number(x.parent) === Number(c.id)).map((x) => ({ type: "category", id: x.id, label: "" })),
        })),
        { type: "link", label: t("nav.contact"), url: "/contact" },
      ])
    );
    setOpen(new Set());
  };

  return (
    <section className="card stack menu-editor">
      <div className="section-head">
        <h2>{t("menu.title")}</h2>
        <span className="row wrap">
          {items.length > 0 && (
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => onChange([])}>
              <FiRotateCcw aria-hidden="true" /> {t("menu.reset")}
            </button>
          )}
          {items.length === 0 && (
            <button type="button" className="btn btn-secondary btn-sm" onClick={fromAutomatic}>
              <FiCornerDownRight aria-hidden="true" /> {t("menu.fromAutomatic")}
            </button>
          )}
        </span>
      </div>
      <p className="muted small">{items.length === 0 ? t("menu.automaticHint") : t("menu.hint")}</p>
      {items.map((it, i) => {
        const isOpen = open.has(it._key);
        const children = it.children || [];
        return (
          <div key={it._key} className={`card-inner stack section-card menu-entry ${isOpen ? "is-open" : ""}`}>
            <div className="section-card-head">
              <button type="button" className="section-card-toggle" aria-expanded={isOpen} onClick={() => toggle(it._key)}>
                {isOpen ? <FiChevronDown aria-hidden="true" /> : <FiChevronRight aria-hidden="true" />}
                <span className="section-num">{i + 1}</span>
                <strong className="section-label">{entrySummary(it, catOptions, t)}</strong>
                {children.length > 0 && <span className="section-summary muted">{t("menu.subCount", { count: children.length })}</span>}
              </button>
              <span className="row">
                <button type="button" className="icon-btn" onClick={() => onChange(move(items, i, -1))} disabled={i === 0} aria-label={t("menu.up")}>
                  <FiArrowUp aria-hidden="true" />
                </button>
                <button type="button" className="icon-btn" onClick={() => onChange(move(items, i, 1))} disabled={i === items.length - 1} aria-label={t("menu.down")}>
                  <FiArrowDown aria-hidden="true" />
                </button>
                <button type="button" className="icon-btn danger" onClick={() => onChange(items.filter((_, j) => j !== i))} aria-label={t("menu.remove")}>
                  <FiTrash2 aria-hidden="true" />
                </button>
              </span>
            </div>
            {isOpen && (
              <>
                <EntryFields item={it} catOptions={catOptions} tagOptions={tagOptions} onChange={(p) => setItem(i, p)} />
                <div className="stack menu-children">
                  <h3 className="small">{t("menu.children")}</h3>
                  {children.length === 0 && <p className="muted small">{t("menu.noChildren")}</p>}
                  {children.map((c, k) => (
                    <div key={c._key} className="menu-child">
                      <EntryFields
                        item={c}
                        child
                        catOptions={catOptions}
                        tagOptions={tagOptions}
                        onChange={(p) => setChildren(i, children.map((x, j) => (j === k ? { ...x, ...p } : x)))}
                      />
                      <span className="row menu-child-actions">
                        <button type="button" className="icon-btn" onClick={() => setChildren(i, move(children, k, -1))} disabled={k === 0} aria-label={t("menu.up")}>
                          <FiArrowUp aria-hidden="true" />
                        </button>
                        <button type="button" className="icon-btn" onClick={() => setChildren(i, move(children, k, 1))} disabled={k === children.length - 1} aria-label={t("menu.down")}>
                          <FiArrowDown aria-hidden="true" />
                        </button>
                        <button type="button" className="icon-btn danger" onClick={() => setChildren(i, children.filter((_, j) => j !== k))} aria-label={t("menu.remove")}>
                          <FiTrash2 aria-hidden="true" />
                        </button>
                      </span>
                    </div>
                  ))}
                  <div>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => setChildren(i, [...children, { type: "category", id: 0, label: "", _key: newKey() }])}
                    >
                      <FiPlus aria-hidden="true" /> {t("menu.addChild")}
                    </button>
                  </div>
                </div>
              </>
            )}
          </div>
        );
      })}
      <div>
        <button type="button" className="btn btn-secondary btn-sm" onClick={add}>
          <FiPlus aria-hidden="true" /> {t("menu.add")}
        </button>
      </div>
    </section>
  );
};

export default MenuEditor;
