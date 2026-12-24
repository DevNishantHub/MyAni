export const audioOptions = { sub: "Sub", dub: "English dub" };
export const themes = {
  light: "Paper Light", kanagawa: "Kanagawa Wave", "tokyo-night": "Tokyo Night",
  "rose-pine": "Rosé Pine Dawn", dark: "Ink Dark", system: "Match device",
};
export const formats = {
  "": "All formats", tv: "TV series", movie: "Film", ova: "OVA", ona: "Web animation (ONA)",
  special: "Special", tv_special: "TV special", music: "Music", cm: "Commercial", pv: "Promotional video",
};
export const discoverOrders = {
  relevance: "Recommended", popular: "Most popular", score: "Highest rated", newest: "Newest releases", title: "Title A–Z",
};
export const watchlistOrders = { updated: "Recently updated", title: "Title A–Z", score: "Highest score", priority: "Priority" };

const latestYear = new Date().getFullYear() + 1;
export const years = Array.from({ length: latestYear - 1917 + 1 }, (_, index) => latestYear - index);
export const deviceZone = Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
export const zones = [...new Set(["UTC", deviceZone, ...(Intl.supportedValuesOf?.("timeZone") || [])])];

export function timezoneOptions(current) {
  return current && !zones.includes(current) ? [current, ...zones] : zones;
}
