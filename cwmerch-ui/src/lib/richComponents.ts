// Components usable in ANY HTML the shop shows (category / tag / product
// descriptions, pages, posts, announcements, FAQ answers…), named like
// cwcloud-website's ImgSlider and VideoPlayer:
//
//   <img-slider ratio="4/3" autoplay interval="5">
//     <img src="…" alt="Label of the photo">
//     <figure><img src="…" alt="…"><figcaption>Its caption</figcaption></figure>
//     <a href="/produit/x"><img src="…" alt="…"></a>
//   </img-slider>
//
//   <video-player url="https://youtu.be/XHJJE_b5DkA"></video-player>
//
// They're custom elements: the browser builds them wherever the HTML lands,
// with no React glue (the home banner uses the same <img-slider>). Their
// parts are plain elements with cwmerch-slider-* / cwmerch-video-* classes
// (global.css), restyled by the shop's custom CSS.
// Inside the admin's visual editor (contenteditable) they're left as written,
// so what the editor saves stays the tag and its images.

interface Labels {
  prev: string;
  next: string;
  goto: string;
  video: string;
}
const LABELS: Record<string, Labels> = {
  fr: { prev: "Précédent", next: "Suivant", goto: "Aller à la diapositive {i} sur {n}", video: "Vidéo" },
  ar: { prev: "السابق", next: "التالي", goto: "انتقل إلى الشريحة {i} من {n}", video: "فيديو" },
  en: { prev: "Previous", next: "Next", goto: "Go to slide {i} of {n}", video: "Video" },
};
const labels = () => LABELS[(document.documentElement.lang || "en").slice(0, 2)] || LABELS.en;

const inEditor = (el: HTMLElement) => el.isContentEditable || !!el.closest("[contenteditable]:not([contenteditable='false'])");

// ratioValue turns "4/3", "4:3", "16 / 9", "1" into a CSS aspect-ratio.
const ratioValue = (v?: string | null) => {
  const s = String(v || "").trim();
  if (!s) return "";
  if (s === "auto") return "auto";
  const m = s.match(/^(\d+(?:\.\d+)?)\s*(?:[/:]\s*(\d+(?:\.\d+)?))?$/);
  return m ? (m[2] ? `${m[1]} / ${m[2]}` : m[1]) : "";
};

// the home banner's arrows (react-icons FiChevronLeft / FiChevronRight)
const chevron = (back: boolean) =>
  `<svg class="flip-rtl" viewBox="0 0 24 24" width="1em" height="1em" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="${back ? "15 18 9 12 15 6" : "9 18 15 12 9 6"}"></polyline></svg>`;

const el = <K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, attrs: Record<string, string> = {}): HTMLElementTagNameMap[K] => {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  Object.entries(attrs).forEach(([k, v]) => e.setAttribute(k, v));
  return e;
};

// ---------------------------------------------------------------- ImgSlider

// ImgSlider is THE slider of the shop: the home banner (HeroSlider renders an
// <img-slider variant="hero">) and any <img-slider> written in a
// description. Each child element is a slide; the slides stay where they are
// (React may own them): they're stacked and the current one gets .is-active
// (a fade), the arrows and dots are added after them — the home banner's
// .hero-arrow / .hero-dot, plus cwmerch-slider-* classes.
const UI = "data-slider-ui";

export class ImgSlider extends HTMLElement {
  ready = false;
  current = 0;
  paused = false;
  touchX: number | null = null;
  tick: ReturnType<typeof setInterval> | undefined;
  mo: MutationObserver | undefined;
  prevBtn!: HTMLButtonElement;
  nextBtn!: HTMLButtonElement;
  dots!: HTMLDivElement;

  static get observedAttributes() {
    return ["ratio", "autoplay", "interval"];
  }

