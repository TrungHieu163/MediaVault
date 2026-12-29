import {
  api,
  categoryLabel,
  coverUrl,
  SERIES_ROLE_PRESETS,
  SeriesDetail,
  SeriesInfo,
  WorkDetail,
  WorkSummary,
} from "../api/client";
import { createIcon, el } from "./dom";
import { isTopmostModal } from "./modalGuard";

export interface SeriesModalOptions {
  contextWork: WorkDetail | null;
  onChanged: () => Promise<void>;
}

const CUSTOM_ROLE_VALUE = "__custom__";

// Tạo dropdown chọn vai trò chuẩn (luôn hiện đủ toàn bộ lựa chọn khi bấm, kèm mục "Tự nhập...").
function createRolePicker(
  initialValue: string,
  onCommit?: (nextRole: string) => void
): { root: HTMLElement; getValue: () => string; reset: () => void } {
  const wrap = el("div", "series-role-wrap");
  const select = el("select", "select series-role-select");

  const emptyOpt = el("option", undefined, "— Vai trò —");
  emptyOpt.value = "";
  select.append(emptyOpt);

  for (const preset of SERIES_ROLE_PRESETS) {
    const opt = el("option", undefined, preset);
    opt.value = preset;
    select.append(opt);
  }

  let customOpt: HTMLOptionElement | null = null;
  const ensureCustomOption = (val: string) => {
    if (!val || SERIES_ROLE_PRESETS.includes(val)) return;
    if (!customOpt) {
      customOpt = el("option", undefined, val);
      select.insertBefore(customOpt, enterCustomOpt);
    }
    customOpt.value = val;
    customOpt.textContent = val;
  };

  const enterCustomOpt = el("option", undefined, "Tự nhập...");
  enterCustomOpt.value = CUSTOM_ROLE_VALUE;
  select.append(enterCustomOpt);

  const customInput = el("input", "input series-role-custom-input");
  customInput.type = "text";
  customInput.placeholder = "Nhập vai trò...";
  customInput.hidden = true;

  let currentVal = initialValue.trim();
  let canceledCustom = false;
  ensureCustomOption(currentVal);
  select.value = currentVal;

  const commitCustom = () => {
    if (customInput.hidden) return;
    if (canceledCustom) {
      canceledCustom = false;
      return;
    }
    const typed = customInput.value.trim();
    currentVal = typed;
    ensureCustomOption(typed);
    select.value = typed;
    customInput.hidden = true;
    select.hidden = false;
    onCommit?.(typed);
  };

  select.addEventListener("change", () => {
    if (select.value === CUSTOM_ROLE_VALUE) {
      canceledCustom = false;
      customInput.value = currentVal;
      select.hidden = true;
      customInput.hidden = false;
      customInput.focus();
      customInput.select();
      return;
    }
    currentVal = select.value;
    onCommit?.(currentVal);
  });

  customInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      customInput.blur();
    } else if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      canceledCustom = true;
      customInput.hidden = true;
      select.hidden = false;
      select.value = currentVal;
    }
  });
  customInput.addEventListener("blur", commitCustom);

  wrap.append(select, customInput);

  return {
    root: wrap,
    getValue: () => (customInput.hidden ? currentVal : customInput.value.trim()),
    reset: () => {
      currentVal = "";
      customInput.value = "";
      customInput.hidden = true;
      select.hidden = false;
      select.value = "";
    },
  };
}

