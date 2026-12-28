import {
  api,
  CATEGORIES,
  Category,
  creatorLabel,
  formatTotalLabel,
  MANUAL_GAME_PLATFORMS,
  RELEASE_STATUS_OPTIONS,
  ReleaseStatus,
  SearchSourceItem,
  sourceLabel,
  STATUS_IDS,
  statusLabel,
  WorkDetail,
  WorkStatus,
} from "../api/client";
import { createIcon, el } from "./dom";
import { openBatchAddModal } from "./batchAddModal";
import {
  bindBackdropOutsideClose,
  createCloseGuard,
  isTopmostModal,
} from "./modalGuard";
import { openSettingsModal } from "./settingsModal";
import { createTagPicker } from "./tagPicker";

export interface AddModalOptions {
  defaultCategory: Category;
  defaultStatus: WorkStatus;
  initialMode?: "source" | "manual";
  onCreated: (work: WorkDetail) => void;
  onBatchFinished?: (addedCount: number) => void;
}

type AddMode = "source" | "manual";

const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

interface CategoryFormConfig {
  titleLabel: string;
  descLabel: string;
  showTotal: boolean;
  totalLabel: string;
}

const CATEGORY_CONFIG: Record<Category, CategoryFormConfig> = {
  game: {
    titleLabel: "Tên game *",
    descLabel: "Mô tả",
    showTotal: false,
    totalLabel: "",
  },
  anime: {
    titleLabel: "Tên anime *",
    descLabel: "Tóm tắt",
    showTotal: true,
    totalLabel: "Số tập",
  },
  manga: {
    titleLabel: "Tên manga *",
    descLabel: "Tóm tắt",
    showTotal: true,
    totalLabel: "Số vol",
  },
  novel: {
    titleLabel: "Tên novel *",
    descLabel: "Tóm tắt",
    showTotal: true,
    totalLabel: "Số vol",
  },
};

function readImageAsDataURL(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    if (file.size > MAX_IMAGE_BYTES) {
      reject(new Error("Ảnh bìa vượt quá giới hạn 10 MB."));
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") resolve(reader.result);
      else reject(new Error("Không đọc được dữ liệu ảnh."));
    };
    reader.onerror = () => reject(new Error("Lỗi đọc file ảnh."));
    reader.readAsDataURL(file);
  });
}