  connectedCallback() {
    if (this.ready || inEditor(this)) return;
    this.ready = true;
    this.current = 0;
    this.classList.add("cwmerch-slider");
    if (!this.hasAttribute("tabindex")) this.tabIndex = 0;
    if (!this.hasAttribute("role")) this.setAttribute("role", "region");
    this.setAttribute("aria-roledescription", "carousel");

    const L = labels();
    this.prevBtn = el("button", "cwmerch-slider-nav hero-arrow hero-prev cwmerch-slider-prev", { type: "button", "aria-label": L.prev, [UI]: "" });
    this.prevBtn.innerHTML = chevron(true);
    this.nextBtn = el("button", "cwmerch-slider-nav hero-arrow hero-next cwmerch-slider-next", { type: "button", "aria-label": L.next, [UI]: "" });
    this.nextBtn.innerHTML = chevron(false);
    this.dots = el("div", "cwmerch-slider-dots hero-dots", { [UI]: "" });
    this.prevBtn.addEventListener("click", () => this.go(this.current - 1));
    this.nextBtn.addEventListener("click", () => this.go(this.current + 1));

    this.addEventListener("keydown", (e) => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight" || (e.target as Element).closest?.("input, textarea, select")) return;
      e.preventDefault();
      this.go(this.current + ((e.key === "ArrowRight") !== this.rtl() ? 1 : -1));
    });
    this.addEventListener("touchstart", (e) => (this.touchX = e.touches[0].clientX), { passive: true });
    this.addEventListener("touchend", (e) => {
      if (this.touchX == null) return;
      const dx = e.changedTouches[0].clientX - this.touchX;
      this.touchX = null;
      // swiping towards the reading start goes forward
      if (Math.abs(dx) > 40) this.go(this.current + ((this.rtl() ? dx > 0 : dx < 0) ? 1 : -1));
    });
    const pause = (on: boolean) => () => (this.paused = on);
    this.addEventListener("mouseenter", pause(true));
    this.addEventListener("mouseleave", pause(false));
    this.addEventListener("focusin", pause(true));
    this.addEventListener("focusout", pause(false));

    // slides added / removed / re-classed by React: sync again
    this.mo = new MutationObserver((list) => {
      if (list.some((m) => m.type === "childList" ? [...m.addedNodes, ...m.removedNodes].some((n) => n.nodeType === 1 && !(n as Element).hasAttribute?.(UI)) : m.target.parentNode === this && !(m.target as Element).hasAttribute(UI) && !(m.target as Element).classList.contains("cwmerch-slider-slide"))) this.sync();
    });
    this.mo.observe(this, { childList: true, subtree: true, attributes: true, attributeFilter: ["class"] });
    this.sync();
    this.apply();
  }

  disconnectedCallback() {
    clearInterval(this.tick);
    this.mo?.disconnect();
    this.ready = false;
  }

  attributeChangedCallback() {
    if (this.ready) this.apply();
  }

  slides() {
    return [...this.children].filter((c) => !c.hasAttribute(UI));
  }

  rtl() {
    return getComputedStyle(this).direction === "rtl";
  }

  apply() {
    const r = ratioValue(this.getAttribute("ratio"));
    if (r && r !== "auto") this.style.setProperty("--slider-ratio", r);
    else this.style.removeProperty("--slider-ratio");
    this.classList.toggle("has-ratio", !!r && r !== "auto");
    clearInterval(this.tick);
    if (this.hasAttribute("autoplay") && !window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) {
      const ms = Math.max(2, Number(this.getAttribute("interval")) || 5) * 1000;
      this.tick = setInterval(() => !this.paused && !document.hidden && this.go(this.current + 1), ms);
    }
  }

  go(i: number) {
    const n = this.slides().length;
    if (!n) return;
    this.current = ((i % n) + n) % n;
    this.sync();
    this.dispatchEvent(new CustomEvent("slidechange", { detail: { index: this.current } }));
  }

  sync() {
    const slides = this.slides();
    const n = slides.length;
    if (this.current >= n) this.current = 0;
    const L = labels();
    slides.forEach((s, i) => {
      const on = i === this.current;
      if (!s.classList.contains("cwmerch-slider-slide")) s.classList.add("cwmerch-slider-slide");
      if (s.classList.contains("is-active") !== on) s.classList.toggle("is-active", on);
      if (s.getAttribute("aria-hidden") !== String(!on)) s.setAttribute("aria-hidden", String(!on));
    });
    this.classList.toggle("has-text", this.getAttribute("variant") !== "hero" && slides.some((s) => (s.textContent || "").trim() !== ""));
    this.classList.toggle("is-static", n < 2);
    if (n < 2) {
      [this.prevBtn, this.nextBtn, this.dots].forEach((u) => u.remove());
      return;
    }
    if (this.dots.childElementCount !== n) {
      this.dots.replaceChildren(
        ...slides.map((_, i) => {
          const d = el("button", "cwmerch-slider-dot hero-dot", { type: "button", "aria-label": L.goto.replace("{i}", String(i + 1)).replace("{n}", String(n)), [UI]: "" });
          d.addEventListener("click", () => this.go(i));
          return d;
        })
      );
    }
    // the page's language may change after the slider was built
    this.prevBtn.setAttribute("aria-label", L.prev);
    this.nextBtn.setAttribute("aria-label", L.next);
    [...this.dots.children].forEach((d, i) => {
      d.setAttribute("aria-label", L.goto.replace("{i}", String(i + 1)).replace("{n}", String(n)));
      d.classList.toggle("is-active", i === this.current);
      d.setAttribute("aria-current", String(i === this.current));
    });
    // the controls stay the last children, after the slides
    if (this.lastElementChild !== this.dots || this.prevBtn.parentNode !== this) this.append(this.prevBtn, this.nextBtn, this.dots);
  }
}

