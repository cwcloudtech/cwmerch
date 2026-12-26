import { useState } from "react";
import { FiArrowDown, FiArrowUp, FiChevronDown, FiChevronRight, FiCornerDownRight, FiPlus, FiRotateCcw, FiTrash2 } from "react-icons/fi";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n, type Vars } from "../../i18n/I18nContext";
import RefPicker from "../../components/RefPicker";
import { SelectField, TextField, Toggle } from "../../components/ui";
import type { MenuItem, Term } from "../../api/types";
import type { SelectOption } from "../../components/Select";

// A category of the lists: its name with its parents', "Shoes › Sandals".
export interface CatOption {
  value: string;
  name: string;
  label: string;
}

// The main menu editor (Appearance > Main menu): entries in order, each
// opening a category, a tag, a page or a link, on three levels at most (an
// entry, its sub-entries and theirs). An empty menu is the automatic one.

let menuSeq = 0;
const newKey = () => `m${++menuSeq}`;

// keys of the form's own (_key, never sent) follow an entry that moves
// an entry with its React key, its children too
export type MenuDraft = Omit<MenuItem, "children"> & { _key?: string; children?: MenuDraft[] };

export const menuWithKeys = (menu: MenuItem[] | null | undefined): MenuDraft[] => (menu || []).map((it) => ({ ...it, _key: newKey(), children: menuWithKeys(it.children) }));
export const menuWithoutKeys = (menu: MenuDraft[] | null | undefined): MenuItem[] =>
  (menu || []).map(({ _key, children, sameColumn, ...it }) => ({
    ...it,
    ...(sameColumn ? { sameColumn: true } : {}),
    ...(children?.length ? { children: menuWithoutKeys(children) } : {}),
  }));

// the last level (the third one) always opens something
const LAST_DEPTH = 2;

const move = (list: MenuDraft[], i: number, d: number) => {
  const j = i + d;
  if (j < 0 || j >= list.length) return list;
  const next = [...list];
  [next[i], next[j]] = [next[j], next[i]];
  return next;
};

interface EntryFieldsProps {
  item: MenuDraft;
  depth?: number;
  catOptions: CatOption[];
  tagOptions: SelectOption<string>[];
  onChange: (patch: Partial<MenuDraft>) => void;
}

const EntryFields = ({ item, depth = 0, catOptions, tagOptions, onChange }: EntryFieldsProps) => {
  const { t } = useI18n();
  const [picking, setPicking] = useState(false);
  const types = ["category", "tag", "page", "link", ...(depth < LAST_DEPTH ? [""] : [])];
  // the storefront shows the category's own name (not its path)
  const catName = catOptions.find((o) => o.value === String(item.id))?.name?.split(" › ").pop();
  const setType = (type: string) => onChange({ type, id: 0, slug: "", url: type === "link" ? "/" : "" });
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
      {depth < LAST_DEPTH && !item.type && <p className="muted small menu-entry-hint">{t("menu.noneHint")}</p>}
    </div>
  );
};

const entrySummary = (item: MenuDraft, catOptions: CatOption[], t: (key: string, vars?: Vars) => string) => {
  if (item.label) return item.label;
  if (item.type === "category") return catOptions.find((o) => o.value === String(item.id))?.name?.split(" › ").pop() || t("menu.types.category");
  return t(`menu.types.${item.type || "none"}`);
};

// ChildList edits the sub-entries of an entry (depth 1) or of a sub-entry
// (depth 2, the third and last level).
interface ChildListProps {
  items: MenuDraft[];
  depth: number;
  catOptions: CatOption[];
  tagOptions: SelectOption<string>[];
  onChange: (items: MenuDraft[]) => void;
}

const ChildList = ({ items, depth, catOptions, tagOptions, onChange }: ChildListProps) => {
  const { t } = useI18n();
  const set = (k: number, patch: Partial<MenuDraft>) => onChange(items.map((x, j) => (j === k ? { ...x, ...patch } : x)));
  return (
    <div className={`stack menu-children menu-depth-${depth}`}>
      <h3 className="small">{t(depth === 1 ? "menu.children" : "menu.grandChildren")}</h3>
      {items.length === 0 && <p className="muted small">{t(depth === 1 ? "menu.noChildren" : "menu.noGrandChildren")}</p>}
      {items.map((c, k) => (
        <div key={c._key} className="menu-child">
          <EntryFields item={c} depth={depth} catOptions={catOptions} tagOptions={tagOptions} onChange={(p) => set(k, p)} />
          <span className="row menu-child-actions">
            <button type="button" className="icon-btn" onClick={() => onChange(move(items, k, -1))} disabled={k === 0} aria-label={t("menu.up")}>
              <FiArrowUp aria-hidden="true" />
            </button>
            <button type="button" className="icon-btn" onClick={() => onChange(move(items, k, 1))} disabled={k === items.length - 1} aria-label={t("menu.down")}>
              <FiArrowDown aria-hidden="true" />
            </button>
            <button type="button" className="icon-btn danger" onClick={() => onChange(items.filter((_, j) => j !== k))} aria-label={t("menu.remove")}>
              <FiTrash2 aria-hidden="true" />
            </button>
          </span>
          {/* on a row of its own: in the fields' column it would squeeze them */}
          {depth === 1 && k > 0 && (
            <div className="menu-child-column">
              <Toggle
                checked={!!c.sameColumn}
                onChange={(sameColumn) => set(k, { sameColumn })}
                label={t("menu.sameColumn")}
                hint={t("menu.sameColumnHint")}
              />
            </div>
          )}
          {depth < LAST_DEPTH && (
            <ChildList items={c.children || []} depth={depth + 1} catOptions={catOptions} tagOptions={tagOptions} onChange={(children) => set(k, { children })} />
          )}
        </div>
      ))}
      <div>
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() => onChange([...items, { type: "category", id: 0, label: "", children: [], _key: newKey() }])}
        >
          <FiPlus aria-hidden="true" /> {t(depth === 1 ? "menu.addChild" : "menu.addGrandChild")}
        </button>
      </div>
    </div>
  );
};

const MenuEditor = ({ menu, onChange, catOptions, productCats }: { menu: MenuDraft[] | null; onChange: (menu: MenuDraft[]) => void; catOptions: CatOption[]; productCats: Term[] }) => {
  const { t } = useI18n();
  const [open, setOpen] = useState(() => new Set());
  const { data: tags } = useAsync(async () => asArray((await api.get<Term[]>("/v1/admin/tags/")).data), [], []);
  const tagOptions = (tags || []).map((x) => ({ value: x.slug, label: `${x.name} (${x.count ?? 0})` }));
  const items = menu || [];
  const setItem = (i: number, patch: Partial<MenuDraft>) => onChange(items.map((x, j) => (j === i ? { ...x, ...patch } : x)));
  const setChildren = (i: number, children: MenuDraft[]) => setItem(i, { children });
  const toggle = (key?: string) =>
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
  // categories with their sub-categories (and theirs), contact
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
          children: cats
            .filter((x) => Number(x.parent) === Number(c.id))
            .map((x) => ({
              type: "category",
              id: x.id,
              label: "",
              children: cats.filter((y) => Number(y.parent) === Number(x.id)).map((y) => ({ type: "category", id: y.id, label: "" })),
            })),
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
                <ChildList items={children} depth={1} catOptions={catOptions} tagOptions={tagOptions} onChange={(next) => setChildren(i, next)} />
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
