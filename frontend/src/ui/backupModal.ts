import { api, BackupZIPSummary, formatLocalDate } from "../api/client";
import { createIcon, el } from "./dom";

export interface BackupModalOptions {
  onRestored: () => Promise<void>;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function openBackupModal(opts: BackupModalOptions): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-settings");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Sao lưu & Khôi phục"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const body = el("div", "modal-body settings-body");

  // =========================================================================
  // PHẦN 1: XUẤT SAO LƯU ZIP
  // =========================================================================
  const exportSec = el("section", "settings-section");
  exportSec.append(el("h3", "panel-block-title", "Sao lưu toàn bộ (ZIP)"));
  exportSec.append(
    el(
      "p",
      "settings-help",
      "Đóng gói toàn bộ dữ liệu thư viện (library.db) và ảnh bìa cục bộ vào một file .zip để khôi phục offline 100%. Không chứa config.json (API key)."
    )
  );

  const exportActions = el("div", "backup-action-row");
  const exportBtn = el("button", "btn btn-primary");
  exportBtn.type = "button";
  exportBtn.append(createIcon("download", 13), el("span", undefined, "Xuất sao lưu ZIP"));
  exportActions.append(exportBtn);

  const exportStatus = el("div", "settings-status");
  exportStatus.hidden = true;

  exportSec.append(exportActions, exportStatus);

  // =========================================================================
  // PHẦN 2: KHÔI PHỤC GHI ĐÈ TỪ ZIP
  // =========================================================================
  const restoreSec = el("section", "settings-section");
  restoreSec.append(el("h3", "panel-block-title", "Khôi phục từ file ZIP (Ghi đè toàn bộ)"));
  restoreSec.append(
    el(
      "p",
      "settings-help",
      "Thay thế toàn bộ thư viện và ảnh bìa hiện tại bằng bản sao lưu đã chọn. Trước khi ghi đè, ứng dụng luôn tự động tạo 1 bản sao lưu an toàn vào data/backups/."
    )
  );

  const pickRow = el("div", "backup-action-row");
  const pickZipBtn = el("button", "btn btn-ghost");
  pickZipBtn.type = "button";
  pickZipBtn.append(createIcon("upload", 13), el("span", undefined, "Chọn file ZIP..."));
  pickRow.append(pickZipBtn);

  const previewBox = el("div", "backup-preview-box");
  previewBox.hidden = true;

  const restoreStatus = el("div", "settings-status");
  restoreStatus.hidden = true;

  restoreSec.append(pickRow, previewBox, restoreStatus);

  body.append(exportSec, restoreSec);

  const footer = el("div", "modal-footer");
  footer.append(
    el("span", "modal-footer-hint", "data/backups/ tự giữ 10 bản gần nhất · Esc để đóng")
  );
  const doneBtn = el("button", "btn btn-ghost", "Đóng");
  doneBtn.type = "button";
  footer.append(doneBtn);

  modal.append(header, body, footer);
  backdrop.append(modal);

  let busy = false;
  let selectedSummary: BackupZIPSummary | null = null;

  const setBoxStatus = (box: HTMLElement, kind: "ok" | "error" | "info", msg: string) => {
    box.className = `settings-status settings-status-${kind}`;
    box.textContent = msg;
    box.hidden = false;
  };

