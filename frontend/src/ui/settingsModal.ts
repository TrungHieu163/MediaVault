import { AccentColor, api, SettingsInfo, ThemeMode } from "../api/client";
import { createIcon, el } from "./dom";

export interface SettingsModalOptions {
  onSaved?: (info: SettingsInfo) => void;
  onAppearanceChange?: (theme: ThemeMode, accent: AccentColor) => void;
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

  const form = el("form", "modal-form");
  const body = el("div", "modal-body settings-body");

  // === Mục RAWG API Key ===
  const rawgSec = el("section", "settings-section");
  rawgSec.append(el("h3", "panel-block-title", "Nguồn Game — RAWG API Key"));

  const keyField = el("div", "field");
  const keyLabel = el("label", "field-label", "RAWG API Key");
  keyLabel.htmlFor = "mv-settings-rawg-key";

  const keyRow = el("div", "key-input-row");
  const keyInput = el("input", "input input-mono");
  keyInput.id = "mv-settings-rawg-key";
  keyInput.type = "password";
  keyInput.placeholder = "Dán RAWG API key của bạn...";
  keyInput.autocomplete = "off";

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

  const guideLine = el("p", "settings-help");
  guideLine.append(
    document.createTextNode("Lấy API key miễn phí (20.000 lượt/tháng cho mục đích cá nhân) tại ")
  );
  const rawgLink = el("button", "source-origin-link", "rawg.io/apidocs");
  rawgLink.type = "button";
  rawgLink.addEventListener("click", () => {
    void api.openExternalURL("https://rawg.io/apidocs");
  });
  guideLine.append(
    rawgLink,
    document.createTextNode(". Key chỉ lưu cục bộ trong data/config.json, không đưa vào sao lưu ZIP.")
  );

  const testStatus = el("div", "settings-status");
  testStatus.hidden = true;

  rawgSec.append(keyField, guideLine, testStatus);

  // === Mục Giao diện (Dark / Light & Màu nhấn) ===
  const appearanceSec = el("section", "settings-section");
  appearanceSec.append(el("h3", "panel-block-title", "Giao diện & Màu nhấn"));

  const appGrid = el("div", "appearance-grid");

  let selectedTheme: ThemeMode =
    document.documentElement.dataset.theme === "light" ? "light" : "dark";
  let selectedAccent: AccentColor =
    document.documentElement.dataset.accent === "orange" ? "orange" : "blue";

  const themeGroup = el("div", "appearance-group");
  themeGroup.append(el("span", "field-label", "Chế độ hiển thị"));
  const themeOpts = el("div", "appearance-options");
  const darkBtn = el("button", "appearance-btn");
  darkBtn.type = "button";
  darkBtn.append(createIcon("moon", 13), el("span", undefined, "Tối"));
  const lightBtn = el("button", "appearance-btn");
  lightBtn.type = "button";
  lightBtn.append(createIcon("sun", 13), el("span", undefined, "Sáng"));
  themeOpts.append(darkBtn, lightBtn);
  themeGroup.append(themeOpts);

  const accentGroup = el("div", "appearance-group");
  accentGroup.append(el("span", "field-label", "Màu nhấn"));
  const accentOpts = el("div", "appearance-options");
  const blueBtn = el("button", "appearance-btn");
  blueBtn.type = "button";
  blueBtn.append(el("span", "color-swatch color-swatch-blue"), el("span", undefined, "Xanh thép"));
  const orangeBtn = el("button", "appearance-btn");
  orangeBtn.type = "button";
  orangeBtn.append(el("span", "color-swatch color-swatch-orange"), el("span", undefined, "Cam gạch"));
  accentOpts.append(blueBtn, orangeBtn);
  accentGroup.append(accentOpts);

  appGrid.append(themeGroup, accentGroup);
  appearanceSec.append(appGrid);