// -------------------------------------------------------------- VideoPlayer

const VIDEO_FILE = /\.(mp4|webm|ogv|ogg|mov|m4v)(\?|#|$)/i;

// videoEmbed answers how to play a URL: an iframe src (YouTube, Vimeo,
// Dailymotion, Facebook, TikTok, Twitch, Loom, Wistia, Streamable, Google
// Drive…), a video file for <video>, or null. Extends cwcloud-website's
// VideoEmbedUrl.
export interface VideoSource {
  type: "iframe" | "video";
  src: string;
  vertical?: boolean;
}

export const videoEmbed = (raw?: string | null): VideoSource | null => {
  let u: URL;
  try {
    u = new URL(String(raw || "").trim(), window.location.href);
  } catch {
    return null;
  }
  if (!/^https?:$/.test(u.protocol)) return null;
  const host = u.hostname.replace(/^(www|m)\./, "");
  const parts = u.pathname.split("/").filter(Boolean);
  const last = parts[parts.length - 1] || "";
  const start = u.searchParams.get("t") || u.searchParams.get("start");
  const secs = start ? String(start).replace(/s$/, "").match(/^\d+$/)?.[0] : "";
  const yt = (id?: string | null, short?: boolean): VideoSource | null => !id ? null : { type: "iframe", src: `https://www.youtube-nocookie.com/embed/${id}${secs ? `?start=${secs}` : ""}`, vertical: short };

  if (host === "youtu.be") return yt(parts[0]);
  if (host.endsWith("youtube.com") || host.endsWith("youtube-nocookie.com")) {
    if (u.searchParams.get("v")) return yt(u.searchParams.get("v"));
    if (["embed", "shorts", "live", "v"].includes(parts[0])) return yt(parts[1], parts[0] === "shorts");
    return null;
  }
  if (host.endsWith("vimeo.com")) {
    const id = parts.find((p) => /^\d+$/.test(p));
    return !id ? null : { type: "iframe", src: `https://player.vimeo.com/video/${id}` };
  }
  if (host === "dai.ly") return { type: "iframe", src: `https://www.dailymotion.com/embed/video/${parts[0]}` };
  if (host.endsWith("dailymotion.com")) {
    const i = parts.indexOf("video");
    const id = (i >= 0 ? parts[i + 1] : u.searchParams.get("video")) || "";
    return !id ? null : { type: "iframe", src: `https://www.dailymotion.com/embed/video/${id.split("_")[0]}` };
  }
  if (host.endsWith("facebook.com") || host === "fb.watch") {
    return { type: "iframe", src: `https://www.facebook.com/plugins/video.php?href=${encodeURIComponent(u.href)}&show_text=false` };
  }
  if (host.endsWith("tiktok.com")) {
    const i = parts.indexOf("video");
    return i >= 0 && parts[i + 1] ? { type: "iframe", src: `https://www.tiktok.com/embed/v2/${parts[i + 1]}`, vertical: true } : null;
  }
  if (host.endsWith("twitch.tv")) {
    const parent = window.location.hostname;
    if (parts[0] === "videos" && parts[1]) return { type: "iframe", src: `https://player.twitch.tv/?video=${parts[1]}&parent=${parent}&autoplay=false` };
    if (host.startsWith("clips.") || parts[1] === "clip") return { type: "iframe", src: `https://clips.twitch.tv/embed?clip=${last}&parent=${parent}&autoplay=false` };
    return parts[0] ? { type: "iframe", src: `https://player.twitch.tv/?channel=${parts[0]}&parent=${parent}&autoplay=false` } : null;
  }
  if (host.endsWith("loom.com") && last) return { type: "iframe", src: `https://www.loom.com/embed/${last}` };
  if (host.endsWith("streamable.com") && last) return { type: "iframe", src: `https://streamable.com/e/${last}` };
  if (host.endsWith("wistia.com") && parts[0] === "medias") return { type: "iframe", src: `https://fast.wistia.net/embed/iframe/${parts[1]}` };
  if (host === "drive.google.com" && parts[0] === "file" && parts[2]) return { type: "iframe", src: `https://drive.google.com/file/d/${parts[2]}/preview` };
  if (VIDEO_FILE.test(u.pathname)) return { type: "video", src: u.href };
  // an URL already made to be embedded (…/embed/…, player.…)
  if (/(^|\.)player\.|\/embed\b/.test(host + u.pathname)) return { type: "iframe", src: u.href };
  return null;
};

export class VideoPlayer extends HTMLElement {
  ready = false;
  builtKey: string | undefined;

  static get observedAttributes() {
    return ["url", "src", "ratio", "title", "poster"];
  }

  connectedCallback() {
    if (inEditor(this)) return;
    // <video-player url="…" /> isn't self-closing in HTML: what follows it
    // was parsed as its content, move it back after the player.
    if (this.childNodes.length) this.after(...this.childNodes);
    this.ready = true;
    this.build();
  }

  // On an upgrade, attributeChangedCallback runs before connectedCallback:
  // building then would wipe the content still to be moved out.
  attributeChangedCallback() {
    if (this.ready && this.isConnected && !inEditor(this)) this.build();
  }

  build() {
    const url = this.getAttribute("url") || this.getAttribute("src") || "";
    const key = [url, this.getAttribute("ratio"), this.getAttribute("title"), this.getAttribute("poster")].join("|");
    if (key === this.builtKey) return;
    this.builtKey = key;
    const v = videoEmbed(url);
    this.classList.add("cwmerch-video");
    this.replaceChildren();
    if (!v) {
      this.hidden = true;
      return;
    }
    this.hidden = false;
    const r = ratioValue(this.getAttribute("ratio")) || (v.vertical ? "9 / 16" : "");
    if (r) this.style.setProperty("--video-ratio", r);
    else this.style.removeProperty("--video-ratio");
    this.classList.toggle("is-vertical", !!v.vertical && !this.getAttribute("ratio"));
    const frame = el("div", "cwmerch-video-frame");
    const title = this.getAttribute("title") || labels().video;
    let media: HTMLElement;
    if (v.type === "video") {
      media = el("video", "cwmerch-video-media", { src: v.src, controls: "", playsinline: "", preload: "metadata", title });
      if (this.getAttribute("poster")) media.setAttribute("poster", this.getAttribute("poster") || "");
    } else {
      media = el("iframe", "cwmerch-video-media", {
        src: v.src,
        title,
        loading: "lazy",
        allow: "accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture; web-share",
        allowfullscreen: "",
        referrerpolicy: "strict-origin-when-cross-origin",
      });
    }
    frame.appendChild(media);
    this.appendChild(frame);
  }
}

if (typeof window !== "undefined" && window.customElements) {
  if (!customElements.get("img-slider")) customElements.define("img-slider", ImgSlider);
  if (!customElements.get("video-player")) customElements.define("video-player", VideoPlayer);
}