  const renderPreview = (summary: BackupZIPSummary | null) => {
    selectedSummary = summary;
    if (!summary) {
      previewBox.hidden = true;
      previewBox.replaceChildren();
      return;
    }

    const kv = el("dl", "kv-list");
    const addRow = (k: string, v: string, mono = false) => {
      kv.append(el("dt", undefined, k), el("dd", mono ? "mono" : undefined, v));
    };
    addRow("File", summary.fileName, true);
    addRow("Ngày tạo", formatLocalDate(summary.createdAt), true);
    addRow("Số tác phẩm", String(summary.workCount), true);
    addRow("Số ảnh bìa", String(summary.coverCount), true);
    addRow("Dung lượng", formatBytes(summary.sizeBytes), true);
    addRow("Phiên bản", `App v${summary.appVersion || "?"} · Schema v${summary.schemaVersion}`, true);

    const warn = el("div", "backup-warning");
    warn.append(
      createIcon("alert", 14),
      el(
        "span",
        undefined,
        "Ghi đè toàn bộ sẽ thay thế dữ liệu và ảnh bìa hiện tại (bản cũ sẽ được tự lưu trước vào data/backups/)."
      )
    );

    const btnRow = el("div", "backup-confirm-row");
    const clearSelBtn = el("button", "btn btn-ghost btn-sm", "Hủy chọn");
    clearSelBtn.type = "button";
    clearSelBtn.addEventListener("click", () => {
      if (busy) return;
      renderPreview(null);
      restoreStatus.hidden = true;
    });

    const confirmBtn = el("button", "btn btn-danger btn-sm", "Xác nhận khôi phục ghi đè");
    confirmBtn.type = "button";
    confirmBtn.addEventListener("click", async () => {
      if (busy || !selectedSummary) return;
      busy = true;
      confirmBtn.disabled = true;
      clearSelBtn.disabled = true;
      pickZipBtn.disabled = true;
      exportBtn.disabled = true;
      confirmBtn.textContent = "Đang khôi phục...";
      setBoxStatus(restoreStatus, "info", "Đang tạo bản sao lưu an toàn và khôi phục dữ liệu...");

      try {
        const res = await api.restoreBackupZIPOverwrite(selectedSummary.filePath);
        await opts.onRestored();
        renderPreview(null);
        setBoxStatus(
          restoreStatus,
          "ok",
          `Đã khôi phục ${res.workCount} tác phẩm và ${res.coverCount} ảnh bìa. Bản cũ đã được lưu an toàn tại: ${res.safetyBackupPath}`
        );
      } catch (err) {
        setBoxStatus(
          restoreStatus,
          "error",
          err instanceof Error ? err.message : "Khôi phục thất bại."
        );
        confirmBtn.disabled = false;
        clearSelBtn.disabled = false;
        confirmBtn.textContent = "Xác nhận khôi phục ghi đè";
      } finally {
        busy = false;
        pickZipBtn.disabled = false;
        exportBtn.disabled = false;
      }
    });

    btnRow.append(clearSelBtn, confirmBtn);
    previewBox.replaceChildren(kv, warn, btnRow);
    previewBox.hidden = false;
  };

  exportBtn.addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    exportBtn.disabled = true;
    pickZipBtn.disabled = true;
    setBoxStatus(exportStatus, "info", "Đang đóng gói database và ảnh bìa...");
    try {
      const res = await api.exportBackupZIP();
      if (!res) {
        exportStatus.hidden = true;
      } else {
        setBoxStatus(
          exportStatus,
          "ok",
          `Đã sao lưu ${res.workCount} tác phẩm và ${res.coverCount} ảnh bìa (${formatBytes(res.sizeBytes)}) tới: ${res.filePath}`
        );
      }
    } catch (err) {
      setBoxStatus(
        exportStatus,
        "error",
        err instanceof Error ? err.message : "Xuất sao lưu thất bại."
      );
    } finally {
      busy = false;
      exportBtn.disabled = false;
      pickZipBtn.disabled = false;
    }
  });

  pickZipBtn.addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    pickZipBtn.disabled = true;
    restoreStatus.hidden = true;
    try {
      const summary = await api.pickAndInspectBackupZIP();
      if (summary) {
        renderPreview(summary);
      }
    } catch (err) {
      renderPreview(null);
      setBoxStatus(
        restoreStatus,
        "error",
        err instanceof Error ? err.message : "File sao lưu không hợp lệ."
      );
    } finally {
      busy = false;
      pickZipBtn.disabled = false;
    }
  });

  const cleanup = () => {
    if (busy) return;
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
  doneBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) cleanup();
  });

  document.body.append(backdrop);
}
