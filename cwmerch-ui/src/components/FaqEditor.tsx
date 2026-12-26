import type { Keyed } from "../lib/util";
import { FiArrowDown, FiArrowUp, FiPlus, FiTrash2 } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";
import RichTextEditor from "./RichTextEditor";
import { TextField, Toggle } from "./ui";
import type { FaqEntry } from "../lib/faq";

export type FaqItem = Keyed<FaqEntry>;

let nextKey = 1;
export const withKeys = (items: FaqItem[]): FaqItem[] => items.map((it) => ({ ...it, _key: it._key || nextKey++ }));
export const withoutKeys = (items: FaqItem[]) => items.map(({ _key, ...it }) => it);

// FaqEditor edits a page's questions and answers: add, edit, remove,
// reorder; each answer may be shown unfolded when the page opens.
const FaqEditor = ({ items, onChange }: { items: FaqItem[]; onChange: (items: FaqItem[]) => void }) => {
  const { t } = useI18n();
  const set = (i: number, patch: Partial<FaqItem>) => onChange(items.map((it, j) => (j === i ? { ...it, ...patch } : it)));
  const move = (i: number, d: number) => {
    const next = [...items];
    [next[i], next[i + d]] = [next[i + d], next[i]];
    onChange(next);
  };
  return (
    <div className="stack faq-editor">
      {items.length === 0 && <p className="muted">{t("faq.empty")}</p>}
      <ol className="plain-list stack">
        {items.map((it, i) => (
          <li key={it._key} className="card stack faq-editor-item">
            <TextField label={t("faq.questionN", { n: i + 1 })} value={it.question} onChange={(question) => set(i, { question })} maxLength={300} required />
            <RichTextEditor label={t("faq.answer")} value={it.answer} onChange={(answer) => set(i, { answer })} minHeight={100} />
            <div className="row wrap">
              <Toggle checked={!!it.open} onChange={(open) => set(i, { open })} label={t("faq.open")} />
              <span className="spacer" />
              <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={i === 0} aria-label={t("common.moveUp")}>
                <FiArrowUp aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={i === items.length - 1} aria-label={t("common.moveDown")}>
                <FiArrowDown aria-hidden="true" />
              </button>
              <button type="button" className="icon-btn danger" onClick={() => onChange(items.filter((_, j) => j !== i))} aria-label={t("faq.remove")}>
                <FiTrash2 aria-hidden="true" />
              </button>
            </div>
          </li>
        ))}
      </ol>
      <div>
        <button type="button" className="btn btn-secondary" onClick={() => onChange(withKeys([...items, { question: "", answer: "", open: false }]))}>
          <FiPlus aria-hidden="true" /> {t("faq.add")}
        </button>
      </div>
    </div>
  );
};

export default FaqEditor;
