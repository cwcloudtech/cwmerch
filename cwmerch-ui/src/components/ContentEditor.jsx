import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "react-toastify";
import { FiCode, FiEdit3, FiImage, FiLink, FiList, FiRotateCcw, FiRotateCw, FiTrash2, FiX } from "react-icons/fi";
import { MdFormatListNumbered, MdFormatQuote, MdFormatClear, MdLinkOff, MdHorizontalRule } from "react-icons/md";
import { api } from "../api/client";
import { useI18n } from "../i18n/I18nContext";
import { uploadMedia } from "./admin";
import { Modal, TextField } from "./ui";
import Select from "./Select";
import CodeEditor from "./code/CodeEditor";
import RefPicker from "./RefPicker";

// ContentEditor edits a page or an article as it is laid out: unlike the
// Quill editor, the columns, accordions, galleries, classes and styles of the
// page are kept (the HTML itself is edited), with an HTML tab for the source.
// Nothing is propagated until the user really edits.
const BLOCKS = ["p", "h2", "h3", "h4"];

const LinkModal = ({ initial, onClose, onPick }) => {
  const { t } = useI18n();
  const [url, setUrl] = useState(initial.href || "");
  const [text, setText] = useState(initial.text || "");
  const [source, setSource] = useState("product");
  // not a <form>: the editor is inside the page's own
  const submit = () => {
    if (url.trim() && !/^\s*javascript:/i.test(url)) onPick({ href: url.trim(), text: text.trim() || url.trim() });
  };
  return (
    <Modal show title={t("contentEditor.link")} onClose={onClose}>
      <div
        className="stack"
        onKeyDown={(e) => {
          if (e.key === "Enter" && e.target.tagName === "INPUT") {
            e.preventDefault();
            if (e.target.type !== "search") submit();
          }
        }}
      >
        <TextField label={t("contentEditor.linkUrl")} value={url} onChange={setUrl} placeholder="https://… / /boutique" />
        <TextField label={t("contentEditor.linkText")} value={text} onChange={setText} />
        <fieldset className="fieldset stack">
          <legend>{t("contentEditor.linkTo")}</legend>
          <div className="row wrap">
            {["product", "category", "page", "post"].map((k) => (
              <button key={k} type="button" className={`chip ${source === k ? "is-active" : ""}`} aria-pressed={source === k} onClick={() => setSource(k)}>
                {t(`contentEditor.sources.${k}`)}
              </button>
            ))}
          </div>
          <RefPicker
            key={source}
            kind={source}
            onPick={(r) => {
              setUrl(r.path);
              setText((x) => x || r.name);
            }}
          />
        </fieldset>
        <div className="row end">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            <FiX aria-hidden="true" /> {t("common.cancel")}
          </button>
          <button type="button" className="btn btn-primary" onClick={submit} disabled={!url.trim()}>
            <FiLink aria-hidden="true" /> {t("contentEditor.insertLink")}
          </button>
        </div>
      </div>
    </Modal>
  );
};

