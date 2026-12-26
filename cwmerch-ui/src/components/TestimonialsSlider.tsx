import { type KeyboardEvent as ReactKeyboardEvent, type TouchEvent as ReactTouchEvent, useRef, useState } from "react";
import { FaStar } from "react-icons/fa";
import { FiChevronLeft, FiChevronRight } from "react-icons/fi";
import { useI18n } from "../i18n/I18nContext";
import type { PublicTestimonial } from "../api/types";

// TestimonialsSlider shows one testimonial at a time: its stars (when rated),
// its text, centred, and its author; arrows, dots and touch swipe. Every
// slide sits in the same grid cell, so the slider keeps the height of the
// longest one and the page doesn't jump.
//
// CSS hooks (documented in the API skill, for the custom CSS):
// .testimonials-slider (--testimonial-star-color), .testimonial (.is-active),
// .testimonial-stars, .testimonial-text, .testimonial-author,
// .testimonials-arrow (.testimonials-prev, .testimonials-next),
// .testimonials-dots, .testimonials-dot (.is-active).
const TestimonialsSlider = ({ testimonials, starColor }: { testimonials: PublicTestimonial[]; starColor?: string }) => {
  const { t, dir } = useI18n();
  const [index, setIndex] = useState(0);
  const touchX = useRef<number | null>(null);
  const count = testimonials.length;
  if (count === 0) return null;
  const current = index % count;
  const go = (i: number) => setIndex(((i % count) + count) % count);

  const onTouchStart = (e: ReactTouchEvent<HTMLDivElement>) => {
    touchX.current = e.touches[0].clientX;
  };
  const onTouchEnd = (e: ReactTouchEvent<HTMLDivElement>) => {
    if (touchX.current === null) return;
    const dx = e.changedTouches[0].clientX - touchX.current;
    // swiping towards the reading start goes forward (leftward in LTR)
    const forward = dir === "rtl" ? dx > 0 : dx < 0;
    if (Math.abs(dx) > 40) go(current + (forward ? 1 : -1));
    touchX.current = null;
  };
  const onKeyDown = (e: ReactKeyboardEvent<HTMLDivElement>) => {
    if (e.key === "ArrowLeft") go(current + (dir === "rtl" ? 1 : -1));
    if (e.key === "ArrowRight") go(current + (dir === "rtl" ? -1 : 1));
  };

  return (
    <div
      className="testimonials-slider"
      style={starColor ? { "--testimonial-star-color": starColor } : undefined}
      aria-roledescription="carousel"
      aria-label={t("home.testimonials")}
      onTouchStart={onTouchStart}
      onTouchEnd={onTouchEnd}
      onKeyDown={onKeyDown}
    >
      <div className="testimonials-track">
        {testimonials.map((x, i) => (
          <figure
            key={x.id}
            className={`testimonial ${i === current ? "is-active" : ""}`}
            role="group"
            aria-roledescription="slide"
            aria-label={t("home.slideOf", { n: i + 1, count })}
            aria-hidden={i !== current}
          >
            {x.rating > 0 && (
              <div className="testimonial-stars" title={t("admin.testimonials.ratingOf", { n: x.rating })}>
                <span aria-hidden="true">
                  {[1, 2, 3, 4, 5].map((n) => (
                    <FaStar key={n} className={n <= x.rating ? "is-on" : "is-off"} />
                  ))}
                </span>
                <span className="sr-only">{t("admin.testimonials.ratingOf", { n: x.rating })}</span>
              </div>
            )}
            <blockquote className="testimonial-text" dir="auto">
              {x.text}
            </blockquote>
            {x.author && (
              <figcaption className="testimonial-author" dir="auto">
                {x.author}
              </figcaption>
            )}
          </figure>
        ))}
      </div>
      {count > 1 && (
        <>
          <button type="button" className="testimonials-arrow testimonials-prev" onClick={() => go(current - 1)} aria-label={t("home.previousSlide")}>
            <FiChevronLeft className="flip-rtl" />
          </button>
          <button type="button" className="testimonials-arrow testimonials-next" onClick={() => go(current + 1)} aria-label={t("home.nextSlide")}>
            <FiChevronRight className="flip-rtl" />
          </button>
          <div className="testimonials-dots">
            {testimonials.map((x, i) => (
              <button
                key={x.id}
                type="button"
                className={`testimonials-dot ${i === current ? "is-active" : ""}`}
                aria-label={t("home.goToSlide", { n: i + 1 })}
                aria-current={i === current}
                onClick={() => go(i)}
              />
            ))}
          </div>
        </>
      )}
    </div>
  );
};

export default TestimonialsSlider;
