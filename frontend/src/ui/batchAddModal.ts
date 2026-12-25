import {
  api,
  BatchCommitResult,
  BatchCommitRow,
  BatchProgressEvent,
  BatchRowAction,
  BatchSearchResponse,
  CATEGORIES,
  Category,
  MANUAL_GAME_PLATFORMS,
  SearchSourceItem,
  STATUS_IDS,
  statusLabel,
  WorkStatus,
} from "../api/client";
import { createIcon, el } from "./dom";
import { askYesNoChoice } from "./confirmModal";
import {
  bindBackdropOutsideClose,
  createCloseGuard,
  isTopmostModal,
} from "./modalGuard";
import { openSettingsModal } from "./settingsModal";

export interface BatchAddModalOptions {
  defaultCategory: Category;
  defaultStatus: WorkStatus;
  onFinished: (addedCount: number) => void;
  onSwitchMode?: (mode: "source" | "manual", category: Category, status: WorkStatus) => void;
}

const MAX_BATCH_LINES = 50;

type Stage = "input" | "searching" | "review" | "committing" | "done";

interface ReviewRowState {
  index: number;
  query: string;
  results: SearchSourceItem[];
  searchError: string;
  canceled: boolean;
  selectedIdx: number;
  action: BatchRowAction;
  status: WorkStatus;
  manualTitle: string;
  playedPlatforms: Set<string>;
}

function parseInputLines(text: string): string[] {
  return text
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((s) => s.trim())
    .filter((s) => s.length > 0);
}

function formatCandidateOption(item: SearchSourceItem): string {
  const parts: string[] = [item.title];
  const meta: string[] = [];
  if (item.year) meta.push(String(item.year));
  if (item.format) meta.push(item.format);
  if (meta.length > 0) parts.push(`(${meta.join(" · ")})`);
  if (item.alreadyInDb) parts.push("[Đã có]");
  return parts.join(" ");
}

function collectGamePlatformOptions(cand: SearchSourceItem | null): string[] {
  const seen = new Set<string>();
  const list: string[] = [];
  if (cand?.platforms) {
    for (const p of cand.platforms) {
      const trimmed = p.trim();
      if (trimmed && !seen.has(trimmed)) {
        seen.add(trimmed);
        list.push(trimmed);
      }
    }
  }
  for (const p of MANUAL_GAME_PLATFORMS) {
    if (!seen.has(p)) {
      seen.add(p);
      list.push(p);
    }
  }
  return list;
}

