export const DEFAULT_UI_FONT = "be_vietnam_pro";

export type UIFontMode = "be_vietnam_pro" | "segoe_ui" | "custom";

export interface ParsedUIFont {
  mode: UIFontMode;
  customName: string;
  rawValue: string;
}

const INVALID_FONT_CHARS_RE = /["';{}\\\r\n\t()<>/]|\/\*|\*\//g;

export function sanitizeCustomFontName(raw: string): string {
  return raw.replace(INVALID_FONT_CHARS_RE, "").trim().slice(0, 80);
}

export function parseUIFont(raw: string | null | undefined): ParsedUIFont {
  const s = (raw ?? "").trim();
  const low = s.toLowerCase();
  if (!s || low === "be_vietnam_pro") {
    return { mode: "be_vietnam_pro", customName: "", rawValue: "be_vietnam_pro" };
  }
  if (low === "segoe_ui") {
    return { mode: "segoe_ui", customName: "", rawValue: "segoe_ui" };
  }
  if (low.startsWith("custom:")) {
    const clean = sanitizeCustomFontName(s.slice("custom:".length));
    if (clean) {
      return { mode: "custom", customName: clean, rawValue: `custom:${clean}` };
    }
  }
  return { mode: "be_vietnam_pro", customName: "", rawValue: "be_vietnam_pro" };
}

export function buildUIFontStack(raw: string | null | undefined): string {
  const parsed = parseUIFont(raw);
  if (parsed.mode === "segoe_ui") {
    return '"Segoe UI", "Yu Gothic UI", "Meiryo", sans-serif';
  }
  if (parsed.mode === "custom" && parsed.customName) {
    return `"${parsed.customName}", "Be Vietnam Pro", "Segoe UI", "Yu Gothic UI", "Meiryo", sans-serif`;
  }
  return '"Be Vietnam Pro", "Segoe UI", "Yu Gothic UI", "Meiryo", sans-serif';
}

export function applyUIFont(raw: string | null | undefined): string {
  const parsed = parseUIFont(raw);
  const root = document.documentElement;
  root.dataset.uiFont = parsed.rawValue;
  root.style.setProperty("--font-ui", buildUIFontStack(parsed.rawValue));
  try {
    window.localStorage.setItem("mv_ui_font", parsed.rawValue);
  } catch {
    // Bỏ qua nếu localStorage bị hạn chế.
  }
  return parsed.rawValue;
}
