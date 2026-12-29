import {
  AccentColor,
  api,
  formatLocalDate,
  SettingsInfo,
  ThemeMode,
  UpdateCheckResult,
} from "../api/client";
import { ACCENT_PRESETS, hexToRgb, normalizeAccentHex } from "./accent";
import { createIcon, el } from "./dom";
import { parseUIFont, sanitizeCustomFontName, UIFontMode } from "./font";
import { isTopmostModal } from "./modalGuard";

export type SettingsTabId = "appearance" | "sources" | "backup" | "about";

export interface SettingsModalOptions {
  onSaved?: (info: SettingsInfo) => void;
  onAppearanceChange?: (theme: ThemeMode, accent: AccentColor) => void;
  onFontChange?: (uiFont: string) => void;
  initialTab?: SettingsTabId;
  initialUpdate?: UpdateCheckResult | null;
  onUpdateChecked?: (res: UpdateCheckResult) => void;
}

export function openSettingsModal(opts: SettingsModalOptions = {}): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-settings");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Cài đặt"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  // === Thanh 4 tab ===
  const tabDefs: { id: SettingsTabId; label: string }[] = [
    { id: "appearance", label: "Giao diện" },
    { id: "sources", label: "Nguồn dữ liệu" },
    { id: "backup", label: "Sao lưu & Dữ liệu" },
    { id: "about", label: "Cập nhật & Thông tin" },
  ];

  const tabsBar = el("div", "settings-tabs");
  tabsBar.setAttribute("role", "tablist");
  const tabBtns = new Map<SettingsTabId, HTMLButtonElement>();
  const aboutTabDot = el("span", "settings-tab-dot");
  aboutTabDot.hidden = !opts.initialUpdate?.updateAvailable;

  const body = el("div", "modal-body settings-body");

  let updating = false;
  let unsubUpdate: (() => void) | null = null;
  let keyDirty = false;
  let appearanceDirty = false;
  let fontDirty = false;

  // =========================================================
  // TAB 1: GIAO DIỆN (Chế độ Tối/Gradient, Màu nhấn, Font chữ)
  // =========================================================
  const appearancePanel = el("div", "settings-tab-panel");

  const appearanceSec = el("section", "settings-section");
  appearanceSec.append(el("h3", "panel-block-title", "Chế độ hiển thị & Màu nhấn"));

  let selectedTheme: ThemeMode =
    document.documentElement.dataset.theme === "light" ? "light" : "dark";
  let selectedAccent: AccentColor = normalizeAccentHex(document.documentElement.dataset.accent);

  const themeGroup = el("div", "appearance-group");
  themeGroup.append(el("span", "field-label", "Chế độ hiển thị"));
  const themeOpts = el("div", "appearance-options");
  const darkBtn = el("button", "appearance-btn");
  darkBtn.type = "button";
  darkBtn.append(createIcon("moon", 13), el("span", undefined, "Tối"));
  const lightBtn = el("button", "appearance-btn");
  lightBtn.type = "button";
  lightBtn.append(createIcon("sun", 13), el("span", undefined, "Gradient"));
  themeOpts.append(darkBtn, lightBtn);
  themeGroup.append(themeOpts);

  const accentGroup = el("div", "appearance-group");
  accentGroup.append(el("span", "field-label", "Màu nhấn"));

  const presetGrid = el("div", "accent-presets-grid");
  const presetBtns = new Map<string, HTMLButtonElement>();
  for (const preset of ACCENT_PRESETS) {
    const btn = el("button", "appearance-btn accent-preset-btn");
    btn.type = "button";
    btn.title = `${preset.label} (${preset.hex})`;
    const sw = el("span", "color-swatch");
    sw.style.backgroundColor = preset.hex;
    btn.append(sw, el("span", undefined, preset.label));
    btn.addEventListener("click", () => void applyAndSaveAppearance(selectedTheme, preset.hex));
    presetBtns.set(preset.hex, btn);
    presetGrid.append(btn);
  }

  const customRow = el("div", "accent-custom-row");
  const customLabel = el("label", "accent-custom-label");
  customLabel.htmlFor = "mv-settings-accent-color";
  customLabel.textContent = "Tùy chọn RGB:";

  const colorInput = el("input", "accent-color-input");
  colorInput.id = "mv-settings-accent-color";
  colorInput.type = "color";
  colorInput.title = "Mở bảng chọn màu RGB";

  const hexInput = el("input", "input input-mono accent-hex-input");
  hexInput.type = "text";
  hexInput.maxLength = 7;
  hexInput.spellcheck = false;
  hexInput.placeholder = "#4C82F7";
  hexInput.title = "Nhập mã màu Hex (#RRGGBB)";

  const rgbReadout = el("span", "accent-rgb-readout mono");

  customRow.append(customLabel, colorInput, hexInput, rgbReadout);
  accentGroup.append(presetGrid, customRow);
  appearanceSec.append(themeGroup, accentGroup);

  // === Mục Font chữ giao diện ===
  const fontSec = el("section", "settings-section");
  fontSec.append(el("h3", "panel-block-title", "Font chữ giao diện"));

  const initialParsedFont = parseUIFont(document.documentElement.dataset.uiFont);
  let selectedFontMode: UIFontMode = initialParsedFont.mode;
  let customFontName = initialParsedFont.customName;

  const fontOptsGrid = el("div", "font-options-grid");
  const fontBeBtn = el("button", "appearance-btn");
  fontBeBtn.type = "button";
  fontBeBtn.textContent = "Be Vietnam Pro";
  fontBeBtn.title = "Mặc định — đóng gói sẵn trong ứng dụng";

  const fontSegoeBtn = el("button", "appearance-btn");
  fontSegoeBtn.type = "button";
  fontSegoeBtn.textContent = "Segoe UI";
  fontSegoeBtn.title = "Font hệ thống Windows";

  const fontCustomBtn = el("button", "appearance-btn");
  fontCustomBtn.type = "button";
  fontCustomBtn.textContent = "Tùy chọn trên máy...";
  fontCustomBtn.title = "Nhập tên font đã cài trên máy của bạn";

  fontOptsGrid.append(fontBeBtn, fontSegoeBtn, fontCustomBtn);

  const fontCustomForm = el("form", "font-custom-row");
  const fontCustomInput = el("input", "input");
  fontCustomInput.type = "text";
  fontCustomInput.placeholder = "Nhập tên font trên máy (vd: Inter, Noto Sans, Tahoma)...";
  fontCustomInput.maxLength = 80;
  fontCustomInput.value = customFontName;

  const fontApplyBtn = el("button", "btn btn-primary btn-sm", "Áp dụng");
  fontApplyBtn.type = "submit";
  fontCustomForm.append(fontCustomInput, fontApplyBtn);

  const fontHelp = el(
    "p",
    "settings-help",
    "Mặc định dùng Be Vietnam Pro đóng gói sẵn (chạy hoàn toàn offline). Số liệu và mã luôn hiển thị bằng JetBrains Mono đóng gói sẵn."
  );

  const appearanceStatus = el("div", "settings-status");
  appearanceStatus.hidden = true;

  const setAppearanceStatus = (kind: "ok" | "error" | "info", msg: string) => {
    appearanceStatus.className = `settings-status settings-status-${kind}`;
    appearanceStatus.textContent = msg;
    appearanceStatus.hidden = false;
  };

  fontSec.append(fontOptsGrid, fontCustomForm, fontHelp, appearanceStatus);
  appearancePanel.append(appearanceSec, fontSec);

  const syncAppearanceBtns = () => {
    const normHex = normalizeAccentHex(selectedAccent);
    darkBtn.classList.toggle("active", selectedTheme === "dark");
    lightBtn.classList.toggle("active", selectedTheme === "light");
    for (const [hex, btn] of presetBtns.entries()) {
      btn.classList.toggle("active", hex === normHex);
    }
    colorInput.value = normHex.toLowerCase();
    if (document.activeElement !== hexInput) {
      hexInput.value = normHex;
    }
    const [r, g, b] = hexToRgb(normHex);
    rgbReadout.textContent = `RGB(${r}, ${g}, ${b})`;
  };

  const syncFontBtns = () => {
    fontBeBtn.classList.toggle("active", selectedFontMode === "be_vietnam_pro");
    fontSegoeBtn.classList.toggle("active", selectedFontMode === "segoe_ui");
    fontCustomBtn.classList.toggle("active", selectedFontMode === "custom");
    fontCustomForm.hidden = selectedFontMode !== "custom";
    if (document.activeElement !== fontCustomInput && customFontName) {
      fontCustomInput.value = customFontName;
    }
  };

  syncAppearanceBtns();
  syncFontBtns();

  const applyAndSaveAppearance = async (theme: ThemeMode, accent: AccentColor) => {
    appearanceDirty = true;
    appearanceStatus.hidden = true;
    selectedTheme = theme;
    selectedAccent = normalizeAccentHex(accent);
    syncAppearanceBtns();
    opts.onAppearanceChange?.(selectedTheme, selectedAccent);
    try {
      await api.saveAppearance(selectedTheme, selectedAccent);
    } catch (err) {
      setAppearanceStatus(
        "error",
        err instanceof Error ? err.message : "Không lưu được cài đặt giao diện."
      );
    }
  };

  const applyAndSaveFont = async (rawFont: string, okMsg?: string) => {
    fontDirty = true;
    appearanceStatus.hidden = true;
    const parsed = parseUIFont(rawFont);
    selectedFontMode = parsed.mode;
    if (parsed.mode === "custom") {
      customFontName = parsed.customName;
    }
    syncFontBtns();
    opts.onFontChange?.(parsed.rawValue);
    try {
      const saved = await api.saveUIFont(parsed.rawValue);
      opts.onSaved?.(saved);
      if (okMsg) {
        setAppearanceStatus("ok", okMsg);
      }
    } catch (err) {
      setAppearanceStatus(
        "error",
        err instanceof Error ? err.message : "Không lưu được cài đặt font chữ."
      );
    }
  };

  darkBtn.addEventListener("click", () => void applyAndSaveAppearance("dark", selectedAccent));
  lightBtn.addEventListener("click", () => void applyAndSaveAppearance("light", selectedAccent));

  colorInput.addEventListener("input", () => {
    appearanceDirty = true;
    const hex = normalizeAccentHex(colorInput.value);
    selectedAccent = hex;
    hexInput.value = hex;
    syncAppearanceBtns();
    opts.onAppearanceChange?.(selectedTheme, hex);
  });
  colorInput.addEventListener("change", () => {
    void applyAndSaveAppearance(selectedTheme, colorInput.value);
  });

  hexInput.addEventListener("input", () => {
    const raw = hexInput.value.trim();
    const withHash = raw.startsWith("#") ? raw : `#${raw}`;
    if (/^#[0-9A-Fa-f]{6}$/.test(withHash)) {
      void applyAndSaveAppearance(selectedTheme, withHash.toUpperCase());
    }
  });
  hexInput.addEventListener("blur", () => {
    hexInput.value = normalizeAccentHex(selectedAccent);
  });

  fontBeBtn.addEventListener("click", () => void applyAndSaveFont("be_vietnam_pro"));
  fontSegoeBtn.addEventListener("click", () => void applyAndSaveFont("segoe_ui"));
  fontCustomBtn.addEventListener("click", () => {
    fontDirty = true;
    selectedFontMode = "custom";
    syncFontBtns();
    fontCustomInput.focus();
    fontCustomInput.select();
  });

  fontCustomForm.addEventListener("submit", (e) => {
    e.preventDefault();
    const cleaned = sanitizeCustomFontName(fontCustomInput.value);
    if (!cleaned) {
      setAppearanceStatus(
        "error",
        "Vui lòng nhập tên font hợp lệ (không chứa ký tự đặc biệt như dấu ngoặc hoặc chấm phẩy)."
      );
      fontCustomInput.focus();
      return;
    }
    fontCustomInput.value = cleaned;
    void applyAndSaveFont(
      `custom:${cleaned}`,
      `Đã áp dụng font "${cleaned}" (nếu máy chưa cài font này, giao diện tự lùi về Be Vietnam Pro).`
    );
  });

  // =========================================================
  // TAB 2: NGUỒN DỮ LIỆU (RAWG API Key + Lưu key ngay trong tab)
  // =========================================================
  const sourcesPanel = el("div", "settings-tab-panel");

  const rawgForm = el("form", "settings-section");
  rawgForm.append(el("h3", "panel-block-title", "Nguồn Game — RAWG API Key"));

  const keyField = el("div", "field");
  const keyLabel = el("label", "field-label", "RAWG API Key");
  keyLabel.htmlFor = "mv-settings-rawg-key";

  const keyRow = el("div", "key-input-row");
  const keyInput = el("input", "input input-mono");
  keyInput.id = "mv-settings-rawg-key";
  keyInput.type = "password";
  keyInput.placeholder = "Dán RAWG API key của bạn...";
  keyInput.autocomplete = "off";

  keyInput.addEventListener("input", () => {
    keyDirty = true;
  });

  let revealed = false;
  const toggleBtn = el("button", "btn btn-ghost btn-sm");
  toggleBtn.type = "button";
  toggleBtn.title = "Hiện / Ẩn API key";
  const syncToggleIcon = () => {
    toggleBtn.replaceChildren(
      createIcon(revealed ? "eyeOff" : "eye", 13),
      el("span", undefined, revealed ? "Ẩn" : "Hiện")
    );
  };
  syncToggleIcon();
  toggleBtn.addEventListener("click", () => {
    revealed = !revealed;
    keyInput.type = revealed ? "text" : "password";
    syncToggleIcon();
  });

  const testBtn = el("button", "btn btn-ghost btn-sm", "Kiểm tra kết nối");
  testBtn.type = "button";

  keyRow.append(keyInput, toggleBtn, testBtn);
  keyField.append(keyLabel, keyRow);

  const rawgActions = el("div", "settings-source-actions");
  const saveKeyBtn = el("button", "btn btn-primary btn-sm", "Lưu API key");
  saveKeyBtn.type = "submit";
  rawgActions.append(saveKeyBtn);

  const guideLine = el("p", "settings-help");
  guideLine.append(
    document.createTextNode("Lấy API key miễn phí (20.000 lượt/tháng cho mục đích cá nhân) tại ")
  );
  const rawgLink = el("button", "source-origin-link", "rawg.io/apidocs");
  rawgLink.type = "button";
  rawgLink.addEventListener("click", () => {
    void api.openExternalURL("https://rawg.io/apidocs").catch(() => {});
  });
  guideLine.append(
    rawgLink,
    document.createTextNode(
      ". Key chỉ lưu cục bộ trong data/config.json, không đưa vào sao lưu ZIP."
    )
  );

  const testStatus = el("div", "settings-status");
  testStatus.hidden = true;

  const setStatus = (kind: "ok" | "error" | "info", msg: string) => {
    testStatus.className = `settings-status settings-status-${kind}`;
    testStatus.textContent = msg;
    testStatus.hidden = false;
  };

  rawgForm.append(keyField, rawgActions, guideLine, testStatus);

  const freeSourcesSec = el("section", "settings-section");
  freeSourcesSec.append(el("h3", "panel-block-title", "Nguồn miễn phí không cần API key"));
  const freeBox = el("div", "settings-free-sources");
  const aniRow = el("div", "settings-free-source-row");
  aniRow.append(
    el("strong", undefined, "AniList"),
    el("span", "settings-free-source-note", "Anime · Manga · Light Novel (sẵn sàng)")
  );
  const rdbRow = el("div", "settings-free-source-row");
  rdbRow.append(
    el("strong", undefined, "RanobeDB"),
    el("span", "settings-free-source-note", "Light Novel — đủ danh sách Vol (sẵn sàng)")
  );
  freeBox.append(aniRow, rdbRow);
  freeSourcesSec.append(freeBox);

  sourcesPanel.append(rawgForm, freeSourcesSec);

  testBtn.addEventListener("click", async () => {
    const key = keyInput.value.trim();
    if (!key) {
      setStatus("error", "Vui lòng dán RAWG API key trước khi kiểm tra.");
      keyInput.focus();
      return;
    }
    testBtn.disabled = true;
    testBtn.textContent = "Đang kiểm tra...";
    setStatus("info", "Đang kết nối tới RAWG...");
    try {
      await api.testRAWGAPIKey(key);
      setStatus("ok", "Kết nối RAWG thành công! API key hợp lệ.");
    } catch (err) {
      setStatus("error", err instanceof Error ? err.message : "Kiểm tra kết nối thất bại.");
    } finally {
      testBtn.disabled = false;
      testBtn.textContent = "Kiểm tra kết nối";
    }
  });

  rawgForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    saveKeyBtn.disabled = true;
    saveKeyBtn.textContent = "Đang lưu...";
    try {
      const saved = await api.saveRAWGAPIKey(keyInput.value.trim());
      keyDirty = false;
      opts.onSaved?.(saved);
      setStatus(
        "ok",
        saved.hasRawgKey
          ? "Đã lưu RAWG API key vào data/config.json."
          : "Đã xóa RAWG API key khỏi data/config.json."
      );
    } catch (err) {
      setStatus("error", err instanceof Error ? err.message : "Không lưu được RAWG API key.");
    } finally {
      saveKeyBtn.disabled = false;
      saveKeyBtn.textContent = "Lưu API key";
    }
  });

  // =========================================================
  // TAB 3: SAO LƯU & DỮ LIỆU (Tự sao lưu + Cache WebView2)
  // =========================================================
  const backupPanel = el("div", "settings-tab-panel");

  const autoBackupSec = el("section", "settings-section");
  autoBackupSec.append(el("h3", "panel-block-title", "Tự sao lưu khi đóng app"));

  const autoCheckLbl = el("label", "merge-opt-check");
  const autoBackupCb = el("input");
  autoBackupCb.type = "checkbox";
  autoBackupCb.checked = true;
  autoCheckLbl.append(
    autoBackupCb,
    el(
      "span",
      undefined,
      "Tự sao lưu ZIP mỗi lần đóng app (ghi đè file ngày hôm nay, giữ 5 ngày gần nhất)"
    )
  );

  const autoDirRow = el("div", "key-input-row");
  const autoDirInput = el("input", "input input-mono");
  autoDirInput.type = "text";
  autoDirInput.readOnly = true;
  autoDirInput.placeholder = "Mặc định: data/backups/";

  const pickAutoDirBtn = el("button", "btn btn-ghost btn-sm", "Chọn thư mục...");
  pickAutoDirBtn.type = "button";
  const resetAutoDirBtn = el("button", "btn btn-ghost btn-sm", "Mặc định");
  resetAutoDirBtn.type = "button";
  resetAutoDirBtn.title = "Quay lại thư mục mặc định data/backups/";
  autoDirRow.append(autoDirInput, pickAutoDirBtn, resetAutoDirBtn);

  const autoBackupMeta = el("p", "settings-help", "Lần tự sao lưu gần nhất: Chưa có");
  const autoBackupStatus = el("div", "settings-status");
  autoBackupStatus.hidden = true;

  autoBackupSec.append(autoCheckLbl, autoDirRow, autoBackupMeta, autoBackupStatus);

  let autoBackupDir = "";
  let defaultBackupsDir = "";

  const setAutoBackupStatus = (kind: "ok" | "error", msg: string) => {
    autoBackupStatus.className = `settings-status settings-status-${kind}`;
    autoBackupStatus.textContent = msg;
    autoBackupStatus.hidden = false;
  };

  const syncAutoBackupUI = (info: SettingsInfo) => {
    autoBackupCb.checked = info.autoBackupEnabled;
    autoBackupDir = info.autoBackupDir;
    defaultBackupsDir = info.effectiveAutoBackupDir;
    autoDirInput.value = info.autoBackupDir || info.effectiveAutoBackupDir;
    autoDirInput.title = autoDirInput.value;
    pickAutoDirBtn.disabled = !info.autoBackupEnabled;
    resetAutoDirBtn.disabled = !info.autoBackupEnabled || !info.autoBackupDir;
    const lastLabel = info.lastAutoBackupAt
      ? formatLocalDate(info.lastAutoBackupAt)
      : info.lastAutoBackupDay;
    autoBackupMeta.textContent = lastLabel
      ? `Lần tự sao lưu gần nhất: ${lastLabel} · File: MediaVault-auto-YYYYMMDD.zip (không gồm API key)`
      : "Chưa có bản tự sao lưu nào · File: MediaVault-auto-YYYYMMDD.zip (không gồm API key)";
    if (info.lastAutoBackupError) {
      const errTime = info.lastAutoBackupErrorAt
        ? ` (${formatLocalDate(info.lastAutoBackupErrorAt)})`
        : "";
      setAutoBackupStatus(
        "error",
        `Lần tự sao lưu trước bị lỗi${errTime}: ${info.lastAutoBackupError}`
      );
    }
  };

  const saveAutoBackup = async (enabled: boolean, dir: string, okMsg?: string) => {
    autoBackupStatus.hidden = true;
    try {
      const saved = await api.saveAutoBackupSettings(enabled, dir);
      syncAutoBackupUI(saved);
      opts.onSaved?.(saved);
      if (okMsg) setAutoBackupStatus("ok", okMsg);
    } catch (err) {
      setAutoBackupStatus(
        "error",
        err instanceof Error ? err.message : "Không lưu được cài đặt tự sao lưu."
      );
      autoDirInput.value = autoBackupDir || defaultBackupsDir;
    }
  };

  autoBackupCb.addEventListener("change", () => {
    void saveAutoBackup(autoBackupCb.checked, autoBackupDir);
  });

  pickAutoDirBtn.addEventListener("click", async () => {
    pickAutoDirBtn.disabled = true;
    try {
      const chosen = await api.pickAutoBackupDir();
      if (chosen) {
        await saveAutoBackup(
          autoBackupCb.checked,
          chosen,
          "Đã đổi thư mục tự sao lưu. Bản ZIP tiếp theo sẽ được tạo khi bạn đóng app."
        );
      }
    } catch (err) {
      setAutoBackupStatus(
        "error",
        err instanceof Error ? err.message : "Không chọn được thư mục."
      );
    } finally {
      pickAutoDirBtn.disabled = !autoBackupCb.checked;
    }
  });

  resetAutoDirBtn.addEventListener("click", () => {
    void saveAutoBackup(
      autoBackupCb.checked,
      "",
      "Đã đưa thư mục tự sao lưu về mặc định (data/backups/)."
    );
  });

  // === Bộ nhớ đệm WebView2 ===
  const cacheSec = el("section", "settings-section");
  const cacheHead = el("div", "settings-sec-head");
  cacheHead.append(el("h3", "panel-block-title", "Bộ nhớ đệm (WebView2)"));
  const clearCacheBtn = el("button", "btn btn-ghost btn-sm");
  clearCacheBtn.type = "button";
  clearCacheBtn.append(createIcon("trash", 12), el("span", undefined, "Xóa cache WebView"));
  cacheHead.append(clearCacheBtn);

  const cacheMeta = el("p", "settings-help", "Dung lượng data/webview/: đang tính...");
  const cacheNote = el(
    "p",
    "settings-help",
    "App tự động dọn cache WebView2 mỗi khi đóng. Xóa cache không làm mất thư viện, ảnh bìa hay cài đặt."
  );
  const cacheStatus = el("div", "settings-status");
  cacheStatus.hidden = true;
  cacheSec.append(cacheHead, cacheMeta, cacheNote, cacheStatus);

  const formatSize = (bytes: number): string => {
    if (bytes <= 0) return "0 MB";
    if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(0)} KB`;
    return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  };

  const syncWebViewCacheUI = (sizeBytes: number, pendingFull: boolean) => {
    cacheMeta.textContent = pendingFull
      ? `Dung lượng data/webview/: ${formatSize(sizeBytes)} (đã hẹn xóa sạch khi đóng / mở lại app)`
      : `Dung lượng data/webview/: ${formatSize(sizeBytes)}`;
  };

  clearCacheBtn.addEventListener("click", async () => {
    clearCacheBtn.disabled = true;
    cacheStatus.hidden = true;
    try {
      const res = await api.clearWebViewCache();
      syncWebViewCacheUI(res.remainingBytes, res.scheduledFullClean);
      cacheStatus.className = "settings-status settings-status-ok";
      cacheStatus.textContent =
        res.freedBytes > 0
          ? `Đã dọn ngay ${formatSize(res.freedBytes)}. Phần đang được WebView2 sử dụng sẽ tự xóa sạch khi đóng/mở lại app.`
          : "Đã hẹn xóa sạch toàn bộ thư mục data/webview/ ngay khi đóng hoặc mở lại app.";
      cacheStatus.hidden = false;
    } catch (err) {
      cacheStatus.className = "settings-status settings-status-error";
      cacheStatus.textContent =
        err instanceof Error ? err.message : "Không xóa được cache WebView.";
      cacheStatus.hidden = false;
    } finally {
      clearCacheBtn.disabled = false;
    }
  });

  backupPanel.append(autoBackupSec, cacheSec);

  // =========================================================
  // TAB 4: CẬP NHẬT & THÔNG TIN
  // =========================================================
  const aboutPanel = el("div", "settings-tab-panel");

  const aboutSec = el("section", "settings-section");
  const aboutHead = el("div", "settings-sec-head");
  aboutHead.append(el("h3", "panel-block-title", "Phiên bản & Cập nhật"));
  const checkUpdateBtn = el("button", "btn btn-ghost btn-sm");
  checkUpdateBtn.type = "button";
  checkUpdateBtn.append(createIcon("refresh", 12), el("span", undefined, "Kiểm tra cập nhật"));
  aboutHead.append(checkUpdateBtn);

  const infoKv = el("dl", "kv-list");
  const verDd = el("dd", "mono", "—");
  const repoDd = el("dd");
  const repoLinkBtn = el("button", "source-origin-link", "TrungHieu163/MediaVault");
  repoLinkBtn.type = "button";
  let repoUrl = "https://github.com/TrungHieu163/MediaVault";
  repoLinkBtn.addEventListener("click", () => {
    void api.openExternalURL(repoUrl).catch(() => {});
  });
  repoDd.append(repoLinkBtn);
  const dataDd = el("dd", "mono", "—");
  const cfgDd = el("dd", "mono", "—");
  infoKv.append(
    el("dt", undefined, "Phiên bản"),
    verDd,
    el("dt", undefined, "Kho GitHub"),
    repoDd,
    el("dt", undefined, "Thư mục data/"),
    dataDd,
    el("dt", undefined, "File cấu hình"),
    cfgDd
  );

  const updateStatus = el("div", "settings-status");
  updateStatus.hidden = true;

  const updateBox = el("div", "update-box");
  updateBox.hidden = true;

  aboutSec.append(aboutHead, infoKv, updateStatus, updateBox);
  aboutPanel.append(aboutSec);

  const setUpdateStatus = (kind: "ok" | "error" | "info", msg: string) => {
    updateStatus.className = `settings-status settings-status-${kind}`;
    updateStatus.textContent = msg;
    updateStatus.hidden = false;
  };

  const formatMB = (bytes: number) =>
    bytes > 0 ? `${(bytes / (1024 * 1024)).toFixed(1)} MB` : "";

  const footer = el("div", "modal-footer");
  const footerHint = el(
    "span",
    "modal-footer-hint",
    "Thay đổi giao diện, font chữ và tự sao lưu được lưu tự động"
  );
  const doneBtn = el("button", "btn btn-ghost", "Đóng");
  doneBtn.type = "button";
  footer.append(footerHint, doneBtn);

  const setTabsDisabled = (disabled: boolean) => {
    for (const btn of tabBtns.values()) {
      btn.disabled = disabled;
    }
  };

  const renderUpdateAvailable = (res: UpdateCheckResult) => {
    aboutTabDot.hidden = false;
    const frag = document.createDocumentFragment();
    const head = el("div", "update-box-head");
    head.append(
      el("strong", undefined, `Có phiên bản mới: v${res.latestVersion}`),
      el(
        "span",
        "mono muted-text",
        [formatMB(res.assetSize), res.publishedAt ? formatLocalDate(res.publishedAt) : ""]
          .filter(Boolean)
          .join(" · ")
      )
    );
    frag.append(head);

    if (res.releaseNotes) {
      frag.append(el("div", "update-notes", res.releaseNotes));
    }

    if (res.expectedSha256) {
      frag.append(
        el(
          "div",
          "update-sha mono",
          `SHA-256: ${res.expectedSha256.slice(0, 16)}…${res.expectedSha256.slice(-8)}`
        )
      );
    }

    const progWrap = el("div", "update-prog-wrap");
    progWrap.hidden = true;
    const progBar = el("div", "refresh-progress-bar");
    const progFill = el("div", "refresh-progress-fill");
    progBar.append(progFill);
    const progText = el("div", "muted-text", "");
    progWrap.append(progBar, progText);
    frag.append(progWrap);

    const actionsRow = el("div", "update-actions-row");
    if (res.releaseUrl) {
      const relBtn = el("button", "btn btn-ghost btn-sm");
      relBtn.type = "button";
      relBtn.append(createIcon("externalLink", 12), el("span", undefined, "Xem trên GitHub"));
      relBtn.addEventListener("click", () => void api.openExternalURL(res.releaseUrl).catch(() => {}));
      actionsRow.append(relBtn);
    }

    if (res.downloadUrl && res.expectedSha256) {
      const applyBtn = el("button", "btn btn-primary btn-sm");
      applyBtn.type = "button";
      applyBtn.append(createIcon("download", 12), el("span", undefined, "Tải & cập nhật ngay"));
      applyBtn.addEventListener("click", async () => {
        if (updating) return;
        updating = true;
        applyBtn.disabled = true;
        checkUpdateBtn.disabled = true;
        doneBtn.disabled = true;
        closeBtn.disabled = true;
        setTabsDisabled(true);
        updateStatus.hidden = true;
        progWrap.hidden = false;
        progFill.style.width = "0%";
        progText.textContent = "Đang kết nối tới GitHub...";

        unsubUpdate = api.onUpdateProgress((p) => {
          progFill.style.width = `${p.percent}%`;
          progText.textContent = p.message || `${p.percent}%`;
        });

        try {
          await api.downloadAndApplyUpdate(res.downloadUrl, res.expectedSha256, res.assetSize);
          progFill.style.width = "100%";
          progText.textContent = "Đã tải xong và xác thực SHA-256. Đang khởi động lại...";
        } catch (err) {
          setUpdateStatus("error", err instanceof Error ? err.message : "Cập nhật thất bại.");
          updating = false;
          applyBtn.disabled = false;
          checkUpdateBtn.disabled = false;
          doneBtn.disabled = false;
          closeBtn.disabled = false;
          setTabsDisabled(false);
          progWrap.hidden = true;
        } finally {
          unsubUpdate?.();
          unsubUpdate = null;
        }
      });
      actionsRow.append(applyBtn);
    } else {
      setUpdateStatus(
        "error",
        "Bản phát hành trên GitHub thiếu file MediaVault.exe hoặc mã SHA-256 nên không thể tự cập nhật."
      );
    }

    frag.append(
      actionsRow,
      el(
        "div",
        "update-note-small",
        "Lưu ý: file .exe không ký số có thể khiến Windows SmartScreen hỏi xác nhận khi mở bản mới. Dữ liệu trong data/ luôn giữ nguyên."
      )
    );

    updateBox.replaceChildren(frag);
    updateBox.hidden = false;
  };

  checkUpdateBtn.addEventListener("click", async () => {
    if (updating) return;
    checkUpdateBtn.disabled = true;
    updateBox.hidden = true;
    setUpdateStatus("info", "Đang kiểm tra bản phát hành mới nhất trên GitHub...");
    try {
      const res = await api.checkForUpdate();
      opts.onUpdateChecked?.(res);
      if (res.updateAvailable) {
        updateStatus.hidden = true;
        renderUpdateAvailable(res);
      } else {
        aboutTabDot.hidden = true;
        setUpdateStatus("ok", `Bạn đang dùng phiên bản mới nhất (v${res.currentVersion}).`);
      }
    } catch (err) {
      setUpdateStatus("error", err instanceof Error ? err.message : "Không kiểm tra được cập nhật.");
    } finally {
      checkUpdateBtn.disabled = false;
    }
  });

  // === Gắn các panel vào body & quản lý chuyển tab ===
  const panels: Record<SettingsTabId, HTMLElement> = {
    appearance: appearancePanel,
    sources: sourcesPanel,
    backup: backupPanel,
    about: aboutPanel,
  };
  body.append(appearancePanel, sourcesPanel, backupPanel, aboutPanel);

  const selectTab = (tabId: SettingsTabId) => {
    if (updating) return;
    for (const [id, btn] of tabBtns.entries()) {
      const active = id === tabId;
      btn.classList.toggle("active", active);
      btn.setAttribute("aria-selected", active ? "true" : "false");
      panels[id].hidden = !active;
    }
    if (tabId === "sources") {
      footerHint.textContent = "Bấm \"Lưu API key\" sau khi thay đổi RAWG API key";
    } else {
      footerHint.textContent = "Thay đổi giao diện, font chữ và tự sao lưu được lưu tự động";
    }
  };

  for (const def of tabDefs) {
    const btn = el("button", "settings-tab");
    btn.type = "button";
    btn.setAttribute("role", "tab");
    btn.append(el("span", undefined, def.label));
    if (def.id === "about") {
      btn.append(aboutTabDot);
    }
    btn.addEventListener("click", () => selectTab(def.id));
    tabBtns.set(def.id, btn);
    tabsBar.append(btn);
  }

  modal.append(header, tabsBar, body, footer);
  backdrop.append(modal);

  // Tải cài đặt hiện tại từ data/config.json
  void (async () => {
    try {
      const info = await api.getSettings();
      if (!keyDirty) {
        keyInput.value = info.rawgApiKey;
      }
      if (!appearanceDirty) {
        selectedTheme = info.theme === "light" ? "light" : "dark";
        selectedAccent = normalizeAccentHex(info.accent);
        syncAppearanceBtns();
      }
      if (!fontDirty) {
        const parsed = parseUIFont(info.uiFont);
        selectedFontMode = parsed.mode;
        customFontName = parsed.customName;
        syncFontBtns();
      }
      syncAutoBackupUI(info);
      syncWebViewCacheUI(info.webViewSizeBytes, info.clearWebViewPending);
      verDd.textContent = `v${info.version}`;
      if (info.repoUrl) {
        repoUrl = info.repoUrl;
        repoLinkBtn.textContent = info.repoUrl.replace(/^https?:\/\/github\.com\//i, "");
      }
      dataDd.textContent = info.dataDir;
      cfgDd.textContent = info.configPath;
    } catch (err) {
      setAppearanceStatus(
        "error",
        err instanceof Error ? err.message : "Không đọc được cấu hình."
      );
    }
  })();

  const cleanup = () => {
    if (updating) return;
    unsubUpdate?.();
    unsubUpdate = null;
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop)) {
      e.preventDefault();
      cleanup();
    }
  };

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", cleanup);
  doneBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) cleanup();
  });

  document.body.append(backdrop);

  const defaultTab: SettingsTabId =
    opts.initialTab ?? (opts.initialUpdate?.updateAvailable ? "about" : "appearance");
  selectTab(defaultTab);
  if (opts.initialUpdate?.updateAvailable) {
    renderUpdateAvailable(opts.initialUpdate);
  }
}
