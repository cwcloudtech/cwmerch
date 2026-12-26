import type { IconType } from "react-icons";
import { type ReactNode, useCallback, useEffect, useRef, useState } from "react";
import { FiCode, FiColumns, FiEdit3, FiGrid, FiImage, FiLink, FiList, FiPlus, FiRefreshCw, FiRotateCcw, FiRotateCw, FiTrash2, FiX } from "react-icons/fi";
import { MdFormatListNumbered, MdFormatQuote, MdFormatClear, MdLinkOff, MdHorizontalRule } from "react-icons/md";
import { useI18n } from "../i18n/I18nContext";
import { type PickOptions, useMediaPicker } from "./MediaPicker";
import { Modal, TextField } from "./ui";
import Select from "./Select";
import CodeEditor from "./code/CodeEditor";
import RefPicker from "./RefPicker";
import {
  ALIGNS,
  GALLERY_COLUMNS,
  GAPS,
  IMG_SIZES,
  MEDIA_WIDTHS,
  RADII,
  SPACES,
  VALIGNS,
  alignClasses,
  columnClasses,
  ensureFigure,
  galleryHTML,
  galleryItemHTML,
  galleryOf,
  gapClasses,
  imageFigure,
  insertBlock,
  linkOf,
  mediaTextHTML,
  mediaTextOf,
  mediaWidth,
  oneOf,
  radiusClasses,
  setMediaWidth,
  setOne,
  sizeClasses,
  spaceClasses,
  valignClasses,
} from "../lib/contentBlocks";
import type { Image } from "../api/types";

interface LinkDraft {
  href: string;
  text?: string;
}
// What the block toolbar edits.
interface Selected {
  img: HTMLImageElement | null;
  gallery: HTMLElement | null;
  mediaText: HTMLElement | null;
}

// ContentEditor edits a page or an article as it is laid out: unlike the
// Quill editor, the columns, accordions, galleries, classes and styles of the
// page are kept (the HTML itself is edited), with an HTML tab for the source.
// Nothing is propagated until the user really edits.
const BLOCKS = ["p", "h2", "h3", "h4"];

interface LinkModalProps {
  initial: LinkDraft;
  onClose: () => void;
  onPick: (link: LinkDraft) => void;
}

