import { useMemo } from "react";
import { useI18n } from "../i18n/I18nContext";
import { Select } from "./Select";

const offsetOf = (zone: string) => {
  try {
    const part = new Intl.DateTimeFormat("en-US", { timeZone: zone, timeZoneName: "longOffset" }).formatToParts(new Date()).find((p) => p.type === "timeZoneName");
    return (part?.value || "").replace("GMT", "UTC") || "UTC";
  } catch {
    return "";
  }
};

// TimezoneSelect lists every timezone (the browser's own list) with today's
// offset; the select has a search box.
const TimezoneSelect = ({ id, value, onChange }: { id: string; value: string | null; onChange: (zone: string) => void }) => {
  const { t } = useI18n();
  const options = useMemo(() => {
    const all = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : [];
    const zones = [...new Set([...all, "Africa/Tunis", "Europe/Paris", "UTC", ...(value ? [value] : [])])].sort();
    return zones.map((z) => ({ value: z, label: `${z.replace(/_/g, " ")} (${offsetOf(z)})` }));
  }, [value]);
  return <Select id={id} className="input" value={value ?? ""} onChange={onChange} options={[{ value: "", label: t("settings.choose") }, ...options]} />;
};

export default TimezoneSelect;
