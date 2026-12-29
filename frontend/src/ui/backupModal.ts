import {
  api,
  BackupInspectPayload,
  categoryLabel,
  formatLocalDate,
  MergeStrategy,
  statusLabel,
} from "../api/client";
import { createIcon, el } from "./dom";
import { isTopmostModal } from "./modalGuard";

export interface BackupModalOptions {
  onRestored: () => Promise<void>;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

const STRATEGY_OPTIONS: { value: MergeStrategy; label: string }[] = [
  { value: "use_newer", label: "Lấy bản mới hơn" },
  { value: "keep_local", label: "Giữ bản đang có" },
  { value: "use_incoming", label: "Ưu tiên file nhập" },
];

function createStrategySelect(
  value: MergeStrategy,
  onChange: (next: MergeStrategy) => void
): HTMLSelectElement {
  const sel = el("select", "select merge-strat-select");
  for (const opt of STRATEGY_OPTIONS) {
    const o = el("option", undefined, opt.label);
    o.value = opt.value;
    if (opt.value === value) o.selected = true;
    sel.append(o);
  }
  sel.addEventListener("change", () => {
    onChange(sel.value as MergeStrategy);
  });
  return sel;
}

export function openBackupModal(opts: BackupModalOptions): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-backup");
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
  // PHẦN 1: XUẤT SAO LƯU (ZIP & JSON)
  // =========================================================================
  const exportSec = el("section", "settings-section");
  exportSec.append(el("h3", "panel-block-title", "Xuất sao lưu"));
  exportSec.append(
    el(
      "p",
      "settings-help",
      "ZIP gồm toàn bộ dữ liệu + ảnh bìa cục bộ (khôi phục offline 100%). JSON chỉ gồm dữ liệu gọn nhẹ. Cả hai định dạng đều không chứa config.json (API key)."
    )
  );

  const exportActions = el("div", "backup-action-row");
  const exportZipBtn = el("button", "btn btn-primary");
  exportZipBtn.type = "button";
  exportZipBtn.append(createIcon("download", 13), el("span", undefined, "Xuất sao lưu ZIP"));

  const exportJsonBtn = el("button", "btn btn-ghost");
  exportJsonBtn.type = "button";
  exportJsonBtn.append(createIcon("download", 13), el("span", undefined, "Xuất sao lưu JSON"));

  exportActions.append(exportZipBtn, exportJsonBtn);

  const exportStatus = el("div", "settings-status");
  exportStatus.hidden = true;

  exportSec.append(exportActions, exportStatus);

  // =========================================================================
  // PHẦN 2: NHẬP & KHÔI PHỤC (GHI ĐÈ HOẶC GỘP TỪ ZIP / JSON)
  // =========================================================================
  const restoreSec = el("section", "settings-section");
  restoreSec.append(el("h3", "panel-block-title", "Nhập & Khôi phục (ZIP hoặc JSON)"));
  restoreSec.append(
    el(
      "p",
      "settings-help",
      "Chọn file .zip hoặc .json để Gộp (Merge) với thư viện hiện tại hoặc Ghi đè toàn bộ. Trước khi thay đổi dữ liệu, ứng dụng luôn tự tạo 1 bản sao lưu an toàn vào data/backups/."
    )
  );

  const pickRow = el("div", "backup-action-row");
  const pickFileBtn = el("button", "btn btn-ghost");
  pickFileBtn.type = "button";
  pickFileBtn.append(
    createIcon("upload", 13),
    el("span", undefined, "Chọn file sao lưu (ZIP / JSON)...")
  );
  pickRow.append(pickFileBtn);

  const previewBox = el("div", "backup-preview-box");
  previewBox.hidden = true;

  const restoreStatus = el("div", "settings-status");
  restoreStatus.hidden = true;

  restoreSec.append(pickRow, previewBox, restoreStatus);

  body.append(exportSec, restoreSec);

  const footer = el("div", "modal-footer");
  footer.append(
    el("span", "modal-footer-hint", "data/backups/ tự giữ 5 bản an toàn gần nhất · Esc để đóng")
  );
  const doneBtn = el("button", "btn btn-ghost", "Đóng");
  doneBtn.type = "button";
  footer.append(doneBtn);

  modal.append(header, body, footer);
  backdrop.append(modal);