  const syncAppearanceBtns = () => {
    darkBtn.classList.toggle("active", selectedTheme === "dark");
    lightBtn.classList.toggle("active", selectedTheme === "light");
    blueBtn.classList.toggle("active", selectedAccent === "blue");
    orangeBtn.classList.toggle("active", selectedAccent === "orange");
  };
  syncAppearanceBtns();

  const applyAndSaveAppearance = async (theme: ThemeMode, accent: AccentColor) => {
    selectedTheme = theme;
    selectedAccent = accent;
    syncAppearanceBtns();
    opts.onAppearanceChange?.(theme, accent);
    try {
      await api.saveAppearance(theme, accent);
    } catch (err) {
      setStatus("error", err instanceof Error ? err.message : "Không lưu được giao diện.");
    }
  };

  darkBtn.addEventListener("click", () => void applyAndSaveAppearance("dark", selectedAccent));
  lightBtn.addEventListener("click", () => void applyAndSaveAppearance("light", selectedAccent));
  blueBtn.addEventListener("click", () => void applyAndSaveAppearance(selectedTheme, "blue"));
  orangeBtn.addEventListener("click", () => void applyAndSaveAppearance(selectedTheme, "orange"));

  // === Mục Thông tin ứng dụng ===
  const aboutSec = el("section", "settings-section");
  aboutSec.append(el("h3", "panel-block-title", "Thông tin ứng dụng"));
  const infoKv = el("dl", "kv-list");
  const verDd = el("dd", "mono", "—");
  const dataDd = el("dd", "mono", "—");
  const cfgDd = el("dd", "mono", "—");
  infoKv.append(
    el("dt", undefined, "Phiên bản"),
    verDd,
    el("dt", undefined, "Thư mục data/"),
    dataDd,
    el("dt", undefined, "File cấu hình"),
    cfgDd
  );
  aboutSec.append(infoKv);

  body.append(rawgSec, appearanceSec, aboutSec);

  const footer = el("div", "modal-footer");
  const hint = el("span", "modal-footer-hint", "AniList (Anime, Manga, Novel) không cần API key");
  const footerBtns = el("div", "modal-footer-actions");
  const cancelBtn = el("button", "btn btn-ghost", "Đóng");
  cancelBtn.type = "button";
  const saveBtn = el("button", "btn btn-primary", "Lưu");
  saveBtn.type = "submit";
  footerBtns.append(cancelBtn, saveBtn);
  footer.append(hint, footerBtns);

  form.append(body, footer);
  modal.append(header, form);
  backdrop.append(modal);

  const setStatus = (kind: "ok" | "error" | "info", msg: string) => {
    testStatus.className = `settings-status settings-status-${kind}`;
    testStatus.textContent = msg;
    testStatus.hidden = false;
  };

  // Tải cài đặt hiện tại
  void (async () => {
    try {
      const info = await api.getSettings();
      keyInput.value = info.rawgApiKey;
      selectedTheme = info.theme === "light" ? "light" : "dark";
      selectedAccent = info.accent === "orange" ? "orange" : "blue";
      syncAppearanceBtns();
      verDd.textContent = `v${info.version}`;
      dataDd.textContent = info.dataDir;
      cfgDd.textContent = info.configPath;
    } catch (err) {
      setStatus("error", err instanceof Error ? err.message : "Không đọc được cấu hình.");
    }
  })();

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

  const cleanup = () => {
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      cleanup();
    }
  };

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", cleanup);
  cancelBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) cleanup();
  });

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    saveBtn.disabled = true;
    saveBtn.textContent = "Đang lưu...";
    try {
      const saved = await api.saveRAWGAPIKey(keyInput.value.trim());
      opts.onSaved?.(saved);
      cleanup();
    } catch (err) {
      setStatus("error", err instanceof Error ? err.message : "Không lưu được cài đặt.");
      saveBtn.disabled = false;
      saveBtn.textContent = "Lưu";
    }
  });

  document.body.append(backdrop);
  keyInput.focus();
}
