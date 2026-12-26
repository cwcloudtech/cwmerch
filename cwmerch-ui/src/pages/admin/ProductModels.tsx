import { useState } from "react";
import { toast } from "react-toastify";
import { FiArrowDown, FiArrowUp, FiDownloadCloud, FiTrash2 } from "react-icons/fi";
import { api, asArray } from "../../api/client";
import { useAsync } from "../../lib/useAsync";
import { useI18n } from "../../i18n/I18nContext";
import { UploadButton } from "../../components/admin";
import { ConfirmModal, Spinner } from "../../components/ui";
import ModelViewer from "../../components/ModelViewer";
import type { ProductModel } from "../../api/types";

// The product's 3D models (product editor): glTF binary files (.glb) the
// product page shows after its photos, in an interactive viewer. Saved at
// once (they are not part of the product's form): added (a file, or an
// address to download it from), reordered, described, removed - a removed
// model's file is deleted when nothing else shows it.

// sizeText is a file size in the visitor's language (1.2 MB, 1,2 Mo...).
const sizeText = (n = 0, locale: string) => {
  const mb = n >= 1 << 20;
  try {
    return new Intl.NumberFormat(locale, { style: "unit", unit: mb ? "megabyte" : "kilobyte", maximumFractionDigits: mb ? 1 : 0 }).format(
      mb ? n / (1 << 20) : Math.max(1, n / 1024),
    );
  } catch {
    return mb ? `${(n / (1 << 20)).toFixed(1)} MB` : `${Math.max(1, Math.round(n / 1024))} KB`;
  }
};

const ProductModels = ({ productId }: { productId: number }) => {
  const { t, errMsg, locale } = useI18n();
  const base = `/v1/admin/products/${productId}/models`;
  const { data, loading, setData } = useAsync(async () => asArray((await api.get(base)).data), [productId], []);
  const models = data || [];
  const [busy, setBusy] = useState(false);
  const [poster, setPoster] = useState<null | File>(null);
  const [alt, setAlt] = useState("");
  const [url, setUrl] = useState("");
  const [removing, setRemoving] = useState<ProductModel | null>(null);

  const run = async (fn: () => Promise<void>, done?: string) => {
    setBusy(true);
    try {
      await fn();
      if (done) toast.success(done);
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  const add = (files: File[]) =>
    run(async () => {
      const fd = new FormData();
      fd.append("file", files[0]);
      if (poster) fd.append("poster", poster);
      if (alt.trim()) fd.append("alt", alt.trim());
      const { data: m } = await api.post(base, fd, { headers: { "Content-Type": "multipart/form-data" } });
      setData((list) => [...(list || []).filter((x) => x.id !== m.id), m]);
      setPoster(null);
      setAlt("");
    }, t("admin.models.added"));
  const importUrl = () =>
    run(async () => {
      const { data: m } = await api.post(base, { url: url.trim(), alt: alt.trim() });
      setData((list) => [...(list || []).filter((x) => x.id !== m.id), m]);
      setUrl("");
      setAlt("");
    }, t("admin.models.added"));
  const save = (list: ProductModel[]) =>
    run(async () => {
      const { data: saved } = await api.put(base, list.map((m) => ({ id: m.id, alt: m.alt || "" })));
      setData(asArray(saved));
    });
  const move = (i: number, d: number) => {
    const j = i + d;
    if (j < 0 || j >= models.length) return;
    const next = [...models];
    [next[i], next[j]] = [next[j], next[i]];
    save(next);
  };
  const remove = (m: ProductModel) =>
    run(async () => {
      await api.delete(`${base}/${m.id}`);
      setData((list) => (list || []).filter((x) => x.id !== m.id));
    }, t("admin.models.removed"));

  return (
    <section className="card stack">
      <h2>{t("admin.models.title")}</h2>
      <p className="muted small">{t("admin.models.hint")}</p>
      {loading ? (
        <Spinner />
      ) : (
        models.length > 0 && (
          <ul className="model-list">
            {models.map((m, i) => (
              <li key={m.id}>
                <div className="model-preview">
                  <ModelViewer src={m.src} poster={m.poster} alt={m.alt} autoRotate={false} ar={false} />
                </div>
                <div className="model-meta">
                  <span className="small">
                    <a href={m.src} target="_blank" rel="noopener noreferrer">
                      {m.name}
                    </a>{" "}
                    <span className="muted">({sizeText(m.size, locale)})</span>
                  </span>
                  <label className="sr-only" htmlFor={`model-alt-${m.id}`}>
                    {t("admin.products.altText")}
                  </label>
                  <input
                    id={`model-alt-${m.id}`}
                    className="input input-sm"
                    placeholder={t("admin.products.altText")}
                    defaultValue={m.alt || ""}
                    disabled={busy}
                    onBlur={(e) => {
                      if (e.target.value !== (m.alt || "")) save(models.map((x) => (x.id === m.id ? { ...x, alt: e.target.value } : x)));
                    }}
                  />
                  <span className="row">
                    <button type="button" className="icon-btn" onClick={() => move(i, -1)} disabled={busy || i === 0} aria-label={t("common.moveUp")}>
                      <FiArrowUp aria-hidden="true" />
                    </button>
                    <button type="button" className="icon-btn" onClick={() => move(i, 1)} disabled={busy || i === models.length - 1} aria-label={t("common.moveDown")}>
                      <FiArrowDown aria-hidden="true" />
                    </button>
                    <button type="button" className="icon-btn danger" onClick={() => setRemoving(m)} disabled={busy} aria-label={t("common.remove")}>
                      <FiTrash2 aria-hidden="true" />
                    </button>
                  </span>
                </div>
              </li>
            ))}
          </ul>
        )
      )}
      <div className="stack">
        <input className="input input-sm" placeholder={t("admin.models.altPlaceholder")} value={alt} onChange={(e) => setAlt(e.target.value)} disabled={busy} />
        <span className="row wrap">
          <UploadButton label={poster ? t("admin.models.posterChosen", { name: poster.name }) : t("admin.models.choosePoster")} onFiles={(f) => setPoster(f[0])} disabled={busy} />
          <UploadButton label={busy ? t("common.loading") : t("admin.models.upload")} accept=".glb,model/gltf-binary" onFiles={add} disabled={busy} />
        </span>
        <span className="row wrap">
          <input className="input input-sm" type="url" placeholder="https://…/model.glb" value={url} onChange={(e) => setUrl(e.target.value)} disabled={busy} />
          <button type="button" className="btn btn-secondary btn-sm" onClick={importUrl} disabled={busy || !/^https?:\/\//i.test(url.trim())}>
            <FiDownloadCloud aria-hidden="true" /> {t("admin.models.importUrl")}
          </button>
        </span>
      </div>
      <ConfirmModal
        show={!!removing}
        title={t("admin.models.removeTitle")}
        body={t("admin.models.removeBody", { name: removing?.name || "" })}
        confirmLabel={t("common.remove")}
        onConfirm={() => {
          const m = removing;
          if (!m) return;
          setRemoving(null);
          remove(m);
        }}
        onCancel={() => setRemoving(null)}
      />
    </section>
  );
};

export default ProductModels;