  let busy = false;
  let inspected: BackupInspectPayload | null = null;
  let restoreMode: "merge" | "overwrite" = "merge";
  let defaultStrategy: MergeStrategy = "use_newer";
  let perConflict: Record<string, MergeStrategy> = {};
  let restoreDeleted = false;
  let redownloadCovers = true;

  const setBoxStatus = (box: HTMLElement, kind: "ok" | "error" | "info", msg: string) => {
    box.className = `settings-status settings-status-${kind}`;
    box.textContent = msg;
    box.hidden = false;
  };

  const setButtonsDisabled = (disabled: boolean) => {
    exportZipBtn.disabled = disabled;
    exportJsonBtn.disabled = disabled;
    pickFileBtn.disabled = disabled;
    closeBtn.disabled = disabled;
    doneBtn.disabled = disabled;
  };

  const renderPreview = () => {
    if (!inspected) {
      previewBox.hidden = true;
      previewBox.replaceChildren();
      return;
    }

    const { summary, mergePlan } = inspected;
    const isJSON = summary.format === "json";

    const frag = document.createDocumentFragment();

    // 1. Thông tin file sao lưu
    const kv = el("dl", "kv-list");
    const addRow = (k: string, v: string, mono = false) => {
      kv.append(el("dt", undefined, k), el("dd", mono ? "mono" : undefined, v));
    };
    addRow("File", `${summary.fileName} (${summary.format.toUpperCase()})`, true);
    addRow("Ngày tạo", formatLocalDate(summary.createdAt), true);
    addRow(
      "Nội dung",
      isJSON
        ? `${summary.workCount} tác phẩm · ${summary.seriesCount} Series`
        : `${summary.workCount} tác phẩm · ${summary.coverCount} ảnh bìa`,
      true
    );
    addRow(
      "Phiên bản",
      `App v${summary.appVersion || "?"} · Schema v${summary.schemaVersion} · ${formatBytes(summary.sizeBytes)}`,
      true
    );
    frag.append(kv);

    // 2. Chọn chế độ: Gộp (Merge) hoặc Ghi đè toàn bộ (Overwrite)
    const modeRow = el("div", "backup-mode-row");
    const addModeRadio = (mode: "merge" | "overwrite", title: string, desc: string) => {
      const lbl = el(
        "label",
        restoreMode === mode ? "backup-mode-opt active" : "backup-mode-opt"
      );
      const radio = el("input");
      radio.type = "radio";
      radio.name = "mv-backup-mode";
      radio.value = mode;
      radio.checked = restoreMode === mode;
      radio.disabled = busy;
      radio.addEventListener("change", () => {
        restoreMode = mode;
        renderPreview();
      });
      const txt = el("div", "backup-mode-text");
      txt.append(el("div", "backup-mode-title", title), el("div", "backup-mode-desc", desc));
      lbl.append(radio, txt);
      modeRow.append(lbl);
    };
    addModeRadio(
      "merge",
      "Gộp với thư viện hiện tại (Merge)",
      "Nhận diện trùng theo UUID hoặc nguồn + ID; cho chọn cách xử lý từng xung đột."
    );
    addModeRadio(
      "overwrite",
      "Ghi đè toàn bộ",
      "Thay thế toàn bộ thư viện hiện tại bằng file sao lưu (tự tạo bản an toàn trước)."
    );
    frag.append(modeRow);

    // 3. Nội dung chi tiết theo chế độ đang chọn
    if (restoreMode === "merge") {
      const statsParts = [
        `Thêm mới: ${mergePlan.newCount}`,
        `Xung đột: ${mergePlan.conflicts.length}`,
        `Giống nhau: ${mergePlan.unchangedCount}`,
      ];
      if ((mergePlan.seriesNewCount ?? 0) > 0) {
        statsParts.push(`Series mới: ${mergePlan.seriesNewCount}`);
      }
      if ((mergePlan.seriesUpdatedCount ?? 0) > 0) {
        statsParts.push(`Series thay đổi: ${mergePlan.seriesUpdatedCount}`);
      }
      if (mergePlan.deletedItems.length > 0) {
        statsParts.push(`Đã xóa trước đó: ${mergePlan.deletedItems.length}`);
      }
      frag.append(el("div", "merge-stats-bar mono", statsParts.join(" · ")));

      // Tùy chọn khôi phục mục đã xóa (mặc định KHÔNG khôi phục theo đặc tả)
      if (mergePlan.deletedItems.length > 0) {
        const delWrap = el("label", "merge-opt-check");
        const delCb = el("input");
        delCb.type = "checkbox";
        delCb.checked = restoreDeleted;
        delCb.disabled = busy;
        delCb.addEventListener("change", () => {
          restoreDeleted = delCb.checked;
        });
        const delTitles = mergePlan.deletedItems
          .slice(0, 4)
          .map((d) => d.title)
          .join(", ");
        const more =
          mergePlan.deletedItems.length > 4
            ? ` (+${mergePlan.deletedItems.length - 4})`
            : "";
        delWrap.append(
          delCb,
          el(
            "span",
            undefined,
            `Khôi phục cả ${mergePlan.deletedItems.length} tác phẩm đã xóa trước đó (${delTitles}${more})`
          )
        );
        frag.append(delWrap);
      }

      // Tùy chọn tải lại ảnh bìa từ nguồn cho file JSON
      if (isJSON) {
        const covWrap = el("label", "merge-opt-check");
        const covCb = el("input");
        covCb.type = "checkbox";
        covCb.checked = redownloadCovers;
        covCb.disabled = busy;
        covCb.addEventListener("change", () => {
          redownloadCovers = covCb.checked;
        });
        covWrap.append(
          covCb,
          el(
            "span",
            undefined,
            "Tải lại ảnh bìa từ nguồn sau khi gộp (nếu máy có mạng)"
          )
        );
        frag.append(covWrap);
      }

      // Danh sách xung đột + thanh "Áp dụng cho tất cả"
      if (mergePlan.conflicts.length > 0) {
        const confSec = el("div", "merge-conflicts-sec");
        const confHead = el("div", "merge-conflicts-head");
        confHead.append(
          el("span", "panel-block-title", `Danh sách xung đột (${mergePlan.conflicts.length})`)
        );

        const applyAllWrap = el("div", "merge-apply-all");
        applyAllWrap.append(el("span", "muted-text", "Áp dụng cho tất cả:"));
        const applyAllSel = createStrategySelect(defaultStrategy, (next) => {
          defaultStrategy = next;
          perConflict = {};
          for (const c of mergePlan.conflicts) {
            perConflict[c.incomingUuid] = next;
          }
          renderPreview();
        });
        applyAllSel.disabled = busy;
        applyAllWrap.append(applyAllSel);
        confHead.append(applyAllWrap);
        confSec.append(confHead);

        const confList = el("div", "merge-conflict-list");
        for (const c of mergePlan.conflicts) {
          const row = el("div", "merge-conflict-row");
          const info = el("div", "merge-conflict-info");

          const titleLine = el("div", "merge-conflict-title");
          titleLine.append(
            el("strong", undefined, c.localTitle),
            el(
              "span",
              "merge-match-tag",
              c.matchReason === "source" ? "Trùng nguồn" : "Trùng UUID"
            ),
            el("span", "muted-text", categoryLabel(c.category))
          );

          const diffLine = el(
            "div",
            "merge-conflict-diff",
            `Khác: ${c.differences.join(", ")}`
          );

          const localSub = `Đang có: ${statusLabel(c.localStatus, c.category)}${
            c.localProgress ? ` (${c.localProgress})` : ""
          } · ${formatLocalDate(c.localUpdatedAt)}${c.newerSide === "local" ? " [Mới hơn]" : ""}`;

          const incSub = `File nhập: ${statusLabel(c.incomingStatus, c.category)}${
            c.incomingProgress ? ` (${c.incomingProgress})` : ""
          } · ${formatLocalDate(c.incomingUpdatedAt)}${c.newerSide === "incoming" ? " [Mới hơn]" : ""}`;

          info.append(
            titleLine,
            diffLine,
            el("div", "merge-conflict-meta mono", localSub),
            el("div", "merge-conflict-meta mono", incSub)
          );

          const currentStrat = perConflict[c.incomingUuid] ?? defaultStrategy;
          const rowSel = createStrategySelect(currentStrat, (next) => {
            perConflict[c.incomingUuid] = next;
          });
          rowSel.disabled = busy;

          row.append(info, rowSel);
          confList.append(row);
        }
        confSec.append(confList);
        frag.append(confSec);
      } else if ((mergePlan.seriesUpdatedCount ?? 0) > 0) {
        const serStratSec = el("div", "merge-conflicts-sec");
        const serStratHead = el("div", "merge-conflicts-head");
        serStratHead.append(
          el("span", "panel-block-title", `Nhóm Series có thay đổi (${mergePlan.seriesUpdatedCount})`)
        );
        const serStratWrap = el("div", "merge-apply-all");
        serStratWrap.append(el("span", "muted-text", "Cách gộp Series:"));
        const serStratSel = createStrategySelect(defaultStrategy, (next) => {
          defaultStrategy = next;
          renderPreview();
        });
        serStratSel.disabled = busy;
        serStratWrap.append(serStratSel);
        serStratHead.append(serStratWrap);
        serStratSec.append(serStratHead);
        frag.append(serStratSec);
      }
    } else {
      // Chế độ Ghi đè toàn bộ
      if (isJSON) {
        const covWrap = el("label", "merge-opt-check");
        const covCb = el("input");
        covCb.type = "checkbox";
        covCb.checked = redownloadCovers;
        covCb.disabled = busy;
        covCb.addEventListener("change", () => {
          redownloadCovers = covCb.checked;
        });
        covWrap.append(
          covCb,
          el(
            "span",
            undefined,
            "Tải lại ảnh bìa từ nguồn sau khi khôi phục (nếu máy có mạng)"
          )
        );
        frag.append(covWrap);
      }

      const warn = el("div", "backup-warning");
      warn.append(
        createIcon("alert", 14),
        el(
          "span",
          undefined,
          isJSON
            ? "Ghi đè toàn bộ từ JSON sẽ thay thế dữ liệu hiện tại và xóa ảnh bìa cũ trên máy (bản cũ sẽ được tự lưu ZIP an toàn vào data/backups/)."
            : "Ghi đè toàn bộ sẽ thay thế dữ liệu và ảnh bìa hiện tại (bản cũ sẽ được tự lưu trước vào data/backups/)."
        )
      );
      frag.append(warn);
    }

    // 4. Nút Hủy chọn & Xác nhận
    const btnRow = el("div", "backup-confirm-row");
    const clearSelBtn = el("button", "btn btn-ghost btn-sm", "Hủy chọn");
    clearSelBtn.type = "button";
    clearSelBtn.disabled = busy;
    clearSelBtn.addEventListener("click", () => {
      if (busy) return;
      inspected = null;
      renderPreview();
      restoreStatus.hidden = true;
    });

    const confirmBtn = el(
      "button",
      restoreMode === "overwrite" ? "btn btn-danger btn-sm" : "btn btn-primary btn-sm",
      restoreMode === "overwrite" ? "Xác nhận khôi phục ghi đè" : "Xác nhận gộp dữ liệu"
    );
    confirmBtn.type = "button";
    confirmBtn.disabled = busy;

    confirmBtn.addEventListener("click", async () => {
      if (busy || !inspected) return;
      busy = true;
      setButtonsDisabled(true);
      confirmBtn.disabled = true;
      clearSelBtn.disabled = true;
      confirmBtn.textContent =
        restoreMode === "overwrite" ? "Đang khôi phục..." : "Đang gộp dữ liệu...";
      setBoxStatus(
        restoreStatus,
        "info",
        "Đang tạo bản sao lưu an toàn vào data/backups/ và xử lý dữ liệu..."
      );

      try {
        const targetSummary = inspected.summary;
        if (restoreMode === "overwrite") {
          const res =
            targetSummary.format === "json"
              ? await api.restoreBackupJSONOverwrite(targetSummary.filePath, redownloadCovers)
              : await api.restoreBackupZIPOverwrite(targetSummary.filePath);
          await opts.onRestored();
          inspected = null;
          renderPreview();
          const coverMsg =
            targetSummary.format === "json"
              ? redownloadCovers
                ? ` · tải lại ${res.coverCount} ảnh bìa từ nguồn`
                : ""
              : ` và ${res.coverCount} ảnh bìa`;
          setBoxStatus(
            restoreStatus,
            "ok",
            `Đã khôi phục ${res.workCount} tác phẩm${coverMsg}. Bản cũ đã được lưu an toàn tại: ${res.safetyBackupPath}`
          );
        } else {
          const res = await api.mergeBackupFile({
            filePath: targetSummary.filePath,
            defaultStrategy,
            perConflict,
            restoreDeleted,
            redownloadCovers: targetSummary.format === "json" && redownloadCovers,
          });
          await opts.onRestored();
          inspected = null;
          renderPreview();
          const parts = [
            `Thêm mới: ${res.added}`,
            `Cập nhật: ${res.updated}`,
            `Giữ bản đang có: ${res.keptLocal}`,
          ];
          if (res.skippedDeleted > 0) parts.push(`Bỏ qua đã xóa: ${res.skippedDeleted}`);
          if ((res.seriesAdded ?? 0) > 0) parts.push(`Series mới: ${res.seriesAdded}`);
          if ((res.seriesUpdated ?? 0) > 0) parts.push(`Series cập nhật: ${res.seriesUpdated}`);
          if (res.coversRestored > 0) parts.push(`Ảnh bìa: ${res.coversRestored}`);
          setBoxStatus(
            restoreStatus,
            "ok",
            `Gộp hoàn tất (${parts.join(" · ")}). Bản an toàn đã lưu tại: ${res.safetyBackupPath}`
          );
        }
      } catch (err) {
        setBoxStatus(
          restoreStatus,
          "error",
          err instanceof Error ? err.message : "Thao tác khôi phục / gộp thất bại."
        );
      } finally {
        busy = false;
        setButtonsDisabled(false);
        renderPreview();
      }
    });

    btnRow.append(clearSelBtn, confirmBtn);
    frag.append(btnRow);

    previewBox.replaceChildren(frag);
    previewBox.hidden = false;
  };

