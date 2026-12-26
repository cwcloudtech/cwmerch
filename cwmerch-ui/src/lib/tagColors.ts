// The palette a new tag's color is picked from (the API's woo.tagPalette):
// saturated enough for a badge, dark enough for white text.
export const TAG_PALETTE = [
  "#e11d48", "#db2777", "#c026d3", "#9333ea", "#7c3aed", "#4f46e5",
  "#2563eb", "#0284c7", "#0891b2", "#0d9488", "#059669", "#16a34a",
  "#65a30d", "#ca8a04", "#d97706", "#ea580c", "#dc2626", "#57534e",
];

export const randomTagColor = (not?: string) => {
  const pool = TAG_PALETTE.filter((c) => c !== not);
  return pool[Math.floor(Math.random() * pool.length)];
};
