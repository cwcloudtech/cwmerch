import { type CSSProperties, useEffect, useRef, useState } from "react";
import { Link } from "react-router-dom";
import { FiX } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";
import type { PublicAnnouncement, ShopAnnouncement } from "../api/types";

const dismissKey = (a: PublicAnnouncement) => `cwmerch.announcement.${a.id}`;

const isDismissed = (a: PublicAnnouncement) => {
  try {
    return window.localStorage.getItem(dismissKey(a)) === String(a.updatedAt || "");
  } catch {
    return false;
  }
};

const px = (n: number | undefined) => (Number(n) > 0 ? `${Number(n)}px` : undefined);

// The announcement's own sizes as CSS variables (unset: the display's
// defaults in global.css). "Mobile" ones apply under 560px.
const layoutVars = (a: Partial<ShopAnnouncement>) => {
  const v: CSSProperties & Record<`--${string}`, string | undefined> = {
    "--announcement-tint": a.background || undefined,
    "--announcement-height": px(a.height),
    "--announcement-height-mobile": px(a.heightMobile || a.height),
    "--announcement-width": px(a.width),
    "--announcement-width-mobile": px(a.widthMobile),
    "--announcement-padding": px(a.padding),
    "--announcement-padding-mobile": px(a.paddingMobile || a.padding),
    "--announcement-gap": px(a.gap),
  };
  (Object.keys(v) as `--${string}`[]).forEach((k) => v[k] === undefined && delete v[k]);
  return Object.keys(v).length ? v : undefined;
};

const isInternal = (href: string) => href.startsWith("/") && !href.startsWith("//");

const hasText = (html: string | undefined) => !!(html && html.replace(/<[^>]*>/g, "").replace(/&nbsp;/g, " ").trim()) || /<img/i.test(html || "");

// AnnouncementCta is the call-to-action button (a shop path stays in the SPA).
const AnnouncementCta = ({ a, preview, onFollow }: { a: Partial<ShopAnnouncement>; preview?: boolean; onFollow?: () => void }) => {
  if (!a.buttonText) return null;
  const href = a.buttonLink || "";
  if (!href || preview) {
    return <span className="btn btn-primary announcement-cta">{a.buttonText}</span>;
  }
  return isInternal(href) ? (
    <Link className="btn btn-primary announcement-cta" to={href} onClick={onFollow}>
      {a.buttonText}
    </Link>
  ) : (
    <a className="btn btn-primary announcement-cta" href={href} target="_blank" rel="noopener noreferrer">
      {a.buttonText}
    </a>
  );
};

// AnnouncementBanner is one announcement, in the page (card or banner) or as
// a popup's window (inPopup): its image, content and button. Classes for the
// custom CSS: .announcement-card (every display) with .is-card / .is-banner /
// .is-popup, .has-image + .image-start|end|top|background, then
// .announcement-media, .announcement-body, .announcement-content,
// .announcement-cta, .announcement-close.
export const AnnouncementBanner = ({ announcement: a, onDismiss, preview, inPopup }: { announcement: Partial<ShopAnnouncement>; onDismiss?: () => void; preview?: boolean; inPopup?: boolean }) => {
  const { t } = useI18n();
  const mode = inPopup ? "popup" : a.display === "banner" ? "banner" : "card";
  const imagePos = a.imagePosition || "start";
  const content = hasText(a.content);
  const closable = inPopup || a.dismissible;
  const cls = ["announcement-card", `is-${mode}`, a.image ? `has-image image-${imagePos}` : "", closable ? "is-closable" : ""].filter(Boolean).join(" ");
  return (
    <section className={cls} style={inPopup ? undefined : layoutVars(a)} aria-label={t("announcements.label")}>
      {a.image && (
        <div className="announcement-media">
          <img src={a.image} alt={imagePos === "background" ? "" : a.imageAlt || ""} />
        </div>
      )}
      {(content || a.buttonText) && (
        <div className="announcement-body">
          {content && <div className="announcement-content rich-content" dangerouslySetInnerHTML={{ __html: a.content || "" }} />}
          <AnnouncementCta a={a} preview={preview} onFollow={inPopup ? onDismiss : undefined} />
        </div>
      )}
      {closable && (
        <button type="button" className="announcement-close" onClick={preview ? undefined : onDismiss} aria-label={t("announcements.dismiss")} title={t("announcements.dismiss")}>
          <FiX aria-hidden="true" />
        </button>
      )}
    </section>
  );
};

