import { type Geo, geoFlag, geoLabel, geoNetwork } from "../lib/geo";

// GeoTag shows an address and where it is (flag, city, country; the network in
// the tooltip). Without a location yet, the address alone.
const GeoTag = ({ ip, geo, showIp = true, className = "small" }: { ip?: string; geo?: Geo | null; showIp?: boolean; className?: string }) => {
  const label = geoLabel(geo);
  if (!ip && !label) return null;
  const net = geoNetwork(geo);
  return (
    <span className={`geo-tag ${className}`} title={net || undefined}>
      {showIp && ip && <code>{ip}</code>}
      {label && (
        <span className="muted">
          {showIp && ip ? " · " : ""}
          {geoFlag(geo) && <span aria-hidden="true">{geoFlag(geo)} </span>}
          {label}
        </span>
      )}
    </span>
  );
};

export default GeoTag;