export function openAddWorkModal(opts: AddModalOptions): void {
  let selectedCategory: Category = opts.defaultCategory;
  let novelSource: "anilist" | "ranobedb" = "anilist";
  let activeMode: AddMode = opts.initialMode ?? "source";
  let hasRawgKey: boolean | null = null;
  let searchSeq = 0;
  let hasSearchResults = false;
  let adding = false;
  let closed = false;

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-add");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  // Header
  const header = el("div", "modal-header");
  const headerLeft = el("div", "modal-header-left");
  headerLeft.append(el("h2", "modal-title", "Thêm tác phẩm"));

  const modeTabs = el("div", "mode-tabs");
  const sourceModeBtn = el("button", "mode-tab", "Tìm từ nguồn");
  sourceModeBtn.type = "button";
  const manualModeBtn = el("button", "mode-tab", "Nhập tay");
  manualModeBtn.type = "button";
  const batchModeBtn = el("button", "mode-tab", "Thêm hàng loạt");
  batchModeBtn.type = "button";
  modeTabs.append(sourceModeBtn, manualModeBtn, batchModeBtn);
  headerLeft.append(modeTabs);

  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(headerLeft, closeBtn);

  // Thanh chọn nhanh 4 loại ngay dưới header
  const catBar = el("div", "category-tabs");
  const catButtons = new Map<Category, HTMLButtonElement>();
  for (const c of CATEGORIES) {
    const btn = el("button", "category-tab", c.label);
    btn.type = "button";
    catButtons.set(c.id, btn);
    catBar.append(btn);
  }

  // =========================================================================
  // TAB 1: TÌM TỪ NGUỒN (AniList cho Anime/Manga/Novel, RAWG cho Game)
  // =========================================================================
  const sourcePanel = el("div", "source-panel");

  const searchBarForm = el("form", "source-search-bar");
  const novelSourceSelect = el("select", "select source-provider-select");
  novelSourceSelect.title = "Chọn nguồn dữ liệu cho mục Novel (mặc định: AniList)";
  const optAniList = el("option", undefined, "AniList");
  optAniList.value = "anilist";
  const optRanobeDB = el("option", undefined, "RanobeDB");
  optRanobeDB.value = "ranobedb";
  novelSourceSelect.append(optAniList, optRanobeDB);
  novelSourceSelect.hidden = selectedCategory !== "novel";

  const searchBySelect = el("select", "select source-by-select");
  searchBySelect.title = "Tìm theo tên tác phẩm hoặc theo Studio / tác giả";
  const byTitleOpt = el("option", undefined, "Theo tên");
  byTitleOpt.value = "title";
  const byCreatorOpt = el("option", undefined, `Theo ${creatorLabel(selectedCategory)}`);
  byCreatorOpt.value = "creator";
  searchBySelect.append(byTitleOpt, byCreatorOpt);

  const searchInputWrap = el("div", "search-input-wrap");
  searchInputWrap.append(createIcon("search", 14));
  const searchInput = el("input", "search-input");
  searchInput.type = "text";
  searchInputWrap.append(searchInput);

  const sourceStatusSelect = el("select", "select source-status-select");
  sourceStatusSelect.title = "Trạng thái khi thêm";
  const sourceStatusOpts = new Map<WorkStatus, HTMLOptionElement>();
  for (const st of STATUS_IDS) {
    const opt = el("option", undefined, statusLabel(st, selectedCategory));
    opt.value = st;
    if (st === opts.defaultStatus) opt.selected = true;
    sourceStatusOpts.set(st, opt);
    sourceStatusSelect.append(opt);
  }

  const searchBtn = el("button", "btn btn-primary", "Tìm");
  searchBtn.type = "submit";
  searchBarForm.append(novelSourceSelect, searchBySelect, searchInputWrap, sourceStatusSelect, searchBtn);

  const sourceError = el("div", "form-error source-error");
  sourceError.hidden = true;

  const sourceResultsEl = el("div", "source-results");

  const sourceFooter = el("div", "modal-footer");
  const sourceHint = el("span", "modal-footer-hint");
  const sourceCloseBtn = el("button", "btn btn-ghost", "Đóng");
  sourceCloseBtn.type = "button";
  sourceFooter.append(sourceHint, sourceCloseBtn);

  sourcePanel.append(searchBarForm, sourceError, sourceResultsEl, sourceFooter);

  // =========================================================================
  // TAB 2: NHẬP TAY
  // =========================================================================
  const manualForm = el("form", "modal-form");
  const body = el("div", "modal-body add-modal-grid");

  const coverCol = el("div", "cover-picker");
  const coverPreview = el("div", "cover-dropzone");
  const coverEmpty = el("div", "cover-dropzone-empty");
  coverEmpty.append(
    createIcon("image", 20),
    el("span", "cover-dropzone-title", "Chưa có bìa"),
    el("span", "cover-dropzone-hint", "Dán bằng Ctrl+V")
  );
  const coverImg = el("img", "cover-dropzone-img");
  coverImg.alt = "Xem trước ảnh bìa";
  coverImg.hidden = true;
  coverPreview.append(coverEmpty, coverImg);

  const fileInput = el("input");
  fileInput.type = "file";
  fileInput.accept = "image/png,image/jpeg,image/webp,image/gif";
  fileInput.hidden = true;

  const coverActions = el("div", "cover-actions");
  const pickBtn = el("button", "btn btn-ghost btn-sm");
  pickBtn.type = "button";
  pickBtn.append(createIcon("upload", 13), el("span", undefined, "Chọn ảnh"));
  const clearCoverBtn = el("button", "btn btn-ghost btn-sm");
  clearCoverBtn.type = "button";
  clearCoverBtn.append(createIcon("trash", 13), el("span", undefined, "Xóa"));
  clearCoverBtn.disabled = true;
  coverActions.append(pickBtn, clearCoverBtn);

  coverCol.append(coverPreview, coverActions, fileInput);

  let coverDataUrl = "";
  const setCover = (dataUrl: string) => {
    coverDataUrl = dataUrl;
    coverPreview.classList.toggle("has-image", Boolean(dataUrl));
    if (dataUrl) {
      coverImg.src = dataUrl;
      coverImg.hidden = false;
      coverEmpty.hidden = true;
      clearCoverBtn.disabled = false;
    } else {
      coverImg.removeAttribute("src");
      coverImg.hidden = true;
      coverEmpty.hidden = false;
      clearCoverBtn.disabled = true;
    }
  };

  const fieldsCol = el("div", "form-fields");

  const titleGroup = el("div", "field");
  const titleLabel = el("label", "field-label");
  titleLabel.htmlFor = "mv-add-title";
  const titleInput = el("input", "input");
  titleInput.id = "mv-add-title";
  titleInput.type = "text";
  titleInput.required = true;
  const dupWarn = el("div", "dup-warning");
  dupWarn.hidden = true;
  titleGroup.append(titleLabel, titleInput, dupWarn);

  const rowMeta = el("div", "field-row-meta");

  const statusGroup = el("div", "field");
  const statusLabelEl = el("label", "field-label", "Trạng thái *");
  statusLabelEl.htmlFor = "mv-add-status";
  const statusSelect = el("select", "select");
  statusSelect.id = "mv-add-status";
  const manualStatusOpts = new Map<WorkStatus, HTMLOptionElement>();
  for (const st of STATUS_IDS) {
    const opt = el("option", undefined, statusLabel(st, selectedCategory));
    opt.value = st;
    if (st === opts.defaultStatus) opt.selected = true;
    manualStatusOpts.set(st, opt);
    statusSelect.append(opt);
  }
  statusGroup.append(statusLabelEl, statusSelect);

  const yearGroup = el("div", "field");
  const yearLabelEl = el("label", "field-label", "Năm");
  yearLabelEl.htmlFor = "mv-add-year";
  const yearInput = el("input", "input input-mono");
  yearInput.id = "mv-add-year";
  yearInput.type = "number";
  yearInput.min = "1900";
  yearInput.max = "2100";
  yearGroup.append(yearLabelEl, yearInput);

  const totalGroup = el("div", "field");
  const totalLabelEl = el("label", "field-label");
  totalLabelEl.htmlFor = "mv-add-total";
  const totalInput = el("input", "input input-mono");
  totalInput.id = "mv-add-total";
  totalInput.type = "number";
  totalInput.min = "1";
  totalInput.max = "99999";
  totalGroup.append(totalLabelEl, totalInput);

  const chapGroup = el("div", "field");
  const chapLabelEl = el("label", "field-label", "Số chap");
  chapLabelEl.htmlFor = "mv-add-chapters";
  const chapInput = el("input", "input input-mono");
  chapInput.id = "mv-add-chapters";
  chapInput.type = "number";
  chapInput.min = "1";
  chapInput.max = "99999";
  chapGroup.append(chapLabelEl, chapInput);

  rowMeta.append(statusGroup, yearGroup, totalGroup, chapGroup);

  const relStatusGroup = el("div", "field");
  const relStatusLabelEl = el("label", "field-label", "Tình trạng phát hành");
  relStatusLabelEl.htmlFor = "mv-add-release-status";
  const relStatusSelect = el("select", "select");
  relStatusSelect.id = "mv-add-release-status";
  const rsEmptyOpt = el("option", undefined, "— (Để trống)");
  rsEmptyOpt.value = "";
  relStatusSelect.append(rsEmptyOpt);
  for (const rs of RELEASE_STATUS_OPTIONS) {
    const opt = el("option", undefined, rs.label);
    opt.value = rs.id;
    relStatusSelect.append(opt);
  }
  relStatusGroup.append(relStatusLabelEl, relStatusSelect);

  const creatorGroup = el("div", "field");
  const creatorLabelEl = el("label", "field-label");
  creatorLabelEl.htmlFor = "mv-add-creators";
  const creatorInput = el("input", "input");
  creatorInput.id = "mv-add-creators";
  creatorInput.type = "text";
  creatorInput.placeholder = "Cách nhau bằng dấu phẩy";
  creatorGroup.append(creatorLabelEl, creatorInput);

  const platGroup = el("div", "field");
  platGroup.append(el("span", "field-label", "Hệ máy đã chơi"));
  const platChecks = el("div", "platform-checks");
  const platformCheckboxes: HTMLInputElement[] = [];
  for (const name of MANUAL_GAME_PLATFORMS) {
    const lbl = el("label", "checkbox-chip");
    const cb = el("input");
    cb.type = "checkbox";
    cb.value = name;
    platformCheckboxes.push(cb);
    lbl.append(cb, el("span", undefined, name));
    platChecks.append(lbl);
  }
  const extraPlatInput = el("input", "input");
  extraPlatInput.type = "text";
  extraPlatInput.placeholder = "Hệ máy khác...";
  platGroup.append(platChecks, extraPlatInput);

  const aliasGroup = el("div", "field");
  const aliasLabel = el("label", "field-label", "Tên phụ");
  aliasLabel.htmlFor = "mv-add-aliases";
  const aliasInput = el("input", "input");
  aliasInput.id = "mv-add-aliases";
  aliasInput.type = "text";
  aliasInput.placeholder = "Cách nhau bằng dấu phẩy";
  aliasGroup.append(aliasLabel, aliasInput);

  const userTagsGroup = el("div", "field");
  const userTagsLabel = el("label", "field-label", "Tag tự thêm");
  userTagsLabel.htmlFor = "mv-add-user-tags";
  const userTagPicker = createTagPicker("mv-add-user-tags");
  userTagsGroup.append(userTagsLabel, userTagPicker.container);

  const descGroup = el("div", "field");
  const descLabelEl = el("label", "field-label");
  descLabelEl.htmlFor = "mv-add-desc";
  const descInput = el("textarea", "textarea");
  descInput.id = "mv-add-desc";
  descInput.rows = 3;
  descGroup.append(descLabelEl, descInput);

  const manualError = el("div", "form-error");
  manualError.hidden = true;

  fieldsCol.append(
    titleGroup,
    rowMeta,
    relStatusGroup,
    creatorGroup,
    platGroup,
    aliasGroup,
    userTagsGroup,
    descGroup,
    manualError
  );
  body.append(coverCol, fieldsCol);

  const manualFooter = el("div", "modal-footer");
  const manualHint = el("span", "modal-footer-hint", "Ctrl+V dán bìa · Enter lưu · Esc đóng");
  const footerBtns = el("div", "modal-footer-actions");
  const cancelBtn = el("button", "btn btn-ghost", "Hủy");
  cancelBtn.type = "button";
  const submitBtn = el("button", "btn btn-primary", "Thêm");
  submitBtn.type = "submit";
  footerBtns.append(cancelBtn, submitBtn);
  manualFooter.append(manualHint, footerBtns);

  manualForm.append(body, manualFooter);

  modal.append(header, catBar, sourcePanel, manualForm);
  backdrop.append(modal);

  // =========================================================================
  // LOGIC TÌM TỪ NGUỒN (ANILIST + RANOBEDB + RAWG)
  // =========================================================================
  const activeSourceCode = (): string => {
    if (selectedCategory === "game") return "rawg";
    if (selectedCategory === "novel") return novelSource;
    return "anilist";
  };

  const activeSourceTitle = (): string => {
    const src = activeSourceCode();
    if (src === "rawg") return "RAWG";
    if (src === "ranobedb") return "RanobeDB";
    return "AniList";
  };

  const updateSourceFooter = () => {
    const src = activeSourceCode();
    if (src === "rawg") {
      const link = el("button", "source-origin-link", "Dữ liệu từ RAWG");
      link.type = "button";
      link.addEventListener("click", () => void api.openExternalURL("https://rawg.io").catch(() => {}));
      sourceHint.replaceChildren(
        link,
        document.createTextNode(" · Ảnh tải về cục bộ để xem offline · Esc để đóng")
      );
    } else if (src === "ranobedb") {
      const link = el("button", "source-origin-link", "Dữ liệu từ RanobeDB");
      link.type = "button";
      link.addEventListener("click", () => void api.openExternalURL("https://ranobedb.org").catch(() => {}));
      sourceHint.replaceChildren(
        link,
        document.createTextNode(" (ODbL) · Có danh sách tập Vol · Esc để đóng")
      );
    } else {
      sourceHint.textContent = "Nguồn AniList · Tải ảnh bìa về máy để xem offline · Esc để đóng";
    }
  };

  const renderMissingRawgKey = () => {
    hasSearchResults = false;
    sourceError.hidden = true;
    const box = el("div", "source-state");
    box.append(
      el("p", "source-state-title", "Chưa nhập RAWG API key"),
      el(
        "p",
        "source-state-desc",
        "Cần RAWG API key miễn phí (lưu trong data/config.json) để tìm thông tin Game từ RAWG."
      )
    );
    const btnRow = el("div", "modal-footer-actions");
    const openCfgBtn = el("button", "btn btn-primary", "Mở Cài đặt nhập key");
    openCfgBtn.type = "button";
    openCfgBtn.addEventListener("click", () => {
      openSettingsModal({
        onSaved: (info) => {
          hasRawgKey = info.hasRawgKey;
          if (selectedCategory === "game") {
            applyCategoryUI("game");
            if (info.hasRawgKey && searchInput.value.trim()) {
              void runSearch();
            }
          }
        },
      });
    });
    const manualBtn = el("button", "btn btn-ghost", "Chuyển sang Nhập tay");
    manualBtn.type = "button";
    manualBtn.addEventListener("click", () => setMode("manual"));
    btnRow.append(openCfgBtn, manualBtn);
    box.append(btnRow);
    sourceResultsEl.replaceChildren(box);
  };

  const renderSourcePlaceholder = () => {
    hasSearchResults = false;
    sourceError.hidden = true;
    if (selectedCategory === "game" && hasRawgKey === false) {
      renderMissingRawgKey();
      return;
    }
    const box = el("div", "source-state");
    const srcName = activeSourceTitle();
    if (selectedCategory === "game") {
      box.append(
        el("p", "source-state-title", "Tìm Game từ RAWG"),
        el("p", "source-state-desc", "Gõ tên game rồi nhấn Enter để tìm.")
      );
    } else {
      box.append(
        el("p", "source-state-title", `Tìm từ ${srcName}`),
        el("p", "source-state-desc", "Nhập tên Romaji, tiếng Anh hoặc tiếng Nhật rồi nhấn Enter để tìm.")
      );
    }
    sourceResultsEl.replaceChildren(box);
  };

  const setAddingState = (isAdding: boolean) => {
    adding = isAdding;
    closeBtn.disabled = isAdding;
    sourceCloseBtn.disabled = isAdding;
    cancelBtn.disabled = isAdding;
    batchModeBtn.disabled = isAdding;
    manualModeBtn.disabled = isAdding;
    sourceModeBtn.disabled = isAdding;
    searchBtn.disabled = isAdding;
    searchBySelect.disabled = isAdding;
    novelSourceSelect.disabled = isAdding;
    for (const btn of catButtons.values()) {
      btn.disabled = isAdding;
    }
  };

  const renderSearchResults = (items: SearchSourceItem[], query: string) => {
    hasSearchResults = items.length > 0;
    const srcName = activeSourceTitle();
    if (items.length === 0) {
      const box = el("div", "source-state");
      box.append(
        el("p", "source-state-title", "Không tìm thấy kết quả"),
        el("p", "source-state-desc", `Không có tác phẩm nào khớp "${query}" trên ${srcName}.`)
      );
      const fallbackBtn = el("button", "btn btn-ghost", "Nhập tay tác phẩm này");
      fallbackBtn.type = "button";
      fallbackBtn.addEventListener("click", () => {
        titleInput.value = query;
        setMode("manual");
        titleInput.focus();
      });
      box.append(fallbackBtn);
      sourceResultsEl.replaceChildren(box);
      return;
    }

    let openPlatDrawer: HTMLElement | null = null;
    const frag = document.createDocumentFragment();

    for (const item of items) {
      const wrapper = el("div", "source-row-wrap");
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
        const nativeEl = el("div", "source-row-native", item.nativeTitle);
        nativeEl.lang = "ja";
        info.append(nativeEl);
      }

      const metaParts: string[] = [];
      if (item.year) metaParts.push(String(item.year));
      const totalTxt = formatTotalLabel(item.total, item.unit, item.sourceType);
      if (totalTxt) metaParts.push(totalTxt);
      if (item.format) metaParts.push(item.format);
      metaParts.push(`${sourceLabel(item.source)} #${item.sourceId}`);
      info.append(el("div", "source-row-meta", metaParts.join(" · ")));

      const right = el("div", "source-row-right");
      if (item.alreadyInDb) {
        right.append(el("span", "source-badge-exists", "Đã có"));
      } else {
        if (item.duplicateOf) {
          const isAniDup = item.duplicateSource === "anilist";
          const warn = el(
            "span",
            "source-badge-dup",
            isAniDup ? "Đã có (AniList)" : "Trùng tên"
          );
          warn.title = isAniDup
            ? `Đã có trong thư viện từ AniList: "${item.duplicateOf}" (khớp anilist_id — vẫn có thể thêm nếu muốn)`
            : `Trong thư viện đã có "${item.duplicateOf}" (vẫn có thể thêm)`;
          right.append(warn);
        }

        const doAdd = async (
          triggerBtn: HTMLButtonElement,
          playedPlatforms: string[],
          isDrawerConfirm: boolean
        ) => {
          if (adding || closed) return;
          setAddingState(true);
          sourceError.hidden = true;
          triggerBtn.disabled = true;
          triggerBtn.textContent = "Đang tải...";
          try {
            const created = await api.addWorkFromSource({
              category: selectedCategory,
              status: sourceStatusSelect.value as WorkStatus,
              source: item.source,
              sourceId: item.sourceId,
              playedPlatforms,
            });
            setAddingState(false);
            if (closed) return;
            cleanup();
            opts.onCreated(created);
          } catch (err) {
            setAddingState(false);
            if (closed) return;
            sourceError.textContent =
              err instanceof Error ? err.message : "Không thể thêm tác phẩm từ nguồn.";
            sourceError.hidden = false;
            triggerBtn.disabled = false;
            if (isDrawerConfirm) {
              triggerBtn.textContent = "Xác nhận thêm";
            } else {
              triggerBtn.replaceChildren(createIcon("plus", 13), el("span", undefined, "Thêm"));
            }
          }
        };

        const addBtn = el("button", "btn btn-primary btn-sm");
        addBtn.type = "button";
        addBtn.append(createIcon("plus", 13), el("span", undefined, "Thêm"));

        if (selectedCategory === "game" && item.platforms && item.platforms.length > 0) {
          // Với Game từ RAWG: bấm "+ Thêm" mở khung nhỏ tick hệ máy đã chơi (có thể bỏ qua và bấm Xác nhận).
          const drawer = el("div", "game-plat-drawer");
          drawer.hidden = true;
          drawer.append(el("div", "game-plat-drawer-title", "Hệ máy đã chơi (có thể bỏ qua):"));
          const checks = el("div", "platform-checks");
          const cbs: HTMLInputElement[] = [];
          for (const pName of item.platforms) {
            const lbl = el("label", "checkbox-chip");
            const cb = el("input");
            cb.type = "checkbox";
            cb.value = pName;
            cbs.push(cb);
            lbl.append(cb, el("span", undefined, pName));
            checks.append(lbl);
          }
          const drawerBtns = el("div", "game-plat-drawer-actions");
          const cancelDrawerBtn = el("button", "btn btn-ghost btn-sm", "Hủy");
          cancelDrawerBtn.type = "button";
          const confirmAddBtn = el("button", "btn btn-primary btn-sm", "Xác nhận thêm");
          confirmAddBtn.type = "button";
          drawerBtns.append(cancelDrawerBtn, confirmAddBtn);
          drawer.append(checks, drawerBtns);

          addBtn.addEventListener("click", () => {
            if (adding) return;
            if (openPlatDrawer && openPlatDrawer !== drawer) {
              openPlatDrawer.hidden = true;
            }
            drawer.hidden = !drawer.hidden;
            openPlatDrawer = drawer.hidden ? null : drawer;
            if (!drawer.hidden) confirmAddBtn.focus();
          });
          cancelDrawerBtn.addEventListener("click", () => {
            if (adding) return;
            drawer.hidden = true;
            if (openPlatDrawer === drawer) openPlatDrawer = null;
          });
          confirmAddBtn.addEventListener("click", () => {
            const played = cbs.filter((c) => c.checked).map((c) => c.value);
            void doAdd(confirmAddBtn, played, true);
          });

          wrapper.append(row, drawer);
        } else {
          addBtn.addEventListener("click", () => {
            void doAdd(addBtn, [], false);
          });
          wrapper.append(row);
        }
        right.append(addBtn);
      }

      row.append(info, right);
      if (!wrapper.contains(row)) wrapper.append(row);
      frag.append(wrapper);
    }

    sourceResultsEl.replaceChildren(frag);
  };

  const runSearch = async () => {
    if (adding || closed) return;
    sourceError.hidden = true;
    const mySeq = ++searchSeq;
    if (selectedCategory === "game") {
      if (hasRawgKey === null) {
        const cfg = await api.getSettings().catch(() => null);
        hasRawgKey = cfg ? cfg.hasRawgKey : false;
        if (closed || adding || mySeq !== searchSeq || selectedCategory !== "game") return;
      }
      if (!hasRawgKey) {
        renderMissingRawgKey();
        return;
      }
    }

    const q = searchInput.value.trim();
    if (!q) {
      renderSourcePlaceholder();
      return;
    }

    const srcCode = activeSourceCode();
    const srcName = activeSourceTitle();
    searchBtn.disabled = true;
    searchBtn.textContent = "Đang tìm...";
    sourceResultsEl.replaceChildren(el("div", "source-state", `Đang tìm kiếm trên ${srcName}...`));

    try {
      const items =
        searchBySelect.value === "creator"
          ? await api.searchSourceByCreator(selectedCategory, q, srcCode)
          : await api.searchSource(selectedCategory, q, srcCode);
      if (closed || mySeq !== searchSeq) return;
      renderSearchResults(items, q);
    } catch (err) {
      if (closed || mySeq !== searchSeq) return;
      const msg = err instanceof Error ? err.message : "Tìm kiếm thất bại.";
      if (selectedCategory === "game" && msg.toLowerCase().includes("chưa có rawg api key")) {
        hasRawgKey = false;
        renderMissingRawgKey();
      } else {
        sourceError.textContent = msg;
        sourceError.hidden = false;
        sourceResultsEl.replaceChildren();
      }
    } finally {
      if (!closed && mySeq === searchSeq) {
        searchBtn.disabled = adding;
        searchBtn.textContent = "Tìm";
      }
    }
  };

  searchBarForm.addEventListener("submit", (e) => {
    e.preventDefault();
    if (adding) return;
    void runSearch();
  });

  searchBySelect.addEventListener("change", () => {
    if (adding) return;
    applyCategoryUI(selectedCategory);
    if (searchInput.value.trim()) {
      void runSearch();
    } else {
      searchInput.focus();
    }
  });

  novelSourceSelect.addEventListener("change", () => {
    if (adding) {
      novelSourceSelect.value = novelSource;
      return;
    }
    novelSource = novelSourceSelect.value === "ranobedb" ? "ranobedb" : "anilist";
    applyCategoryUI(selectedCategory);
    if (searchInput.value.trim()) {
      void runSearch();
    } else {
      searchInput.focus();
    }
  });

  const setMode = (mode: AddMode) => {
    if (adding) return;
    activeMode = mode;
    modal.classList.toggle("mode-source", mode === "source");
    sourceModeBtn.classList.toggle("active", mode === "source");
    manualModeBtn.classList.toggle("active", mode === "manual");
    sourcePanel.hidden = mode !== "source";
    manualForm.hidden = mode !== "manual";
    if (mode === "source") {
      searchInput.focus();
    } else {
      titleInput.focus();
    }
  };

  const applyCategoryUI = (cat: Category) => {
    selectedCategory = cat;
    const cfg = CATEGORY_CONFIG[cat];

    for (const [id, btn] of catButtons.entries()) {
      btn.classList.toggle("active", id === cat);
    }

    titleLabel.textContent = cfg.titleLabel;
    for (const st of STATUS_IDS) {
      const mOpt = manualStatusOpts.get(st);
      if (mOpt) mOpt.textContent = statusLabel(st, cat);
      const sOpt = sourceStatusOpts.get(st);
      if (sOpt) sOpt.textContent = statusLabel(st, cat);
    }

    const showChap = cat === "manga" || cat === "novel";
    totalGroup.hidden = !cfg.showTotal;
    chapGroup.hidden = !showChap;
    relStatusGroup.hidden = cat === "game";
    rowMeta.classList.toggle("has-total", cfg.showTotal && !showChap);
    rowMeta.classList.toggle("has-vol-chap", showChap);
    if (cfg.showTotal) totalLabelEl.textContent = cfg.totalLabel;

    creatorLabelEl.textContent = creatorLabel(cat);
    byCreatorOpt.textContent = `Theo ${creatorLabel(cat)}`;
    novelSourceSelect.hidden = cat !== "novel";
    novelSourceSelect.value = novelSource;
    searchBarForm.classList.toggle("has-provider", cat === "novel");
    platGroup.hidden = cat !== "game";
    descLabelEl.textContent = cfg.descLabel;

    const srcName = activeSourceTitle();
    const updateSearchPlaceholder = () => {
      if (searchBySelect.value === "creator") {
        if (cat === "game") {
          searchInput.placeholder = "Nhập tên Studio / hãng game (vd: Atlus, Nintendo, FromSoftware)...";
        } else if (cat === "anime") {
          searchInput.placeholder = "Nhập tên Studio anime (vd: MAPPA, Madhouse, ufotable)...";
        } else {
          searchInput.placeholder = `Nhập tên tác giả trên ${srcName}...`;
        }
      } else {
        searchInput.placeholder =
          cat === "game"
            ? "Tìm game trên RAWG..."
            : `Tìm trên ${srcName} (Romaji, tiếng Anh hoặc tiếng Nhật)...`;
      }
    };
    updateSearchPlaceholder();
    updateSourceFooter();
    renderSourcePlaceholder();

    if (cat === "game" && hasRawgKey === null) {
      void api
        .getSettings()
        .then((info) => {
          hasRawgKey = info.hasRawgKey;
          if (selectedCategory === "game" && activeMode === "source" && !searchInput.value.trim()) {
            renderSourcePlaceholder();
          }
        })
        .catch(() => {});
    }
  };

  sourceModeBtn.addEventListener("click", () => {
    if (adding) return;
    setMode("source");
  });
  manualModeBtn.addEventListener("click", () => {
    if (adding) return;
    setMode("manual");
  });
  const isDirty = (): boolean => {
    if (searchInput.value.trim() !== "" || hasSearchResults) return true;
    if (
      titleInput.value.trim() !== "" ||
      yearInput.value.trim() !== "" ||
      totalInput.value.trim() !== "" ||
      chapInput.value.trim() !== "" ||
      (selectedCategory !== "game" && relStatusSelect.value !== "") ||
      creatorInput.value.trim() !== "" ||
      aliasInput.value.trim() !== "" ||
      descInput.value.trim() !== "" ||
      extraPlatInput.value.trim() !== "" ||
      coverDataUrl !== ""
    ) {
      return true;
    }
    if (platformCheckboxes.some((cb) => cb.checked)) return true;
    if (userTagPicker.getTags().length > 0) return true;
    return false;
  };

  const guardClose = createCloseGuard(isDirty, {
    title: "Đóng hộp thoại Thêm?",
    message: "Bạn đang có nội dung đã nhập hoặc kết quả tìm kiếm chưa thêm.",
    subtext: "Nếu đóng ngay, thông tin vừa nhập và danh sách kết quả hiện tại sẽ bị bỏ.",
    confirmLabel: "Đóng",
    cancelLabel: "Ở lại",
  });

  batchModeBtn.addEventListener("click", () => {
    if (adding) return;
    const curStatus = (
      activeMode === "source" ? sourceStatusSelect.value : statusSelect.value
    ) as WorkStatus;
    void guardClose(() => {
      cleanup();
      openBatchAddModal({
        defaultCategory: selectedCategory,
        defaultStatus: curStatus,
        onFinished: (addedCount) => {
          opts.onBatchFinished?.(addedCount);
        },
        onSwitchMode: (mode, cat, st) => {
          openAddWorkModal({
            ...opts,
            defaultCategory: cat,
            defaultStatus: st,
            initialMode: mode,
          });
        },
      });
    });
  });

  let dupTimer: number | undefined;
  const checkDup = () => {
    window.clearTimeout(dupTimer);
    const title = titleInput.value.trim();
    if (!title) {
      dupWarn.hidden = true;
      return;
    }
    const targetCat = selectedCategory;
    dupTimer = window.setTimeout(async () => {
      try {
        const matches = await api.checkDuplicateTitle(targetCat, title);
        if (matches.length > 0 && titleInput.value.trim() === title && selectedCategory === targetCat) {
          dupWarn.replaceChildren(
            createIcon("alert", 13),
            el(
              "span",
              undefined,
              `Đã có tác phẩm trùng tên trong mục này: "${matches[0].title}" (vẫn có thể thêm).`
            )
          );
          dupWarn.hidden = false;
        } else {
          dupWarn.hidden = true;
        }
      } catch {
        dupWarn.hidden = true;
      }
    }, 250);
  };

  for (const [id, btn] of catButtons.entries()) {
    btn.addEventListener("click", () => {
      if (adding || selectedCategory === id) return;
      applyCategoryUI(id);
      checkDup();
      if (activeMode === "source" && searchInput.value.trim()) {
        void runSearch();
      }
    });
  }

  titleInput.addEventListener("input", checkDup);

  pickBtn.addEventListener("click", () => fileInput.click());
  fileInput.addEventListener("change", async () => {
    const file = fileInput.files?.[0];
    if (!file) return;
    try {
      manualError.hidden = true;
      const dataUrl = await readImageAsDataURL(file);
      setCover(dataUrl);
    } catch (err) {
      manualError.textContent = err instanceof Error ? err.message : "Không đọc được ảnh.";
      manualError.hidden = false;
    } finally {
      fileInput.value = "";
    }
  });
  clearCoverBtn.addEventListener("click", () => setCover(""));

  const onPaste = async (e: ClipboardEvent) => {
    if (!isTopmostModal(backdrop) || activeMode !== "manual") return;
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of Array.from(items)) {
      if (item.type.startsWith("image/")) {
        const blob = item.getAsFile();
        if (!blob) continue;
        e.preventDefault();
        try {
          manualError.hidden = true;
          const dataUrl = await readImageAsDataURL(blob);
          setCover(dataUrl);
        } catch (err) {
          manualError.textContent = err instanceof Error ? err.message : "Không dán được ảnh bìa.";
          manualError.hidden = false;
        }
        return;
      }
    }
  };

  const requestClose = () => {
    if (adding) return;
    void guardClose(cleanup);
  };

  const unbindBackdrop = bindBackdropOutsideClose(backdrop, requestClose);

  const cleanup = () => {
    closed = true;
    searchSeq++;
    window.clearTimeout(dupTimer);
    unbindBackdrop();
    window.removeEventListener("paste", onPaste);
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop)) {
      e.preventDefault();
      requestClose();
    }
  };

  window.addEventListener("paste", onPaste);
  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", requestClose);
  sourceCloseBtn.addEventListener("click", requestClose);
  cancelBtn.addEventListener("click", requestClose);

  manualForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (adding || closed) return;
    manualError.hidden = true;

    const title = titleInput.value.trim();
    if (!title) {
      manualError.textContent = "Vui lòng nhập tên tác phẩm.";
      manualError.hidden = false;
      titleInput.focus();
      return;
    }

    let year: number | null = null;
    const rawYear = yearInput.value.trim();
    if (rawYear !== "") {
      const parsed = Number.parseInt(rawYear, 10);
      if (Number.isNaN(parsed) || parsed < 1900 || parsed > 2100) {
        manualError.textContent = "Năm phải nằm trong khoảng 1900–2100.";
        manualError.hidden = false;
        yearInput.focus();
        return;
      }
      year = parsed;
    }

    let total: number | null = null;
    if (CATEGORY_CONFIG[selectedCategory].showTotal) {
      const rawTotal = totalInput.value.trim();
      if (rawTotal !== "") {
        const parsed = Number.parseInt(rawTotal, 10);
        if (Number.isNaN(parsed) || parsed <= 0) {
          manualError.textContent = "Số tập/vol phải lớn hơn 0.";
          manualError.hidden = false;
          totalInput.focus();
          return;
        }
        total = parsed;
      }
    }

    let chapters: number | null = null;
    if (selectedCategory === "manga" || selectedCategory === "novel") {
      const rawChap = chapInput.value.trim();
      if (rawChap !== "") {
        const parsed = Number.parseInt(rawChap, 10);
        if (Number.isNaN(parsed) || parsed <= 0) {
          manualError.textContent = "Số chap phải lớn hơn 0.";
          manualError.hidden = false;
          chapInput.focus();
          return;
        }
        chapters = parsed;
      }
    }

    const aliases = aliasInput.value
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.length > 0);

    const userTags = userTagPicker.getTags();

    const creators = creatorInput.value
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.length > 0);

    const platforms: string[] = [];
    if (selectedCategory === "game") {
      for (const cb of platformCheckboxes) {
        if (cb.checked) platforms.push(cb.value);
      }
      for (const extra of extraPlatInput.value.split(",")) {
        const trimmed = extra.trim();
        if (trimmed) platforms.push(trimmed);
      }
    }

    setAddingState(true);
    submitBtn.disabled = true;
    submitBtn.textContent = "Đang lưu...";
    try {
      const created = await api.createManualWork({
        category: selectedCategory,
        status: statusSelect.value as WorkStatus,
        title,
        year,
        total,
        chapters,
        releaseStatus: selectedCategory === "game" ? "" : (relStatusSelect.value as ReleaseStatus | ""),
        description: descInput.value.trim(),
        coverDataUrl,
        aliases,
        userTags,
        creators,
        platforms,
      });
      setAddingState(false);
      if (closed) return;
      cleanup();
      opts.onCreated(created);
    } catch (err) {
      setAddingState(false);
      if (closed) return;
      manualError.textContent =
        err instanceof Error ? err.message : "Không thể lưu tác phẩm. Vui lòng thử lại.";
      manualError.hidden = false;
      submitBtn.disabled = false;
      submitBtn.textContent = "Thêm";
    }
  });

  applyCategoryUI(selectedCategory);
  document.body.append(backdrop);
  setMode(activeMode);
}
