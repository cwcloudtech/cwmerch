import type { ReactNode } from "react";
import { usePermalinks } from "../lib/permalinks";
import { Link } from "react-router-dom";
import { useI18n } from "../i18n/I18nContext";
import "../lib/richComponents";
import type { Banner } from "../api/types";

const CtaLink = ({ href, children }: { href: string; children?: ReactNode }) => {
  const links = usePermalinks();
  return /^https?:\/\//i.test(href) ? (
    <a className="btn btn-primary btn-lg" href={href}>
      {children}
    </a>
  ) : (
    <Link className="btn btn-primary btn-lg" to={href || links.shop}>
      {children}
    </Link>
  );
};

// HeroSlider is the home banner: an <img-slider variant="hero"> (the shop's
// one slider web component, lib/richComponents.ts) gives it the arrows, dots,
// swipe, keyboard and the autoplay (paused on hover/focus and when the user
// prefers reduced motion); this only renders its slides.
const HeroSlider = ({ banner, preview = false }: { banner: Partial<Banner> | null | undefined; preview?: boolean }) => {
  const { t } = useI18n();
  const slides = (banner?.slides || []).filter((s) => s.image || s.title);
  const count = slides.length;
  if (!banner?.enabled || count === 0) return null;
  const autoplay = banner.autoplay && count > 1 ? { autoplay: "", interval: String(Math.max(2, Number(banner.intervalSeconds) || 6)) } : {};

  return (
    <section className={`hero hero-${banner.height || "medium"} ${preview ? "hero-preview" : ""}`} aria-label={t("home.banner")}>
      <img-slider variant="hero" {...autoplay}>
        {slides.map((s, i) => (
          <div
            key={i}
            className={`hero-slide align-${s.align || "center"}`}
            role="group"
            aria-roledescription="slide"
            aria-label={t("home.slideOf", { n: i + 1, count })}
          >
            {s.image && (
              <picture>
                {s.mobileImage && <source media="(max-width: 640px)" srcSet={s.mobileImage} />}
                <img src={s.image} alt={s.title || ""} loading={i === 0 ? "eager" : "lazy"} />
              </picture>
            )}
            <div className="hero-overlay" style={{ background: `rgba(0,0,0,${Math.min(90, Math.max(0, Number(s.overlay) || 0)) / 100})` }} />
            <div className="hero-content container" style={{ color: s.textColor || "#fff" }}>
              {s.title && <p className="hero-title" dir="auto">{s.title}</p>}
              {s.subtitle && <p className="hero-subtitle" dir="auto">{s.subtitle}</p>}
              {s.buttonText && <CtaLink href={s.buttonLink}>{s.buttonText}</CtaLink>}
            </div>
          </div>
        ))}
      </img-slider>
    </section>
  );
};

export default HeroSlider;
