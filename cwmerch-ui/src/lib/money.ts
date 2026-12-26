import type { ShopSettings } from "../api/types";

// formatMoney renders an amount with the shop's WooCommerce currency options
// (symbol, position, separators, decimals) from GET /v1/shop/settings.
const NBSP = "\u00a0";
// LRI…PDI: an amount stays one left-to-right run inside right-to-left text
// (else Arabic pages show "DT 12,500" reordered around the symbol).
const LRI = "\u2066";
const PDI = "\u2069";

export type MoneyFormat = Partial<Pick<ShopSettings, "decimals" | "thousandSeparator" | "decimalSeparator" | "currencySymbol" | "currency" | "currencyPosition">>;
export type Amount = number | string | null | undefined;

export const formatMoney = (amount: Amount, settings: MoneyFormat = {}) => {
  const decimals = Number.isFinite(Number(settings.decimals)) ? Number(settings.decimals) : 2;
  const thousand = settings.thousandSeparator ?? ",";
  const decimal = settings.decimalSeparator ?? ".";
  const symbol = settings.currencySymbol ?? settings.currency ?? "";
  const n = Number(amount) || 0;
  const negative = n < 0;
  const fixed = Math.abs(n).toFixed(decimals);
  const [int, frac] = fixed.split(".");
  const grouped = int.replace(/\B(?=(\d{3})+(?!\d))/g, thousand);
  const number = frac ? `${grouped}${decimal}${frac}` : grouped;
  let out: string;
  switch (settings.currencyPosition) {
    case "right":
      out = `${number}${symbol}`;
      break;
    case "left_space":
      out = `${symbol}${NBSP}${number}`;
      break;
    case "right_space":
      out = `${number}${NBSP}${symbol}`;
      break;
    default:
      out = `${symbol}${number}`;
  }
  return `${LRI}${negative ? `-${out}` : out}${PDI}`;
};
