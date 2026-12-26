import { useEffect } from "react";
import { useLocation } from "react-router-dom";
import { useShop } from "../context/ShopContext";
import { CONSENT_EVENT, configureAnalytics, trackPage } from "../lib/analytics";

// Analytics counts the storefront's page views (the shop's own team isn't).
const Analytics = ({ off }: { off: boolean }) => {
  const { settings, loaded } = useShop();
  const { pathname, search } = useLocation();
  const config = settings.analytics;
  useEffect(() => {
    if (!loaded) return undefined;
    configureAnalytics(off ? {} : config);
    if (off) return undefined;
    // the page sets its title once its data has arrived
    const timer = setTimeout(() => trackPage(), 900);
    return () => clearTimeout(timer);
  }, [loaded, off, config, pathname, search]);
  useEffect(() => {
    const onConsent = (e: Event) => (e as CustomEvent).detail === "granted" && trackPage({ googleOnly: true });
    window.addEventListener(CONSENT_EVENT, onConsent);
    return () => window.removeEventListener(CONSENT_EVENT, onConsent);
  }, []);
  return null;
};

export default Analytics;