export function openSeriesModal(opts: SeriesModalOptions): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-series");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Quản lý Series / Franchise"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const errBox = el("div", "form-error source-error");
  errBox.hidden = true;

  const grid = el("div", "series-modal-grid");

  // === Cột trái: Danh sách Series + Tạo mới ===
  const leftPane = el("div", "series-list-pane");

  const createForm = el("form", "series-create-form");
  const createInput = el("input", "input");
  createInput.type = "text";
  createInput.placeholder = "Tên Series mới...";
  if (opts.contextWork && !opts.contextWork.series) {
    createInput.value = opts.contextWork.title;
  }
  const createBtn = el("button", "btn btn-primary btn-sm", "Tạo");
  createBtn.type = "submit";
  createForm.append(createInput, createBtn);

  const seriesListEl = el("div", "series-list-scroll");
  leftPane.append(createForm, seriesListEl);

  // === Cột phải: Chi tiết Series đang chọn ===
  const rightPane = el("div", "series-editor-pane");
  grid.append(leftPane, rightPane);

  const footer = el("div", "modal-footer");
  footer.append(
    el("span", "modal-footer-hint", "Mỗi tác phẩm thuộc tối đa 1 Series · Xóa Series không xóa tác phẩm")
  );
  const doneBtn = el("button", "btn btn-ghost", "Đóng");
  doneBtn.type = "button";
  footer.append(doneBtn);

  modal.append(header, errBox, grid, footer);
  backdrop.append(modal);

  let allSeries: SeriesInfo[] = [];
  let activeSeriesUUID: string | null = opts.contextWork?.series?.uuid ?? null;
  let activeSeriesDetail: SeriesDetail | null = null;
  let allWorks: WorkSummary[] = [];
  let searchMatchedWorks: WorkSummary[] | null = null;
  let workSearchQuery = "";
  let searchTimer: number | null = null;
  let searchSeq = 0;
  let confirmDelete = false;
  let dirty = false;
  let loadSeq = 0;

  const queryWorksForSeries = (q: string) =>
    api.queryWorks({
      category: "all",
      status: "all",
      query: q,
      source: "",
      manualOnly: false,
      hasLockedFields: false,
      missingCover: false,
      year: null,
      platform: "",
      seriesUuid: "",
      creator: "",
      tags: [],
      sortBy: "title_asc",
    });

  const showError = (msg: string) => {
    errBox.textContent = msg;
    errBox.hidden = false;
  };
  const clearError = () => {
    errBox.hidden = true;
  };

  const renderLeftList = () => {
    if (allSeries.length === 0) {
      seriesListEl.replaceChildren(
        el("div", "muted-text series-empty-hint", "Chưa có nhóm Series nào. Hãy nhập tên ở trên để tạo.")
      );
      return;
    }
    const frag = document.createDocumentFragment();
    for (const s of allSeries) {
      const btn = el(
        "button",
        s.uuid === activeSeriesUUID ? "series-list-item active" : "series-list-item"
      );
      btn.type = "button";
      btn.append(
        el("span", "series-list-name", s.name),
        el("span", "nav-count", String(s.memberCount))
      );
      btn.addEventListener("click", () => {
        if (activeSeriesUUID === s.uuid) return;
        activeSeriesUUID = s.uuid;
        confirmDelete = false;
        void loadActiveSeries();
      });
      frag.append(btn);
    }
    seriesListEl.replaceChildren(frag);
  };

  const renderRightPane = () => {
    if (!activeSeriesDetail) {
      rightPane.replaceChildren(
        el(
          "div",
          "source-state",
          allSeries.length === 0
            ? "Tạo một nhóm Series mới bên trái để bắt đầu gom các tác phẩm liên quan."
            : "Chọn một nhóm Series ở cột bên trái để chỉnh sửa."
        )
      );
      return;
    }

    const detail = activeSeriesDetail;
    const frag = document.createDocumentFragment();

    // 1. Đổi tên & Xóa Series
    const headForm = el("form", "series-rename-bar");
    const renameInput = el("input", "input");
    renameInput.type = "text";
    renameInput.value = detail.name;
    const renameBtn = el("button", "btn btn-ghost btn-sm", "Đổi tên");
    renameBtn.type = "submit";
    const delBtn = el("button", "btn btn-ghost-danger btn-sm");
    delBtn.type = "button";
    delBtn.append(createIcon("trash", 12), el("span", undefined, "Xóa Series"));
    headForm.append(renameInput, renameBtn, delBtn);

    headForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      clearError();
      const name = renameInput.value.trim();
      if (!name || name === detail.name) return;
      renameBtn.disabled = true;
      try {
        activeSeriesDetail = await api.renameSeries(detail.uuid, name);
        dirty = true;
        await reloadAll(detail.uuid);
      } catch (err) {
        showError(err instanceof Error ? err.message : "Không đổi được tên Series.");
        renameBtn.disabled = false;
      }
    });

    delBtn.addEventListener("click", () => {
      confirmDelete = true;
      renderRightPane();
    });

    frag.append(headForm);

    if (confirmDelete) {
      const confBar = el("div", "series-delete-confirm");
      confBar.append(
        el(
          "span",
          undefined,
          `Xóa Series "${detail.name}"? Các tác phẩm bên trong vẫn giữ nguyên.`
        )
      );
      const cBtns = el("div", "complete-suggest-actions");
      const noBtn = el("button", "btn btn-ghost btn-sm", "Hủy");
      noBtn.type = "button";
      noBtn.addEventListener("click", () => {
        confirmDelete = false;
        renderRightPane();
      });
      const yesBtn = el("button", "btn btn-danger btn-sm", "Xác nhận xóa");
      yesBtn.type = "button";
      yesBtn.addEventListener("click", async () => {
        yesBtn.disabled = true;
        clearError();
        try {
          await api.deleteSeries(detail.uuid);
          dirty = true;
          confirmDelete = false;
          activeSeriesUUID = null;
          activeSeriesDetail = null;
          await reloadAll();
        } catch (err) {
          showError(err instanceof Error ? err.message : "Không xóa được Series.");
          yesBtn.disabled = false;
        }
      });
      cBtns.append(noBtn, yesBtn);
      confBar.append(cBtns);
      frag.append(confBar);
    }

    // 2. Danh sách thành viên hiện tại trong Series
    const memSec = el("section", "series-subsec");
    memSec.append(el("h3", "panel-block-title", `Tác phẩm trong nhóm (${detail.members.length})`));

    if (detail.members.length === 0) {
      memSec.append(el("div", "muted-text", "Chưa có tác phẩm nào trong Series này."));
    } else {
      const mList = el("div", "series-member-list");
      for (const m of detail.members) {
        const row = el("div", "series-member-row");

        if (m.work.coverFile) {
          const img = el("img", "related-thumb");
          img.src = coverUrl(m.work.coverFile);
          img.alt = "";
          row.append(img);
        } else {
          const ph = el("div", "related-thumb-ph");
          ph.append(createIcon("image", 11));
          row.append(ph);
        }

        const info = el("div", "related-info");
        const sub = [categoryLabel(m.work.category)];
        if (m.work.year) sub.push(String(m.work.year));
        info.append(
          el("div", "related-title", m.work.title),
          el("div", "related-sub", sub.join(" · "))
        );

        const rolePicker = createRolePicker(m.role, async (nextRole) => {
          clearError();
          try {
            activeSeriesDetail = await api.updateSeriesMemberRole(
              detail.uuid,
              m.work.uuid,
              nextRole
            );
            dirty = true;
          } catch (err) {
            showError(err instanceof Error ? err.message : "Không cập nhật được vai trò.");
          }
        });

        const remBtn = el("button", "icon-btn");
        remBtn.type = "button";
        remBtn.title = "Gỡ khỏi Series";
        remBtn.append(createIcon("close", 13));
        remBtn.addEventListener("click", async () => {
          clearError();
          remBtn.disabled = true;
          try {
            activeSeriesDetail = await api.removeWorkFromSeries(detail.uuid, m.work.uuid);
            dirty = true;
            await reloadAll(detail.uuid);
          } catch (err) {
            showError(err instanceof Error ? err.message : "Không gỡ được tác phẩm.");
            remBtn.disabled = false;
          }
        });

        row.append(info, rolePicker.root, remBtn);
        mList.append(row);
      }
      memSec.append(mList);
    }
    frag.append(memSec);

    // 3. Tìm và thêm tác phẩm từ thư viện vào Series này
    const addSec = el("section", "series-subsec");
    addSec.append(el("h3", "panel-block-title", "Thêm tác phẩm vào Series"));

    const addFilterRow = el("div", "series-add-controls");
    const searchInput = el("input", "input");
    searchInput.type = "text";
    searchInput.placeholder = "Tìm theo tên, tên phụ, Studio/tác giả...";
    searchInput.value = workSearchQuery;

    const addRolePicker = createRolePicker("");
    addFilterRow.append(searchInput, addRolePicker.root);

    const candListEl = el("div", "series-cand-list");
    const memberSet = new Set(detail.members.map((m) => m.work.uuid));

    const renderCandidates = (sourceList: WorkSummary[]) => {
      const ctxUUID = opts.contextWork?.uuid;

      const cands = sourceList
        .filter((w) => !memberSet.has(w.uuid))
        .sort((a, b) => {
          if (ctxUUID) {
            if (a.uuid === ctxUUID) return -1;
            if (b.uuid === ctxUUID) return 1;
          }
          return a.title.localeCompare(b.title);
        })
        .slice(0, 25);

      if (cands.length === 0) {
        candListEl.replaceChildren(
          el("div", "muted-text series-empty-hint", "Không có tác phẩm nào phù hợp để thêm.")
        );
        return;
      }

      const cFrag = document.createDocumentFragment();
      for (const w of cands) {
        const row = el("div", "series-cand-row");
        const info = el("div", "related-info");
        const sub = [categoryLabel(w.category)];
        if (w.year) sub.push(String(w.year));
        if (w.creator) sub.push(w.creator);
        if (w.uuid === ctxUUID) sub.push("Đang chọn");
        info.append(
          el("div", "related-title", w.title),
          el("div", "related-sub", sub.join(" · "))
        );
        const addBtn = el("button", "btn btn-ghost btn-sm");
        addBtn.type = "button";
        addBtn.append(createIcon("plus", 12), el("span", undefined, "Thêm"));
        addBtn.addEventListener("click", async () => {
          clearError();
          addBtn.disabled = true;
          try {
            activeSeriesDetail = await api.addWorkToSeries(
              detail.uuid,
              w.uuid,
              addRolePicker.getValue()
            );
            addRolePicker.reset();
            dirty = true;
            await reloadAll(detail.uuid);
          } catch (err) {
            showError(err instanceof Error ? err.message : "Không thêm được tác phẩm.");
            addBtn.disabled = false;
          }
        });
        row.append(info, addBtn);
        cFrag.append(row);
      }
      candListEl.replaceChildren(cFrag);
    };

    const runBackendSearch = (rawQuery: string) => {
      if (searchTimer !== null) {
        window.clearTimeout(searchTimer);
        searchTimer = null;
      }
      const trimmed = rawQuery.trim();
      if (!trimmed) {
        searchSeq++;
        searchMatchedWorks = null;
        renderCandidates(allWorks);
        return;
      }
      const mySeq = ++searchSeq;
      searchTimer = window.setTimeout(async () => {
        searchTimer = null;
        try {
          const matched = await queryWorksForSeries(trimmed);
          if (mySeq !== searchSeq || activeSeriesDetail?.uuid !== detail.uuid) return;
          searchMatchedWorks = matched;
          renderCandidates(matched);
        } catch (err) {
          if (mySeq !== searchSeq) return;
          showError(err instanceof Error ? err.message : "Không tìm được tác phẩm trong thư viện.");
        }
      }, 180);
    };

    searchInput.addEventListener("input", () => {
      workSearchQuery = searchInput.value;
      runBackendSearch(workSearchQuery);
    });
    renderCandidates(workSearchQuery.trim() && searchMatchedWorks ? searchMatchedWorks : allWorks);

    addSec.append(addFilterRow, candListEl);
    frag.append(addSec);

    rightPane.replaceChildren(frag);
  };

  const loadActiveSeries = async () => {
    const mySeq = ++loadSeq;
    const targetUUID = activeSeriesUUID;
    renderLeftList();
    if (!targetUUID) {
      activeSeriesDetail = null;
      renderRightPane();
      return;
    }
    try {
      const detail = await api.getSeriesDetail(targetUUID);
      if (mySeq !== loadSeq || activeSeriesUUID !== targetUUID) return;
      activeSeriesDetail = detail;
      renderRightPane();
    } catch (err) {
      if (mySeq !== loadSeq || activeSeriesUUID !== targetUUID) return;
      showError(err instanceof Error ? err.message : "Không tải được chi tiết Series.");
    }
  };

  const reloadAll = async (preferSeriesUUID?: string) => {
    try {
      const trimmedSearch = workSearchQuery.trim();
      const [seriesList, worksList, matchedList] = await Promise.all([
        api.listSeries(),
        queryWorksForSeries(""),
        trimmedSearch ? queryWorksForSeries(trimmedSearch) : Promise.resolve(null),
      ]);
      allSeries = seriesList;
      allWorks = worksList;
      searchMatchedWorks = matchedList;

      const target = preferSeriesUUID ?? activeSeriesUUID;
      if (target && allSeries.some((s) => s.uuid === target)) {
        activeSeriesUUID = target;
      } else if (allSeries.length > 0) {
        activeSeriesUUID = allSeries[0].uuid;
      } else {
        activeSeriesUUID = null;
      }
      await loadActiveSeries();
    } catch (err) {
      showError(err instanceof Error ? err.message : "Không tải được dữ liệu Series.");
    }
  };

  createForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    clearError();
    const name = createInput.value.trim();
    if (!name) {
      createInput.focus();
      return;
    }
    createBtn.disabled = true;
    try {
      const created = await api.createSeries(name);
      createInput.value = "";
      if (opts.contextWork && !opts.contextWork.series) {
        await api.addWorkToSeries(created.uuid, opts.contextWork.uuid, "");
        opts.contextWork = { ...opts.contextWork, series: created };
      }
      dirty = true;
      await reloadAll(created.uuid);
    } catch (err) {
      showError(err instanceof Error ? err.message : "Không tạo được Series.");
    } finally {
      createBtn.disabled = false;
    }
  });

  const cleanup = () => {
    loadSeq++;
    searchSeq++;
    if (searchTimer !== null) {
      window.clearTimeout(searchTimer);
      searchTimer = null;
    }
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
    if (dirty) {
      void opts.onChanged();
    }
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
  void reloadAll();
}
