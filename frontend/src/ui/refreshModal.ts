import {
  api,
  BatchRefreshProgress,
  BatchRefreshResult,
  CategoryFilter,
  categoryLabel,
  RefreshScope,
  RefreshScopeCounts,
  sourceLabel,
} from "../api/client";
import { createIcon, el } from "./dom";
import { isTopmostModal } from "./modalGuard";

export interface RefreshModalOptions {
  activeCategory: CategoryFilter;
  onFinished: () => Promise<void>;
}

export function openRefreshGroupModal(opts: RefreshModalOptions): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-refresh");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Làm mới nhóm từ nguồn"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const body = el("div", "modal-body refresh-modal-body");
  const errBox = el("div", "form-error");
  errBox.hidden = true;

  // 1. Vùng chọn phạm vi (trước khi chạy)
  const setupSec = el("div", "refresh-setup");
  setupSec.append(
    el(
      "p",
      "muted-text",
      "Chỉ cập nhật dữ liệu gốc từ AniList / RanobeDB / RAWG theo hàng đợi giãn cách. Các trường đã khóa, ghi chú, tiến độ, hệ máy đã chơi và ngày cập nhật đều giữ nguyên."
    )
  );

  const scopeListEl = el("div", "refresh-scope-list");
  setupSec.append(scopeListEl);

  const rateNoteEl = el("div", "refresh-rate-note");
  rateNoteEl.hidden = true;
  setupSec.append(rateNoteEl);

  // 2. Vùng tiến trình đang chạy
  const progressSec = el("div", "refresh-progress-box");
  progressSec.hidden = true;

  const progHead = el("div", "refresh-progress-head");
  const progTitle = el("div", "refresh-progress-title", "Đang chuẩn bị...");
  const progCount = el("span", "mono refresh-progress-count", "0/0");
  progHead.append(progTitle, progCount);

  const progBar = el("div", "refresh-progress-bar");
  const progFill = el("div", "refresh-progress-fill");
  progBar.append(progFill);

  const progMeta = el("div", "refresh-progress-meta");
  const progMsg = el("span", "muted-text", "");
  const progStats = el("span", "mono", "");
  progMeta.append(progMsg, progStats);

  progressSec.append(progHead, progBar, progMeta);

  // 3. Vùng tổng kết sau khi hoàn tất
  const resultSec = el("div", "refresh-result-sec");
  resultSec.hidden = true;

  body.append(errBox, setupSec, progressSec, resultSec);

  // Footer
  const footer = el("div", "modal-footer");
  const footerHint = el("span", "modal-footer-hint", "Tự giãn cách theo từng nguồn (AniList ~2,2s, RanobeDB ~1,1s) để tránh giới hạn API");
  const footerActions = el("div", "modal-footer-actions");

  const cancelBtn = el("button", "btn btn-ghost", "Đóng");
  cancelBtn.type = "button";
  const stopBtn = el("button", "btn btn-ghost-danger", "Dừng");
  stopBtn.type = "button";
  stopBtn.hidden = true;
  const startBtn = el("button", "btn btn-primary");
  startBtn.type = "button";
  startBtn.append(createIcon("refresh", 13), el("span", undefined, "Bắt đầu làm mới"));
  startBtn.disabled = true;

  footerActions.append(cancelBtn, stopBtn, startBtn);
  footer.append(footerHint, footerActions);

  modal.append(header, body, footer);
  backdrop.append(modal);

  let selectedScope: RefreshScope = "active";
  let counts: RefreshScopeCounts = { active: 0, category: 0, all: 0 };
  let running = false;
  let dirty = false;
  let unsubscribeProgress: (() => void) | null = null;

  const getCountForScope = (sc: RefreshScope): number => {
    if (sc === "active") return counts.active;
    if (sc === "category") return counts.category;
    return counts.all;
  };

  const syncStartState = () => {
    const cnt = getCountForScope(selectedScope);
    startBtn.disabled = running || cnt === 0;
    if (cnt > 20) {
      rateNoteEl.textContent = `Nhóm này có ${cnt} tác phẩm — ứng dụng sẽ tự giãn cách để tôn trọng giới hạn lượt gọi (bạn có thể bấm Dừng bất cứ lúc nào).`;
      rateNoteEl.hidden = false;
    } else {
      rateNoteEl.hidden = true;
    }
  };

  const renderScopes = () => {
    const options: { id: RefreshScope; title: string; desc: string; count: number }[] = [
      {
        id: "active",
        title: "Chỉ nhóm Đang theo dõi / chơi (khuyên dùng)",
        desc: "Cập nhật nhanh các bộ đang xem, đang đọc hoặc đang chơi.",
        count: counts.active,
      },
    ];
    if (opts.activeCategory !== "all") {
      options.push({
        id: "category",
        title: `Tất cả mục ${categoryLabel(opts.activeCategory)} có nguồn`,
        desc: `Làm mới toàn bộ ${categoryLabel(opts.activeCategory)} đã gắn nguồn.`,
        count: counts.category,
      });
    }
    options.push({
      id: "all",
      title: "Toàn bộ tác phẩm có nguồn trong thư viện",
      desc: "Bao gồm tất cả các mục và trạng thái đã gắn AniList, RanobeDB hoặc RAWG.",
      count: counts.all,
    });

    // Nếu phạm vi mặc định "active" đang trống nhưng thư viện có tác phẩm nguồn khác thì tự chọn mục đầu tiên có >0.
    if (getCountForScope(selectedScope) === 0) {
      const firstNonEmpty = options.find((o) => o.count > 0);
      if (firstNonEmpty) selectedScope = firstNonEmpty.id;
    }

    const frag = document.createDocumentFragment();
    for (const opt of options) {
      const lbl = el(
        "label",
        selectedScope === opt.id ? "refresh-scope-opt active" : "refresh-scope-opt"
      );
      const radio = el("input");
      radio.type = "radio";
      radio.name = "mv-refresh-scope";
      radio.value = opt.id;
      radio.checked = selectedScope === opt.id;
      radio.disabled = opt.count === 0;
      radio.addEventListener("change", () => {
        selectedScope = opt.id;
        renderScopes();
      });

      const info = el("div", "refresh-scope-info");
      info.append(
        el("div", "refresh-scope-title", opt.title),
        el("div", "refresh-scope-desc", opt.desc)
      );

      const badge = el("span", "nav-count", `${opt.count}`);
      lbl.append(radio, info, badge);
      frag.append(lbl);
    }
    scopeListEl.replaceChildren(frag);
    syncStartState();
  };

  const renderProgress = (p: BatchRefreshProgress) => {
    const pct = p.total > 0 ? Math.min(100, Math.round((p.current / p.total) * 100)) : 0;
    progFill.style.width = `${pct}%`;
    progCount.textContent = `${p.current}/${p.total}`;
    progTitle.textContent = p.title
      ? `${p.title}${p.source ? ` (${sourceLabel(p.source)})` : ""}`
      : "Đang xử lý...";
    progMsg.textContent = p.message || "";
    progStats.textContent = `Thành công: ${p.succeeded} · Lỗi: ${p.failed}`;
  };

  const renderResult = (res: BatchRefreshResult) => {
    resultSec.hidden = false;
    const frag = document.createDocumentFragment();

    const summaryText = res.canceled
      ? `Đã dừng giữa chừng · Thành công: ${res.succeeded} · Lỗi: ${res.failed} (trên tổng ${res.total})`
      : `Hoàn tất · Thành công: ${res.succeeded} · Lỗi: ${res.failed} (tổng ${res.total})`;

    const summary = el(
      "div",
      res.failed > 0 ? "refresh-summary has-errors" : "refresh-summary",
      summaryText
    );
    frag.append(summary);

    if (res.items.length > 0) {
      const sorted = [...res.items].sort((a, b) => Number(a.ok) - Number(b.ok));
      const list = el("div", "refresh-result-list");
      for (const item of sorted) {
        const row = el(
          "div",
          item.ok ? "refresh-result-row ok" : "refresh-result-row fail"
        );
        const head = el("div", "refresh-result-head");
        head.append(
          el("span", "refresh-result-title", item.title),
          el("span", "refresh-result-badge", item.ok ? "Thành công" : "Lỗi")
        );
        row.append(head);
        if (!item.ok && item.error) {
          row.append(el("div", "refresh-result-err", item.error));
        }
        list.append(row);
      }
      frag.append(list);
    }

    resultSec.replaceChildren(frag);
  };

  const cleanup = () => {
    if (running) return;
    unsubscribeProgress?.();
    unsubscribeProgress = null;
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
    if (dirty) {
      void opts.onFinished();
    }
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop) && !running) {
      e.preventDefault();
      cleanup();
    }
  };

  startBtn.addEventListener("click", async () => {
    if (running) return;
    errBox.hidden = true;
    resultSec.hidden = true;
    setupSec.hidden = true;
    progressSec.hidden = false;

    running = true;
    closeBtn.disabled = true;
    cancelBtn.hidden = true;
    startBtn.hidden = true;
    stopBtn.hidden = false;
    stopBtn.disabled = false;

    const total = getCountForScope(selectedScope);
    renderProgress({
      current: 0,
      total,
      succeeded: 0,
      failed: 0,
      title: "",
      source: "",
      message: "Đang khởi tạo hàng đợi...",
    });

    unsubscribeProgress = api.onRefreshProgress((p) => {
      renderProgress(p);
    });

    try {
      const res = await api.refreshGroupFromSource(selectedScope, opts.activeCategory);
      if (res.succeeded > 0) dirty = true;
      renderProgress({
        current: res.succeeded + res.failed,
        total: res.total,
        succeeded: res.succeeded,
        failed: res.failed,
        title: res.canceled ? "Đã dừng" : "Đã hoàn tất",
        source: "",
        message: "",
      });
      renderResult(res);
    } catch (err) {
      errBox.textContent = err instanceof Error ? err.message : "Không thể làm mới nhóm.";
      errBox.hidden = false;
      setupSec.hidden = false;
      progressSec.hidden = true;
    } finally {
      running = false;
      unsubscribeProgress?.();
      unsubscribeProgress = null;
      closeBtn.disabled = false;
      stopBtn.hidden = true;
      cancelBtn.hidden = false;
      startBtn.hidden = false;
      startBtn.textContent = "Chạy lại";
      syncStartState();
    }
  });

  stopBtn.addEventListener("click", async () => {
    stopBtn.disabled = true;
    progMsg.textContent = "Đang dừng sau mục hiện tại...";
    try {
      await api.cancelBatchRefresh();
    } catch (err) {
      errBox.textContent = err instanceof Error ? err.message : "Không gửi được yêu cầu dừng.";
      errBox.hidden = false;
      stopBtn.disabled = false;
    }
  });

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", cleanup);
  cancelBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop && !running) cleanup();
  });

  document.body.append(backdrop);

  // Tải số lượng tác phẩm có nguồn cho các phạm vi.
  scopeListEl.replaceChildren(el("div", "muted-text", "Đang kiểm tra thư viện..."));
  void api
    .getRefreshScopeCounts(opts.activeCategory)
    .then((c) => {
      counts = c;
      if (c.all === 0) {
        scopeListEl.replaceChildren(
          el(
            "div",
            "muted-text",
            "Chưa có tác phẩm nào gắn nguồn (AniList, RanobeDB hoặc RAWG) để làm mới."
          )
        );
        syncStartState();
      } else {
        renderScopes();
      }
    })
    .catch((err) => {
      errBox.textContent =
        err instanceof Error ? err.message : "Không đọc được danh sách tác phẩm có nguồn.";
      errBox.hidden = false;
    });
}
