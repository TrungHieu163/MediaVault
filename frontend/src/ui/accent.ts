import { ThemeMode } from "../api/client";

export interface AccentPreset {
  id: string;
  label: string;
  hex: string;
}

export const DEFAULT_ACCENT_HEX = "#4C82F7";

export const ACCENT_PRESETS: AccentPreset[] = [
  { id: "blue", label: "Xanh thép", hex: "#4C82F7" },
  { id: "orange", label: "Cam gạch", hex: "#D96B43" },
  { id: "teal", label: "Xanh ngọc", hex: "#2EA89C" },
  { id: "green", label: "Xanh lá", hex: "#4EA86E" },
  { id: "violet", label: "Tím oải hương", hex: "#8B6CF6" },
  { id: "rose", label: "Hồng đào", hex: "#D95B82" },
];

const HEX_RE = /^#[0-9A-Fa-f]{6}$/;

export function normalizeAccentHex(raw: string | null | undefined): string {
  const s = (raw ?? "").trim();
  const low = s.toLowerCase();
  if (low === "blue") return "#4C82F7";
  if (low === "orange") return "#D96B43";
  if (HEX_RE.test(s)) return s.toUpperCase();
  return DEFAULT_ACCENT_HEX;
}

export function hexToRgb(hex: string): [number, number, number] {
  const clean = normalizeAccentHex(hex);
  const r = Number.parseInt(clean.slice(1, 3), 16);
  const g = Number.parseInt(clean.slice(3, 5), 16);
  const b = Number.parseInt(clean.slice(5, 7), 16);
  return [r, g, b];
}

function rgbToHex(r: number, g: number, b: number): string {
  const clamp = (n: number) => Math.max(0, Math.min(255, Math.round(n)));
  const to2 = (n: number) => clamp(n).toString(16).padStart(2, "0");
  return `#${to2(r)}${to2(g)}${to2(b)}`.toUpperCase();
}

function mixRgb(
  a: [number, number, number],
  b: [number, number, number],
  weightB: number
): [number, number, number] {
  const wA = 1 - weightB;
  return [
    a[0] * wA + b[0] * weightB,
    a[1] * wA + b[1] * weightB,
    a[2] * wA + b[2] * weightB,
  ];
}

function relativeLuminance([r, g, b]: [number, number, number]): number {
  const toLinear = (c: number) => {
    const s = c / 255;
    return s <= 0.03928 ? s / 12.92 : Math.pow((s + 0.055) / 1.055, 2.4);
  };
  return 0.2126 * toLinear(r) + 0.7152 * toLinear(g) + 0.0722 * toLinear(b);
}

/**
 * Tính và áp bộ biến CSS màu nhấn lên :root từ bất kỳ mã màu RGB (#RRGGBB) nào,
 * tự động hài hòa với cả Dark Mode và chế độ Gradient tối theo màu nhấn.
 */
export function applyAccentTokens(theme: ThemeMode, accent: string): string {
  const hex = normalizeAccentHex(accent);
  const rgb = hexToRgb(hex);

  const hoverRgb = mixRgb(rgb, [0, 0, 0], 0.12);
  const fillRgb = mixRgb(rgb, [0, 0, 0], 0.18);
  const fillHoverRgb = mixRgb(rgb, [0, 0, 0], 0.27);
  const selectedRgb =
    theme === "light"
      ? mixRgb([22, 22, 30], rgb, 0.22)
      : mixRgb([25, 25, 28], rgb, 0.18);

  // Nền gradient tối sâu ánh nhẹ theo màu nhấn (kèm 1 góc ánh phụ lệch sắc nhẹ cho chiều sâu).
  const shiftRgb: [number, number, number] = [rgb[2], rgb[0], rgb[1]];
  const gradA = mixRgb([16, 16, 22], rgb, 0.18);
  const gradB = mixRgb([11, 11, 15], rgb, 0.06);
  const gradC = mixRgb([16, 15, 24], mixRgb(rgb, shiftRgb, 0.35), 0.14);
  const gradBorder = mixRgb([42, 42, 52], rgb, 0.22);

  const onFill = relativeLuminance(fillRgb) > 0.56 ? "#141416" : "#FFFFFF";

  const root = document.documentElement;
  root.dataset.accent = hex;
  root.style.setProperty("--accent", hex);
  root.style.setProperty("--accent-hover", rgbToHex(...hoverRgb));
  root.style.setProperty("--accent-fill", rgbToHex(...fillRgb));
  root.style.setProperty("--accent-fill-hover", rgbToHex(...fillHoverRgb));
  root.style.setProperty("--accent-selected", rgbToHex(...selectedRgb));
  root.style.setProperty("--accent-on-fill", onFill);
  root.style.setProperty("--grad-a", rgbToHex(...gradA));
  root.style.setProperty("--grad-b", rgbToHex(...gradB));
  root.style.setProperty("--grad-c", rgbToHex(...gradC));
  root.style.setProperty("--grad-border", rgbToHex(...gradBorder));
  root.style.setProperty(
    "--grad-bg",
    `radial-gradient(ellipse 80% 60% at 15% 0%, rgba(${rgb[0]}, ${rgb[1]}, ${rgb[2]}, 0.16), transparent 65%), radial-gradient(ellipse 70% 55% at 95% 100%, rgba(${Math.round(rgb[0] * 0.65 + shiftRgb[0] * 0.35)}, ${Math.round(rgb[1] * 0.65 + shiftRgb[1] * 0.35)}, ${Math.round(rgb[2] * 0.65 + shiftRgb[2] * 0.35)}, 0.12), transparent 65%), linear-gradient(145deg, ${rgbToHex(...gradA)} 0%, ${rgbToHex(...gradB)} 52%, ${rgbToHex(...gradC)} 100%)`
  );

  return hex;
}
