import { type ReactNode, useEffect, useId, useMemo, useRef, useState } from "react";
import ReactQuill from "react-quill";
import "react-quill/dist/quill.snow.css";
import { FiCode, FiEdit3 } from "react-icons/fi";
import { useMediaPicker } from "./MediaPicker";
import { useI18n } from "../i18n/I18nContext";

// HTML Quill can't represent: editing it visually would drop it (layout
// blocks, classes/styles, tables, embeds, WordPress shortcodes...).
const RICH_HTML = /<(div|span|table|thead|tbody|tr|td|th|iframe|video|audio|figure|figcaption|section|article|style|script|form|input|button|hr|details|summary)\b|\sclass=|\sstyle=|\[[a-z_][\w-]*(?:\s[^\]]*)?\]/i;

export const needsHtmlMode = (html: string | null | undefined) => RICH_HTML.test(html || "");

// Quill's empty document.
const isEmptyQuill = (html: string) => !html || /^<p>(<br>)?<\/p>$/.test(html.trim());

// RichTextEditor edits HTML like the comwork-cloud-ui email editor (Quill),
// with an "HTML" tab to edit the source directly. Only the user's own edits are
// propagated: loading a value never rewrites it, and HTML Quill would mangle
// opens in the HTML tab.
interface RichTextEditorProps {
  label: string;
  hint?: ReactNode;
  value: string | null;
  onChange: (html: string) => void;
  minHeight?: number;
}

const RichTextEditor = ({ label, hint, value, onChange, minHeight = 220 }: RichTextEditorProps) => {
  const { t } = useI18n();
  const id = useId();
  const quillRef = useRef<ReactQuill>(null);
  const [pickMedia, picker] = useMediaPicker();
  const pickRef = useRef(pickMedia);
  pickRef.current = pickMedia;
  const [mode, setMode] = useState(() => (needsHtmlMode(value) ? "html" : "visual"));
  const rich = needsHtmlMode(value);

  // A product loaded after mount with HTML Quill can't keep: switch to HTML.
  const lastRich = useRef(rich);
  useEffect(() => {
    if (rich && !lastRich.current) setMode("html");
    lastRich.current = rich;
  }, [rich]);

  const modules = useMemo(
    () => ({
      toolbar: {
        container: [
          [{ header: [2, 3, 4, false] }],
          ["bold", "italic", "underline", "strike"],
          ["link", "image"],
          [{ list: "ordered" }, { list: "bullet" }],
          ["blockquote", "code-block"],
          [{ color: [] }, { background: [] }],
          [{ align: [] }],
          ["clean"],
        ],
        handlers: {
          // Images come from the media library (chosen or uploaded there, never base64 in the text).
          image() {
            const editor = quillRef.current?.getEditor();
            const range = editor?.getSelection(true);
            pickRef.current({ multiple: true }).then((items) => {
              const ed = quillRef.current?.getEditor();
              if (!ed || !items.length) return;
              let at = range ? range.index : ed.getLength();
              for (const m of items) {
                ed.insertEmbed(at, "image", m.src, "user");
                at += 1;
              }
              ed.setSelection(at, 0, "user");
            });
          },
        },
      },
      clipboard: { matchVisual: false },
    }),
    []
  );

  return (
    <div className="field rich-editor">
      <div className="rich-editor-head">
        <label className="field-label" htmlFor={mode === "html" ? id : undefined}>
          {label}
        </label>
        <div className="rich-editor-tabs" role="tablist" aria-label={label}>
          <button type="button" role="tab" aria-selected={mode === "visual"} className={mode === "visual" ? "is-active" : ""} onClick={() => setMode("visual")}>
            <FiEdit3 aria-hidden="true" /> {t("editor.visual")}
          </button>
          <button type="button" role="tab" aria-selected={mode === "html"} className={mode === "html" ? "is-active" : ""} onClick={() => setMode("html")}>
            <FiCode aria-hidden="true" /> {t("editor.html")}
          </button>
        </div>
      </div>
      {mode === "visual" && rich && <p className="notice notice-warning small">{t("editor.richWarning")}</p>}
      {mode === "visual" ? (
        <div className="rich-editor-quill" style={{ "--rich-min-height": `${minHeight}px` }}>
          <ReactQuill
            ref={quillRef}
            theme="snow"
            value={value || ""}
            modules={modules}
            onChange={(html, _delta, source) => {
              if (source !== "user") return;
              onChange(isEmptyQuill(html) ? "" : html);
            }}
          />
        </div>
      ) : (
        <textarea id={id} className="input mono-area rich-editor-source" value={value || ""} onChange={(e) => onChange(e.target.value)} rows={Math.max(6, Math.round(minHeight / 22))} spellCheck={false} />
      )}
      {hint && <p className="hint">{hint}</p>}
      {picker}
    </div>
  );
};

export default RichTextEditor;
