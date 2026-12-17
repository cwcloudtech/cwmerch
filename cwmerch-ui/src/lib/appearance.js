import { apiUrl } from "../api/client";

export const COLOR_KEYS = [
  ["primary", "--cwmerch-primary"],
  ["primaryText", "--cwmerch-primary-text"],
  ["secondary", "--cwmerch-secondary"],
  ["accent", "--cwmerch-accent"],
  ["background", "--cwmerch-bg"],
  ["surface", "--cwmerch-surface"],
  ["text", "--cwmerch-text"],
  ["muted", "--cwmerch-muted"],
  ["border", "--cwmerch-border"],
  ["header", "--cwmerch-header"],
  ["headerText", "--cwmerch-header-text"],
  ["footer", "--cwmerch-footer"],
  ["footerText", "--cwmerch-footer-text"],
  ["sale", "--cwmerch-sale"],
];

export const SYSTEM_FONTS = ["system-ui", "Arial", "Helvetica", "Georgia", "Times New Roman", "Verdana", "Courier New", "serif", "sans-serif", "monospace"];

export const GOOGLE_FONTS = [
  "Inter",
  "Roboto",
  "Open Sans",
  "Lato",
  "Montserrat",
  "Poppins",
  "Nunito",
  "Raleway",
  "Playfair Display",
  "Merriweather",
  "Lora",
  "Cormorant Garamond",
  "Dancing Script",
  "Josefin Sans",
];

const fontStack = (name, fallback) => (name ? `"${name}", ${fallback}` : fallback);

// cssVarsFor maps an appearance JSON onto the storefront CSS variables.
export const cssVarsFor = (app) => {
  const vars = {};
  if (!app) return vars;
  const colors = app.colors || {};
  COLOR_KEYS.forEach(([key, cssVar]) => {
    if (colors[key]) vars[cssVar] = colors[key];
  });
  if (app.fonts?.heading) vars["--cwmerch-font-heading"] = fontStack(app.fonts.heading, "Georgia, serif");
  if (app.fonts?.body) vars["--cwmerch-font-body"] = fontStack(app.fonts.body, "system-ui, sans-serif");
  if (app.radius !== undefined && app.radius !== null && app.radius !== "") vars["--cwmerch-radius"] = `${Number(app.radius)}px`;
  return vars;
};

export const loadGoogleFonts = (fonts) => {
  const families = [...new Set([fonts?.heading, fonts?.body].filter(Boolean))].filter((f) => !SYSTEM_FONTS.includes(f));
  const id = "cwmerch-google-fonts";
  let link = document.getElementById(id);
  if (families.length === 0) {
    link?.remove();
    return;
  }
  const href = `https://fonts.googleapis.com/css2?${families
    .map((f) => `family=${encodeURIComponent(f).replace(/%20/g, "+")}:wght@400;600;700`)
    .join("&")}&display=swap`;
  if (!link) {
    link = document.createElement("link");
    link.id = id;
    link.rel = "stylesheet";
    document.head.appendChild(link);
  }
  if (link.href !== href) link.href = href;
};

// setFavicon points the icon links at the shop's square icons (the API draws
// them from the favicon, else the logo); the server already wrote them in the
// HTML: they are left as they are. No image: cwmerch's icon stays.
const iconVersion = (src) => {
  let h = 0;
  for (let i = 0; i < src.length; i++) h = (h * 31 + src.charCodeAt(i)) | 0;
  return (h >>> 0).toString(16);
};
const setFavicon = (src) => {
  if (!src) return;
  const base = `${apiUrl()}/v1/shop/icon/`;
  const v = `?s=${iconVersion(src)}`;
  if (document.querySelector('link[rel="icon"][href^="' + base + '"]') && !document.querySelector("[data-cwmerch-icon]")) return;
  let link = document.querySelector("link[data-cwmerch-icon]") || document.querySelector('link[rel="icon"]');
  if (!link) {
    link = document.createElement("link");
    link.rel = "icon";
    document.head.appendChild(link);
  }
  link.setAttribute("data-cwmerch-icon", "");
  link.type = "image/png";
  link.setAttribute("sizes", "192x192");
  link.href = base + "192" + v;
};

// setBackgroundImage puts the shop's page background image on <body> (none: cleared).
const BG_SIZES = new Set(["auto", "cover", "contain"]);
const BG_REPEATS = new Set(["repeat", "no-repeat", "repeat-x", "repeat-y"]);
export const backgroundStyle = (bg) => {
  const src = bg?.src || "";
  if (!src || /["'()\\\s<>]/.test(src)) return null;
  return {
    backgroundImage: `url("${src}")`,
    backgroundSize: BG_SIZES.has(bg.size) ? bg.size : "cover",
    backgroundRepeat: BG_REPEATS.has(bg.repeat) ? bg.repeat : "no-repeat",
    backgroundPosition: /^[a-z0-9.% -]{1,40}$/i.test(bg.position || "") ? bg.position : "center top",
    backgroundAttachment: bg.attachment === "fixed" ? "fixed" : "scroll",
  };
};
const setBackgroundImage = (bg) => {
  const style = backgroundStyle(bg);
  const body = document.body.style;
  ["backgroundImage", "backgroundSize", "backgroundRepeat", "backgroundPosition", "backgroundAttachment"].forEach((k) => {
    body[k] = style ? style[k] : "";
  });
};

const injectCustomCss = (version) => {
  const id = "cwmerch-custom-css";
  let link = document.getElementById(id);
  const href = `${apiUrl()}/v1/shop/custom.css${version ? `?v=${encodeURIComponent(version)}` : ""}`;
  if (!link) {
    link = document.createElement("link");
    link.id = id;
    link.rel = "stylesheet";
    document.head.appendChild(link);
  }
  if (link.href !== href) link.href = href;
};

// applyAppearance applies the shop look globally: CSS variables on :root (so it
// works before custom.css loads), Google Fonts, favicon and the API's custom.css.
export const applyAppearance = (app) => {
  const root = document.documentElement;
  Object.entries(cssVarsFor(app)).forEach(([k, v]) => root.style.setProperty(k, v));
  loadGoogleFonts(app?.fonts);
  setFavicon(app?.favicon || app?.logo?.src);
  setBackgroundImage(app?.background);
  injectCustomCss(app?.updatedAt);
};
