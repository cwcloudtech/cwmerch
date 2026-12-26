import { useEffect, useState } from "react";
import { useI18n } from "../i18n/I18nContext";

// A product's 3D model (.glb) in an interactive viewer: turn it (drag),
// zoom (wheel, pinch), augmented reality on a phone (Scene Viewer on Android,
// Quick Look on iPhone). Google's <model-viewer> web component (and three.js)
// is loaded only when a model is shown, never in the main bundle.

let loading = null;
const loadViewer = () => {
  loading ||= import("@google/model-viewer").catch((e) => {
    loading = null;
    throw e;
  });
  return loading;
};

const defined = () => typeof window !== "undefined" && !!window.customElements?.get("model-viewer");

interface ModelViewerProps {
  src: string;
  poster?: string;
  alt?: string;
  autoRotate?: boolean;
  ar?: boolean;
  className?: string;
}

const ModelViewer = ({ src, poster, alt, autoRotate = true, ar = true, className = "" }: ModelViewerProps) => {
  const { t } = useI18n();
  const [ready, setReady] = useState(defined);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    if (ready) return undefined;
    let live = true;
    loadViewer()
      .then(() => live && setReady(true))
      .catch(() => live && setFailed(true));
    return () => {
      live = false;
    };
  }, [ready]);
  if (!ready) {
    return (
      <div className={`model-viewer is-loading ${className}`} aria-busy={!failed}>
        {poster && <img src={poster} alt={alt || ""} />}
        <span className="model-viewer-status">{failed ? t("product.modelUnavailable") : t("common.loading")}</span>
      </div>
    );
  }
  return (
    <model-viewer
      class={`model-viewer ${className}`}
      src={src}
      poster={poster || undefined}
      alt={alt || t("product.model3d")}
      camera-controls=""
      touch-action="pan-y"
      interaction-prompt="auto"
      shadow-intensity="1"
      exposure="1"
      {...(autoRotate ? { "auto-rotate": "", "auto-rotate-delay": "1500", "rotation-per-second": "20deg" } : {})}
      {...(ar ? { ar: "", "ar-modes": "webxr scene-viewer quick-look" } : {})}
    />
  );
};

export default ModelViewer;
