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
import { isTopmostModal } from "./modalGuard";
import { openSettingsModal } from "./settingsModal";

export interface AttachSourceModalOptions {
  work: WorkDetail;
  onAttached: (updated: WorkDetail) => void;
}

export function openAttachSourceModal(opts: AttachSourceModalOptions): void {
  const { work } = opts;
  const isGame = work.category === "game";
  const isNovel = work.category === "novel";

  // Với Novel: mặc định là AniList (trừ khi tác phẩm đang gắn sẵn RanobeDB).
  // Chỉ tìm trên RanobeDB khi người dùng chuyển sang.
  let activeSource: string = isGame
    ? "rawg"
    : isNovel
      ? work.source === "ranobedb"
        ? "ranobedb"
        : "anilist"
      : "anilist";
  let searchSeq = 0;
  let previewSeq = 0;
  let closed = false;
  let inFlight = false;

  const activeSourceTitle = () => sourceLabel(activeSource);

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-add mode-source");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  // Header
  const header = el("div", "modal-header");
  const titleText = work.source
    ? `Đổi nguồn · ${work.title}`
    : `Gắn nguồn · ${work.title}`;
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

  const searchBar = el("form", isNovel ? "attach-search-bar has-provider" : "attach-search-bar");

  const sourceSelect = el("select", "select source-provider-select");
  sourceSelect.title = "Chọn nguồn cho Novel (mặc định: AniList)";
  if (isNovel) {
    const optAni = el("option", undefined, "AniList");
    optAni.value = "anilist";
    const optRdb = el("option", undefined, "RanobeDB");
    optRdb.value = "ranobedb";
    sourceSelect.append(optAni, optRdb);
    sourceSelect.value = activeSource;
    searchBar.append(sourceSelect);
  }

  const searchWrap = el("div", "search-input-wrap");
  searchWrap.append(createIcon("search", 14));
  const searchInput = el("input", "search-input");
  searchInput.type = "text";
  searchInput.value = work.title;
  searchWrap.append(searchInput);

  const searchBtn = el("button", "btn btn-primary", "Tìm");
  searchBtn.type = "submit";
  searchBar.append(searchWrap, searchBtn);

  const searchErr = el("div", "form-error source-error");
  searchErr.hidden = true;

  const resultsEl = el("div", "source-results");

  const searchFooter = el("div", "modal-footer");
  const searchHint = el("span", "modal-footer-hint");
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
  const confirmBtn = el("button", "btn btn-primary", work.source ? "Xác nhận đổi nguồn" : "Xác nhận gắn nguồn");
  confirmBtn.type = "button";
  previewFooter.append(backBtn, confirmBtn);

  stepPreview.append(previewErr, previewScroll, previewFooter);

  modal.append(header, stepSearch, stepPreview);
  backdrop.append(modal);

  let currentPreview: AttachPreviewResponse | null = null;
  const keepCheckboxes = new Map<string, HTMLInputElement>();
  let unmatchedAction: "keep" | "drop" | "" = "";

  const updateSearchUI = () => {
    const srcName = activeSourceTitle();
    searchInput.placeholder = isGame
      ? "Tìm game trên RAWG..."
      : `Tìm ${categoryLabel(work.category)} trên ${srcName} (Romaji, Anh, Nhật)...`;

    if (activeSource === "rawg") {
      const attrLink = el("button", "source-origin-link", "Dữ liệu từ RAWG");
      attrLink.type = "button";
      attrLink.addEventListener("click", () => void api.openExternalURL("https://rawg.io").catch(() => {}));
      searchHint.replaceChildren(attrLink, document.createTextNode(" · Chọn kết quả để xem trước thay đổi"));
    } else if (activeSource === "ranobedb") {
      const attrLink = el("button", "source-origin-link", "Dữ liệu từ RanobeDB");
      attrLink.type = "button";
      attrLink.addEventListener("click", () => void api.openExternalURL("https://ranobedb.org").catch(() => {}));
      searchHint.replaceChildren(
        attrLink,
        document.createTextNode(" (ODbL) · Tự tìm theo tên Nhật, Romaji, Anh · Chọn kết quả để xem trước")
      );
    } else {
      searchHint.textContent = "Nguồn AniList · Chọn kết quả để xem trước thay đổi";
    }
  };

  const showStep = (step: "search" | "preview") => {
    stepSearch.hidden = step !== "search";
    stepPreview.hidden = step !== "preview";
  };

  const renderPreview = (pv: AttachPreviewResponse) => {
    currentPreview = pv;
    keepCheckboxes.clear();
    previewErr.hidden = true;
    const unmatched = pv.unmatchedDoneParts ?? [];
    unmatchedAction = unmatched.length > 0 ? "keep" : "";

    const srcName = sourceLabel(pv.source);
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
    meta.append(document.createTextNode(`${srcName} #${pv.sourceId}`));
    if (pv.siteUrl) {
      meta.append(document.createTextNode(" · "));
      const link = el("button", "source-origin-link", `Mở trên ${srcName}`);
      link.type = "button";
      link.addEventListener("click", () => void api.openExternalURL(pv.siteUrl).catch(() => {}));
      meta.append(link);
    }
    sumInfo.append(meta);
    summary.append(sumInfo);
    frag.append(summary);

    // Cảnh báo trùng anilist_id với một tác phẩm AniList khác đang có trong thư viện
    if (pv.duplicateAnilistTitle) {
      const dupBox = el("div", "preview-warn-box");
      dupBox.append(
        createIcon("alert", 14),
        el(
          "span",
          undefined,
          `Lưu ý: bộ này có anilist_id trùng với "${pv.duplicateAnilistTitle}" (AniList) đang có sẵn trong thư viện.`
        )
      );
      frag.append(dupBox);
    }

    // Thông tin đối chiếu tiến độ Vol đã đánh dấu (Yêu cầu 3)
    if (pv.matchedDoneVols > 0 && unmatched.length === 0) {
      const matchNote = el(
        "div",
        "preview-info-box",
        `Đã khớp ${pv.matchedDoneVols} tập Vol đã đánh dấu theo số tập — toàn bộ tiến độ sẽ được giữ nguyên.`
      );
      frag.append(matchNote);
    }

    if (unmatched.length > 0) {
      const warnBox = el("div", "preview-unmatched-box");
      const titleMsg =
        pv.matchedDoneVols > 0
          ? `Đã khớp ${pv.matchedDoneVols} Vol, nhưng có ${unmatched.length} mục đã đánh dấu không khớp được với nguồn mới:`
          : `Có ${unmatched.length} mục đã đánh dấu không khớp được với danh sách tập của nguồn mới:`;
      warnBox.append(el("div", "preview-unmatched-title", titleMsg));

      const ul = el("ul", "preview-unmatched-list");
      for (const p of unmatched) {
        ul.append(el("li", undefined, p.label));
      }
      warnBox.append(ul);

      const choiceGroup = el("div", "preview-unmatched-choices");
      const radioName = `mv-unmatched-${Date.now()}`;

      const mkRadio = (val: "keep" | "drop", labelText: string, checked: boolean) => {
        const lbl = el("label", "preview-radio-label");
        const input = el("input");
        input.type = "radio";
        input.name = radioName;
        input.value = val;
        input.checked = checked;
        input.addEventListener("change", () => {
          if (input.checked) unmatchedAction = val;
        });
        lbl.append(input, el("span", undefined, labelText));
        return lbl;
      };

      choiceGroup.append(
        mkRadio("keep", "Giữ lại các mục này trong checklist (không làm mất tiến độ)", true),
        mkRadio("drop", "Bỏ các mục không khớp này", false)
      );
      warnBox.append(choiceGroup);
      frag.append(warnBox);
    }

    // Bảng so sánh từng trường
    const table = el("table", "preview-table");
    const thead = el("thead");
    const hr = el("tr");
    hr.append(
      el("th", undefined, "Trường"),
      el("th", undefined, "Hiện tại"),
      el("th", undefined, `Từ ${srcName}`),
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
        "Tên phụ cũ, ghi chú cá nhân, link cá nhân, hệ máy đã chơi và tiến độ đã đánh dấu luôn được bảo vệ."
      )
    );

    previewScroll.replaceChildren(frag);
    showStep("preview");
  };

  const renderResults = (items: SearchSourceItem[], queryLabel: string) => {
    const srcName = activeSourceTitle();
    if (items.length === 0) {
      const box = el("div", "source-state");
      box.append(
        el("p", "source-state-title", "Không tìm thấy kết quả"),
        el(
          "p",
          "source-state-desc",
          queryLabel
            ? `Không có kết quả nào khớp "${queryLabel}" trên ${srcName}.`
            : `Không tìm thấy kết quả khớp trên ${srcName}. Hãy nhập từ khóa khác vào ô tìm kiếm.`
        )
      );
      resultsEl.replaceChildren(box);
      return;
    }

    const frag = document.createDocumentFragment();
    for (const item of items) {
      const row = el("div", item.matchedAnilist ? "source-row is-recommended" : "source-row");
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
      const titleRow = el("div", "source-row-title-wrap");
      titleRow.append(el("span", "source-row-title", item.title));
      if (item.matchedAnilist) {
        const matchBadge = el("span", "source-badge-match", "Khớp AniList");
        matchBadge.title = "Khớp chính xác anilist_id của tác phẩm hiện tại";
        titleRow.append(matchBadge);
      }
      info.append(titleRow);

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
          if (inFlight || closed) return;
          inFlight = true;
          const myPreviewSeq = ++previewSeq;
          searchErr.hidden = true;
          pickBtn.disabled = true;
          pickBtn.textContent = "Đang tải...";
          closeBtn.disabled = true;
          cancelBtn1.disabled = true;
          searchBtn.disabled = true;
          sourceSelect.disabled = true;
          try {
            const pv = await api.previewAttachSource(work.uuid, item.source, item.sourceId);
            if (closed || myPreviewSeq !== previewSeq) return;
            renderPreview(pv);
          } catch (err) {
            if (closed || myPreviewSeq !== previewSeq) return;
            searchErr.textContent =
              err instanceof Error ? err.message : "Không tải được dữ liệu xem trước.";
            searchErr.hidden = false;
          } finally {
            inFlight = false;
            if (!closed) {
              closeBtn.disabled = false;
              cancelBtn1.disabled = false;
              searchBtn.disabled = false;
              sourceSelect.disabled = false;
              pickBtn.disabled = false;
              pickBtn.textContent = "Xem trước";
            }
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
            void runSearch(true);
          }
        },
      });
    });
    box.append(openCfg);
    resultsEl.replaceChildren(box);
  };

  const runSearch = async (autoMultiTitle: boolean) => {
    if (inFlight || closed) return;
    searchErr.hidden = true;
    const manualQuery = autoMultiTitle ? "" : searchInput.value.trim();
    if (!autoMultiTitle && !manualQuery) return;

    if (isGame) {
      const cfg = await api.getSettings().catch(() => null);
      if (inFlight || closed) return;
      if (cfg && !cfg.hasRawgKey) {
        renderMissingKeyState();
        return;
      }
    }

    const srcName = activeSourceTitle();
    const mySeq = ++searchSeq;
    previewSeq++;
    searchBtn.disabled = true;
    searchBtn.textContent = "Đang tìm...";
    resultsEl.replaceChildren(
      el(
        "div",
        "source-state",
        autoMultiTitle
          ? `Đang tự tìm trên ${srcName} theo tên Nhật, Romaji, Anh có sẵn...`
          : `Đang tìm trên ${srcName}...`
      )
    );
    try {
      const items = await api.searchSourceForAttach(work.uuid, activeSource, manualQuery);
      if (closed || mySeq !== searchSeq) return;
      renderResults(items, manualQuery);
    } catch (err) {
      if (closed || mySeq !== searchSeq) return;
      const msg = err instanceof Error ? err.message : "Tìm kiếm thất bại.";
      if (isGame && msg.toLowerCase().includes("api key")) {
        renderMissingKeyState();
      } else {
        searchErr.textContent = msg;
        searchErr.hidden = false;
        resultsEl.replaceChildren();
      }
    } finally {
      if (!closed && mySeq === searchSeq) {
        searchBtn.disabled = false;
        searchBtn.textContent = "Tìm";
      }
    }
  };

  searchBar.addEventListener("submit", (e) => {
    e.preventDefault();
    if (inFlight || closed) return;
    void runSearch(false);
  });

  if (isNovel) {
    sourceSelect.addEventListener("change", () => {
      if (inFlight || closed) {
        sourceSelect.value = activeSource;
        return;
      }
      activeSource = sourceSelect.value === "ranobedb" ? "ranobedb" : "anilist";
      updateSearchUI();
      // Khi đổi nguồn (vd AniList -> RanobeDB): tự tìm theo tên Nhật, Romaji, Anh có sẵn, không tự đổi.
      void runSearch(true);
    });
  }

  backBtn.addEventListener("click", () => showStep("search"));

  confirmBtn.addEventListener("click", async () => {
    if (inFlight || closed || !currentPreview) return;
    inFlight = true;
    previewErr.hidden = true;

    const keepFields: string[] = [];
    for (const [field, cb] of keepCheckboxes.entries()) {
      if (cb.checked) keepFields.push(field);
    }

    confirmBtn.disabled = true;
    confirmBtn.textContent = "Đang gắn nguồn...";
    backBtn.disabled = true;
    closeBtn.disabled = true;
    try {
      const updated = await api.attachSourceToWork({
        workUuid: work.uuid,
        source: currentPreview.source,
        sourceId: currentPreview.sourceId,
        keepFields,
        unmatchedPartAction: unmatchedAction,
      });
      inFlight = false;
      if (closed) return;
      cleanup();
      opts.onAttached(updated);
    } catch (err) {
      inFlight = false;
      if (closed) return;
      previewErr.textContent =
        err instanceof Error ? err.message : "Không thể gắn nguồn.";
      previewErr.hidden = false;
      confirmBtn.disabled = false;
      confirmBtn.textContent = work.source ? "Xác nhận đổi nguồn" : "Xác nhận gắn nguồn";
      backBtn.disabled = false;
      closeBtn.disabled = false;
    }
  });

  const cleanup = () => {
    if (inFlight) return;
    closed = true;
    searchSeq++;
    previewSeq++;
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop) && !inFlight) {
      e.preventDefault();
      cleanup();
    }
  };

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", cleanup);
  cancelBtn1.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop && !inFlight) cleanup();
  });

  document.body.append(backdrop);
  updateSearchUI();
  searchInput.focus();
  if (work.title.trim()) {
    void runSearch(true);
  }
}
