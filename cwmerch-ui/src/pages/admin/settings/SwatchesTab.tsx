import { type FormEvent, useEffect, useState } from "react";
import { toast } from "react-toastify";
import { FiPlus, FiSave, FiX } from "react-icons/fi";
import { api } from "../../../api/client";
import { useAsync } from "../../../lib/useAsync";
import { useI18n } from "../../../i18n/I18nContext";
import { ColorField, ErrorBox, Spinner } from "../../../components/ui";
import { Swatch } from "../../../components/SwatchPicker";
import type { SwatchUse } from "../../../api/types";

const HEX6 = /^#[0-9a-f]{6}$/i;
const filled = (colors: string[]) => colors.map((c) => c.trim()).filter(Boolean);
// The attributes that look like a color come first; the others (sizes…) are
// folded, unless one of their values has a shade.
const isColorAttribute = (name: string) => /coul|colou?r|colori|teinte|لون/i.test(name);
const isMain = (row: { saved: string[]; colors: string[]; attributes: string[]; products: number; name: string }) => row.saved.length > 0 || row.attributes.some(isColorAttribute);

const toRows = (list: SwatchUse[]) => (list || []).map((s) => ({ ...s, saved: s.colors, colors: s.colors.length ? s.colors : [""] }));

interface RowProps {
  row: { saved: string[]; colors: string[]; attributes: string[]; products: number; name: string };
  onChange: (colors: string[]) => void;
}

const Row = ({ row, onChange }: RowProps) => {
  const { t } = useI18n();
  const colors = filled(row.colors);
  const set = (i: number) => (v: any) => onChange(row.colors.map((c, j) => (j === i ? v : c)));
  return (
    <li className="card swatch-row">
      <div className="swatch-row-name">
        {colors.length > 0 && colors.every((c) => HEX6.test(c)) ? <Swatch colors={colors} /> : <span className="swatch-dot is-empty" aria-hidden="true" />}
        <span>
          <strong>{row.name}</strong>
          <span className="small muted swatch-row-use">
            {row.products ? `${row.attributes.join(", ")} · ${t("swatches.products", { count: row.products })}` : t("swatches.unused")}
            {row.products > 0 && colors.length === 0 && ` · ${t("swatches.missing")}`}
          </span>
        </span>
      </div>
      {row.colors.map((c, i) => (
        <ColorField key={i} label={t(i ? "swatches.second" : "swatches.color")} ariaLabel={`${row.name} – ${t(i ? "swatches.second" : "swatches.color")}`} value={c} placeholder="#rrggbb" onChange={set(i)}>
          {(i > 0 || c) && (
            <button type="button" className="icon-btn" onClick={() => onChange(row.colors.length > 1 ? row.colors.filter((_, j) => j !== i) : [""])} title={t("common.remove")} aria-label={`${t("common.remove")} – ${row.name}`}>
              <FiX aria-hidden="true" />
            </button>
          )}
        </ColorField>
      ))}
      {row.colors.length < 2 && row.colors[0] && (
        <button type="button" className="link-btn small" onClick={() => onChange([...row.colors, ""])}>
          <FiPlus aria-hidden="true" /> {t("swatches.addSecond")}
        </button>
      )}
    </li>
  );
};

// Settings > Color swatches: the shade of each color the products offer.
const SwatchesTab = () => {
  const { t, errMsg } = useI18n();
  const { data, loading, error } = useAsync(async () => (await api.get<{ swatches: SwatchUse[] }>("/v1/admin/swatches")).data.swatches, [], null);
  const [rows, setRows] = useState<{ saved: string[]; colors: string[]; attributes: string[]; products: number; name: string }[]>([]);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (data) setRows(toRows(data));
  }, [data]);

  if (loading) return <Spinner />;

  const changed = rows.filter((r) => filled(r.colors).join() !== r.saved.join());
  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    try {
      const res = await api.put<{ swatches: SwatchUse[] }>("/v1/admin/swatches", { swatches: changed.map((r) => ({ name: r.name, colors: filled(r.colors) })) });
      setRows(toRows(res.data.swatches));
      toast.success(t("admin.saved"));
    } catch (err) {
      toast.error(errMsg(err));
    } finally {
      setBusy(false);
    }
  };
  const list = (items: { saved: string[]; colors: string[]; attributes: string[]; products: number; name: string }[]) => (
    <ul className="plain-list stack">
      {items.map((r) => (
        <Row key={r.name} row={r} onChange={(colors) => setRows((all) => all.map((x) => (x.name === r.name ? { ...x, colors } : x)))} />
      ))}
    </ul>
  );
  const main = rows.filter(isMain);
  const others = rows.filter((r) => !isMain(r));
  return (
    <form className="stack swatches-admin" onSubmit={save}>
      <p className="muted">{t("swatches.intro")}</p>
      <ErrorBox error={error} />
      {main.length > 0 ? list(main) : <p className="muted">{t("swatches.empty")}</p>}
      {others.length > 0 && (
        <details>
          <summary>{t("swatches.others", { count: others.length })}</summary>
          {list(others)}
        </details>
      )}
      <div>
        <button type="submit" className="btn btn-primary" disabled={busy || changed.length === 0}>
          <FiSave aria-hidden="true" /> {t("common.save")}
        </button>
      </div>
    </form>
  );
};

export default SwatchesTab;