  exportZipBtn.addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    setButtonsDisabled(true);
    setBoxStatus(exportStatus, "info", "Đang đóng gói database và ảnh bìa thành ZIP...");
    try {
      const res = await api.exportBackupZIP();
      if (!res) {
        exportStatus.hidden = true;
      } else {
        setBoxStatus(
          exportStatus,
          "ok",
          `Đã sao lưu ZIP gồm ${res.workCount} tác phẩm và ${res.coverCount} ảnh bìa (${formatBytes(res.sizeBytes)}) tới: ${res.filePath}`
        );
      }
    } catch (err) {
      setBoxStatus(
        exportStatus,
        "error",
        err instanceof Error ? err.message : "Xuất sao lưu ZIP thất bại."
      );
    } finally {
      busy = false;
      setButtonsDisabled(false);
    }
  });

  exportJsonBtn.addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    setButtonsDisabled(true);
    setBoxStatus(exportStatus, "info", "Đang xuất dữ liệu thư viện ra file JSON...");
    try {
      const res = await api.exportBackupJSON();
      if (!res) {
        exportStatus.hidden = true;
      } else {
        setBoxStatus(
          exportStatus,
          "ok",
          `Đã xuất JSON gồm ${res.workCount} tác phẩm (${formatBytes(res.sizeBytes)}) tới: ${res.filePath}`
        );
      }
    } catch (err) {
      setBoxStatus(
        exportStatus,
        "error",
        err instanceof Error ? err.message : "Xuất sao lưu JSON thất bại."
      );
    } finally {
      busy = false;
      setButtonsDisabled(false);
    }
  });

  pickFileBtn.addEventListener("click", async () => {
    if (busy) return;
    busy = true;
    setButtonsDisabled(true);
    restoreStatus.hidden = true;
    try {
      const payload = await api.pickAndInspectBackupFile();
      busy = false;
      setButtonsDisabled(false);
      if (payload) {
        inspected = payload;
        restoreMode = "merge";
        defaultStrategy = "use_newer";
        perConflict = {};
        restoreDeleted = false;
        redownloadCovers = true;
        renderPreview();
      }
    } catch (err) {
      busy = false;
      setButtonsDisabled(false);
      inspected = null;
      renderPreview();
      setBoxStatus(
        restoreStatus,
        "error",
        err instanceof Error ? err.message : "File sao lưu không hợp lệ."
      );
    } finally {
      busy = false;
      setButtonsDisabled(false);
    }
  });

  const cleanup = () => {
    if (busy) return;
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
}
