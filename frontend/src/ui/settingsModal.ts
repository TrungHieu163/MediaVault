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
import { isTopmostModal } from "./modalGuard";

export interface SettingsModalOptions {
  onSaved?: (info: SettingsInfo) => void;
  onAppearanceChange?: (theme: ThemeMode, accent: AccentColor) => void;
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

  let keyDirty = false;
  let appearanceDirty = false;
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
    document.createTextNode(". Key chỉ lưu cục bộ trong data/config.json, không đưa vào sao lưu ZIP.")
  );

  const testStatus = el("div", "settings-status");
  testStatus.hidden = true;

  rawgSec.append(keyField, guideLine, testStatus);

  // === Mục Giao diện (Dark / Light & Màu nhấn RGB + bộ màu sẵn) ===
  const appearanceSec = el("section", "settings-section");
  appearanceSec.append(el("h3", "panel-block-title", "Giao diện & Màu nhấn"));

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

  // Hàng chọn màu RGB tùy ý (bảng màu hệ thống + ô mã #RRGGBB + hiển thị RGB)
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
  syncAppearanceBtns();

  const applyAndSaveAppearance = async (theme: ThemeMode, accent: AccentColor) => {
    appearanceDirty = true;
    selectedTheme = theme;
    selectedAccent = normalizeAccentHex(accent);
    syncAppearanceBtns();
    opts.onAppearanceChange?.(selectedTheme, selectedAccent);
    try {
      await api.saveAppearance(selectedTheme, selectedAccent);
    } catch (err) {
      setStatus("error", err instanceof Error ? err.message : "Không lưu được giao diện.");
    }
  };

  darkBtn.addEventListener("click", () => void applyAndSaveAppearance("dark", selectedAccent));
  lightBtn.addEventListener("click", () => void applyAndSaveAppearance("light", selectedAccent));

  // Kéo chọn màu trên bảng RGB: xem trước tức thì, thả chuột (change) mới ghi config.json.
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

  // === Mục Tự sao lưu khi đóng app ===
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

  // === Mục Bộ nhớ đệm (WebView2) ===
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

  // === Mục Thông tin ứng dụng & Cập nhật ===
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

  body.append(rawgSec, appearanceSec, autoBackupSec, cacheSec, aboutSec);

  const footer = el("div", "modal-footer");
  const hint = el("span", "modal-footer-hint", "AniList & RanobeDB không cần API key");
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

  const setUpdateStatus = (kind: "ok" | "error" | "info", msg: string) => {
    updateStatus.className = `settings-status settings-status-${kind}`;
    updateStatus.textContent = msg;
    updateStatus.hidden = false;
  };

  let updating = false;
  let unsubUpdate: (() => void) | null = null;

  const formatMB = (bytes: number) =>
    bytes > 0 ? `${(bytes / (1024 * 1024)).toFixed(1)} MB` : "";

  const renderUpdateAvailable = (res: UpdateCheckResult) => {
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
      const notes = el("div", "update-notes", res.releaseNotes);
      frag.append(notes);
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
        saveBtn.disabled = true;
        cancelBtn.disabled = true;
        closeBtn.disabled = true;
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
          setUpdateStatus(
            "error",
            err instanceof Error ? err.message : "Cập nhật thất bại."
          );
          updating = false;
          applyBtn.disabled = false;
          checkUpdateBtn.disabled = false;
          saveBtn.disabled = false;
          cancelBtn.disabled = false;
          closeBtn.disabled = false;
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
        setUpdateStatus(
          "ok",
          `Bạn đang dùng phiên bản mới nhất (v${res.currentVersion}).`
        );
      }
    } catch (err) {
      setUpdateStatus(
        "error",
        err instanceof Error ? err.message : "Không kiểm tra được cập nhật."
      );
    } finally {
      checkUpdateBtn.disabled = false;
    }
  });

  // Tải cài đặt hiện tại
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
  if (opts.initialUpdate?.updateAvailable) {
    renderUpdateAvailable(opts.initialUpdate);
    aboutSec.scrollIntoView({ block: "end" });
  } else {
    keyInput.focus();
  }
}
