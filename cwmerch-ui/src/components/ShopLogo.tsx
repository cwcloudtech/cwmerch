import { useEffect, useState } from "react";
import { useShop } from "../context/ShopContext";

// ShopLogo is the shop's logo on the public pages. While the appearance (and
// then the image itself) loads, a small spinner holds its place: the cwmerch
// logo is only shown when the shop really has no logo, never as a flash
// before the shop's own. If the appearance can't be read or the image fails,
// nothing is shown.
const ShopLogo = ({ alt, className = "", imgClassName = "brand-logo", defaultClassName = "brand-logo brand-logo-default" }: { alt: string; className?: string; imgClassName?: string; defaultClassName?: string }) => {
  const { appearance, loaded } = useShop();
  const src = appearance?.logo?.src || "";
  const [state, setState] = useState("loading"); // loading | ready | failed
  useEffect(() => setState("loading"), [src]);

  if (!loaded) return <span className={`logo-pending ${className}`} role="status" aria-label={alt || ""} />;
  if (!appearance) return null;
  if (!src) return <img src="/cwmerch-logo-small.png" alt={alt || "cwmerch"} className={defaultClassName} width="1229" height="590" />;
  if (state === "failed") return null;
  return (
    <span className={`logo-wrap ${state === "ready" ? "is-ready" : "is-loading"} ${className}`}>
      {state === "loading" && <span className="logo-pending" aria-hidden="true" />}
      <img
        ref={(el) => {
          // already in the cache: its load event may have fired before React listened
          if (el && el.complete && el.naturalWidth > 0 && state === "loading") setState("ready");
        }}
        src={src}
        alt={alt || ""}
        className={imgClassName}
        onLoad={() => setState("ready")}
        onError={() => setState("failed")}
      />
    </span>
  );
};

export default ShopLogo;