const ContentEditor = ({ label, value, onChange, minHeight = 420 }) => {
  const { t, errMsg } = useI18n();
  const [mode, setMode] = useState("visual");
  const box = useRef(null);
  const last = useRef(null); // the HTML the canvas shows
  const range = useRef(null);
  const [link, setLink] = useState(null);
  const [img, setImg] = useState(null); // {el, alt}

  // the canvas is only rewritten when the value changes from outside
  useEffect(() => {
    if (mode === "visual" && box.current && value !== last.current) {
      box.current.innerHTML = value || "";
      last.current = value;
      setImg(null);
    }
  }, [value, mode]);

  const emit = useCallback(() => {
    const clone = box.current.cloneNode(true);
    clone.querySelectorAll(".is-selected-img").forEach((el) => {
      el.classList.remove("is-selected-img");
      if (!el.getAttribute("class")) el.removeAttribute("class");
    });
    const html = clone.innerHTML;
    if (html === last.current) return;
    last.current = html;
    onChange(html === "<br>" ? "" : html);
  }, [onChange]);

  const keepRange = () => {
    const s = window.getSelection();
    if (s?.rangeCount && box.current?.contains(s.anchorNode)) range.current = s.getRangeAt(0).cloneRange();
  };
  const restore = () => {
    box.current.focus();
    const s = window.getSelection();
    if (range.current && box.current.contains(range.current.startContainer)) {
      s.removeAllRanges();
      s.addRange(range.current);
    }
  };
  const cmd = (name, arg) => {
    restore();
    document.execCommand("styleWithCSS", false, false);
    document.execCommand(name, false, arg);
    keepRange();
    emit();
  };
  const selectImg = (el) => {
    box.current.querySelectorAll(".is-selected-img").forEach((x) => x.classList.remove("is-selected-img"));
    if (el) el.classList.add("is-selected-img");
    setImg(el ? { el, alt: el.getAttribute("alt") || "" } : null);
  };
  const pickImage = () => {
    keepRange();
    const input = document.createElement("input");
    input.type = "file";
    input.accept = "image/*";
    input.onchange = async () => {
      const file = input.files?.[0];
      if (!file) return;
      try {
        const { src } = await uploadMedia(api, file);
        const el = document.createElement("img");
        el.src = src;
        el.alt = "";
        cmd("insertHTML", el.outerHTML);
      } catch (err) {
        toast.error(errMsg(err));
      }
    };
    input.click();
  };
  const openLink = () => {
    keepRange();
    const node = range.current?.startContainer;
    const a = (node?.nodeType === 1 ? node : node?.parentElement)?.closest?.("a");
    const inside = a && box.current.contains(a) ? a : null;
    setLink({ a: inside, href: inside?.getAttribute("href") || "", text: inside ? inside.textContent : range.current?.toString() || "" });
  };
  const applyLink = ({ href, text }) => {
    const target = link;
    setLink(null);
    // after the modal gave the focus back
    setTimeout(() => {
      if (target.a) {
        target.a.setAttribute("href", href);
        if (text !== target.a.textContent && !target.a.querySelector("img")) target.a.textContent = text;
        emit();
        return;
      }
      if (range.current && !range.current.collapsed && text === target.text) {
        cmd("createLink", href);
        return;
      }
      const el = document.createElement("a");
      el.setAttribute("href", href);
      el.textContent = text;
      // not insertHTML: the browser would add inline styles to the link
      restore();
      const r = range.current && box.current.contains(range.current.startContainer) ? range.current : null;
      if (r) {
        r.deleteContents();
        r.insertNode(el);
      } else {
        box.current.appendChild(el);
      }
      const s = window.getSelection();
      s.removeAllRanges();
      const after = document.createRange();
      after.setStartAfter(el);
      s.addRange(after);
      keepRange();
      emit();
    }, 0);
  };

  const Btn = ({ icon: Icon, text, name, arg, onClick, label: shown }) => (
    <button type="button" className="icon-btn has-tooltip" aria-label={text} data-tooltip={text} onMouseDown={(e) => e.preventDefault()} onClick={onClick || (() => cmd(name, arg))}>
      {Icon ? <Icon aria-hidden="true" /> : shown}
    </button>
  );
  const E = (k) => t(`contentEditor.${k}`);

  return (
    <div className="field rich-editor content-editor">
      <div className="rich-editor-head">
        <span className="field-label">{label}</span>
        <div className="rich-editor-tabs" role="tablist" aria-label={label}>
          <button type="button" role="tab" aria-selected={mode === "visual"} className={mode === "visual" ? "is-active" : ""} onClick={() => mode !== "visual" && ((last.current = null), setMode("visual"))}>
            <FiEdit3 aria-hidden="true" /> {t("editor.visual")}
          </button>
          <button type="button" role="tab" aria-selected={mode === "html"} className={mode === "html" ? "is-active" : ""} onClick={() => setMode("html")}>
            <FiCode aria-hidden="true" /> {t("editor.html")}
          </button>
        </div>
      </div>
      {mode === "html" ? (
        <CodeEditor label={label} language="html" value={value || ""} onChange={(v) => v !== (value || "") && onChange(v)} height={`${minHeight + 60}px`} />
      ) : (
        <div className="content-editor-frame">
          <div className="content-editor-bar" role="toolbar" aria-label={label}>
            <Select className="input input-sm" aria-label={E("format")} value="" onChange={(v) => v && cmd("formatBlock", v)}>
              <option value="">{E("format")}</option>
              {BLOCKS.map((b) => (
                <option key={b} value={b}>
                  {E(`blocks.${b}`)}
                </option>
              ))}
            </Select>
            <Btn text={E("bold")} name="bold" label={<strong>B</strong>} />
            <Btn text={E("italic")} name="italic" label={<em>I</em>} />
            <Btn text={E("underline")} name="underline" label={<u>U</u>} />
            <Btn icon={FiList} text={E("bullets")} name="insertUnorderedList" />
            <Btn icon={MdFormatListNumbered} text={E("numbers")} name="insertOrderedList" />
            <Btn icon={MdFormatQuote} text={E("quote")} name="formatBlock" arg="blockquote" />
            <Btn icon={FiLink} text={E("link")} onClick={openLink} />
            <Btn icon={MdLinkOff} text={E("unlink")} name="unlink" />
            <Btn icon={FiImage} text={E("image")} onClick={pickImage} />
            <Btn icon={MdHorizontalRule} text={E("separator")} name="insertHorizontalRule" />
            <Btn icon={MdFormatClear} text={E("clear")} name="removeFormat" />
            <Btn icon={FiRotateCcw} text={E("undo")} name="undo" />
            <Btn icon={FiRotateCw} text={E("redo")} name="redo" />
          </div>
          {img && (
            <div className="content-editor-img">
              <label className="grow">
                <span className="small muted">{E("alt")}</span>
                <input
                  className="input input-sm"
                  value={img.alt}
                  onChange={(e) => {
                    img.el.setAttribute("alt", e.target.value);
                    setImg({ ...img, alt: e.target.value });
                    emit();
                  }}
                />
              </label>
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => {
                  img.el.remove();
                  setImg(null);
                  emit();
                }}
              >
                <FiTrash2 aria-hidden="true" /> {E("removeImage")}
              </button>
            </div>
          )}
          <div
            ref={box}
            className="content-editor-canvas rich-content wp-content"
            style={{ minHeight }}
            contentEditable
            suppressContentEditableWarning
            role="textbox"
            aria-multiline="true"
            aria-label={label}
            dir="auto"
            onFocus={() => document.execCommand("defaultParagraphSeparator", false, "p")}
            onInput={emit}
            onKeyUp={keepRange}
            onMouseUp={keepRange}
            onBlur={keepRange}
            onClick={(e) => {
              if (e.target.closest("a")) e.preventDefault();
              selectImg(e.target.tagName === "IMG" ? e.target : null);
            }}
            onPaste={(e) => {
              // no foreign styles, scripts or classes
              const html = e.clipboardData.getData("text/html");
              if (!html) return;
              e.preventDefault();
              const doc = new DOMParser().parseFromString(html, "text/html");
              doc.querySelectorAll("script,style,meta,link,title").forEach((x) => x.remove());
              doc.body.querySelectorAll("*").forEach((x) =>
                [...x.attributes].forEach((a) => !["href", "src", "alt", "colspan", "rowspan"].includes(a.name) && x.removeAttribute(a.name))
              );
              doc.body.querySelectorAll("span,font").forEach((x) => x.replaceWith(...x.childNodes));
              doc.body.querySelectorAll('[href^="javascript:"]').forEach((x) => x.removeAttribute("href"));
              document.execCommand("insertHTML", false, doc.body.innerHTML);
            }}
          />
        </div>
      )}
      {link && <LinkModal initial={link} onClose={() => setLink(null)} onPick={applyLink} />}
    </div>
  );
};

export default ContentEditor;
