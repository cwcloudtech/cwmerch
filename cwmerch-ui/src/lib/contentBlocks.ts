// The visual page editor's image blocks (since 1.4.155), written in
// WordPress' own markup so a WordPress still running on the database shows
// them too, plus cwmerch's classes styled by CSS variables (see global.css,
// "Images, galleries and image + text in a page"):
//   - an image: <figure class="wp-block-image cwmerch-img size-medium
//     alignleft cwmerch-space-l cwmerch-radius-m"><a?><img></a?>
//     <figcaption class="wp-element-caption">…</figcaption></figure>
//     (a free width: is-resized + the image's style="width:320px");
//   - a gallery: <figure class="wp-block-gallery has-nested-images columns-3
//     is-cropped cwmerch-gallery cwmerch-gap-m"> holding one
//     <figure class="wp-block-image"> per image;
//   - an image beside a text: <div class="wp-block-media-text cwmerch-media-text
//     is-stacked-on-mobile is-vertically-aligned-center [has-media-on-the-right]"
//     style="grid-template-columns:40% auto"> with its
//     <figure class="wp-block-media-text__media"> and
//     <div class="wp-block-media-text__content">.

export const IMG_SIZES = ["small", "medium", "large", "full"];
export const ALIGNS = ["left", "center", "right"];
export const SPACES = ["0", "s", "m", "l"];
export const RADII = ["s", "m", "l", "round"];
export const GALLERY_COLUMNS = [2, 3, 4, 5];
export const GAPS = ["s", "m", "l"];
export const MEDIA_WIDTHS = [30, 40, 50, 60, 70];
export const VALIGNS = ["top", "center", "bottom"];

type Names = Record<string, string>;
// An image of the library, as the blocks write it.
export interface BlockImage {
  id?: number | string;
  src: string;
  alt?: string;
}

const esc = (v: unknown) => String(v ?? "").replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

const within = (el: Element | null | undefined, root: HTMLElement, selector: string) => {
  const found = el?.closest?.<HTMLElement>(selector);
  return found && root.contains(found) && found !== root ? found : null;
};
export const galleryOf = (el: Element | null | undefined, root: HTMLElement) => within(el, root, ".wp-block-gallery");
export const mediaTextOf = (el: Element | null | undefined, root: HTMLElement) => within(el, root, ".wp-block-media-text");

// imageFigure is the figure holding only this image (not a gallery's, nor an
// image + text's), or null.
export const imageFigure = (img: Element, root: HTMLElement) => {
  const f = within(img, root, "figure");
  if (!f || galleryOf(img, root) || mediaTextOf(img, root)) return null;
  return f.querySelectorAll("img").length === 1 ? f : null;
};

// topBlock is the canvas' direct child holding a node.
export const topBlock = (node: Node, root: HTMLElement): HTMLElement | null => {
  let n: Node | null = node;
  while (n && n.parentNode !== root) n = n.parentNode;
  return n && n.parentNode === root ? (n as HTMLElement) : null;
};

// linkOf is the link holding only the image (its text is the image).
export const linkOf = (img: Element) => {
  const a = img.parentElement;
  return a?.tagName === "A" && a.children.length === 1 && !a.textContent?.trim() ? (a as HTMLAnchorElement) : null;
};

// ensureFigure wraps an image in its figure (before the paragraph it was in,
// or in its place when the paragraph only held it) and answers the figure.
export const ensureFigure = (img: Element, root: HTMLElement) => {
  let f = imageFigure(img, root);
  if (f) {
    f.classList.add("wp-block-image", "cwmerch-img");
    return f;
  }
  const unit = linkOf(img) || img;
  f = document.createElement("figure");
  f.className = "wp-block-image cwmerch-img";
  const block = topBlock(unit, root);
  if (block && block !== unit) {
    const alone = block.tagName === "P" && !block.textContent?.trim() && block.querySelectorAll("img").length === 1;
    if (alone) block.replaceWith(f);
    else block.parentNode?.insertBefore(f, block);
    f.appendChild(unit);
    return f;
  }
  unit.replaceWith(f);
  f.appendChild(unit);
  return f;
};

