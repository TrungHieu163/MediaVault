import {
  api,
  AttachPreviewResponse,
  categoryLabel,
  formatTotalLabel,
  SearchSourceItem,
  sourceLabel,
  WorkDetail,
} from "../api/client";
import { createIcon, el } from "./dom";
import { openSettingsModal } from "./settingsModal";

export interface AttachSourceModalOptions {
  work: WorkDetail;
  onAttached: (updated: WorkDetail) => void;
}

export function openAttachSourceModal(opts: AttachSourceModalOptions): void {
  const { work } = opts;
  const isGame = work.category === "game";
  const sourceTitle = isGame ? "RAWG" : "AniList";
  let searchSeq = 0;

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-add mode-source");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  // Header
  const header = el("div", "modal-header");
  const titleText = work.source
    ? `Đổi nguồn · ${work.title}`
    : `Gắn nguồn (${sourceTitle}) · ${work.title}`;
  header.append(el("h2", "modal-title modal-title-truncate", titleText));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  // =========================================================================
  // BƯỚC 1: TÌM TỪ NGUỒN
  // =========================================================================
  const stepSearch = el("div", "source-panel");

  const searchBar = el("form", "attach-search-bar");
  const searchWrap = el("div", "search-input-wrap");
  searchWrap.append(createIcon("search", 14));
  const searchInput = el("input", "search-input");
  searchInput.type = "text";
  searchInput.value = work.title;
  searchInput.placeholder = isGame
    ? "Tìm game trên RAWG..."
    : `Tìm ${categoryLabel(work.category)} trên AniList (Romaji, Anh, Nhật)...`;
  searchWrap.append(searchInput);

  const searchBtn = el("button", "btn btn-primary", "Tìm");
  searchBtn.type = "submit";
  searchBar.append(searchWrap, searchBtn);

  const searchErr = el("div", "form-error source-error");
  searchErr.hidden = true;

  const resultsEl = el("div", "source-results");

  const searchFooter = el("div", "modal-footer");
  const searchHint = el("span", "modal-footer-hint");
  if (isGame) {
    const attrLink = el("button", "source-origin-link", "Dữ liệu từ RAWG");
    attrLink.type = "button";
    attrLink.addEventListener("click", () => void api.openExternalURL("https://rawg.io"));
    searchHint.append(attrLink, document.createTextNode(" · Chọn kết quả để xem trước thay đổi"));
  } else {
    searchHint.textContent = "Nguồn AniList · Chọn kết quả để xem trước thay đổi";
  }
  const cancelBtn1 = el("button", "btn btn-ghost", "Đóng");
  cancelBtn1.type = "button";
  searchFooter.append(searchHint, cancelBtn1);

  stepSearch.append(searchBar, searchErr, resultsEl, searchFooter);

  // =========================================================================
  // BƯỚC 2: XEM TRƯỚC TRƯỜNG THAY ĐỔI
  // =========================================================================
  const stepPreview = el("div", "source-panel");
  stepPreview.hidden = true;

  const previewScroll = el("div", "modal-body preview-body");
  const previewErr = el("div", "form-error source-error");
  previewErr.hidden = true;

  const previewFooter = el("div", "modal-footer");
  const backBtn = el("button", "btn btn-ghost");
  backBtn.type = "button";
  backBtn.append(createIcon("arrowLeft", 13), el("span", undefined, "Chọn lại"));
  const confirmBtn = el("button", "btn btn-primary", "Xác nhận gắn nguồn");
  confirmBtn.type = "button";
  previewFooter.append(backBtn, confirmBtn);

  stepPreview.append(previewErr, previewScroll, previewFooter);

  modal.append(header, stepSearch, stepPreview);
  backdrop.append(modal);

  let currentPreview: AttachPreviewResponse | null = null;
  const keepCheckboxes = new Map<string, HTMLInputElement>();

  const showStep = (step: "search" | "preview") => {
    stepSearch.hidden = step !== "search";
    stepPreview.hidden = step !== "preview";
  };

  const renderPreview = (pv: AttachPreviewResponse) => {
    currentPreview = pv;
    keepCheckboxes.clear();
    previewErr.hidden = true;

    const frag = document.createDocumentFragment();

    // Tóm tắt nguồn đang chọn
    const summary = el("div", "preview-summary");
    if (pv.coverUrl) {
      const img = el("img", "source-thumb");
      img.src = pv.coverUrl;
      img.alt = "";
      summary.append(img);
    }
    const sumInfo = el("div", "preview-summary-info");
    sumInfo.append(el("div", "preview-summary-title", pv.sourceName));
    const meta = el("div", "source-row-meta");
    meta.append(document.createTextNode(`${sourceLabel(pv.source)} #${pv.sourceId}`));
    if (pv.siteUrl) {
      meta.append(document.createTextNode(" · "));
      const link = el("button", "source-origin-link", "Mở trang gốc");
      link.type = "button";
      link.addEventListener("click", () => void api.openExternalURL(pv.siteUrl));
      meta.append(link);
    }
    sumInfo.append(meta);
    summary.append(sumInfo);
    frag.append(summary);

    // Bảng so sánh từng trường
    const table = el("table", "preview-table");
    const thead = el("thead");
    const hr = el("tr");
    hr.append(
      el("th", undefined, "Trường"),
      el("th", undefined, "Hiện tại"),
      el("th", undefined, `Từ ${sourceTitle}`),
      el("th", undefined, "Giữ bản cũ")
    );
    thead.append(hr);
    table.append(thead);

    const tbody = el("tbody");
    for (const f of pv.fields) {
      const tr = el("tr", f.changed ? "preview-row-changed" : "preview-row-same");
      tr.append(
        el("td", "preview-field-name", f.label),
        el("td", "preview-val", f.currentValue),
        el("td", f.changed ? "preview-val preview-val-new" : "preview-val", f.sourceValue)
      );

      const keepTd = el("td", "preview-keep-cell");
      if (f.changed) {
        const lbl = el("label", "preview-keep-label");
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = f.defaultKeepUser;
        keepCheckboxes.set(f.field, cb);
        lbl.append(cb, el("span", undefined, "Giữ"));
        keepTd.append(lbl);
      } else {
        keepTd.append(el("span", "muted-text", "—"));
      }
      tr.append(keepTd);
      tbody.append(tr);
    }
    table.append(tbody);
    frag.append(table);

    frag.append(
      el(
        "p",
        "preview-safe-note",
        "Ghi chú cá nhân, link, tên phụ tự thêm, hệ máy đã chơi và tiến độ đã đánh dấu luôn được giữ nguyên."
      )
    );

    previewScroll.replaceChildren(frag);
    showStep("preview");
  };

  const renderResults = (items: SearchSourceItem[], query: string) => {
    if (items.length === 0) {
      const box = el("div", "source-state");
      box.append(
        el("p", "source-state-title", "Không tìm thấy kết quả"),
        el("p", "source-state-desc", `Không có kết quả nào khớp "${query}" trên ${sourceTitle}.`)
      );
      resultsEl.replaceChildren(box);
      return;
    }

    const frag = document.createDocumentFragment();
    for (const item of items) {
      const row = el("div", "source-row");
      const isWideThumb = item.source === "rawg";
      if (item.coverUrl) {
        const img = el("img", isWideThumb ? "source-thumb is-wide" : "source-thumb");
        img.src = item.coverUrl;
        img.alt = "";
        img.loading = "lazy";
        row.append(img);
      } else {
        const ph = el("div", isWideThumb ? "source-thumb-ph is-wide" : "source-thumb-ph");
        ph.append(createIcon("image", 14));
        row.append(ph);
      }

      const info = el("div", "source-row-info");
      info.append(el("div", "source-row-title", item.title));
      if (item.nativeTitle && item.nativeTitle !== item.title) {
        const nat = el("div", "source-row-native", item.nativeTitle);
        nat.lang = "ja";
        info.append(nat);
      }
      const metaParts: string[] = [];
      if (item.year) metaParts.push(String(item.year));
      const totalTxt = formatTotalLabel(item.total, item.unit, item.sourceType);
      if (totalTxt) metaParts.push(totalTxt);
      metaParts.push(`${sourceLabel(item.source)} #${item.sourceId}`);
      info.append(el("div", "source-row-meta", metaParts.join(" · ")));

      const right = el("div", "source-row-right");
      const isSameCurrent = work.source === item.source && work.sourceId === item.sourceId;
      if (isSameCurrent) {
        right.append(el("span", "source-badge-exists", "Đang gắn"));
      } else if (item.alreadyInDb) {
        right.append(el("span", "source-badge-exists", "Đã có ở bộ khác"));
      } else {
        const pickBtn = el("button", "btn btn-primary btn-sm", "Xem trước");
        pickBtn.type = "button";
        pickBtn.addEventListener("click", async () => {
          searchErr.hidden = true;
          pickBtn.disabled = true;
          pickBtn.textContent = "Đang tải...";
          try {
            const pv = await api.previewAttachSource(work.uuid, item.source, item.sourceId);
            renderPreview(pv);
          } catch (err) {
            searchErr.textContent =
              err instanceof Error ? err.message : "Không tải được dữ liệu xem trước.";
            searchErr.hidden = false;
          } finally {
            pickBtn.disabled = false;
            pickBtn.textContent = "Xem trước";
          }
        });
        right.append(pickBtn);
      }

      row.append(info, right);
      frag.append(row);
    }
    resultsEl.replaceChildren(frag);
  };

  const renderMissingKeyState = () => {
    const box = el("div", "source-state");
    box.append(
      el("p", "source-state-title", "Chưa có RAWG API key"),
      el("p", "source-state-desc", "Hãy dán RAWG API key miễn phí trong Cài đặt để tìm và gắn nguồn cho Game.")
    );
    const openCfg = el("button", "btn btn-primary", "Mở Cài đặt");
    openCfg.type = "button";
    openCfg.addEventListener("click", () => {
      openSettingsModal({
        onSaved: (info) => {
          if (info.hasRawgKey) {
            void runSearch();
          }
        },
      });
    });
    box.append(openCfg);
    resultsEl.replaceChildren(box);
  };

  const runSearch = async () => {
    searchErr.hidden = true;
    const q = searchInput.value.trim();
    if (!q) return;

    if (isGame) {
      const cfg = await api.getSettings().catch(() => null);
      if (cfg && !cfg.hasRawgKey) {
        renderMissingKeyState();
        return;
      }
    }

    const mySeq = ++searchSeq;
    searchBtn.disabled = true;
    searchBtn.textContent = "Đang tìm...";
    resultsEl.replaceChildren(el("div", "source-state", `Đang tìm trên ${sourceTitle}...`));
    try {
      const items = await api.searchSource(work.category, q);
      if (mySeq !== searchSeq) return;
      renderResults(items, q);
    } catch (err) {
      if (mySeq !== searchSeq) return;
      const msg = err instanceof Error ? err.message : "Tìm kiếm thất bại.";
      if (isGame && msg.toLowerCase().includes("api key")) {
        renderMissingKeyState();
      } else {
        searchErr.textContent = msg;
        searchErr.hidden = false;
        resultsEl.replaceChildren();
      }
    } finally {
      if (mySeq === searchSeq) {
        searchBtn.disabled = false;
        searchBtn.textContent = "Tìm";
      }
    }
  };

  searchBar.addEventListener("submit", (e) => {
    e.preventDefault();
    void runSearch();
  });

  backBtn.addEventListener("click", () => showStep("search"));

  confirmBtn.addEventListener("click", async () => {
    if (!currentPreview) return;
    previewErr.hidden = true;

    const keepFields: string[] = [];
    for (const [field, cb] of keepCheckboxes.entries()) {
      if (cb.checked) keepFields.push(field);
    }

    confirmBtn.disabled = true;
    confirmBtn.textContent = "Đang gắn nguồn...";
    backBtn.disabled = true;
    try {
      const updated = await api.attachSourceToWork({
        workUuid: work.uuid,
        source: currentPreview.source,
        sourceId: currentPreview.sourceId,
        keepFields,
      });
      cleanup();
      opts.onAttached(updated);
    } catch (err) {
      previewErr.textContent =
        err instanceof Error ? err.message : "Không thể gắn nguồn.";
      previewErr.hidden = false;
      confirmBtn.disabled = false;
      confirmBtn.textContent = "Xác nhận gắn nguồn";
      backBtn.disabled = false;
    }
  });

  const cleanup = () => {
    searchSeq++;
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
  cancelBtn1.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) cleanup();
  });

  document.body.append(backdrop);
  searchInput.focus();
  if (work.title.trim()) {
    void runSearch();
  }
}
