import {
  api,
  CATEGORIES,
  CategoryFilter,
  categoryLabel,
  coverUrl,
  statusLabel,
  WorkSummary,
} from "../api/client";
import { createIcon, el } from "./dom";
import { isTopmostModal } from "./modalGuard";

export interface BatchDeleteModalOptions {
  onFinished: (deletedCount: number) => void;
}

const PAGE_SIZE = 50;

type Stage = "select" | "confirm" | "deleting" | "done";

interface DeleteOutcome {
  title: string;
  ok: boolean;
  error: string;
}

export function openBatchDeleteModal(opts: BatchDeleteModalOptions): void {
  // Lưu cả WorkSummary theo UUID để giữ nguyên danh sách đã tick khi chuyển trang phân trang DB.
  const selectedMap = new Map<string, WorkSummary>();
  let pageItems: WorkSummary[] = [];
  let currentPage = 1;
  let totalPages = 1;
  let totalMatching = 0;
  let filterCategory: CategoryFilter = "all";
  let searchText = "";
  let stage: Stage = "select";
  let deletedCount = 0;
  let loadSeq = 0;
  let searchTimer: number | undefined;

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-batch-delete");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Xóa hàng loạt tác phẩm"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const body = el("div", "modal-body batch-delete-body");
  const footer = el("div", "modal-footer");
  const footerHintEl = el("span", "modal-footer-hint");
  const footerActionsEl = el("div", "modal-footer-actions");
  footer.append(footerHintEl, footerActionsEl);

  // =========================================================================
  // STAGE 1: CHỌN CÁC TÁC PHẨM MUỐN XÓA (TOÀN THƯ VIỆN, PHÂN TRANG TỪ SQLITE)
  // =========================================================================
  const selectStageEl = el("div", "batch-stage");

  const topTools = el("div", "batch-delete-tools");
  const searchInput = el("input", "input batch-delete-search");
  searchInput.type = "text";
  searchInput.placeholder = "Tìm trong toàn thư viện (tên, tên phụ, Studio/tác giả)...";

  const catSelect = el("select", "select batch-delete-cat");
  const allOpt = el("option", undefined, "Tất cả mục");
  allOpt.value = "all";
  catSelect.append(allOpt);
  for (const c of CATEGORIES) {
    const opt = el("option", undefined, c.label);
    opt.value = c.id;
    catSelect.append(opt);
  }
  topTools.append(searchInput, catSelect);

  const quickBar = el("div", "batch-delete-quickbar");
  const countLabel = el("span", "batch-delete-count", "Đã chọn: 0");
  const quickBtns = el("div", "batch-delete-quickbtns");
  const selectPageBtn = el("button", "btn btn-ghost btn-xs", "Chọn trang này");
  selectPageBtn.type = "button";
  const clearAllBtn = el("button", "btn btn-ghost btn-xs", "Bỏ chọn tất cả");
  clearAllBtn.type = "button";
  quickBtns.append(selectPageBtn, clearAllBtn);
  quickBar.append(countLabel, quickBtns);

  const listEl = el("div", "batch-delete-list");

  const pagerBar = el("div", "batch-delete-pager");
  const prevPageBtn = el("button", "btn btn-ghost btn-xs", "Trang trước");
  prevPageBtn.type = "button";
  const pageInfoEl = el("span", "batch-delete-pageinfo mono", "Trang 1 / 1");
  const nextPageBtn = el("button", "btn btn-ghost btn-xs", "Trang sau");
  nextPageBtn.type = "button";
  pagerBar.append(prevPageBtn, pageInfoEl, nextPageBtn);

  selectStageEl.append(topTools, quickBar, listEl, pagerBar);

  // =========================================================================
  // STAGE 2: XÁC NHẬN AN TOÀN
  // =========================================================================
  const confirmStageEl = el("div", "batch-stage");
  confirmStageEl.hidden = true;

  const confirmTextEl = el("p", "confirm-text");
  const confirmSubEl = el(
    "p",
    "confirm-sub",
    "Trước khi xóa, ứng dụng sẽ tự tạo 1 bản sao lưu ZIP an toàn (pre-delete-*.zip) trong data/backups/. Nếu sao lưu lỗi, thao tác sẽ dừng ngay và không xóa tác phẩm nào."
  );
  const confirmErrEl = el("div", "form-error");
  confirmErrEl.hidden = true;
  const confirmPreviewList = el("div", "batch-delete-preview");
  confirmStageEl.append(confirmTextEl, confirmSubEl, confirmErrEl, confirmPreviewList);

  // =========================================================================
  // STAGE 3: TIẾN ĐỘ XÓA
  // =========================================================================
  const progressStageEl = el("div", "batch-stage");
  progressStageEl.hidden = true;

  const progBox = el("div", "refresh-progress-box");
  const progHead = el("div", "refresh-progress-head");
  const progTitleEl = el("span", "refresh-progress-title", "Đang xóa...");
  const progCountEl = el("span", "refresh-progress-count mono", "0 / 0");
  progHead.append(progTitleEl, progCountEl);
  const progBar = el("div", "refresh-progress-bar");
  const progFill = el("div", "refresh-progress-fill");
  progBar.append(progFill);
  progBox.append(progHead, progBar);
  progressStageEl.append(progBox);

  // =========================================================================
  // STAGE 4: BÁO CÁO KẾT QUẢ
  // =========================================================================
  const doneStageEl = el("div", "batch-stage");
  doneStageEl.hidden = true;

  const doneSummaryEl = el("div", "refresh-summary");
  const doneListEl = el("div", "refresh-result-list batch-done-list");
  doneStageEl.append(doneSummaryEl, doneListEl);

  body.append(selectStageEl, confirmStageEl, progressStageEl, doneStageEl);
  modal.append(header, body, footer);
  backdrop.append(modal);

  let nextBtn: HTMLButtonElement | null = null;

  const syncSelectionCount = () => {
    const n = selectedMap.size;
    countLabel.textContent = `Đã chọn: ${n} · Tổng khớp: ${totalMatching}`;
    clearAllBtn.disabled = n === 0;
    selectPageBtn.disabled = pageItems.length === 0;
    if (nextBtn) {
      nextBtn.disabled = n === 0;
      nextBtn.textContent = n > 0 ? `Xóa (${n} tác phẩm)` : "Xóa";
    }
  };

  const syncPager = () => {
    pagerBar.hidden = totalPages <= 1;
    prevPageBtn.disabled = currentPage <= 1;
    nextPageBtn.disabled = currentPage >= totalPages;
    pageInfoEl.textContent = `Trang ${currentPage} / ${totalPages} (${totalMatching} bộ)`;
  };

  const renderPageItems = () => {
    if (pageItems.length === 0) {
      listEl.replaceChildren(
        el("div", "batch-review-empty", "Không có tác phẩm nào khớp điều kiện tìm kiếm.")
      );
      syncSelectionCount();
      syncPager();
      return;
    }

    const frag = document.createDocumentFragment();
    for (const w of pageItems) {
      const isChecked = selectedMap.has(w.uuid);
      const row = el("label", isChecked ? "batch-del-row selected" : "batch-del-row");

      const cb = el("input");
      cb.type = "checkbox";
      cb.checked = isChecked;
      cb.addEventListener("change", () => {
        if (cb.checked) selectedMap.set(w.uuid, w);
        else selectedMap.delete(w.uuid);
        row.classList.toggle("selected", cb.checked);
        syncSelectionCount();
      });

      let thumb: HTMLElement;
      if (w.coverFile) {
        const img = el("img", "batch-del-thumb");
        img.src = coverUrl(w.coverFile);
        img.alt = "";
        img.loading = "lazy";
        thumb = img;
      } else {
        const ph = el("div", "batch-del-thumb-ph");
        ph.append(createIcon("image", 12));
        thumb = ph;
      }

      const info = el("div", "batch-del-info");
      info.append(el("div", "batch-del-title", w.title));
      const meta = [categoryLabel(w.category)];
      if (w.year) meta.push(String(w.year));
      if (w.creator) meta.push(w.creator);
      info.append(el("div", "batch-del-meta", meta.join(" · ")));

      const dot = el("span", `status-dot status-dot-${w.status}`);
      dot.title = statusLabel(w.status, w.category);

      row.append(cb, thumb, info, dot);
      frag.append(row);
    }

    listEl.replaceChildren(frag);
    listEl.scrollTop = 0;
    syncSelectionCount();
    syncPager();
  };

  const loadPage = async (page: number) => {
    const seq = ++loadSeq;
    listEl.replaceChildren(el("div", "batch-review-empty", "Đang tải danh sách..."));
    try {
      const res = await api.queryWorksPage(
        {
          category: filterCategory,
          status: "all",
          query: searchText.trim(),
          source: "",
          manualOnly: false,
          hasLockedFields: false,
          missingCover: false,
          year: null,
          platform: "",
          seriesUuid: "",
          creator: "",
          tags: [],
          sortBy: "category_asc",
        },
        page,
        PAGE_SIZE
      );
      if (seq !== loadSeq) return;
      pageItems = res.items;
      currentPage = res.page;
      totalPages = res.totalPages;
      totalMatching = res.total;
      renderPageItems();
    } catch (err) {
      if (seq !== loadSeq) return;
      listEl.replaceChildren(
        el(
          "div",
          "form-error",
          err instanceof Error ? err.message : "Không thể tải danh sách tác phẩm."
        )
      );
    }
  };

  const renderConfirmStage = () => {
    confirmErrEl.hidden = true;
    const targets = Array.from(selectedMap.values());
    confirmTextEl.replaceChildren(
      document.createTextNode("Bạn có chắc muốn xóa "),
      el("strong", undefined, `${targets.length} tác phẩm`),
      document.createTextNode(" khỏi thư viện?")
    );
    const frag = document.createDocumentFragment();
    for (const w of targets) {
      const item = el("div", "batch-del-preview-item");
      item.append(
        el("span", "batch-del-preview-title", w.title),
        el(
          "span",
          "batch-del-preview-meta",
          `${categoryLabel(w.category)}${w.year ? ` · ${w.year}` : ""}`
        )
      );
      frag.append(item);
    }
    confirmPreviewList.replaceChildren(frag);
  };

  const runDelete = async () => {
    const targets = Array.from(selectedMap.values());
    if (targets.length === 0) return;

    confirmErrEl.hidden = true;
    setStage("deleting");

    // 1. Bắt buộc tạo bản sao lưu ZIP an toàn trước khi xóa; lỗi -> dừng ngay, không xóa gì!
    progTitleEl.textContent = "Đang tạo bản sao lưu ZIP an toàn trước khi xóa...";
    progCountEl.textContent = "";
    progFill.style.width = "0%";

    let safetyPath = "";
    try {
      safetyPath = await api.createPreDeleteBackup();
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "Không thể tạo bản sao lưu ZIP trước khi xóa.";
      confirmErrEl.textContent = `Sao lưu thất bại — đã dừng, chưa xóa tác phẩm nào: ${msg}`;
      confirmErrEl.hidden = false;
      setStage("confirm");
      return;
    }

    // 2. Sau khi đã có bản sao lưu an toàn mới bắt đầu xóa từng tác phẩm.
    const outcomes: DeleteOutcome[] = [];
    let okCount = 0;
    let failCount = 0;

    for (let i = 0; i < targets.length; i++) {
      const w = targets[i];
      progTitleEl.textContent = w.title;
      progCountEl.textContent = `${i + 1} / ${targets.length}`;
      progFill.style.width = `${Math.round(((i + 1) / targets.length) * 100)}%`;

      try {
        await api.deleteWork(w.uuid);
        okCount++;
        outcomes.push({ title: w.title, ok: true, error: "" });
      } catch (err) {
        failCount++;
        outcomes.push({
          title: w.title,
          ok: false,
          error: err instanceof Error ? err.message : "Không thể xóa tác phẩm.",
        });
      }
    }

    deletedCount = okCount;
    const safetyFileName = safetyPath.split(/[\\/]/).pop() || safetyPath;
    doneSummaryEl.textContent = `Hoàn tất xóa hàng loạt · Đã xóa: ${okCount} · Lỗi: ${failCount} · Đã sao lưu trước khi xóa: ${safetyFileName}`;
    doneSummaryEl.classList.toggle("has-errors", failCount > 0);

    const sorted = [...outcomes].sort((a, b) => Number(a.ok) - Number(b.ok));
    const frag = document.createDocumentFragment();
    for (const o of sorted) {
      const row = el("div", o.ok ? "refresh-result-row ok" : "refresh-result-row fail");
      const head = el("div", "refresh-result-head");
      head.append(
        el("span", "refresh-result-title", o.title),
        el("span", "refresh-result-badge", o.ok ? "Đã xóa" : "Lỗi")
      );
      row.append(head);
      if (o.error) row.append(el("div", "refresh-result-err", o.error));
      frag.append(row);
    }
    doneListEl.replaceChildren(frag);
    setStage("done");
  };

  const setStage = (next: Stage) => {
    stage = next;
    selectStageEl.hidden = next !== "select";
    confirmStageEl.hidden = next !== "confirm";
    progressStageEl.hidden = next !== "deleting";
    doneStageEl.hidden = next !== "done";
    closeBtn.disabled = next === "deleting";

    footerActionsEl.replaceChildren();
    nextBtn = null;

    if (next === "select") {
      footerHintEl.textContent = `Hiển thị toàn bộ thư viện (${PAGE_SIZE} bộ/trang, giữ lựa chọn khi chuyển trang)`;
      const cancelBtn = el("button", "btn btn-ghost", "Đóng");
      cancelBtn.type = "button";
      cancelBtn.addEventListener("click", handleClose);
      nextBtn = el("button", "btn btn-danger", "Xóa");
      nextBtn.type = "button";
      nextBtn.addEventListener("click", () => {
        if (selectedMap.size === 0) return;
        renderConfirmStage();
        setStage("confirm");
      });
      footerActionsEl.append(cancelBtn, nextBtn);
      syncSelectionCount();
      return;
    }

    if (next === "confirm") {
      footerHintEl.textContent = "Tự động tạo bản ZIP pre-delete trong data/backups/ trước khi xóa";
      const backBtn = el("button", "btn btn-ghost", "Quay lại");
      backBtn.type = "button";
      backBtn.addEventListener("click", () => setStage("select"));
      const confirmBtn = el("button", "btn btn-danger", `Xác nhận xóa (${selectedMap.size})`);
      confirmBtn.type = "button";
      confirmBtn.addEventListener("click", () => void runDelete());
      footerActionsEl.append(backBtn, confirmBtn);
      backBtn.focus();
      return;
    }

    if (next === "deleting") {
      footerHintEl.textContent = "Đang xóa tác phẩm và dọn ảnh bìa cục bộ...";
      return;
    }

    footerHintEl.textContent =
      deletedCount > 0 ? "Thư viện sẽ tự cập nhật khi đóng hộp thoại." : "Không có tác phẩm nào bị xóa.";
    const doneBtn = el("button", "btn btn-primary", "Đóng");
    doneBtn.type = "button";
    doneBtn.addEventListener("click", handleClose);
    footerActionsEl.append(doneBtn);
    doneBtn.focus();
  };

  searchInput.addEventListener("input", () => {
    searchText = searchInput.value;
    window.clearTimeout(searchTimer);
    searchTimer = window.setTimeout(() => {
      void loadPage(1);
    }, 180);
  });

  catSelect.addEventListener("change", () => {
    filterCategory = catSelect.value as CategoryFilter;
    void loadPage(1);
  });

  selectPageBtn.addEventListener("click", () => {
    for (const w of pageItems) selectedMap.set(w.uuid, w);
    renderPageItems();
  });

  clearAllBtn.addEventListener("click", () => {
    selectedMap.clear();
    renderPageItems();
  });

  prevPageBtn.addEventListener("click", () => {
    if (currentPage > 1) void loadPage(currentPage - 1);
  });

  nextPageBtn.addEventListener("click", () => {
    if (currentPage < totalPages) void loadPage(currentPage + 1);
  });

  const cleanup = () => {
    loadSeq++;
    window.clearTimeout(searchTimer);
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const handleClose = () => {
    if (stage === "deleting") return;
    cleanup();
    if (deletedCount > 0) {
      opts.onFinished(deletedCount);
    }
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop) && stage !== "deleting") {
      e.preventDefault();
      handleClose();
    }
  };

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", handleClose);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop && stage !== "deleting") handleClose();
  });

  document.body.append(backdrop);
  setStage("select");
  void loadPage(1);
  searchInput.focus();
}