// setOne keeps one class of a group (values mapped to class names): value ""
// removes them all.
export const setOne = (el: Element, names: Names, value: string | number) => {
  Object.values(names).forEach((c) => el.classList.remove(c));
  if (value && names[value]) el.classList.add(names[value]);
};
export const oneOf = (el: Element | null | undefined, names: Names) => Object.keys(names).find((k) => el?.classList.contains(names[k])) || "";

export const sizeClasses = Object.fromEntries(IMG_SIZES.map((s) => [s, `size-${s}`]));
export const alignClasses = Object.fromEntries(ALIGNS.map((a) => [a, `align${a}`]));
export const spaceClasses: Names = { 0: "cwmerch-space-0", s: "cwmerch-space-s", l: "cwmerch-space-l" }; // m: the default
export const radiusClasses: Names = { s: "cwmerch-radius-s", m: "cwmerch-radius-m", l: "cwmerch-radius-l", round: "is-style-rounded" };
export const columnClasses = Object.fromEntries(GALLERY_COLUMNS.map((n) => [n, `columns-${n}`]));
export const gapClasses: Names = { s: "cwmerch-gap-s", l: "cwmerch-gap-l" }; // m: the default
export const valignClasses = Object.fromEntries(VALIGNS.map((v) => [v, `is-vertically-aligned-${v}`]));

const imgTag = (m: BlockImage) => `<img src="${esc(m.src)}" alt="${esc(m.alt || "")}"${m.id ? ` class="wp-image-${Number(m.id)}"` : ""}>`;

export const galleryHTML = (items: BlockImage[], columns = 3) =>
  `<figure class="wp-block-gallery has-nested-images columns-${columns} is-cropped cwmerch-gallery">${items
    .map((m) => `<figure class="wp-block-image size-large">${imgTag(m)}</figure>`)
    .join("")}</figure>`;

export const galleryItemHTML = (m: BlockImage) => `<figure class="wp-block-image size-large">${imgTag(m)}</figure>`;

export const mediaTextHTML = (m: BlockImage, text: string) =>
  `<div class="wp-block-media-text is-stacked-on-mobile is-vertically-aligned-center cwmerch-media-text" style="grid-template-columns:50% auto">` +
  `<figure class="wp-block-media-text__media">${imgTag(m)}</figure>` +
  `<div class="wp-block-media-text__content"><p>${esc(text)}</p></div></div>`;

// mediaWidth is an image + text's image width (%), from its grid columns.
export const mediaWidth = (block: HTMLElement) => {
  const cols = block.style.gridTemplateColumns || "";
  const m = cols.match(/(\d+(?:\.\d+)?)%/);
  return m ? Math.round(Number(m[1])) : 50;
};
export const setMediaWidth = (block: HTMLElement, pct: number) => {
  const right = block.classList.contains("has-media-on-the-right");
  block.style.gridTemplateColumns = right ? `auto ${pct}%` : `${pct}% auto`;
};

// insertBlock puts HTML after the block holding the caret (at the end when
// there is none) followed by an empty paragraph to go on typing; answers the
// inserted element.
export const insertBlock = (root: HTMLElement, range: Range | null | undefined, html: string) => {
  const tpl = document.createElement("template");
  tpl.innerHTML = html;
  const el = tpl.content.firstElementChild as HTMLElement;
  const at = range && root.contains(range.startContainer) ? topBlock(range.startContainer, root) : null;
  if (at) at.after(el);
  else root.appendChild(el);
  if (!el.nextElementSibling) {
    const p = document.createElement("p");
    p.appendChild(document.createElement("br"));
    el.after(p);
  }
  return el;
};
