export const PROVINCES: Record<string, string> = {
  AB: "Alberta",
  BC: "British Columbia",
  MB: "Manitoba",
  NB: "New Brunswick",
  NL: "Newfoundland and Labrador",
  NT: "Northwest Territories",
  NS: "Nova Scotia",
  NU: "Nunavut",
  ON: "Ontario",
  PE: "Prince Edward Island",
  QC: "Quebec",
  SK: "Saskatchewan",
  YT: "Yukon",
};

export const dollars = (n: number) => `$${n.toLocaleString("en-US")}`;

export const percent = (bps: number) => `${(bps / 100).toFixed(2)}%`;

export const day = (iso: string) =>
  new Date(iso).toLocaleDateString("en-CA", { year: "numeric", month: "long", day: "numeric" });

/** Reads "$92,000" or "92 000" as 92000. Returns null for anything that is not a whole number. */
export function wholeNumber(text: string): number | null {
  const digits = text.replace(/[$,\s]/g, "");
  return /^\d{1,9}$/.test(digits) ? Number(digits) : null;
}