const LinkModal = ({ initial, onClose, onPick }: LinkModalProps) => {
  const { t } = useI18n();
  const [url, setUrl] = useState(initial.href || "");
  const [text, setText] = useState<string>(initial.text || "");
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
          if (e.key === "Enter" && e.target instanceof HTMLInputElement) {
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
              setUrl(r.path || "");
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

// Choice is a small labelled select of the block toolbar.
type Option = [value: string, label: string];
interface ChoiceProps {
  label: string;
  value: string | number;
  onChange: (value: string) => void;
  options: Option[];
}

const Choice = ({ label, value, onChange, options }: ChoiceProps) => (
  <label className="content-editor-choice">
    <span className="small muted">{label}</span>
    <Select className="input input-sm" aria-label={label} value={String(value)} onChange={onChange}>
      {options.map(([v, text]) => (
        <option key={v} value={v}>
          {text}
        </option>
      ))}
    </Select>
  </label>
);

// BlockBar edits the selected image (size, alignment, margins, corners,
// caption, link, file, alternative text), gallery (columns, spacing, crop,
// images) or image + text (side, width, vertical alignment), without HTML.
interface BlockBarProps {
  sel: Selected;
  root: HTMLElement;
  E: (k: string) => string;
  change: (fn: () => void) => void;
  select: (target: HTMLElement | null) => void;
  replaceImage: (img: HTMLImageElement) => void;
  pickMedia: (opts: PickOptions) => Promise<Image[]>;
  onLink: (img: HTMLImageElement | null) => void;
}

const BlockBar = ({ sel, root, E, change, select, replaceImage, pickMedia, onLink }: BlockBarProps) => {
  const { img, gallery, mediaText } = sel;
  const lone = img && !gallery && !mediaText;
  const fig = lone ? imageFigure(img, root) : null;
  const custom = !!fig?.classList.contains("is-resized");
  const size = custom ? "custom" : oneOf(fig, sizeClasses);
  const caption = fig?.querySelector("figcaption");
  const onFig = (fn: (figure: HTMLElement) => void) => change(() => img && fn(ensureFigure(img, root)));
  const mtImg = mediaText?.querySelector<HTMLImageElement>(".wp-block-media-text__media img");
  const edited = img || mtImg;
  const remove = () =>
    change(() => {
      if (img && lone) (fig || linkOf(img) || img).remove();
      else if (gallery && img) img.closest("figure")?.remove();
      select(null);
    });
  return (
    <div className="content-editor-img" role="group" aria-label={E(lone ? "imageSettings" : gallery ? "gallerySettings" : "mediaTextSettings")}>
      {img && lone && (
        <>
          <Choice
            label={E("size")}
            value={size}
            onChange={(v) =>
              onFig((f) => {
                setOne(f, sizeClasses, v === "custom" ? "" : v);
                if (v === "custom") {
                  f.classList.add("is-resized");
                  if (!img.style.width) img.style.width = `${Math.min(img.naturalWidth || 400, 600)}px`;
                } else {
                  f.classList.remove("is-resized");
                  img.style.removeProperty("width");
                  if (!img.getAttribute("style")) img.removeAttribute("style");
                }
              })
            }
            options={[["", E("sizes.original")], ...IMG_SIZES.map((x): Option => [x, E(`sizes.${x}`)]), ["custom", E("sizes.custom")]]}
          />
          {custom && (
            <label className="content-editor-choice">
              <span className="small muted">{E("width")}</span>
              <input
                className="input input-sm content-editor-px"
                type="number"
                min="40"
                max="2000"
                step="10"
                value={parseInt(img.style.width, 10) || ""}
                onChange={(e) => change(() => (img.style.width = `${Math.max(40, Math.min(2000, Number(e.target.value) || 40))}px`))}
              />
            </label>
          )}
          <Choice label={E("align")} value={oneOf(fig, alignClasses)} onChange={(v) => onFig((f) => setOne(f, alignClasses, v))} options={[["", E("aligns.none")], ...ALIGNS.map((x): Option => [x, E(`aligns.${x}`)])]} />
          <Choice label={E("space")} value={oneOf(fig, spaceClasses) || "m"} onChange={(v) => onFig((f) => setOne(f, spaceClasses, v))} options={SPACES.map((x): Option => [x, E(`spaces.${x}`)])} />
          <Choice label={E("radius")} value={oneOf(fig, radiusClasses)} onChange={(v) => onFig((f) => setOne(f, radiusClasses, v))} options={[["", E("radii.none")], ...RADII.map((x): Option => [x, E(`radii.${x}`)])]} />
          <button
            type="button"
            className={`btn btn-secondary btn-sm ${caption ? "is-active" : ""}`}
            aria-pressed={!!caption}
            onClick={() =>
              onFig((f) => {
                const c = f.querySelector("figcaption");
                if (c) c.remove();
                else {
                  const el = document.createElement("figcaption");
                  el.className = "wp-element-caption";
                  el.textContent = E("captionPlaceholder");
                  f.appendChild(el);
                }
              })
            }
          >
            {E(caption ? "captionRemove" : "captionAdd")}
          </button>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => onLink(img)}>
            <FiLink aria-hidden="true" /> {E(linkOf(img) ? "imageLinkEdit" : "imageLink")}
          </button>
          {linkOf(img) && (
            <button type="button" className="link-btn small" onClick={() => change(() => linkOf(img)?.replaceWith(img))}>
              {E("unlink")}
            </button>
          )}
        </>
      )}
      {gallery && (
        <>
          <Choice
            label={E("columns")}
            value={String(oneOf(gallery, columnClasses) || 3)}
            onChange={(v) => change(() => setOne(gallery, columnClasses, v))}
            options={GALLERY_COLUMNS.map((n): Option => [String(n), String(n)])}
          />
          <Choice label={E("gap")} value={oneOf(gallery, gapClasses) || "m"} onChange={(v) => change(() => setOne(gallery, gapClasses, v))} options={GAPS.map((x): Option => [x, E(`spaces.${x}`)])} />
          <Choice
            label={E("crop")}
            value={gallery.classList.contains("is-cropped") ? "1" : "0"}
            onChange={(v) => change(() => gallery.classList.toggle("is-cropped", v === "1"))}
            options={[
              ["1", E("cropSquare")],
              ["0", E("cropNone")],
            ]}
          />
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={async () => {
              const items = await pickMedia({ multiple: true, title: E("galleryPick") });
              if (items.length) change(() => gallery.insertAdjacentHTML("beforeend", items.map(galleryItemHTML).join("")));
            }}
          >
            <FiPlus aria-hidden="true" /> {E("galleryAdd")}
          </button>
        </>
      )}
      {mediaText && (
        <>
          <Choice
            label={E("mediaSide")}
            value={mediaText.classList.contains("has-media-on-the-right") ? "right" : "left"}
            onChange={(v) =>
              change(() => {
                const pct = mediaWidth(mediaText);
                mediaText.classList.toggle("has-media-on-the-right", v === "right");
                setMediaWidth(mediaText, pct);
              })
            }
            options={[
              ["left", E("aligns.left")],
              ["right", E("aligns.right")],
            ]}
          />
          <Choice label={E("mediaWidth")} value={String(mediaWidth(mediaText))} onChange={(v) => change(() => setMediaWidth(mediaText, Number(v)))} options={MEDIA_WIDTHS.map((n): Option => [String(n), `${n} %`])} />
          <Choice label={E("valign")} value={oneOf(mediaText, valignClasses) || "top"} onChange={(v) => change(() => setOne(mediaText, valignClasses, v))} options={VALIGNS.map((x): Option => [x, E(`valigns.${x}`)])} />
        </>
      )}
      {edited && (
        <>
          <label className="content-editor-choice grow">
            <span className="small muted">{E("alt")}</span>
            <input className="input input-sm" value={edited.getAttribute("alt") || ""} onChange={(e) => change(() => edited.setAttribute("alt", e.target.value))} />
          </label>
          <button type="button" className="btn btn-secondary btn-sm" onClick={() => replaceImage(edited)}>
            <FiRefreshCw aria-hidden="true" /> {E("replaceImage")}
          </button>
        </>
      )}
      {(lone || (gallery && img)) && (
        <button type="button" className="btn btn-secondary btn-sm" onClick={remove}>
          <FiTrash2 aria-hidden="true" /> {E("removeImage")}
        </button>
      )}
      {(gallery || mediaText) && (
        <button
          type="button"
          className="btn btn-secondary btn-sm"
          onClick={() =>
            change(() => {
              (gallery || mediaText)?.remove();
              select(null);
            })
          }
        >
          <FiTrash2 aria-hidden="true" /> {E(gallery ? "galleryRemove" : "mediaTextRemove")}
        </button>
      )}
    </div>
  );
};

interface BtnProps {
  icon?: IconType;
  text: string;
  name?: string;
  arg?: string;
  onClick?: () => void;
  label?: ReactNode;
}

const ContentEditor = ({ label, value, onChange, minHeight = 420 }: { label: string; value: string; onChange: (html: string) => void; minHeight?: number }) => {
  const { t } = useI18n();
  const [mode, setMode] = useState("visual");
  const box = useRef<HTMLDivElement>(null);
  const last = useRef<string | null>(null); // the HTML the canvas shows
  const range = useRef<Range | null>(null);
  const [link, setLink] = useState<(LinkDraft & { a: HTMLAnchorElement | null }) | null>(null);
  const [sel, setSel] = useState<Selected | null>(null); // {img, gallery, mediaText}: what the block toolbar edits
  const [, setTick] = useState(0);
  const bump = () => setTick((x) => x + 1);
  const [imgLink, setImgLink] = useState<HTMLImageElement | null>(null); // the image a link is being set on

  // the canvas is only rewritten when the value changes from outside
  useEffect(() => {
    if (mode === "visual" && box.current && value !== last.current) {
      box.current.innerHTML = value || "";
      last.current = value;
      setSel(null);
    }
  }, [value, mode]);

  const emit = useCallback(() => {
    if (!box.current) return;
    const clone = box.current.cloneNode(true) as HTMLElement;
    clone.querySelectorAll(".is-selected-img, .is-selected-block").forEach((el) => {
      el.classList.remove("is-selected-img", "is-selected-block");
      if (!el.getAttribute("class")) el.removeAttribute("class");
    });
    clone.querySelectorAll('[class=""]').forEach((el) => el.removeAttribute("class"));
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
    box.current?.focus();
    const s = window.getSelection();
    if (range.current && box.current?.contains(range.current.startContainer)) {
      s?.removeAllRanges();
      s?.addRange(range.current);
    }
  };
  const cmd = (name: string, arg?: string) => {
    restore();
    document.execCommand("styleWithCSS", false, "false");
    document.execCommand(name, false, arg);
    keepRange();
    emit();
  };
  // select: the image clicked, and the gallery or image + text block it is in.
  const select = (target: HTMLElement | null) => {
    const root = box.current;
    if (!root) return;
    root.querySelectorAll(".is-selected-img, .is-selected-block").forEach((x) => x.classList.remove("is-selected-img", "is-selected-block"));
    const img = target instanceof HTMLImageElement ? target : null;
    const gallery = target ? galleryOf(target, root) : null;
    const mediaText = target ? mediaTextOf(target, root) : null;
    if (img) img.classList.add("is-selected-img");
    (gallery || mediaText)?.classList.add("is-selected-block");
    setSel(img || gallery || mediaText ? { img, gallery, mediaText } : null);
  };
  // change applies a DOM change of the block toolbar and saves it
  const change = (fn: () => void) => {
    fn();
    emit();
    bump();
  };
  const [pickMedia, picker] = useMediaPicker();
  // pickImage inserts images chosen in the media library (or uploaded there).
  const pickImage = async () => {
    keepRange();
    const items = await pickMedia({ multiple: true });
    if (!items.length) return;
    const html = items
      .map((m) => {
        const el = document.createElement("img");
        el.src = m.src;
        el.alt = m.alt || "";
        if (m.id) el.className = `wp-image-${m.id}`;
        return el.outerHTML;
      })
      .join("");
    cmd("insertHTML", html);
  };
  const addGallery = async () => {
    keepRange();
    const items = await pickMedia({ multiple: true, title: E("galleryPick") });
    if (!items.length || !box.current) return;
    const el = insertBlock(box.current, range.current, galleryHTML(items, Math.min(3, Math.max(2, items.length))));
    emit();
    select(el);
  };
  const addMediaText = async () => {
    keepRange();
    const [m] = await pickMedia({ title: E("mediaTextPick") });
    if (!m || !box.current) return;
    const el = insertBlock(box.current, range.current, mediaTextHTML(m, E("mediaTextPlaceholder")));
    emit();
    select(el);
  };
  // replaceImage swaps an image's file, keeping its place and settings
  const replaceImage = async (img: HTMLImageElement) => {
    const [m] = await pickMedia({ title: E("replaceImage") });
    if (!m) return;
    change(() => {
      img.setAttribute("src", m.src);
      img.removeAttribute("srcset"); // WordPress' resized copies of the former one
      img.removeAttribute("sizes");
      if (!img.getAttribute("alt") && m.alt) img.setAttribute("alt", m.alt);
      [...img.classList].filter((c) => /^wp-image-\d+$/.test(c)).forEach((c) => img.classList.remove(c));
      if (m.id) img.classList.add(`wp-image-${m.id}`);
    });
  };
  const applyImageLink = ({ href }: LinkDraft) => {
    const img = imgLink;
    if (!img) return;
    setImgLink(null);
    change(() => {
      const a = linkOf(img);
      if (a) {
        a.setAttribute("href", href);
        return;
      }
      const el = document.createElement("a");
      el.setAttribute("href", href);
      img.replaceWith(el);
      el.appendChild(img);
    });
  };
  const openLink = () => {
    keepRange();
    const node = range.current?.startContainer;
    const a = (node instanceof Element ? node : node?.parentElement)?.closest("a");
    const inside = a && box.current?.contains(a) ? a : null;
    setLink({ a: inside, href: inside?.getAttribute("href") || "", text: inside ? inside.textContent || "" : range.current?.toString() || "" });
  };
  const applyLink = ({ href, text = "" }: LinkDraft) => {
    const target = link;
    if (!target) return;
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
      const r = range.current && box.current?.contains(range.current.startContainer) ? range.current : null;
      if (r) {
        r.deleteContents();
        r.insertNode(el);
      } else {
        box.current?.appendChild(el);
      }
      const s = window.getSelection();
      s?.removeAllRanges();
      const after = document.createRange();
      after.setStartAfter(el);
      s?.addRange(after);
      keepRange();
      emit();
    }, 0);
  };

  const Btn = ({ icon: Icon, text, name, arg, onClick, label: shown }: BtnProps) => (
    <button type="button" className="icon-btn has-tooltip" aria-label={text} data-tooltip={text} onMouseDown={(e) => e.preventDefault()} onClick={onClick || (() => name && cmd(name, arg))}>
      {Icon ? <Icon aria-hidden="true" /> : shown}
    </button>
  );
  const E = (k: string) => t(`contentEditor.${k}`);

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
          <div className="content-editor-sticky">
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
            <Btn icon={FiGrid} text={E("gallery")} onClick={addGallery} />
            <Btn icon={FiColumns} text={E("mediaText")} onClick={addMediaText} />
            <Btn icon={MdHorizontalRule} text={E("separator")} name="insertHorizontalRule" />
            <Btn icon={MdFormatClear} text={E("clear")} name="removeFormat" />
            <Btn icon={FiRotateCcw} text={E("undo")} name="undo" />
            <Btn icon={FiRotateCw} text={E("redo")} name="redo" />
          </div>
          {sel && box.current && <BlockBar sel={sel} root={box.current} E={E} change={change} select={select} replaceImage={replaceImage} pickMedia={pickMedia} onLink={setImgLink} />}
          </div>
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
              const target = e.target as HTMLElement;
              if (target.closest("a")) e.preventDefault();
              select(target);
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
      {imgLink && <LinkModal initial={{ href: linkOf(imgLink)?.getAttribute("href") || "", text: imgLink.getAttribute("alt") || "" }} onClose={() => setImgLink(null)} onPick={applyImageLink} />}
      {picker}
    </div>
  );
};

export default ContentEditor;