export function openBatchAddModal(opts: BatchAddModalOptions): void {
  let selectedCategory: Category = opts.defaultCategory;
  let novelSource: "anilist" | "ranobedb" = "anilist";
  let lastSearchSource = "anilist";
  let defaultStatus: WorkStatus = opts.defaultStatus;
  let stage: Stage = "input";
  let hasRawgKey: boolean | null = null;
  let reviewRows: ReviewRowState[] = [];
  let removedCount = 0;
  let searchWasCanceled = false;
  let commitResult: BatchCommitResult | null = null;
  let bulkGamePlatforms = new Set<string>();
  let addedTotal = 0;
  let startingSearch = false;
  let startingCommit = false;

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-batch-add");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  // Header dùng chung 3 tab chế độ để đồng bộ với modal Thêm tác phẩm
  const header = el("div", "modal-header");
  const headerLeft = el("div", "modal-header-left");
  headerLeft.append(el("h2", "modal-title", "Thêm tác phẩm"));

  const modeTabs = el("div", "mode-tabs");
  const sourceModeBtn = el("button", "mode-tab", "Tìm từ nguồn");
  sourceModeBtn.type = "button";
  const manualModeBtn = el("button", "mode-tab", "Nhập tay");
  manualModeBtn.type = "button";
  const batchModeBtn = el("button", "mode-tab active", "Thêm hàng loạt");
  batchModeBtn.type = "button";
  if (opts.onSwitchMode) {
    modeTabs.append(sourceModeBtn, manualModeBtn, batchModeBtn);
  } else {
    modeTabs.append(batchModeBtn);
  }
  headerLeft.append(modeTabs);

  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(headerLeft, closeBtn);

  // Thanh chọn 4 mục (chỉ hiện ở bước Nhập danh sách)
  const catBar = el("div", "category-tabs");
  const catButtons = new Map<Category, HTMLButtonElement>();
  for (const c of CATEGORIES) {
    const btn = el("button", "category-tab", c.label);
    btn.type = "button";
    catButtons.set(c.id, btn);
    catBar.append(btn);
  }

  const body = el("div", "modal-body batch-modal-body");
  const footer = el("div", "modal-footer");

  // =========================================================================
  // STAGE 1: NHẬP DANH SÁCH
  // =========================================================================
  const inputStageEl = el("div", "batch-stage");

  const inputTopRow = el("div", "batch-input-top");
  const statusField = el("div", "batch-status-field");
  const statusLbl = el("label", "field-label", "Trạng thái chung:");
  statusLbl.htmlFor = "mv-batch-default-status";
  const defaultStatusSelect = el("select", "select batch-default-status");
  defaultStatusSelect.id = "mv-batch-default-status";
  const defaultStatusOpts = new Map<WorkStatus, HTMLOptionElement>();
  for (const st of STATUS_IDS) {
    const opt = el("option", undefined, statusLabel(st, selectedCategory));
    opt.value = st;
    if (st === defaultStatus) opt.selected = true;
    defaultStatusOpts.set(st, opt);
    defaultStatusSelect.append(opt);
  }
  defaultStatusSelect.addEventListener("change", () => {
    defaultStatus = defaultStatusSelect.value as WorkStatus;
  });
  statusField.append(statusLbl, defaultStatusSelect);

  const novelSourceField = el("div", "batch-status-field");
  const novelSourceLbl = el("label", "field-label", "Nguồn Novel:");
  novelSourceLbl.htmlFor = "mv-batch-novel-source";
  const novelSourceSelect = el("select", "select batch-novel-source");
  novelSourceSelect.id = "mv-batch-novel-source";
  const optBatchAni = el("option", undefined, "AniList (mặc định)");
  optBatchAni.value = "anilist";
  const optBatchRdb = el("option", undefined, "RanobeDB");
  optBatchRdb.value = "ranobedb";
  novelSourceSelect.append(optBatchAni, optBatchRdb);
  novelSourceSelect.addEventListener("change", () => {
    novelSource = novelSourceSelect.value === "ranobedb" ? "ranobedb" : "anilist";
    syncInputStageControls();
  });
  novelSourceField.append(novelSourceLbl, novelSourceSelect);
  novelSourceField.hidden = selectedCategory !== "novel";

  const lineCounterEl = el("span", "batch-line-counter mono", `0 / ${MAX_BATCH_LINES} dòng`);
  inputTopRow.append(statusField, novelSourceField, lineCounterEl);

  const missingKeyBox = el("div", "batch-missing-key");
  missingKeyBox.hidden = true;
  const missingKeyText = el(
    "span",
    undefined,
    "Chưa có RAWG API key để tìm Game. Nhập key trong Cài đặt trước khi tìm hàng loạt."
  );
  const openKeyBtn = el("button", "btn btn-primary btn-sm", "Mở Cài đặt nhập key");
  openKeyBtn.type = "button";
  openKeyBtn.addEventListener("click", () => {
    openSettingsModal({
      onSaved: (info) => {
        hasRawgKey = info.hasRawgKey;
        syncInputStageControls();
      },
    });
  });
  missingKeyBox.append(missingKeyText, openKeyBtn);

  const textareaLabel = el(
    "label",
    "field-label",
    "Dán danh sách tên (mỗi dòng một bộ, tối đa 50 dòng):"
  );
  textareaLabel.htmlFor = "mv-batch-textarea";

  const textarea = el("textarea", "textarea batch-textarea");
  textarea.id = "mv-batch-textarea";
  textarea.rows = 11;
  textarea.spellcheck = false;
  textarea.placeholder = "Ví dụ:\nSousou no Frieren\nDungeon Meshi\nChainsaw Man";

  const rateNoteEl = el("div", "batch-rate-note");
  const inputErrorEl = el("div", "form-error");
  inputErrorEl.hidden = true;

  inputStageEl.append(inputTopRow, missingKeyBox, textareaLabel, textarea, rateNoteEl, inputErrorEl);

  // =========================================================================
  // STAGE 2 & 4: TIẾN ĐỘ TÌM KIẾM / TIẾN ĐỘ THÊM
  // =========================================================================
  const progressStageEl = el("div", "batch-stage");
  progressStageEl.hidden = true;

  const progBox = el("div", "refresh-progress-box");
  const progHead = el("div", "refresh-progress-head");
  const progTitleEl = el("span", "refresh-progress-title", "Đang chuẩn bị...");
  const progCountEl = el("span", "refresh-progress-count mono", "0 / 0");
  progHead.append(progTitleEl, progCountEl);

  const progBar = el("div", "refresh-progress-bar");
  const progFill = el("div", "refresh-progress-fill");
  progBar.append(progFill);

  const progMeta = el("div", "refresh-progress-meta");
  const progMsgEl = el("span", undefined, "");
  const progStatsEl = el("span", "mono", "");
  progMeta.append(progMsgEl, progStatsEl);

  progBox.append(progHead, progBar, progMeta);
  const progHintEl = el(
    "div",
    "batch-prog-hint",
    "Bạn có thể bấm Dừng bất cứ lúc nào. Dữ liệu chỉ được thêm vào thư viện sau khi bạn duyệt và bấm Xác nhận."
  );
  progressStageEl.append(progBox, progHintEl);

  // =========================================================================
  // STAGE 3: BẢNG DUYỆT (REVIEW TABLE)
  // =========================================================================
  const reviewStageEl = el("div", "batch-stage");
  reviewStageEl.hidden = true;

  const reviewBannerEl = el("div", "batch-review-summary");
  const reviewCanceledNote = el("div", "batch-review-notice");
  reviewCanceledNote.hidden = true;

  const bulkPlatBar = el("div", "batch-plat-bar");
  bulkPlatBar.hidden = true;

  const reviewListEl = el("div", "batch-review-list");
  const reviewErrorEl = el("div", "form-error");
  reviewErrorEl.hidden = true;

  reviewStageEl.append(
    reviewBannerEl,
    reviewCanceledNote,
    bulkPlatBar,
    reviewErrorEl,
    reviewListEl
  );

  // =========================================================================
  // STAGE 5: BÁO CÁO KẾT QUẢ CUỐI CÙNG
  // =========================================================================
  const doneStageEl = el("div", "batch-stage");
  doneStageEl.hidden = true;

  const doneSummaryEl = el("div", "refresh-summary");
  const doneListEl = el("div", "refresh-result-list batch-done-list");
  doneStageEl.append(doneSummaryEl, doneListEl);

  body.append(inputStageEl, progressStageEl, reviewStageEl, doneStageEl);
  modal.append(header, catBar, body, footer);
  backdrop.append(modal);

  // Footer controls (được lắp động theo từng bước)
  const footerHintEl = el("span", "modal-footer-hint");
  const footerActionsEl = el("div", "modal-footer-actions");
  footer.append(footerHintEl, footerActionsEl);

  let startSearchBtn: HTMLButtonElement | null = null;
  let startManualBtn: HTMLButtonElement | null = null;
  let cancelRunBtn: HTMLButtonElement | null = null;
  let confirmAddBtn: HTMLButtonElement | null = null;

  // Đăng ký nhận sự kiện tiến độ "batch:progress" từ Go backend
  const unsubProgress = api.onBatchProgress((ev: BatchProgressEvent) => {
    if (stage !== "searching" && stage !== "committing") return;
    if (ev.phase === "search" && stage !== "searching") return;
    if (ev.phase === "commit" && stage !== "committing") return;

    const pct = ev.total > 0 ? Math.min(100, Math.round((ev.current / ev.total) * 100)) : 0;
    progFill.style.width = `${pct}%`;
    progTitleEl.textContent = ev.query || (ev.phase === "search" ? "Đang tìm kiếm..." : "Đang thêm...");
    progCountEl.textContent = `${ev.current} / ${ev.total}`;
    progMsgEl.textContent = ev.message || "";
    if (ev.phase === "search") {
      progStatsEl.textContent = `Tìm thấy: ${ev.succeeded} · Lỗi: ${ev.failed}`;
    } else {
      progStatsEl.textContent = `Thành công: ${ev.succeeded} · Bỏ qua: ${ev.skipped} · Lỗi: ${ev.failed}`;
    }
  });

  const isBusy = () => stage === "searching" || stage === "committing";

  const syncModeTabDisabled = () => {
    const busy = isBusy();
    sourceModeBtn.disabled = busy;
    manualModeBtn.disabled = busy;
    closeBtn.disabled = busy;
  };

  const syncInputStageControls = () => {
    const lines = parseInputLines(textarea.value);
    const over = lines.length > MAX_BATCH_LINES;
    lineCounterEl.textContent = `${lines.length} / ${MAX_BATCH_LINES} dòng`;
    lineCounterEl.classList.toggle("is-over", over);

    const needKey = selectedCategory === "game" && hasRawgKey === false;
    missingKeyBox.hidden = !needKey;

    novelSourceField.hidden = selectedCategory !== "novel";
    novelSourceSelect.value = novelSource;

    if (selectedCategory === "game") {
      rateNoteEl.textContent =
        "Nguồn RAWG · Giãn cách nhẹ giữa từng lượt gọi để tránh vượt giới hạn API.";
      textarea.placeholder = "Ví dụ:\nPersona 3 Reload\nHollow Knight\nElden Ring";
    } else if (selectedCategory === "novel" && novelSource === "ranobedb") {
      const rdbLink = el("button", "source-origin-link", "Dữ liệu từ RanobeDB");
      rdbLink.type = "button";
      rdbLink.addEventListener("click", () => void api.openExternalURL("https://ranobedb.org").catch(() => {}));
      rateNoteEl.replaceChildren(
        rdbLink,
        document.createTextNode(" (ODbL) · Tự động giãn cách ~1,1 giây/tên (≤ 60 lượt/phút) để tuân thủ giới hạn API.")
      );
      textarea.placeholder = "Ví dụ:\nMushoku Tensei\nRe:Zero\n86 -Eighty Six-";
    } else {
      rateNoteEl.textContent =
        "Nguồn AniList · Tự động giãn cách ~2,2 giây/tên (30 lượt/phút) để tránh lỗi giới hạn API.";
      textarea.placeholder =
        selectedCategory === "anime"
          ? "Ví dụ:\nSousou no Frieren\nDungeon Meshi\nChainsaw Man"
          : selectedCategory === "manga"
            ? "Ví dụ:\nVagabond\nBerserk\nYotsuba to!"
            : "Ví dụ:\nMushoku Tensei\nRe:Zero\n86 -Eighty Six-";
    }

    if (startSearchBtn) {
      startSearchBtn.disabled = lines.length === 0 || over || needKey;
      startSearchBtn.textContent =
        lines.length > 0 ? `Tìm từ nguồn (${lines.length} dòng)` : "Tìm từ nguồn";
    }
    if (startManualBtn) {
      startManualBtn.disabled = lines.length === 0 || over;
      startManualBtn.textContent =
        lines.length > 0 ? `Nhập thuần tay (${lines.length} dòng)` : "Nhập thuần tay";
    }
  };

  const applyCategoryUI = (cat: Category) => {
    selectedCategory = cat;
    for (const [id, btn] of catButtons.entries()) {
      btn.classList.toggle("active", id === cat);
    }
    for (const st of STATUS_IDS) {
      const opt = defaultStatusOpts.get(st);
      if (opt) opt.textContent = statusLabel(st, cat);
    }
    if (cat === "game" && hasRawgKey === null) {
      void api
        .getSettings()
        .then((info) => {
          hasRawgKey = info.hasRawgKey;
          if (stage === "input") syncInputStageControls();
        })
        .catch(() => {});
    }
    syncInputStageControls();
  };

  // Tính tập các (source, sourceId) bị chọn trùng giữa các dòng trong cùng bảng duyệt
  const computeInBatchSourceOwners = (): Map<string, number> => {
    const owners = new Map<string, number>();
    for (const r of reviewRows) {
      if (r.action !== "source") continue;
      const cand = r.results[r.selectedIdx];
      if (!cand) continue;
      const key = `${cand.source}:${cand.sourceId}`;
      if (!owners.has(key)) {
        owners.set(key, r.index);
      }
    }
    return owners;
  };

  const updateReviewSummaryAndConfirm = () => {
    let toAddSource = 0;
    let toAddManual = 0;
    let skippedExisting = 0;
    let skippedOther = 0;
    let inBatchDupCount = 0;

    const owners = computeInBatchSourceOwners();

    for (const r of reviewRows) {
      if (r.action === "source") {
        const cand = r.results[r.selectedIdx];
        if (cand) {
          const key = `${cand.source}:${cand.sourceId}`;
          if (owners.get(key) !== r.index) {
            inBatchDupCount++;
          } else {
            toAddSource++;
          }
        }
      } else if (r.action === "manual") {
        toAddManual++;
      } else {
        const cand = r.results[r.selectedIdx];
        if (cand?.alreadyInDb) skippedExisting++;
        else skippedOther++;
      }
    }

    const totalAdd = toAddSource + toAddManual;
    const totalSkipped = skippedOther + removedCount;
    const summaryParts = [
      `Sẽ thêm: ${totalAdd} (Nguồn: ${toAddSource} · Nhập tay: ${toAddManual})`,
      `Đã có trong thư viện: ${skippedExisting}`,
      `Bỏ qua: ${totalSkipped}`,
    ];
    if (inBatchDupCount > 0) {
      summaryParts.push(`Trùng trong danh sách: ${inBatchDupCount}`);
    }
    reviewBannerEl.textContent = summaryParts.join(" · ");

    if (confirmAddBtn) {
      confirmAddBtn.disabled = totalAdd === 0 || inBatchDupCount > 0;
      confirmAddBtn.textContent =
        inBatchDupCount > 0
          ? `Xử lý ${inBatchDupCount} dòng trùng trước`
          : `Xác nhận thêm (${totalAdd} bộ)`;
    }
  };

  const renderBulkGamePlatformsBar = () => {
    if (selectedCategory !== "game") {
      bulkPlatBar.hidden = true;
      bulkPlatBar.replaceChildren();
      return;
    }
    bulkPlatBar.hidden = false;
    const title = el("span", "batch-plat-bar-label", "Hệ máy đã chơi (áp nhanh cho tất cả game sẽ thêm):");
    const checks = el("div", "platform-checks batch-plat-checks");
    for (const pName of MANUAL_GAME_PLATFORMS) {
      const lbl = el("label", "checkbox-chip");
      const cb = el("input");
      cb.type = "checkbox";
      cb.checked = bulkGamePlatforms.has(pName);
      cb.addEventListener("change", () => {
        if (cb.checked) bulkGamePlatforms.add(pName);
        else bulkGamePlatforms.delete(pName);
        for (const r of reviewRows) {
          if (r.action === "skip") continue;
          if (cb.checked) r.playedPlatforms.add(pName);
          else r.playedPlatforms.delete(pName);
        }
        renderReviewRows();
      });
      lbl.append(cb, el("span", undefined, pName));
      checks.append(lbl);
    }
    bulkPlatBar.replaceChildren(title, checks);
  };

  const renderReviewRows = () => {
    if (reviewRows.length === 0) {
      reviewListEl.replaceChildren(
        el(
          "div",
          "batch-review-empty",
          "Không còn dòng nào trong danh sách duyệt. Bấm Quay lại để dán danh sách khác."
        )
      );
      updateReviewSummaryAndConfirm();
      return;
    }

    const owners = computeInBatchSourceOwners();
    const frag = document.createDocumentFragment();

    for (const row of reviewRows) {
      const cand: SearchSourceItem | null =
        row.results.length > 0 ? row.results[row.selectedIdx] ?? row.results[0] : null;
      const isSkip = row.action === "skip";
      const isSourceDupInBatch =
        row.action === "source" &&
        cand !== null &&
        owners.get(`${cand.source}:${cand.sourceId}`) !== row.index;

      const card = el(
        "div",
        isSkip
          ? "batch-row is-skip"
          : isSourceDupInBatch
            ? "batch-row is-dup-warn"
            : "batch-row"
      );

      // Dòng đầu: số thứ tự + tên gốc người dùng dán + nhãn trạng thái phát hiện
      const topLine = el("div", "batch-row-top");
      const queryWrap = el("div", "batch-row-query");
      queryWrap.append(
        el("span", "batch-row-idx mono", `#${row.index + 1}`),
        el("span", "batch-row-query-text", row.query)
      );

      const badges = el("div", "batch-row-badges");
      if (row.canceled) {
        badges.append(el("span", "batch-badge batch-badge-mute", "Đã dừng tìm"));
      } else if (row.searchError) {
        const b = el("span", "batch-badge batch-badge-err", "Lỗi tìm kiếm");
        b.title = row.searchError;
        badges.append(b);
      } else if (row.results.length === 0) {
        badges.append(el("span", "batch-badge batch-badge-warn", "Không tìm thấy"));
      }

      if (cand && row.action !== "manual") {
        if (cand.alreadyInDb) {
          badges.append(el("span", "batch-badge batch-badge-exists", "Đã có trong thư viện"));
        } else if (isSourceDupInBatch) {
          const firstIdx = owners.get(`${cand.source}:${cand.sourceId}`) ?? 0;
          badges.append(
            el("span", "batch-badge batch-badge-err", `Trùng với dòng #${firstIdx + 1}`)
          );
        } else if (cand.duplicateOf) {
          const isAniDup = cand.duplicateSource === "anilist";
          const b = el(
            "span",
            "batch-badge batch-badge-warn",
            isAniDup ? "Đã có (AniList)" : "Trùng tên"
          );
          b.title = isAniDup
            ? `Đã có trong thư viện từ AniList: "${cand.duplicateOf}" (khớp anilist_id — vẫn có thể thêm nếu muốn)`
            : `Trong thư viện đã có "${cand.duplicateOf}" (vẫn có thể thêm)`;
          badges.append(b);
        }
      }
      topLine.append(queryWrap, badges);
      card.append(topLine);

      // Dòng điều khiển chính: ảnh thu nhỏ + dropdown ứng viên (hoặc input nhập tay) + hành động + trạng thái
      const controls = el("div", "batch-row-controls");

      const thumbWrap = el("div", "batch-row-thumb-wrap");
      const isWide = selectedCategory === "game";
      if (cand?.coverUrl && row.action === "source") {
        const img = el("img", isWide ? "batch-thumb is-wide" : "batch-thumb");
        img.src = cand.coverUrl;
        img.alt = "";
        img.loading = "lazy";
        thumbWrap.append(img);
      } else {
        const ph = el("div", isWide ? "batch-thumb-ph is-wide" : "batch-thumb-ph");
        ph.append(createIcon("image", 12));
        thumbWrap.append(ph);
      }
      controls.append(thumbWrap);

      // Cột giữa: nếu action === "manual" -> ô sửa tên thủ công; nếu có kết quả -> dropdown đổi kết quả; else -> mô tả ngắn
      const matchCol = el("div", "batch-row-match");
      if (row.action === "manual") {
        const manualInput = el("input", "input batch-manual-input");
        manualInput.type = "text";
        manualInput.value = row.manualTitle;
        manualInput.placeholder = "Tên tác phẩm sẽ lưu thủ công...";
        manualInput.addEventListener("input", () => {
          row.manualTitle = manualInput.value;
        });
        matchCol.append(manualInput);
      } else if (row.results.length > 0) {
        const candSelect = el("select", "select batch-cand-select");
        candSelect.title = "Đổi sang kết quả khác từ nguồn";
        row.results.forEach((item, idx) => {
          const opt = el("option", undefined, formatCandidateOption(item));
          opt.value = String(idx);
          if (idx === row.selectedIdx) opt.selected = true;
          candSelect.append(opt);
        });
        candSelect.addEventListener("change", () => {
          const nextIdx = Number.parseInt(candSelect.value, 10);
          if (Number.isNaN(nextIdx) || nextIdx < 0 || nextIdx >= row.results.length) return;
          row.selectedIdx = nextIdx;
          const nextCand = row.results[nextIdx];
          if (nextCand.alreadyInDb) {
            row.action = "skip";
          } else if (row.action === "skip") {
            row.action = "source";
          }
          renderReviewRows();
        });
        matchCol.append(candSelect);
      } else {
        const emptyText = row.searchError
          ? row.searchError
          : row.canceled
            ? "Chưa kịp tìm trên nguồn (có thể chọn Thêm tay hoặc Bỏ qua)."
            : "Không có kết quả khớp trên nguồn (chọn Thêm tay để giữ tên đã gõ hoặc Bỏ qua).";
        matchCol.append(el("span", "batch-row-empty-msg", emptyText));
      }
      controls.append(matchCol);

      // Cột hành động: chọn Thêm từ nguồn / Thêm tay (xóa dòng bằng nút × bên phải)
      if (row.results.length > 0) {
        const actionSelect = el("select", "select batch-action-select");
        actionSelect.title = "Cách thêm dòng này";
        if (cand?.alreadyInDb && row.action === "skip") {
          const optExists = el("option", undefined, "Đã có (không thêm)");
          optExists.value = "skip";
          optExists.selected = true;
          optExists.disabled = true;
          actionSelect.append(optExists);
        } else {
          const optSource = el(
            "option",
            undefined,
            cand?.alreadyInDb ? "Đã có (không thêm)" : "Thêm từ nguồn"
          );
          optSource.value = "source";
          optSource.disabled = Boolean(cand?.alreadyInDb);
          if (row.action === "source") optSource.selected = true;
          actionSelect.append(optSource);
        }

        const optManual = el("option", undefined, "Thêm tay");
        optManual.value = "manual";
        if (row.action === "manual") optManual.selected = true;
        actionSelect.append(optManual);

        actionSelect.addEventListener("change", () => {
          const nextAction = actionSelect.value as BatchRowAction;
          row.action = nextAction;
          if (nextAction === "manual" && !row.manualTitle.trim()) {
            row.manualTitle = row.query;
          }
          renderReviewRows();
        });
        controls.append(actionSelect);
      } else if (row.action === "manual") {
        controls.append(el("span", "batch-action-tag", "Thêm tay"));
      } else {
        const addManualBtn = el("button", "btn btn-ghost batch-manual-btn");
        addManualBtn.type = "button";
        addManualBtn.append(createIcon("plus", 12), el("span", undefined, "Thêm tay"));
        addManualBtn.title = "Thêm thủ công bằng tên đã gõ";
        addManualBtn.addEventListener("click", () => {
          row.action = "manual";
          if (!row.manualTitle.trim()) row.manualTitle = row.query;
          renderReviewRows();
        });
        controls.append(addManualBtn);
      }

      // Cột trạng thái riêng của từng dòng
      const rowStatusSelect = el("select", "select batch-status-select");
      rowStatusSelect.title = "Trạng thái riêng cho dòng này";
      rowStatusSelect.disabled = isSkip;
      for (const st of STATUS_IDS) {
        const opt = el("option", undefined, statusLabel(st, selectedCategory));
        opt.value = st;
        if (st === row.status) opt.selected = true;
        rowStatusSelect.append(opt);
      }
      rowStatusSelect.addEventListener("change", () => {
        row.status = rowStatusSelect.value as WorkStatus;
      });
      controls.append(rowStatusSelect);

      // Nút thùng rác xóa nhanh dòng khỏi danh sách thêm
      const removeBtn = el("button", "icon-btn batch-row-remove-btn");
      removeBtn.type = "button";
      removeBtn.title = "Xóa khỏi danh sách thêm";
      removeBtn.setAttribute("aria-label", `Xóa ${row.query}`);
      removeBtn.append(createIcon("trash", 13));
      removeBtn.addEventListener("click", () => {
        reviewRows = reviewRows.filter((r) => r.index !== row.index);
        removedCount++;
        renderReviewRows();
      });
      controls.append(removeBtn);

      card.append(controls);

      // Với Game và dòng không bị Bỏ qua: cho phép tick hệ máy đã chơi
      if (selectedCategory === "game" && !isSkip) {
        const platOpts = collectGamePlatformOptions(row.action === "source" ? cand : null);
        const platRow = el("div", "batch-row-plats");
        platRow.append(el("span", "batch-row-plats-label", "Hệ máy:"));
        const checks = el("div", "platform-checks batch-plat-checks");
        for (const pName of platOpts) {
          const lbl = el("label", "checkbox-chip batch-plat-chip");
          const cb = el("input");
          cb.type = "checkbox";
          cb.checked = row.playedPlatforms.has(pName);
          cb.addEventListener("change", () => {
            if (cb.checked) row.playedPlatforms.add(pName);
            else row.playedPlatforms.delete(pName);
          });
          lbl.append(cb, el("span", undefined, pName));
          checks.append(lbl);
        }
        platRow.append(checks);
        card.append(platRow);
      }

      frag.append(card);
    }

    reviewListEl.replaceChildren(frag);
    updateReviewSummaryAndConfirm();
  };

  const renderDoneStage = (res: BatchCommitResult) => {
    const warnCount = res.items.filter((it) => it.outcome === "added" && Boolean(it.error)).length;
    const prefix = res.canceled ? "Đã dừng giữa chừng" : "Hoàn tất thêm hàng loạt";
    const summaryParts = [
      prefix,
      `Thành công: ${res.added}`,
      `Bỏ qua: ${res.skipped}`,
      `Lỗi: ${res.failed}`,
    ];
    if (warnCount > 0) {
      summaryParts.push(`Cảnh báo: ${warnCount}`);
    }
    doneSummaryEl.textContent = summaryParts.join(" · ");
    doneSummaryEl.classList.toggle("has-errors", res.failed > 0 || warnCount > 0 || res.canceled);

    // Đưa các dòng lỗi, rồi dòng có cảnh báo lên đầu để người dùng dễ kiểm tra ngay.
    const sorted = [...res.items].sort((a, b) => {
      const rank = (it: typeof a) => {
        if (it.outcome === "failed") return 0;
        if (it.outcome === "added" && it.error) return 1;
        if (it.outcome === "added") return 2;
        return 3;
      };
      const diff = rank(a) - rank(b);
      return diff !== 0 ? diff : a.index - b.index;
    });

    const frag = document.createDocumentFragment();
    for (const item of sorted) {
      const hasWarn = item.outcome === "added" && Boolean(item.error);
      const rowCls =
        item.outcome === "failed"
          ? "refresh-result-row fail"
          : hasWarn
            ? "refresh-result-row ok has-warning"
            : item.outcome === "added"
              ? "refresh-result-row ok"
              : "refresh-result-row skipped";
      const row = el("div", rowCls);
      const head = el("div", "refresh-result-head");
      const label = item.title && item.title !== item.query
        ? `#${item.index + 1} ${item.title} (${item.query})`
        : `#${item.index + 1} ${item.title || item.query}`;
      head.append(
        el("span", "refresh-result-title", label),
        el(
          "span",
          "refresh-result-badge",
          item.outcome === "added"
            ? "Đã thêm"
            : item.outcome === "skipped"
              ? "Bỏ qua"
              : "Lỗi"
        )
      );
      row.append(head);
      if (item.error) {
        row.append(
          el("div", hasWarn ? "refresh-result-warn" : "refresh-result-err", item.error)
        );
      }
      frag.append(row);
    }
    doneListEl.replaceChildren(frag);
  };

  const setStage = (next: Stage) => {
    stage = next;
    catBar.hidden = next !== "input";
    inputStageEl.hidden = next !== "input";
    progressStageEl.hidden = next !== "searching" && next !== "committing";
    reviewStageEl.hidden = next !== "review";
    doneStageEl.hidden = next !== "done";
    syncModeTabDisabled();

    footerActionsEl.replaceChildren();
    startSearchBtn = null;
    startManualBtn = null;
    cancelRunBtn = null;
    confirmAddBtn = null;

    if (next === "input") {
      footerHintEl.textContent =
        "Mỗi dòng 1 tên, tối đa 50 dòng · Có thể tìm từ nguồn hoặc nhập thuần tay (offline)";
      const cancelBtn = el("button", "btn btn-ghost", "Đóng");
      cancelBtn.type = "button";
      cancelBtn.addEventListener("click", handleClose);

      startManualBtn = el("button", "btn btn-ghost", "Nhập thuần tay");
      startManualBtn.type = "button";
      startManualBtn.title = "Không gọi API — đi thẳng sang bảng duyệt để thêm hàng loạt thủ công";
      startManualBtn.addEventListener("click", () => startPureManualReview());

      startSearchBtn = el("button", "btn btn-primary", "Tìm từ nguồn");
      startSearchBtn.type = "button";
      startSearchBtn.addEventListener("click", () => void runBatchSearch());
      footerActionsEl.append(cancelBtn, startManualBtn, startSearchBtn);
      syncInputStageControls();
      textarea.focus();
      return;
    }

    if (next === "searching" || next === "committing") {
      footerHintEl.textContent =
        next === "searching"
          ? "Đang tìm lần lượt trên nguồn và giãn cách API..."
          : "Đang thêm các tác phẩm đã duyệt và tải ảnh bìa cục bộ...";
      cancelRunBtn = el(
        "button",
        "btn btn-danger",
        next === "searching" ? "Dừng tìm kiếm" : "Dừng thêm"
      );
      cancelRunBtn.type = "button";
      cancelRunBtn.addEventListener("click", () => {
        if (!cancelRunBtn) return;
        cancelRunBtn.disabled = true;
        cancelRunBtn.textContent = "Đang dừng...";
        void api.cancelBatchAdd().catch(() => {});
      });
      footerActionsEl.append(cancelRunBtn);
      return;
    }

    if (next === "review") {
      if (selectedCategory === "game") {
        const rawgLink = el("button", "source-origin-link", "Dữ liệu từ RAWG");
        rawgLink.type = "button";
        rawgLink.addEventListener("click", () => void api.openExternalURL("https://rawg.io").catch(() => {}));
        footerHintEl.replaceChildren(
          rawgLink,
          document.createTextNode(" · Chỉ thêm khi bạn bấm Xác nhận")
        );
      } else if (selectedCategory === "novel" && lastSearchSource === "ranobedb") {
        const rdbLink = el("button", "source-origin-link", "Dữ liệu từ RanobeDB");
        rdbLink.type = "button";
        rdbLink.addEventListener("click", () => void api.openExternalURL("https://ranobedb.org").catch(() => {}));
        footerHintEl.replaceChildren(
          rdbLink,
          document.createTextNode(" (ODbL) · Chỉ thêm khi bạn bấm Xác nhận")
        );
      } else {
        footerHintEl.textContent = "Nguồn AniList · Chỉ thêm vào thư viện khi bạn bấm Xác nhận";
      }

      const backBtn = el("button", "btn btn-ghost", "Quay lại");
      backBtn.type = "button";
      backBtn.addEventListener("click", () => setStage("input"));

      const closeReviewBtn = el("button", "btn btn-ghost", "Đóng");
      closeReviewBtn.type = "button";
      closeReviewBtn.addEventListener("click", handleClose);

      confirmAddBtn = el("button", "btn btn-primary", "Xác nhận thêm");
      confirmAddBtn.type = "button";
      confirmAddBtn.addEventListener("click", () => void runBatchCommit());

      footerActionsEl.append(backBtn, closeReviewBtn, confirmAddBtn);
      renderBulkGamePlatformsBar();
      renderReviewRows();
      return;
    }

    // stage === "done"
    footerHintEl.textContent =
      addedTotal > 0 ? "Thư viện sẽ tự cập nhật khi đóng hộp thoại." : "Không có tác phẩm mới nào được thêm.";
    const doneCloseBtn = el("button", "btn btn-primary", "Đóng");
    doneCloseBtn.type = "button";
    doneCloseBtn.addEventListener("click", handleClose);
    footerActionsEl.append(doneCloseBtn);
    doneCloseBtn.focus();
  };

  const buildReviewStateFromSearch = (resp: BatchSearchResponse): ReviewRowState[] => {
    const claimedSources = new Set<string>();
    return resp.rows.map((r) => {
      const results = r.results ?? [];
      let action: BatchRowAction = "skip";
      if (results.length > 0) {
        const first = results[0];
        const key = `${first.source}:${first.sourceId}`;
        if (!first.alreadyInDb && !claimedSources.has(key)) {
          action = "source";
          claimedSources.add(key);
        } else {
          // Đã có trong thư viện (hoặc trùng với dòng đã chọn trước đó) -> mặc định không thêm.
          action = "skip";
        }
      }
      return {
        index: r.index,
        query: r.query,
        results,
        searchError: r.searchError ?? "",
        canceled: Boolean(r.canceled),
        selectedIdx: 0,
        action,
        status: defaultStatus,
        manualTitle: r.query,
        playedPlatforms: new Set<string>(bulkGamePlatforms),
      };
    });
  };

  const startPureManualReview = () => {
    inputErrorEl.hidden = true;
    const lines = parseInputLines(textarea.value);
    if (lines.length === 0) {
      inputErrorEl.textContent = "Vui lòng dán ít nhất 1 tên tác phẩm.";
      inputErrorEl.hidden = false;
      return;
    }
    if (lines.length > MAX_BATCH_LINES) {
      inputErrorEl.textContent = `Chỉ hỗ trợ tối đa ${MAX_BATCH_LINES} dòng mỗi lần (bạn đang nhập ${lines.length} dòng).`;
      inputErrorEl.hidden = false;
      return;
    }

    searchWasCanceled = false;
    bulkGamePlatforms = new Set<string>();
    removedCount = 0;
    reviewRows = lines.map((line, i) => ({
      index: i,
      query: line,
      results: [],
      searchError: "",
      canceled: false,
      selectedIdx: 0,
      action: "manual",
      status: defaultStatus,
      manualTitle: line,
      playedPlatforms: new Set<string>(),
    }));
    reviewErrorEl.hidden = true;
    reviewCanceledNote.hidden = true;
    setStage("review");
  };

  const runBatchSearch = async () => {
    if (startingSearch || stage !== "input") return;
    inputErrorEl.hidden = true;
    const lines = parseInputLines(textarea.value);
    if (lines.length === 0) {
      inputErrorEl.textContent = "Vui lòng dán ít nhất 1 tên tác phẩm.";
      inputErrorEl.hidden = false;
      return;
    }
    if (lines.length > MAX_BATCH_LINES) {
      inputErrorEl.textContent = `Chỉ hỗ trợ tối đa ${MAX_BATCH_LINES} dòng mỗi lần (bạn đang nhập ${lines.length} dòng).`;
      inputErrorEl.hidden = false;
      return;
    }

    startingSearch = true;
    if (startSearchBtn) startSearchBtn.disabled = true;
    try {
      if (selectedCategory === "game") {
        if (hasRawgKey === null) {
          const cfg = await api.getSettings().catch(() => null);
          hasRawgKey = cfg ? cfg.hasRawgKey : false;
        }
        if (!hasRawgKey) {
          syncInputStageControls();
          return;
        }
      }

      progFill.style.width = "0%";
      progTitleEl.textContent = lines[0];
      progCountEl.textContent = `0 / ${lines.length}`;
      progMsgEl.textContent = "Đang bắt đầu tìm kiếm...";
      progStatsEl.textContent = "Tìm thấy: 0 · Lỗi: 0";
      progHintEl.textContent =
        "Bạn có thể bấm Dừng bất cứ lúc nào. Kết quả tìm được sẽ hiện ở bảng duyệt trước khi thêm.";
      setStage("searching");

      try {
        const targetSource = selectedCategory === "novel" ? novelSource : "";
        const resp = await api.batchSearchNames(selectedCategory, lines, targetSource);
        lastSearchSource = resp.source || targetSource || "anilist";
        searchWasCanceled = Boolean(resp.canceled);
        bulkGamePlatforms = new Set<string>();
        removedCount = 0;
        reviewRows = buildReviewStateFromSearch(resp);
        reviewErrorEl.hidden = true;
        reviewCanceledNote.hidden = !searchWasCanceled;
        if (searchWasCanceled) {
          reviewCanceledNote.textContent =
            "Đã dừng tìm kiếm giữa chừng. Các dòng chưa kịp tìm mặc định ở trạng thái Bỏ qua (bạn vẫn có thể đổi sang Thêm tay).";
        }
        setStage("review");
      } catch (err) {
        inputErrorEl.textContent =
          err instanceof Error ? err.message : "Tìm kiếm hàng loạt thất bại.";
        inputErrorEl.hidden = false;
        setStage("input");
      }
    } finally {
      startingSearch = false;
      if (stage === "input") syncInputStageControls();
    }
  };

  const executeBatchCommit = async (commitRows: BatchCommitRow[], markCompletedFull: boolean) => {
    progFill.style.width = "0%";
    progTitleEl.textContent = "Đang bắt đầu thêm vào thư viện...";
    progCountEl.textContent = `0 / ${commitRows.length}`;
    progMsgEl.textContent = "Đang chuẩn bị...";
    progStatsEl.textContent = "Thành công: 0 · Bỏ qua: 0 · Lỗi: 0";
    progHintEl.textContent =
      "Nếu một dòng gặp lỗi mạng hoặc trùng dữ liệu, các dòng khác vẫn tiếp tục được thêm bình thường.";
    setStage("committing");

    try {
      const res = await api.batchCommitAdd({
        category: selectedCategory,
        markCompletedFull,
        rows: commitRows,
      });
      commitResult = res;
      addedTotal = res.added;
      renderDoneStage(res);
      setStage("done");
    } catch (err) {
      reviewErrorEl.textContent =
        err instanceof Error ? err.message : "Không thể thực hiện thêm hàng loạt.";
      reviewErrorEl.hidden = false;
      setStage("review");
    }
  };

  const runBatchCommit = async () => {
    if (startingCommit || stage !== "review") return;
    startingCommit = true;
    if (confirmAddBtn) confirmAddBtn.disabled = true;
    reviewErrorEl.hidden = true;

    try {
      const commitRows: BatchCommitRow[] = [];
      let completedCount = 0;
      for (const r of reviewRows) {
        if (r.action === "manual") {
          const title = r.manualTitle.trim() || r.query;
          if (r.status === "completed") completedCount++;
          commitRows.push({
            index: r.index,
            query: r.query,
            action: "manual",
            category: selectedCategory,
            status: r.status,
            source: "",
            sourceId: "",
            title,
            playedPlatforms: selectedCategory === "game" ? Array.from(r.playedPlatforms) : [],
          });
        } else if (r.action === "source") {
          const cand = r.results[r.selectedIdx];
          if (!cand) {
            commitRows.push({
              index: r.index,
              query: r.query,
              action: "skip",
              category: selectedCategory,
              status: r.status,
              source: "",
              sourceId: "",
              title: r.query,
              playedPlatforms: [],
            });
            continue;
          }
          if (r.status === "completed") completedCount++;
          commitRows.push({
            index: r.index,
            query: r.query,
            action: "source",
            category: selectedCategory,
            status: r.status,
            source: cand.source,
            sourceId: cand.sourceId,
            title: cand.title,
            playedPlatforms: selectedCategory === "game" ? Array.from(r.playedPlatforms) : [],
          });
        } else {
          const cand = r.results[r.selectedIdx];
          commitRows.push({
            index: r.index,
            query: r.query,
            action: "skip",
            category: selectedCategory,
            status: r.status,
            source: "",
            sourceId: "",
            title: cand ? cand.title : r.query,
            playedPlatforms: [],
          });
        }
      }

      // Thêm hàng loạt với trạng thái Đã hoàn thành (Anime/Manga/Novel): hỏi một lần cho cả đợt.
      let markCompletedFull = false;
      if (selectedCategory !== "game" && completedCount > 0) {
        const verb = selectedCategory === "anime" ? "xem" : "đọc";
        const sub =
          selectedCategory === "anime"
            ? `Có ${completedCount} bộ được chọn trạng thái "${statusLabel("completed", selectedCategory)}". Nếu chọn Có, các bộ có tổng số tập sẽ tự đánh dấu xem hết.`
            : `Có ${completedCount} bộ được chọn trạng thái "${statusLabel("completed", selectedCategory)}". Nếu chọn Có, các bộ có danh sách Vol / tổng số chương sẽ tự đánh dấu hết tập chính (không gồm ngoại truyện).`;
        const choice = await askYesNoChoice({
          title: "Đánh dấu tiến độ cho cả đợt",
          message: `Đánh dấu đã ${verb} hết cho ${completedCount} bộ Đã hoàn thành?`,
          subtext: sub,
          yesLabel: "Có",
          noLabel: "Không",
          showCancel: true,
        });
        if (choice === "cancel") return;
        markCompletedFull = choice === "yes";
      }

      await executeBatchCommit(commitRows, markCompletedFull);
    } finally {
      startingCommit = false;
      if (stage === "review") updateReviewSummaryAndConfirm();
    }
  };

  // Wiring các nút tương tác
  for (const [id, btn] of catButtons.entries()) {
    btn.addEventListener("click", () => {
      if (selectedCategory === id || stage !== "input") return;
      applyCategoryUI(id);
    });
  }

  textarea.addEventListener("input", () => {
    inputErrorEl.hidden = true;
    syncInputStageControls();
  });

  const isDirty = (): boolean => {
    if (stage === "input") return textarea.value.trim() !== "";
    if (stage === "review") return reviewRows.length > 0;
    return false;
  };

  const guardClose = createCloseGuard(isDirty, {
    title: "Đóng Thêm hàng loạt?",
    message: "Bạn đang có danh sách đã nhập hoặc bảng kết quả duyệt chưa thêm.",
    subtext: "Nếu đóng ngay, danh sách và các lựa chọn hiện tại sẽ bị bỏ.",
    confirmLabel: "Đóng",
    cancelLabel: "Ở lại",
  });

  const finishClose = () => {
    const count = commitResult?.added ?? addedTotal;
    cleanup();
    if (count > 0) {
      opts.onFinished(count);
    }
  };

  const handleClose = () => {
    if (isBusy()) return;
    if (stage === "done") {
      finishClose();
      return;
    }
    void guardClose(finishClose);
  };

  const unbindBackdrop = bindBackdropOutsideClose(backdrop, handleClose);

  const cleanup = () => {
    unsubProgress();
    unbindBackdrop();
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop)) {
      if (isBusy()) return;
      e.preventDefault();
      handleClose();
    }
  };

  if (opts.onSwitchMode) {
    sourceModeBtn.addEventListener("click", () => {
      if (isBusy()) return;
      void guardClose(() => {
        cleanup();
        opts.onSwitchMode!("source", selectedCategory, defaultStatus);
      });
    });
    manualModeBtn.addEventListener("click", () => {
      if (isBusy()) return;
      void guardClose(() => {
        cleanup();
        opts.onSwitchMode!("manual", selectedCategory, defaultStatus);
      });
    });
  }

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", handleClose);

  document.body.append(backdrop);
  applyCategoryUI(selectedCategory);
  setStage("input");
}
