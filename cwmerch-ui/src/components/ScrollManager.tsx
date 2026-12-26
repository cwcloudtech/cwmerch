import { useEffect, useLayoutEffect, useRef } from "react";
import { useLocation, useNavigationType } from "react-router-dom";

// ScrollManager is the scroll handling of page changes, for the whole app:
// - a new page (a link, a redirect, the next page of a list) opens at the top,
//   or at its #anchor when it has one;
// - back / forward come back where the visitor was on that page, once its
//   content (loaded asynchronously) is tall enough again;
// - changes of the same page (filters, sorting, a tab in the query) keep
//   the position.
// The positions live in sessionStorage, by history entry, so a reload or
// coming back from another site restores them too.

const STORE = "cwmerch-scroll";
const RESTORE_FOR_MS = 5000; // long enough for a slow connection

const load = (): Record<string, number> => {
  try {
    return JSON.parse(sessionStorage.getItem(STORE) || "null") || {};
  } catch {
    return {};
  }
};
const save = (positions: Record<string, number>) => {
  try {
    const keys = Object.keys(positions);
    // keep the last 100 entries
    for (const k of keys.slice(0, Math.max(0, keys.length - 100))) delete positions[k];
    sessionStorage.setItem(STORE, JSON.stringify(positions));
  } catch {
    /* private mode, quota: positions just aren't kept */
  }
};

// what makes a "new page": its path and its page number in a list
const pageOf = (location: { pathname: string; search: string }) => `${location.pathname}?page=${new URLSearchParams(location.search).get("page") || ""}`;

const ScrollManager = () => {
  const location = useLocation();
  const navType = useNavigationType();
  const positions = useRef<Record<string, number>>(undefined as never);
  const keyRef = useRef(location.key);
  const pageRef = useRef<string | null>(null);

  if (!positions.current) positions.current = load();
  // a new location is rendering: the previous page is still on screen, so
  // this is exactly where the visitor left it (scroll events may not have
  // been delivered yet, e.g. in a background tab)
  if (keyRef.current !== location.key) positions.current[keyRef.current] = Math.round(window.scrollY);

  // the browser must not restore on its own: the content isn't there yet
  useEffect(() => {
    if (!("scrollRestoration" in window.history)) return undefined;
    const previous = window.history.scrollRestoration;
    window.history.scrollRestoration = "manual";
    return () => {
      window.history.scrollRestoration = previous;
    };
  }, []);

  // remember where the visitor is on the current entry
  useEffect(() => {
    const onScroll = () => {
      positions.current[keyRef.current] = Math.round(window.scrollY);
    };
    const persist = () => save(positions.current);
    window.addEventListener("scroll", onScroll, { passive: true });
    window.addEventListener("pagehide", persist);
    return () => {
      window.removeEventListener("scroll", onScroll);
      window.removeEventListener("pagehide", persist);
      persist();
    };
  }, []);

  useLayoutEffect(() => {
    keyRef.current = location.key;
    const page = pageOf(location);
    const samePage = pageRef.current === page;
    pageRef.current = page;
    save(positions.current);

    if (navType === "POP") {
      // back / forward (or a reload): come back to the saved position, retried
      // while the page loads its content, until the visitor scrolls themselves
      const target = positions.current[location.key];
      if (target === undefined) {
        if (!samePage) window.scrollTo(0, 0);
        return undefined;
      }
      let timer: ReturnType<typeof setTimeout> | undefined;
      let stopped = false;
      const stop = () => {
        stopped = true;
      };
      const events = ["wheel", "touchstart", "keydown", "mousedown"];
      events.forEach((e) => window.addEventListener(e, stop, { passive: true, once: true }));
      const started = performance.now();
      const tick = () => {
        if (stopped) return;
        window.scrollTo(0, target);
        const reached = Math.abs(window.scrollY - target) < 2;
        if (!reached && performance.now() - started < RESTORE_FOR_MS) timer = setTimeout(tick, 50);
      };
      tick();
      return () => {
        stopped = true;
        clearTimeout(timer);
        events.forEach((e) => window.removeEventListener(e, stop));
      };
    }

    if (samePage) return undefined; // filters, sorting...: stay put
    if (location.hash) {
      const el = document.getElementById(decodeURIComponent(location.hash.slice(1)));
      if (el) {
        el.scrollIntoView();
        return undefined;
      }
      // not rendered yet: the page scrolls to its anchor once loaded
    }
    window.scrollTo(0, 0);
    return undefined;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [location.key]);

  return null;
};

export default ScrollManager;
