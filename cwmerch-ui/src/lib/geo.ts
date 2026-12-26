import type { GeoInfo } from "../api/types";

export type Geo = Partial<GeoInfo>;

// Geolocation of a recorded address, as the API returns it (ip-api.com /
// ipinfo.io fields): "City, Region, Country (CC)".
export const geoLabel = (geo?: Geo | null) => {
  if (!geo) return "";
  const label = [geo.city, geo.region, geo.country].filter(Boolean).join(", ");
  return geo.countryCode ? (label ? `${label} (${geo.countryCode})` : geo.countryCode) : label;
};

// The network side (provider, AS, time zone), for a tooltip.
export const geoNetwork = (geo?: Geo | null) => (geo ? [geo.isp || geo.org, geo.as, geo.timezone].filter(Boolean).join(" · ") : "");

// The country's flag emoji from its ISO code.
export const geoFlag = (geo?: Geo | null) => {
  const cc = (geo?.countryCode || "").toUpperCase();
  return /^[A-Z]{2}$/.test(cc) ? String.fromCodePoint(...[...cc].map((c) => 0x1f1a5 + c.charCodeAt(0))) : "";
};