// AnnouncementPopup is a popup announcement: a window over the page with a
// backdrop, opened after its delay; Escape, the backdrop or the × close it
// (for the visit; for good — until it changes — when visitors may dismiss it).
const AnnouncementPopup = ({ announcement: a, onClose }: { announcement: PublicAnnouncement; onClose: () => void }) => {
  const [open, setOpen] = useState(false);
  const boxRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const timer = window.setTimeout(() => setOpen(true), Math.max(0, Number(a.delay) || 0) * 1000);
    return () => window.clearTimeout(timer);
  }, [a.delay]);
  useEffect(() => {
    if (!open) return undefined;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    boxRef.current?.querySelector<HTMLElement>(".announcement-close")?.focus();
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);
  if (!open) return null;
  return (
    <div className="announcement-popup-backdrop" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div className="announcement-popup" role="dialog" aria-modal="true" ref={boxRef} style={layoutVars(a)}>
        <AnnouncementBanner announcement={a} onDismiss={onClose} inPopup />
      </div>
    </div>
  );
};

// AnnouncementPreview shows an announcement as visitors will (a popup's
// window drawn in place, without its backdrop or delay).
export const AnnouncementPreview = ({ announcement: a }: { announcement: Partial<ShopAnnouncement> }) =>
  a.popup ? (
    <div className="announcement-popup is-preview" style={layoutVars(a)}>
      <AnnouncementBanner announcement={a} preview inPopup />
    </div>
  ) : (
    <AnnouncementBanner announcement={a} preview />
  );

// Announcements shows the active announcements for the current page: the
// banners across the page, the cards in its width, and the first popup.
const Announcements = ({ items, home }: { items: PublicAnnouncement[]; home: boolean }) => {
  const [hidden, setHidden] = useState<number[]>([]);
  const now = Date.now();
  const visible = (items || []).filter(
    (a) =>
      (a.placement === "all" || home) &&
      (!a.startsAt || new Date(a.startsAt).getTime() <= now) &&
      (!a.expiresAt || new Date(a.expiresAt).getTime() > now) &&
      !hidden.includes(a.id) &&
      !isDismissed(a)
  );
  const dismiss = (a: PublicAnnouncement, remember: boolean) => {
    if (remember) {
      try {
        window.localStorage.setItem(dismissKey(a), String(a.updatedAt || ""));
      } catch {
        /* storage unavailable: hidden until the next page load */
      }
    }
    setHidden((h) => [...h, a.id]);
  };
  const banners = visible.filter((a) => !a.popup && a.display === "banner");
  const cards = visible.filter((a) => !a.popup && a.display !== "banner");
  const popup = visible.find((a) => a.popup);
  if (banners.length + cards.length === 0 && !popup) return null;
  // the popup first: the page's own rules look at what follows the
  // announcements (.announcements + .home)
  return (
    <>
      {popup && <AnnouncementPopup key={popup.id} announcement={popup} onClose={() => dismiss(popup, popup.dismissible)} />}
      {banners.length > 0 && (
        <div className="announcements announcement-banners">
          {banners.map((a) => (
            <AnnouncementBanner key={a.id} announcement={a} onDismiss={() => dismiss(a, true)} />
          ))}
        </div>
      )}
      {cards.length > 0 && (
        <div className="container announcements">
          {cards.map((a) => (
            <AnnouncementBanner key={a.id} announcement={a} onDismiss={() => dismiss(a, true)} />
          ))}
        </div>
      )}
    </>
  );
};

export default Announcements;
