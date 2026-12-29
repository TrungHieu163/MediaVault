import "./styles/fonts.css";
import "./styles/tokens.css";
import "./styles/layout.css";
import "./styles/components.css";

import {
  AccentColor,
  api,
  CATEGORIES,
  Category,
  CategoryFilter,
  categoryLabel,
  CountsSummary,
  coverUrl,
  creatorLabel,
  displayLinkLabel,
  FilterOptions,
  formatLocalDate,
  formatProgressSummary,
  getIncrementAction,
  hasIncompleteTrackableProgress,
  isMainVolumePart,
  lockedFieldLabel,
  MANUAL_GAME_PLATFORMS,
  releaseStatusLabel,
  sameCreatorHeading,
  SortBy,
  sourceLabel,
  STATUS_IDS,
  StatusFilter,
  statusLabel,
  ThemeMode,
  UpdateCheckResult,
  ViewMode,
  WorkDetail,
  WorkStatus,
  WorkSummary,
  yearLabel,
} from "./api/client";
import { openAddWorkModal } from "./ui/addModal";
import { applyAccentTokens, DEFAULT_ACCENT_HEX, normalizeAccentHex } from "./ui/accent";
import { openAttachSourceModal } from "./ui/attachSourceModal";
import { openBackupModal } from "./ui/backupModal";
import { openBatchDeleteModal } from "./ui/batchDeleteModal";
import {
  askYesNoChoice,
  openConfirmActionModal,
  openConfirmDeleteModal,
} from "./ui/confirmModal";
import {
  closeContextMenu,
  isContextMenuOpen,
  openVolPartContextMenu,
  openWorkContextMenu,
} from "./ui/contextMenu";
import { createIcon, el, IconName } from "./ui/dom";
import { openEditModal } from "./ui/editModal";
import { applyUIFont, DEFAULT_UI_FONT } from "./ui/font";
import {
  countActiveFilters,
  createEmptyFilterState,
  FilterState,
  renderFilterPanel,
} from "./ui/filterPanel";
import { renderGridView } from "./ui/gridView";
import {
  ListSortColumn,
  ListSortState,
  renderListView,
  sortWorksForListView,
} from "./ui/listView";
import { openRefreshGroupModal } from "./ui/refreshModal";
import { buildRecommendationsSection } from "./ui/recommendationsSection";
import { openSeriesModal } from "./ui/seriesModal";
import { openSettingsModal } from "./ui/settingsModal";

interface AppState {
  version: string;
  viewMode: ViewMode;
  activeCategory: CategoryFilter;
  activeStatus: StatusFilter;
  searchQuery: string;
  sortBy: SortBy;
  listSort: ListSortState | null;
  filters: FilterState;
  filterOptions: FilterOptions;
  filterPanelOpen: boolean;
  tagSearch: string;
  works: WorkSummary[];
  selectedUUID: string | null;
  selectedDetail: WorkDetail | null;
  suggestCompleteUUID: string | null;
  refreshSuccessUUID: string | null;
  counts: CountsSummary;
  errorMessage: string;
}

const state: AppState = {
  version: "1.2.0",
  viewMode: "details",
  activeCategory: "all",
  activeStatus: "all",
  searchQuery: "",
  sortBy: "updated_desc",
  listSort: null,
  filters: createEmptyFilterState(),
  filterOptions: {
    years: [],
    platforms: [],
    series: [],
    creators: [],
    tags: [],
  },
  filterPanelOpen: false,
  tagSearch: "",
  works: [],
  selectedUUID: null,
  selectedDetail: null,
  suggestCompleteUUID: null,
  refreshSuccessUUID: null,
  counts: {
    total: 0,
    byCategory: { game: 0, anime: 0, manga: 0, novel: 0 },
    byStatus: { active: 0, completed: 0, planned: 0, dropped: 0 },
    statusAll: 0,
  },
  errorMessage: "",
};

let versionBadgeEl: HTMLElement;
let updateNoticeBtnEl: HTMLButtonElement;
let searchInputEl: HTMLInputElement;
let searchClearBtnEl: HTMLButtonElement;
let searchKbdEl: HTMLElement;
let viewSwitchBtns: Record<ViewMode, HTMLButtonElement>;
let filterToggleBtnEl: HTMLButtonElement;
let workspaceEl: HTMLElement;
let autoBackupBannerEl: HTMLElement;
let sidebarNavEl: HTMLElement;
let statusTabsEl: HTMLElement;
let detailsLayoutEl: HTMLElement;
let masterListEl: HTMLElement;
let detailPaneEl: HTMLElement;
let listViewEl: HTMLElement;
let gridViewEl: HTMLElement;
let filterPanelEl: HTMLElement;
let settingsDotEl: HTMLElement;
let themeToggleBtnEl: HTMLButtonElement;

let currentTheme: ThemeMode = "dark";
let currentAccent: AccentColor = DEFAULT_ACCENT_HEX;
let availableUpdate: UpdateCheckResult | null = null;

function renderAutoBackupAlert(errorMsg: string, errorAt: string): void {
  if (!autoBackupBannerEl) return;
  const trimmed = errorMsg.trim();
  if (!trimmed) {
    autoBackupBannerEl.hidden = true;
    autoBackupBannerEl.replaceChildren();
    return;
  }

  const main = el("div", "autobackup-alert-main");
  const iconWrap = el("span", "autobackup-alert-icon");
  iconWrap.append(createIcon("alert", 15));

  const textWrap = el("div", "autobackup-alert-text");
  const timeSuffix = errorAt ? ` (${formatLocalDate(errorAt)})` : "";
  textWrap.append(
    el("div", "autobackup-alert-title", `Tự sao lưu lần đóng app trước bị lỗi${timeSuffix}`),
    el("div", "autobackup-alert-detail", trimmed)
  );
  main.append(iconWrap, textWrap);

  const actions = el("div", "autobackup-alert-actions");
  const openSettingsBtn = el("button", "btn btn-ghost btn-sm", "Mở Cài đặt");
  openSettingsBtn.type = "button";
  openSettingsBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openSettingsModal({
      initialTab: "backup",
      initialUpdate: availableUpdate,
      onSaved: (saved) => {
        renderAutoBackupAlert(saved.lastAutoBackupError, saved.lastAutoBackupErrorAt);
      },
      onAppearanceChange: (theme, accent) => {
        applyAppearance(theme, accent);
      },
      onFontChange: (uiFont) => {
        applyUIFont(uiFont);
      },
      onUpdateChecked: (res) => {
        availableUpdate = res.updateAvailable ? res : null;
        syncUpdateNoticeUI();
      },
    });
  });

  const dismissBtn = el("button", "btn btn-ghost btn-sm", "Đã hiểu");
  dismissBtn.type = "button";
  dismissBtn.addEventListener("click", async () => {
    renderAutoBackupAlert("", "");
    try {
      await api.dismissAutoBackupError();
    } catch {
      // Bỏ qua lỗi ghi tạm; lần tự sao lưu thành công kế tiếp cũng sẽ tự xóa.
    }
  });

  actions.append(openSettingsBtn, dismissBtn);
  autoBackupBannerEl.replaceChildren(main, actions);
  autoBackupBannerEl.hidden = false;
}

function syncUpdateNoticeUI(): void {
  const hasUpdate = Boolean(availableUpdate?.updateAvailable);
  if (updateNoticeBtnEl) {
    updateNoticeBtnEl.hidden = !hasUpdate;
    if (hasUpdate && availableUpdate) {
      updateNoticeBtnEl.replaceChildren(
        createIcon("download", 11),
        el("span", undefined, `Có v${availableUpdate.latestVersion}`)
      );
      updateNoticeBtnEl.title = `Có phiên bản mới v${availableUpdate.latestVersion} — bấm để xem chi tiết (không tự cài)`;
    }
  }
  if (settingsDotEl) {
    settingsDotEl.hidden = !hasUpdate;
  }
}

async function checkForUpdateSilently(): Promise<void> {
  try {
    const res = await api.checkForUpdate();
    if (res.updateAvailable) {
      availableUpdate = res;
      syncUpdateNoticeUI();
    }
  } catch {
    // Tắt mạng hoặc GitHub lỗi -> bỏ qua im lặng, không hiện thông báo làm phiền người dùng.
  }
}

function syncThemeToggleButton(): void {
  if (!themeToggleBtnEl) return;
  const isGrad = currentTheme === "light";
  themeToggleBtnEl.replaceChildren(
    createIcon(isGrad ? "moon" : "sun", 14),
    el("span", undefined, isGrad ? "Chế độ tối" : "Chế độ Gradient")
  );
  themeToggleBtnEl.title = isGrad
    ? "Chuyển sang nền tối phẳng"
    : "Chuyển sang nền Gradient theo màu nhấn";
}

function applyAppearance(theme: ThemeMode, accent: AccentColor): void {
  currentTheme = theme === "light" ? "light" : "dark";
  currentAccent = applyAccentTokens(currentTheme, accent);
  document.documentElement.dataset.theme = currentTheme;
  try {
    window.localStorage.setItem("mv_theme", currentTheme);
    window.localStorage.setItem("mv_accent", currentAccent);
  } catch {
    // Bỏ qua nếu localStorage bị hạn chế.
  }
  syncThemeToggleButton();
}

let searchDebounceTimer: number | undefined;
let keyNavSelectTimer: number | undefined;
let refreshSeq = 0;
let restoreSeq = 0;

function openExternalSafe(url: string): void {
  void api.openExternalURL(url).catch((err) => {
    alert(err instanceof Error ? err.message : "Không thể mở liên kết.");
  });
}

interface NavSnapshot {
  viewMode: ViewMode;
  activeCategory: CategoryFilter;
  activeStatus: StatusFilter;
  selectedUUID: string | null;
  searchQuery: string;
  filters: FilterState;
}

const navSnapshots = new Map<number, NavSnapshot>();
let nextNavId = 1;
let currentNavId = 0;
let isRestoringNav = false;
let popstateSeq = 0;

function captureNavSnapshot(): NavSnapshot {
  return {
    viewMode: state.viewMode,
    activeCategory: state.activeCategory,
    activeStatus: state.activeStatus,
    selectedUUID: state.selectedUUID,
    searchQuery: state.searchQuery,
    filters: {
      ...state.filters,
      tags: [...state.filters.tags],
    },
  };
}

function navSnapshotKey(s: NavSnapshot): string {
  return JSON.stringify({
    v: s.viewMode,
    c: s.activeCategory,
    st: s.activeStatus,
    u: s.viewMode === "details" ? s.selectedUUID : null,
    q: s.searchQuery,
    f: s.filters,
  });
}

function trimNavHistory(): void {
  if (navSnapshots.size <= 80) return;
  const oldestKey = navSnapshots.keys().next().value;
  if (oldestKey !== undefined) navSnapshots.delete(oldestKey);
}

function initNavHistory(): void {
  const snap = captureNavSnapshot();
  currentNavId = nextNavId++;
  navSnapshots.set(currentNavId, snap);
  try {
    window.history.replaceState({ mvNavId: currentNavId }, "");
  } catch {
    // Bỏ qua nếu môi trường không hỗ trợ replaceState.
  }
}

function updateCurrentNavSelection(): void {
  const cur = navSnapshots.get(currentNavId);
  if (cur) {
    cur.selectedUUID = state.selectedUUID;
  }
}

function pushNavSnapshot(): void {
  if (isRestoringNav) return;
  const snap = captureNavSnapshot();
  const prev = navSnapshots.get(currentNavId);
  if (prev && navSnapshotKey(prev) === navSnapshotKey(snap)) {
    prev.selectedUUID = snap.selectedUUID;
    return;
  }
  currentNavId = nextNavId++;
  navSnapshots.set(currentNavId, snap);
  trimNavHistory();
  try {
    window.history.pushState({ mvNavId: currentNavId }, "");
  } catch {
    // Bỏ qua nếu môi trường không hỗ trợ pushState.
  }
}

async function restoreNavSnapshot(navId: number): Promise<void> {
  const snap = navSnapshots.get(navId);
  if (!snap) return;
  const myRestoreSeq = ++restoreSeq;
  closeContextMenu();
  window.clearTimeout(keyNavSelectTimer);
  await flushPendingNotes();
  if (myRestoreSeq !== restoreSeq) return;

  isRestoringNav = true;
  currentNavId = navId;
  try {
    const needReload =
      state.activeCategory !== snap.activeCategory ||
      state.activeStatus !== snap.activeStatus ||
      state.searchQuery !== snap.searchQuery ||
      JSON.stringify(state.filters) !== JSON.stringify(snap.filters);

    state.viewMode = snap.viewMode;
    state.activeCategory = snap.activeCategory;
    state.activeStatus = snap.activeStatus;
    state.searchQuery = snap.searchQuery;
    state.filters = {
      ...snap.filters,
      tags: [...snap.filters.tags],
    };
    state.selectedUUID = snap.selectedUUID;

    searchInputEl.value = snap.searchQuery;
    const hasText = snap.searchQuery.length > 0;
    searchClearBtnEl.hidden = !hasText;
    searchKbdEl.hidden = hasText;

    syncViewVisibility();
    syncFilterPanelUI();

    if (needReload) {
      await refreshLibrary(snap.selectedUUID ?? undefined);
    } else if (state.viewMode === "details") {
      renderMasterList();
      if (state.selectedUUID) {
        await selectWork(state.selectedUUID, true);
      } else {
        state.selectedDetail = null;
        renderDetailPane();
      }
    } else {
      renderActiveView();
    }
    if (myRestoreSeq === restoreSeq) {
      scrollSelectedIntoView();
    }
  } finally {
    if (myRestoreSeq === restoreSeq) {
      isRestoringNav = false;
    }
  }
}

function blurActiveButton(): void {
  const active = document.activeElement as HTMLElement | null;
  if (active && active.tagName === "BUTTON") {
    active.blur();
  }
}

// Trạng thái tự lưu ghi chú để đảm bảo lưu trước khi chuyển tác phẩm khác và hủy timer tránh rò rỉ.
let pendingNotesFlush: (() => Promise<void>) | null = null;
let cancelPendingNotesTimer: (() => void) | null = null;

function clearPendingNotesState(): void {
  cancelPendingNotesTimer?.();
  cancelPendingNotesTimer = null;
  pendingNotesFlush = null;
}

async function flushPendingNotes(): Promise<void> {
  if (pendingNotesFlush) {
    await pendingNotesFlush();
  }
}

function buildShell(root: HTMLElement): void {
  const shell = el("div", "shell");

  // 1. Toolbar trên cùng (42px): Trái Logo · Giữa Ô tìm kiếm · Phải Sắp xếp, Bộ lọc, + Thêm
  const toolbar = el("header", "toolbar");
  const brand = el("div", "brand");
  versionBadgeEl = el("span", "brand-version", `v${state.version}`);
  updateNoticeBtnEl = el("button", "brand-update-badge");
  updateNoticeBtnEl.type = "button";
  updateNoticeBtnEl.hidden = true;
  updateNoticeBtnEl.addEventListener("click", () => {
    updateNoticeBtnEl.blur();
    openSettingsModal({
      initialTab: "about",
      initialUpdate: availableUpdate,
      onAppearanceChange: (theme, accent) => {
        applyAppearance(theme, accent);
      },
      onFontChange: (uiFont) => {
        applyUIFont(uiFont);
      },
      onUpdateChecked: (res) => {
        availableUpdate = res.updateAvailable ? res : null;
        syncUpdateNoticeUI();
      },
    });
  });
  brand.append(
    el("span", "brand-name", "MediaVault"),
    versionBadgeEl,
    updateNoticeBtnEl
  );

  const searchWrap = el("div", "toolbar-search");
  searchWrap.append(createIcon("search", 13));
  searchInputEl = el("input", "toolbar-search-input");
  searchInputEl.type = "text";
  searchInputEl.placeholder = "Tìm tên, tên phụ, Studio / tác giả (gõ không dấu)...";
  searchKbdEl = el("span", "toolbar-search-kbd", "Ctrl+K");
  searchClearBtnEl = el("button", "toolbar-search-clear");
  searchClearBtnEl.type = "button";
  searchClearBtnEl.title = "Xóa tìm kiếm";
  searchClearBtnEl.hidden = true;
  searchClearBtnEl.append(createIcon("close", 12));
  searchWrap.append(searchInputEl, searchClearBtnEl, searchKbdEl);

  const syncSearchUI = () => {
    const hasText = searchInputEl.value.length > 0;
    searchClearBtnEl.hidden = !hasText;
    searchKbdEl.hidden = hasText;
  };
  searchInputEl.addEventListener("input", () => {
    syncSearchUI();
    window.clearTimeout(searchDebounceTimer);
    searchDebounceTimer = window.setTimeout(() => {
      void (async () => {
        await flushPendingNotes();
        state.searchQuery = searchInputEl.value;
        await refreshLibrary();
      })();
    }, 180);
  });
  searchClearBtnEl.addEventListener("click", () => {
    window.clearTimeout(searchDebounceTimer);
    searchInputEl.value = "";
    state.searchQuery = "";
    syncSearchUI();
    void (async () => {
      await flushPendingNotes();
      await refreshLibrary();
    })();
    searchInputEl.focus();
  });

  const actions = el("div", "toolbar-actions");

  // Cụm 3 nút chuyển chế độ xem: Chi tiết · Danh sách · Lưới
  const viewSwitch = el("div", "view-switcher");
  viewSwitch.setAttribute("role", "group");
  viewSwitch.setAttribute("aria-label", "Chế độ xem");

  const viewDefs: { id: ViewMode; label: string; icon: IconName }[] = [
    { id: "details", label: "Chi tiết", icon: "viewDetails" },
    { id: "list", label: "Danh sách", icon: "viewList" },
    { id: "grid", label: "Lưới", icon: "viewGrid" },
  ];
  viewSwitchBtns = {} as Record<ViewMode, HTMLButtonElement>;
  for (const v of viewDefs) {
    const btn = el("button", state.viewMode === v.id ? "view-switch-btn active" : "view-switch-btn");
    btn.type = "button";
    btn.title = `Chế độ ${v.label}`;
    btn.append(createIcon(v.icon, 13), el("span", undefined, v.label));
    btn.addEventListener("click", () => {
      btn.blur();
      void setViewMode(v.id);
    });
    viewSwitchBtns[v.id] = btn;
    viewSwitch.append(btn);
  }

  const sortSelect = el("select", "select toolbar-sort");
  sortSelect.title = "Sắp xếp danh sách";
  const sortOptions: [SortBy, string][] = [
    ["updated_desc", "Cập nhật gần nhất"],
    ["created_desc", "Ngày thêm"],
    ["title_asc", "Tên A–Z"],
    ["category_asc", "Theo mục"],
    ["year_desc", "Năm phát hành (mới nhất)"],
    ["year_asc", "Năm phát hành (cũ nhất)"],
  ];
  for (const [val, label] of sortOptions) {
    const opt = el("option", undefined, label);
    opt.value = val;
    if (val === state.sortBy) opt.selected = true;
    sortSelect.append(opt);
  }
  sortSelect.addEventListener("change", () => {
    state.sortBy = sortSelect.value as SortBy;
    state.listSort = null;
    void (async () => {
      await flushPendingNotes();
      await refreshLibrary();
    })();
  });

  filterToggleBtnEl = el("button", "btn btn-ghost");
  filterToggleBtnEl.type = "button";
  filterToggleBtnEl.addEventListener("click", () => {
    state.filterPanelOpen = !state.filterPanelOpen;
    syncFilterPanelUI();
  });

  const addBtn = el("button", "btn btn-primary");
  addBtn.type = "button";
  addBtn.append(createIcon("plus", 14), el("span", undefined, "Thêm"));
  addBtn.addEventListener("click", openAddDialog);

  actions.append(viewSwitch, sortSelect, filterToggleBtnEl, addBtn);
  toolbar.append(brand, searchWrap, actions);

  // 2. Thân ứng dụng: Sidebar trái (168px) + Vùng giữa + Bảng Bộ lọc bên phải (236px, mặc định ĐÓNG)
  workspaceEl = el("div", "workspace");

  const sidebar = el("aside", "sidebar");
  sidebarNavEl = el("nav");

  const sidebarFooter = el("div", "sidebar-footer");

  const refreshGroupBtn = el("button", "sidebar-action");
  refreshGroupBtn.type = "button";
  refreshGroupBtn.append(createIcon("refresh", 14), el("span", undefined, "Làm mới nhóm"));
  refreshGroupBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openRefreshGroupModal({
      activeCategory: state.activeCategory,
      onFinished: async () => {
        await refreshLibrary(state.selectedUUID ?? undefined);
      },
    });
  });

  const backupBtn = el("button", "sidebar-action");
  backupBtn.type = "button";
  backupBtn.append(createIcon("archive", 14), el("span", undefined, "Sao lưu & Khôi phục"));
  backupBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openBackupModal({
      onRestored: async () => {
        state.activeCategory = "all";
        state.activeStatus = "all";
        state.searchQuery = "";
        searchInputEl.value = "";
        syncSearchUI();
        state.filters = createEmptyFilterState();
        state.selectedUUID = null;
        state.selectedDetail = null;
        await refreshLibrary();
      },
    });
  });

  const settingsBtn = el("button", "sidebar-action");
  settingsBtn.type = "button";
  settingsDotEl = el("span", "sidebar-update-dot");
  settingsDotEl.hidden = true;
  settingsDotEl.title = "Có phiên bản mới";
  settingsBtn.append(createIcon("settings", 14), el("span", undefined, "Cài đặt"), settingsDotEl);
  settingsBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openSettingsModal({
      initialUpdate: availableUpdate,
      onSaved: (saved) => {
        renderAutoBackupAlert(saved.lastAutoBackupError, saved.lastAutoBackupErrorAt);
      },
      onAppearanceChange: (theme, accent) => {
        applyAppearance(theme, accent);
      },
      onFontChange: (uiFont) => {
        applyUIFont(uiFont);
      },
      onUpdateChecked: (res) => {
        availableUpdate = res.updateAvailable ? res : null;
        syncUpdateNoticeUI();
      },
    });
  });

  themeToggleBtnEl = el("button", "sidebar-action");
  themeToggleBtnEl.type = "button";
  syncThemeToggleButton();
  themeToggleBtnEl.addEventListener("click", async () => {
    themeToggleBtnEl.blur();
    const nextTheme: ThemeMode = currentTheme === "dark" ? "light" : "dark";
    applyAppearance(nextTheme, currentAccent);
    try {
      await api.saveAppearance(nextTheme, currentAccent);
    } catch {
      // Giữ giao diện đã chọn nếu ghi file lỗi tạm thời.
    }
  });

  const batchDeleteBtn = el("button", "sidebar-action");
  batchDeleteBtn.type = "button";
  batchDeleteBtn.append(createIcon("trash", 14), el("span", undefined, "Xóa hàng loạt"));
  batchDeleteBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openBatchDeleteModal({
      onFinished: async () => {
        state.selectedUUID = null;
        state.selectedDetail = null;
        await refreshLibrary();
      },
    });
  });

  sidebarFooter.append(refreshGroupBtn, batchDeleteBtn, backupBtn, settingsBtn, themeToggleBtnEl);

  sidebar.append(sidebarNavEl, sidebarFooter);

  const center = el("div", "center-region");
  autoBackupBannerEl = el("div", "autobackup-alert-banner");
  autoBackupBannerEl.setAttribute("role", "alert");
  autoBackupBannerEl.hidden = true;
  statusTabsEl = el("div", "status-tabs");

  detailsLayoutEl = el("div", "details-layout");
  masterListEl = el("section", "master-list");
  detailPaneEl = el("main", "detail-pane");
  detailsLayoutEl.append(masterListEl, detailPaneEl);

  listViewEl = el("section", "list-view-container");
  listViewEl.hidden = true;

  gridViewEl = el("section", "grid-view-container");
  gridViewEl.hidden = true;

  center.append(autoBackupBannerEl, statusTabsEl, detailsLayoutEl, listViewEl, gridViewEl);

  filterPanelEl = el("aside", "filter-panel");
  filterPanelEl.hidden = true;

  workspaceEl.append(sidebar, center, filterPanelEl);
  shell.append(toolbar, workspaceEl);
  root.replaceChildren(shell);

  syncViewVisibility();
  syncFilterPanelUI();
  bindGlobalShortcuts();
}

function getDisplayedWorks(): WorkSummary[] {
  if (state.viewMode === "list") {
    return sortWorksForListView(state.works, state.listSort);
  }
  return state.works;
}

function syncViewVisibility(): void {
  for (const mode of ["details", "list", "grid"] as ViewMode[]) {
    viewSwitchBtns[mode].classList.toggle("active", state.viewMode === mode);
  }
  detailsLayoutEl.hidden = state.viewMode !== "details";
  listViewEl.hidden = state.viewMode !== "list";
  gridViewEl.hidden = state.viewMode !== "grid";
}

async function setViewMode(mode: ViewMode, focusUUID?: string): Promise<void> {
  closeContextMenu();
  window.clearTimeout(keyNavSelectTimer);
  if (state.viewMode === "details" && mode !== "details") {
    await flushPendingNotes();
  }
  const changed = state.viewMode !== mode;
  state.viewMode = mode;
  if (focusUUID) {
    state.selectedUUID = focusUUID;
  }
  syncViewVisibility();

  if (mode === "details") {
    renderMasterList();
    if (state.selectedUUID) {
      if (!state.selectedDetail || state.selectedDetail.uuid !== state.selectedUUID) {
        await selectWork(state.selectedUUID, true);
      } else {
        renderDetailPane();
      }
      scrollSelectedIntoView();
    } else {
      renderDetailPane();
    }
  } else if (changed || focusUUID) {
    renderActiveView();
    scrollSelectedIntoView();
  }
  pushNavSnapshot();
}

function scrollSelectedIntoView(): void {
  if (!state.selectedUUID) return;
  const container =
    state.viewMode === "details"
      ? masterListEl
      : state.viewMode === "list"
        ? listViewEl
        : gridViewEl;
  const selector = `[data-uuid="${CSS.escape(state.selectedUUID)}"]`;
  const node = container.querySelector<HTMLElement>(selector);
  node?.scrollIntoView({ block: "nearest", inline: "nearest" });
}

function updateSelectionVisualOnly(uuid: string): void {
  const container =
    state.viewMode === "details"
      ? masterListEl
      : state.viewMode === "list"
        ? listViewEl
        : gridViewEl;
  container.querySelector(".selected")?.classList.remove("selected");
  const next = container.querySelector<HTMLElement>(`[data-uuid="${CSS.escape(uuid)}"]`);
  if (next) {
    next.classList.add("selected");
    next.scrollIntoView({ block: "nearest", inline: "nearest" });
  }
}

function computeGridColumnCount(): number {
  const tiles = Array.from(gridViewEl.querySelectorAll<HTMLElement>(".poster-tile"));
  if (tiles.length <= 1) return 1;
  const firstTop = tiles[0].offsetTop;
  let cols = 0;
  for (const tile of tiles) {
    if (tile.offsetTop === firstTop) cols++;
    else break;
  }
  return Math.max(1, cols);
}

function bindGlobalShortcuts(): void {
  // Lịch sử tiến/lùi trang (hỗ trợ nút Back / Forward bên hông chuột và Alt+← / Alt+→).
  window.addEventListener("popstate", (e) => {
    popstateSeq++;
    if (document.querySelector(".modal-backdrop")) return;
    const navId = (e.state as { mvNavId?: number } | null)?.mvNavId;
    if (typeof navId === "number") {
      void restoreNavSnapshot(navId);
    }
  });

  const triggerHistoryStep = (goBack: boolean) => {
    const seqBefore = popstateSeq;
    window.setTimeout(() => {
      if (popstateSeq === seqBefore) {
        if (goBack) window.history.back();
        else window.history.forward();
      }
    }, 30);
  };

  window.addEventListener("mouseup", (e) => {
    if (e.button !== 3 && e.button !== 4) return;
    e.preventDefault();
    if (document.querySelector(".modal-backdrop")) return;
    triggerHistoryStep(e.button === 3);
  });

  // Capture phase cho Esc để đảm bảo Context Menu luôn được đóng trước cả Modal hay Bộ lọc.
  window.addEventListener(
    "keydown",
    (e) => {
      if (e.key === "Escape" && isContextMenuOpen()) {
        e.preventDefault();
        e.stopPropagation();
        closeContextMenu();
      }
    },
    true
  );

  window.addEventListener("keydown", (e) => {
    // Nếu đang mở hộp thoại nổi (modal) thì nhường phím tắt cho modal xử lý trước.
    if (document.querySelector(".modal-backdrop")) return;

    const target = e.target as HTMLElement | null;
    const isTyping =
      target !== null &&
      (target.tagName === "INPUT" ||
        target.tagName === "TEXTAREA" ||
        target.tagName === "SELECT" ||
        target.isContentEditable);

    // Alt + ← / Alt + → để lùi / tiến lịch sử giống trình duyệt & Explorer.
    if (e.altKey && !e.ctrlKey && !e.metaKey && !isTyping && (e.key === "ArrowLeft" || e.key === "ArrowRight")) {
      e.preventDefault();
      triggerHistoryStep(e.key === "ArrowLeft");
      return;
    }

    // Ctrl+K luôn nhảy vào ô tìm kiếm.
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      closeContextMenu();
      searchInputEl.focus();
      searchInputEl.select();
      return;
    }

    // Phím '/' nhảy vào ô tìm kiếm (chỉ khi không đang gõ trong ô nhập).
    if (e.key === "/" && !e.ctrlKey && !e.metaKey && !e.altKey && !isTyping) {
      e.preventDefault();
      closeContextMenu();
      searchInputEl.focus();
      searchInputEl.select();
      return;
    }

    // Esc: đóng Bảng Bộ lọc nếu đang mở (hoặc xóa nhanh ô tìm kiếm khi đang focus).
    if (e.key === "Escape") {
      if (state.filterPanelOpen) {
        e.preventDefault();
        state.filterPanelOpen = false;
        syncFilterPanelUI();
      } else if (document.activeElement === searchInputEl && searchInputEl.value) {
        e.preventDefault();
        window.clearTimeout(searchDebounceTimer);
        searchInputEl.value = "";
        state.searchQuery = "";
        searchClearBtnEl.hidden = true;
        searchKbdEl.hidden = false;
        void (async () => {
          await flushPendingNotes();
          await refreshLibrary();
        })();
      }
      return;
    }

    // Khi đang gõ trong ô nhập thì tắt điều hướng mũi tên và Enter của danh sách.
    if (isTyping || e.ctrlKey || e.metaKey || e.altKey) return;

    // Điều hướng ↑ / ↓ (và ← / → trong chế độ Lưới).
    const isArrow =
      e.key === "ArrowDown" ||
      e.key === "ArrowUp" ||
      (state.viewMode === "grid" && (e.key === "ArrowLeft" || e.key === "ArrowRight"));

    if (isArrow) {
      const list = getDisplayedWorks();
      if (list.length === 0) return;
      e.preventDefault();
      closeContextMenu();
      blurActiveButton();

      const curIdx = state.selectedUUID
        ? list.findIndex((w) => w.uuid === state.selectedUUID)
        : -1;

      let step = 0;
      if (state.viewMode === "grid") {
        if (e.key === "ArrowRight") step = 1;
        else if (e.key === "ArrowLeft") step = -1;
        else if (e.key === "ArrowDown") step = computeGridColumnCount();
        else if (e.key === "ArrowUp") step = -computeGridColumnCount();
      } else {
        step = e.key === "ArrowDown" ? 1 : -1;
      }

      let nextIdx: number;
      if (curIdx === -1) {
        nextIdx = step >= 0 ? 0 : list.length - 1;
      } else {
        nextIdx = Math.min(list.length - 1, Math.max(0, curIdx + step));
      }
      if (nextIdx === curIdx) return;

      const nextUUID = list[nextIdx].uuid;
      state.selectedUUID = nextUUID;
      updateSelectionVisualOnly(nextUUID);
      updateCurrentNavSelection();

      if (state.viewMode === "details") {
        window.clearTimeout(keyNavSelectTimer);
        keyNavSelectTimer = window.setTimeout(async () => {
          await flushPendingNotes();
          if (state.viewMode === "details" && state.selectedUUID === nextUUID) {
            await selectWork(nextUUID);
          }
        }, 60);
      }
      return;
    }

    // Enter mở tác phẩm đang chọn ở chế độ Chi tiết (khi đang ở Danh sách hoặc Lưới).
    if (e.key === "Enter" && state.viewMode !== "details" && state.selectedUUID) {
      const isOtherControl =
        target !== null &&
        target !== document.body &&
        target.closest(".list-view-container, .grid-view-container, .view-switcher") === null &&
        (target.tagName === "BUTTON" || target.tagName === "A");
      if (!isOtherControl) {
        e.preventDefault();
        closeContextMenu();
        void setViewMode("details", state.selectedUUID);
      }
    }
  });
}

function syncFilterPanelUI(): void {
  const activeCount = countActiveFilters(state.filters);
  filterToggleBtnEl.classList.toggle("btn-filter-active", activeCount > 0 || state.filterPanelOpen);
  filterToggleBtnEl.replaceChildren(
    createIcon("filter", 13),
    el("span", undefined, activeCount > 0 ? `Lọc (${activeCount})` : "Lọc")
  );

  workspaceEl.classList.toggle("filter-open", state.filterPanelOpen);
  filterPanelEl.hidden = !state.filterPanelOpen;

  if (state.filterPanelOpen) {
    renderFilterPanel({
      container: filterPanelEl,
      filters: state.filters,
      options: state.filterOptions,
      tagSearch: state.tagSearch,
      onTagSearchChange: (q) => {
        state.tagSearch = q;
      },
      onChange: () => {
        syncFilterPanelUI();
        void (async () => {
          await flushPendingNotes();
          await refreshLibrary();
        })();
      },
      onClearAll: () => {
        state.filters = createEmptyFilterState();
        state.tagSearch = "";
        syncFilterPanelUI();
        void (async () => {
          await flushPendingNotes();
          await refreshLibrary();
        })();
      },
      onClose: () => {
        state.filterPanelOpen = false;
        syncFilterPanelUI();
      },
    });
  }
}

function openAddDialog(): void {
  const defaultCategory: Category =
    state.activeCategory === "all" ? "game" : state.activeCategory;
  const defaultStatus: WorkStatus =
    state.activeStatus === "all" ? "active" : state.activeStatus;

  openAddWorkModal({
    defaultCategory,
    defaultStatus,
    onCreated: async (created) => {
      await flushPendingNotes();
      let finalCreated = created;
      if (created.status === "completed" && hasIncompleteTrackableProgress(created)) {
        const choice = await promptCompleteProgressDetail(created);
        if (choice === "yes") {
          try {
            finalCreated = await api.markWorkProgressComplete(created.uuid);
          } catch (err) {
            alert(
              err instanceof Error
                ? err.message
                : "Đã thêm tác phẩm nhưng không đánh dấu tiến độ hết được."
            );
          }
        }
      }
      state.filters = createEmptyFilterState();
      state.searchQuery = "";
      searchInputEl.value = "";
      searchClearBtnEl.hidden = true;
      searchKbdEl.hidden = false;
      if (state.activeCategory !== "all" && state.activeCategory !== finalCreated.category) {
        state.activeCategory = finalCreated.category;
      }
      if (state.activeStatus !== "all" && state.activeStatus !== finalCreated.status) {
        state.activeStatus = finalCreated.status;
      }
      state.selectedUUID = finalCreated.uuid;
      state.selectedDetail = finalCreated;
      await refreshLibrary(finalCreated.uuid);
    },
    onBatchFinished: async () => {
      await flushPendingNotes();
      await refreshLibrary(state.selectedUUID ?? undefined);
    },
  });
}

function renderSidebar(): void {
  const frag = document.createDocumentFragment();
  frag.append(el("div", "sidebar-heading", "Thư viện"));

  const items: { id: CategoryFilter; label: string; count: number }[] = [
    { id: "all", label: "Tất cả", count: state.counts.total },
    ...CATEGORIES.map((c) => ({
      id: c.id,
      label: c.label,
      count: state.counts.byCategory[c.id] ?? 0,
    })),
  ];

  for (const item of items) {
    const btn = el(
      "button",
      state.activeCategory === item.id ? "nav-item active" : "nav-item"
    );
    btn.type = "button";
    btn.append(
      el("span", undefined, item.label),
      el("span", "nav-count", String(item.count))
    );
    btn.addEventListener("click", async () => {
      btn.blur();
      if (state.activeCategory === item.id) return;
      await flushPendingNotes();
      state.activeCategory = item.id;
      await refreshLibrary();
      pushNavSnapshot();
    });
    frag.append(btn);
  }

  sidebarNavEl.replaceChildren(frag);
}

function renderStatusTabs(): void {
  const frag = document.createDocumentFragment();

  const tabs: { id: StatusFilter; label: string; count: number; dotClass?: string }[] = [
    { id: "all", label: "Tất cả", count: state.counts.statusAll },
    ...STATUS_IDS.map((st) => ({
      id: st,
      label: statusLabel(st, state.activeCategory),
      count: state.counts.byStatus[st] ?? 0,
      dotClass: `status-dot status-dot-${st}`,
    })),
  ];

  for (const tab of tabs) {
    const btn = el(
      "button",
      state.activeStatus === tab.id ? "status-tab active" : "status-tab"
    );
    btn.type = "button";
    if (tab.dotClass) {
      btn.append(el("span", tab.dotClass));
    }
    btn.append(
      el("span", undefined, tab.label),
      el("span", "status-tab-count", String(tab.count))
    );
    btn.addEventListener("click", async () => {
      btn.blur();
      if (state.activeStatus === tab.id) return;
      await flushPendingNotes();
      state.activeStatus = tab.id;
      await refreshLibrary();
      pushNavSnapshot();
    });
    frag.append(btn);
  }

  statusTabsEl.replaceChildren(frag);
}

function buildActiveFilterBar(): HTMLElement | null {
  const activeFilterSummaryParts: string[] = [];
  if (state.filters.creator) activeFilterSummaryParts.push(state.filters.creator);
  for (const t of state.filters.tags) activeFilterSummaryParts.push(`#${t}`);
  if (state.filters.source) activeFilterSummaryParts.push(sourceLabel(state.filters.source));
  if (state.filters.manualOnly) activeFilterSummaryParts.push("Chỉ nhập tay");
  if (state.filters.hasLockedFields) activeFilterSummaryParts.push("Đã khóa");
  if (state.filters.missingCover) activeFilterSummaryParts.push("Chưa có bìa");
  if (state.filters.releaseStatus) {
    const rsLbl = releaseStatusLabel(state.filters.releaseStatus);
    if (rsLbl) activeFilterSummaryParts.push(rsLbl);
  }
  if (state.filters.year !== null) activeFilterSummaryParts.push(String(state.filters.year));
  if (state.filters.platform) activeFilterSummaryParts.push(state.filters.platform);
  if (state.filters.seriesUuid) {
    const serName = state.filterOptions.series.find((s) => s.uuid === state.filters.seriesUuid)?.name;
    activeFilterSummaryParts.push(serName ? `Series: ${serName}` : "Series");
  }

  if (activeFilterSummaryParts.length === 0) return null;

  const bar = el("div", "active-filter-bar");
  const labelText = `Lọc: ${activeFilterSummaryParts.join(" · ")}`;
  const txt = el("span", "active-filter-text", labelText);
  txt.title = labelText;
  const clearBtn = el("button", "active-filter-clear", "Bỏ lọc");
  clearBtn.type = "button";
  clearBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    state.filters = createEmptyFilterState();
    syncFilterPanelUI();
    await refreshLibrary();
  });
  bar.append(txt, clearBtn);
  return bar;
}

function buildWorksEmptyState(): HTMLElement | null {
  if (state.works.length > 0) return null;
  const empty = el("div", "empty-state");
  if (state.counts.total === 0) {
    empty.append(
      el("p", "empty-state-title", "Thư viện đang trống"),
      el(
        "p",
        "empty-state-desc",
        "Bắt đầu bằng cách thêm Game, Anime, Manga hoặc Novel đầu tiên của bạn."
      )
    );
    const cta = el("button", "btn btn-primary");
    cta.type = "button";
    cta.append(createIcon("plus", 14), el("span", undefined, "Thêm tác phẩm"));
    cta.addEventListener("click", openAddDialog);
    empty.append(cta);
  } else {
    empty.append(
      el("p", "empty-state-title", "Không có tác phẩm nào"),
      el("p", "empty-state-desc", "Chưa có tác phẩm nào khớp bộ lọc đang chọn.")
    );
  }
  return empty;
}

async function promptCompleteProgressDetail(work: WorkDetail): Promise<"yes" | "no" | "cancel"> {
  const isAnime = work.category === "anime";
  const verb = isAnime ? "xem" : "đọc";
  const details: string[] = [];
  if (isAnime && work.total && work.total > 0) {
    details.push(`đặt tiến độ thành ${work.total}/${work.total} tập`);
  } else {
    const uncheckedMain = work.parts.filter(
      (p) => isMainVolumePart(work.category, p) && !p.done
    ).length;
    if (uncheckedMain > 0) {
      details.push(`đánh dấu hết các tập chính (không gồm ngoại truyện)`);
    }
    if (work.chapters && work.chapters > 0 && work.progress < work.chapters) {
      details.push(`đặt số chương thành ${work.chapters}/${work.chapters}`);
    }
  }
  const subtext =
    details.length > 0
      ? `Chọn Có để ${details.join(" và ")}. Chọn Không để chỉ đổi trạng thái và giữ nguyên tiến độ hiện tại.`
      : undefined;

  return askYesNoChoice({
    title: "Cập nhật tiến độ",
    message: `Đánh dấu đã ${verb} hết?`,
    subtext,
    yesLabel: "Có",
    noLabel: "Không",
  });
}

async function changeWorkStatusWithPrompt(
  work: WorkDetail,
  nextStatus: WorkStatus
): Promise<WorkDetail | null> {
  if (
    nextStatus === "completed" &&
    work.status !== "completed" &&
    hasIncompleteTrackableProgress(work)
  ) {
    const choice = await promptCompleteProgressDetail(work);
    if (choice === "cancel") return null;
    return api.completeWorkWithOption(work.uuid, choice === "yes");
  }
  return api.updateWorkStatus(work.uuid, nextStatus);
}

async function maybePromptMarkProgressAfterEdit(
  prevStatus: WorkStatus,
  updated: WorkDetail
): Promise<WorkDetail> {
  if (
    prevStatus !== "completed" &&
    updated.status === "completed" &&
    hasIncompleteTrackableProgress(updated)
  ) {
    const choice = await promptCompleteProgressDetail(updated);
    if (choice === "yes") {
      return api.markWorkProgressComplete(updated.uuid);
    }
  }
  return updated;
}

function handleWorkContextMenu(e: MouseEvent, item: WorkSummary): void {
  if (state.selectedUUID !== item.uuid) {
    state.selectedUUID = item.uuid;
    updateSelectionVisualOnly(item.uuid);
    if (state.viewMode === "details") {
      void flushPendingNotes().then(() => {
        if (state.viewMode === "details" && state.selectedUUID === item.uuid) {
          void selectWork(item.uuid);
        }
      });
    }
  }

  openWorkContextMenu(e.clientX, e.clientY, item, {
    onOpenDetail: (w) => {
      void setViewMode("details", w.uuid);
    },
    onChangeStatus: async (w, st) => {
      try {
        await flushPendingNotes();
        let updated: WorkDetail | null;
        if (st === "completed" && w.status !== "completed" && w.category !== "game") {
          const detail =
            state.selectedDetail && state.selectedDetail.uuid === w.uuid
              ? state.selectedDetail
              : await api.getWorkDetail(w.uuid);
          updated = await changeWorkStatusWithPrompt(detail, st);
        } else {
          updated = await api.updateWorkStatus(w.uuid, st);
        }
        if (!updated) return;
        state.suggestCompleteUUID = null;
        if (state.selectedUUID === updated.uuid) state.selectedDetail = updated;
        await refreshLibrary(w.uuid);
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không thể đổi trạng thái.");
      }
    },
    onIncrementProgress: async (w) => {
      try {
        await flushPendingNotes();
        const res = await api.incrementWorkProgress(w.uuid);
        state.suggestCompleteUUID = res.suggestComplete ? w.uuid : null;
        if (state.selectedUUID === w.uuid) state.selectedDetail = res.detail;
        await refreshLibrary(w.uuid);
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không thể tăng tiến độ.");
      }
    },
    onRefreshSource: async (w) => {
      try {
        await flushPendingNotes();
        const updated = await api.refreshWorkFromSource(w.uuid);
        state.refreshSuccessUUID = updated.uuid;
        if (state.selectedUUID === updated.uuid) state.selectedDetail = updated;
        await refreshLibrary(updated.uuid);
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không thể làm mới thông tin từ nguồn.");
      }
    },
    onAttachSource: async (w) => {
      try {
        await flushPendingNotes();
        const detail = await api.getWorkDetail(w.uuid);
        openAttachSourceModal({
          work: detail,
          onAttached: async (updated) => {
            if (state.selectedUUID === updated.uuid) state.selectedDetail = updated;
            await refreshLibrary(updated.uuid);
          },
        });
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không tải được chi tiết tác phẩm.");
      }
    },
    onManageSeries: async (w) => {
      try {
        await flushPendingNotes();
        const detail = await api.getWorkDetail(w.uuid);
        openSeriesModal({
          contextWork: detail,
          onChanged: async () => {
            await refreshLibrary(w.uuid);
          },
        });
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không tải được chi tiết tác phẩm.");
      }
    },
    onEdit: async (w) => {
      try {
        await flushPendingNotes();
        const detail = await api.getWorkDetail(w.uuid);
        const prevStatus = detail.status;
        openEditModal({
          work: detail,
          onUpdated: async (updated) => {
            let finalWork = updated;
            try {
              finalWork = await maybePromptMarkProgressAfterEdit(prevStatus, updated);
            } catch (err) {
              alert(
                err instanceof Error
                  ? err.message
                  : "Đã lưu thay đổi nhưng không đánh dấu tiến độ hết được."
              );
            } finally {
              if (state.selectedUUID === finalWork.uuid) state.selectedDetail = finalWork;
              await refreshLibrary(finalWork.uuid);
            }
          },
        });
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không tải được chi tiết tác phẩm.");
      }
    },
    onDelete: (w) => {
      openConfirmDeleteModal({
        workTitle: w.title,
        onConfirm: async () => {
          const deletingSelected = state.selectedUUID === w.uuid;
          if (deletingSelected) {
            cancelPendingNotesTimer?.();
          } else {
            await flushPendingNotes();
          }
          const displayed = getDisplayedWorks();
          const currentIdx = displayed.findIndex((x) => x.uuid === w.uuid);
          const nextCandidate = deletingSelected
            ? displayed[currentIdx + 1]?.uuid ?? displayed[currentIdx - 1]?.uuid
            : state.selectedUUID ?? undefined;
          await api.deleteWork(w.uuid);
          if (deletingSelected) {
            clearPendingNotesState();
            state.selectedUUID = null;
            state.selectedDetail = null;
          }
          await refreshLibrary(nextCandidate);
        },
      });
    },
  });
}

function renderActiveView(): void {
  if (state.viewMode === "details") {
    renderMasterList();
    return;
  }
  if (state.viewMode === "list") {
    if (state.errorMessage) {
      listViewEl.replaceChildren(el("div", "inline-error", state.errorMessage));
      return;
    }
    renderListView({
      container: listViewEl,
      works: getDisplayedWorks(),
      selectedUUID: state.selectedUUID,
      sortState: state.listSort,
      filterBar: buildActiveFilterBar(),
      emptyState: buildWorksEmptyState(),
      onSortColumn: (col: ListSortColumn) => {
        if (state.listSort && state.listSort.column === col) {
          state.listSort = {
            column: col,
            dir: state.listSort.dir === "asc" ? "desc" : "asc",
          };
        } else {
          const defaultDesc = col === "year" || col === "updated" || col === "progress";
          state.listSort = { column: col, dir: defaultDesc ? "desc" : "asc" };
        }
        renderActiveView();
      },
      onSelect: (w) => {
        blurActiveButton();
        state.selectedUUID = w.uuid;
        updateSelectionVisualOnly(w.uuid);
        updateCurrentNavSelection();
      },
      onOpenDetail: (w) => {
        void setViewMode("details", w.uuid);
      },
      onContextMenu: handleWorkContextMenu,
    });
    return;
  }

  // Chế độ Lưới (Grid View)
  if (state.errorMessage) {
    gridViewEl.replaceChildren(el("div", "inline-error", state.errorMessage));
    return;
  }
  renderGridView({
    container: gridViewEl,
    works: state.works,
    selectedUUID: state.selectedUUID,
    filterBar: buildActiveFilterBar(),
    emptyState: buildWorksEmptyState(),
    onSelect: (w) => {
      blurActiveButton();
      state.selectedUUID = w.uuid;
      updateSelectionVisualOnly(w.uuid);
      updateCurrentNavSelection();
    },
    onOpenDetail: (w) => {
      void setViewMode("details", w.uuid);
    },
    onContextMenu: handleWorkContextMenu,
  });
}

function renderMasterList(): void {
  if (state.errorMessage) {
    masterListEl.replaceChildren(el("div", "inline-error", state.errorMessage));
    return;
  }

  const frag = document.createDocumentFragment();
  const filterBar = buildActiveFilterBar();
  if (filterBar) frag.append(filterBar);

  const empty = buildWorksEmptyState();
  if (empty) {
    frag.append(empty);
    masterListEl.replaceChildren(frag);
    return;
  }

  for (const item of state.works) {
    const row = el(
      "button",
      state.selectedUUID === item.uuid ? "master-row selected" : "master-row"
    );
    row.type = "button";
    row.dataset.uuid = item.uuid;

    if (item.coverFile) {
      const img = el("img", "thumb-26");
      img.src = coverUrl(item.coverFile);
      img.alt = "";
      img.loading = "lazy";
      row.append(img);
    } else {
      const ph = el("div", "thumb-placeholder");
      ph.append(createIcon("image", 12));
      row.append(ph);
    }

    const info = el("div", "master-row-info");
    const subParts = [categoryLabel(item.category)];
    const progText = formatProgressSummary(item);
    if (progText) subParts.push(progText);
    else if (item.year) subParts.push(String(item.year));
    if (item.creator) subParts.push(item.creator);
    info.append(
      el("div", "master-row-title", item.title),
      el("div", "master-row-sub", subParts.join(" · "))
    );

    const dot = el("span", `status-dot status-dot-${item.status}`);
    dot.title = statusLabel(item.status, item.category);

    row.append(info, dot);
    row.addEventListener("click", async () => {
      if (state.selectedUUID === item.uuid) return;
      await flushPendingNotes();
      await selectWork(item.uuid);
    });
    row.addEventListener("contextmenu", (e) => {
      e.preventDefault();
      handleWorkContextMenu(e, item);
    });
    frag.append(row);
  }

  masterListEl.replaceChildren(frag);
}

function renderDetailPane(): void {
  clearPendingNotesState();

  const work = state.selectedDetail;
  if (!work) {
    const empty = el("div", "empty-state");
    if (state.counts.total === 0) {
      empty.append(
        el("p", "empty-state-title", "Chưa có tác phẩm nào trong MediaVault"),
        el(
          "p",
          "empty-state-desc",
          "Nhấn nút \"+ Thêm\" ở góc trên phải để thêm tác phẩm đầu tiên."
        )
      );
    } else {
      empty.append(
        el("p", "empty-state-title", "Chọn một tác phẩm ở danh sách bên trái"),
        el("p", "empty-state-desc", "Thông tin chi tiết sẽ hiển thị ngay tại đây.")
      );
    }
    detailPaneEl.replaceChildren(empty);
    return;
  }

  const wrap = el("div", "detail-wrap");

  // Phần đầu phẳng: bìa 130x195 + metadata 1 dòng + tiêu đề 20px + tên phụ + dãy nút hành động
  const header = el("div", "detail-header");

  if (work.coverFile) {
    const cover = el("img", "detail-cover");
    cover.src = coverUrl(work.coverFile);
    cover.alt = work.title;
    // Tự co giãn khung bìa theo đúng tỉ lệ thật của ảnh (dọc 2:3, vuông 1:1 DS/3DS/PS1, ngang 16:9...).
    const syncAspect = () => {
      const isWide =
        cover.naturalWidth > 0 &&
        cover.naturalHeight > 0 &&
        cover.naturalWidth / cover.naturalHeight > 280 / 195;
      header.classList.toggle("is-wide", isWide);
      cover.classList.toggle("is-wide", isWide);
    };
    cover.addEventListener("load", syncAspect);
    if (cover.complete) syncAspect();
    header.append(cover);
  } else {
    const ph = el("div", "detail-cover-placeholder");
    ph.append(createIcon("image", 22), el("span", undefined, "Chưa có bìa"));
    header.append(ph);
  }

  const headInfo = el("div", "detail-head-info");
  const metaLine = el("div", "detail-meta-line");
  metaLine.append(el("span", undefined, categoryLabel(work.category)));
  if (work.year) {
    metaLine.append(el("span", undefined, "·"), el("span", undefined, String(work.year)));
  }
  if ((work.category === "manga" || work.category === "novel") && work.chapters) {
    metaLine.append(el("span", undefined, "·"), el("span", undefined, `${work.chapters} chap`));
  }
  metaLine.append(el("span", undefined, "·"));
  const srcText =
    work.source && work.sourceId
      ? `${sourceLabel(work.source)} #${work.sourceId}`
      : sourceLabel(work.source);
  if (work.siteUrl) {
    const srcLink = el("button", "source-origin-link", srcText);
    srcLink.type = "button";
    srcLink.title = work.siteUrl;
    srcLink.addEventListener("click", () => {
      openExternalSafe(work.siteUrl);
    });
    metaLine.append(srcLink);
  } else {
    metaLine.append(el("span", undefined, srcText));
  }

  headInfo.append(metaLine, el("h1", "detail-title", work.title));

  if (work.aliases.length > 0) {
    const aliasLine = el("div", "detail-aliases");
    // Hiển thị gọn tối đa 6 tên phụ trên phần đầu để tránh tràn dòng khi AniList có 15+ synonym.
    const shown = work.aliases.slice(0, 6);
    shown.forEach((a, idx) => {
      if (idx > 0) aliasLine.append(document.createTextNode(" · "));
      const span = el("span", undefined, a.name);
      if (/[\u3040-\u30ff\u4e00-\u9faf]/.test(a.name)) {
        span.lang = "ja";
      }
      aliasLine.append(span);
    });
    if (work.aliases.length > shown.length) {
      aliasLine.append(document.createTextNode(` (+${work.aliases.length - shown.length})`));
    }
    headInfo.append(aliasLine);
  }

  // Dãy nút hành động nằm ngang: Dropdown trạng thái · Chỉnh sửa · Xóa
  const actionBar = el("div", "detail-actions");

  const statusWrap = el("div", "status-select-wrap");
  const statusDot = el("span", `status-dot status-dot-${work.status}`);
  const statusSelect = el("select", "status-select-inline");
  statusSelect.title = "Đổi trạng thái";
  for (const st of STATUS_IDS) {
    const opt = el("option", undefined, statusLabel(st, work.category));
    opt.value = st;
    if (st === work.status) opt.selected = true;
    statusSelect.append(opt);
  }
  statusSelect.addEventListener("change", async () => {
    const nextStatus = statusSelect.value as WorkStatus;
    statusSelect.disabled = true;
    try {
      await flushPendingNotes();
      const updated = await changeWorkStatusWithPrompt(work, nextStatus);
      if (!updated) {
        statusSelect.value = work.status;
        statusSelect.disabled = false;
        return;
      }
      state.suggestCompleteUUID = null;
      state.selectedDetail = updated;
      await refreshLibrary(updated.uuid);
    } catch (err) {
      statusSelect.value = work.status;
      statusSelect.disabled = false;
      alert(err instanceof Error ? err.message : "Không thể đổi trạng thái.");
    }
  });
  statusWrap.append(statusDot, statusSelect);

  const incAction = getIncrementAction(work);
  const incBtn = el("button", "btn btn-primary");
  incBtn.type = "button";
  incBtn.textContent = incAction.label;
  incBtn.hidden = !incAction.allowed;
  incBtn.addEventListener("click", async () => {
    incBtn.disabled = true;
    try {
      await flushPendingNotes();
      const res = await api.incrementWorkProgress(work.uuid);
      state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
      state.selectedDetail = res.detail;
      await refreshLibrary(work.uuid);
    } catch (err) {
      incBtn.disabled = false;
      alert(err instanceof Error ? err.message : "Không thể tăng tiến độ.");
    }
  });

  const refreshNoticeEl = el("div", "detail-inline-notice");
  if (state.refreshSuccessUUID === work.uuid && work.syncedAt) {
    refreshNoticeEl.textContent = `Đã làm mới từ ${sourceLabel(work.source)} lúc ${formatLocalDate(work.syncedAt)} (giữ nguyên trường đã khóa và ngày cập nhật).`;
    refreshNoticeEl.className = "detail-inline-notice success";
    refreshNoticeEl.hidden = false;
  } else {
    refreshNoticeEl.hidden = true;
  }

  const refreshBtn = el("button", "btn btn-ghost");
  refreshBtn.type = "button";
  refreshBtn.hidden = !work.source;
  const refreshIcon = createIcon("refresh", 13);
  const refreshLabel = el("span", undefined, "Làm mới nguồn");
  refreshBtn.append(refreshIcon, refreshLabel);
  refreshBtn.addEventListener("click", async () => {
    refreshBtn.disabled = true;
    refreshIcon.classList.add("spin");
    refreshLabel.textContent = "Đang làm mới...";
    state.refreshSuccessUUID = null;
    refreshNoticeEl.hidden = true;
    try {
      await flushPendingNotes();
      const updated = await api.refreshWorkFromSource(work.uuid);
      state.refreshSuccessUUID = updated.uuid;
      state.selectedDetail = updated;
      await refreshLibrary(updated.uuid);
    } catch (err) {
      refreshBtn.disabled = false;
      refreshIcon.classList.remove("spin");
      refreshLabel.textContent = "Làm mới nguồn";
      refreshNoticeEl.textContent =
        err instanceof Error ? err.message : "Không thể làm mới thông tin từ nguồn.";
      refreshNoticeEl.className = "detail-inline-notice error";
      refreshNoticeEl.hidden = false;
    }
  });

  const attachBtn = el("button", "btn btn-ghost");
  attachBtn.type = "button";
  attachBtn.append(
    createIcon("link", 13),
    el("span", undefined, work.source ? "Đổi nguồn" : "Gắn nguồn")
  );
  attachBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openAttachSourceModal({
      work: state.selectedDetail ?? work,
      onAttached: async (updated) => {
        state.selectedDetail = updated;
        await refreshLibrary(updated.uuid);
      },
    });
  });

  const seriesBtn = el("button", "btn btn-ghost");
  seriesBtn.type = "button";
  seriesBtn.append(
    createIcon("layers", 13),
    el("span", undefined, work.series ? "Series" : "Thêm vào Series")
  );
  seriesBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openSeriesModal({
      contextWork: state.selectedDetail ?? work,
      onChanged: async () => {
        await refreshLibrary(work.uuid);
      },
    });
  });

  const editBtn = el("button", "btn btn-ghost");
  editBtn.type = "button";
  editBtn.append(createIcon("edit", 13), el("span", undefined, "Chỉnh sửa"));
  editBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    const targetWork = state.selectedDetail ?? work;
    const prevStatus = targetWork.status;
    openEditModal({
      work: targetWork,
      onUpdated: async (updated) => {
        let finalWork = updated;
        try {
          finalWork = await maybePromptMarkProgressAfterEdit(prevStatus, updated);
        } catch (err) {
          alert(
            err instanceof Error
              ? err.message
              : "Đã lưu thay đổi nhưng không đánh dấu tiến độ hết được."
          );
        } finally {
          state.selectedDetail = finalWork;
          await refreshLibrary(finalWork.uuid);
        }
      },
    });
  });

  const deleteBtn = el("button", "btn btn-ghost-danger");
  deleteBtn.type = "button";
  deleteBtn.append(createIcon("trash", 13), el("span", undefined, "Xóa"));
  deleteBtn.addEventListener("click", () => {
    openConfirmDeleteModal({
      workTitle: work.title,
      onConfirm: async () => {
        cancelPendingNotesTimer?.();
        const currentIdx = state.works.findIndex((w) => w.uuid === work.uuid);
        const nextCandidate =
          state.works[currentIdx + 1]?.uuid ?? state.works[currentIdx - 1]?.uuid;
        await api.deleteWork(work.uuid);
        clearPendingNotesState();
        state.selectedUUID = null;
        state.selectedDetail = null;
        await refreshLibrary(nextCandidate);
      },
    });
  });

  actionBar.append(statusWrap, incBtn, refreshBtn, attachBtn, seriesBtn, editBtn, deleteBtn);
  headInfo.append(actionBar, refreshNoticeEl);

  header.append(headInfo);
  wrap.append(header);

  // Phần thân 2 cột kiểu Playnite (cột trái 260px Key-Value, cột phải 1fr)
  const body = el("div", "detail-body");

  // === Cột trái ===
  const side = el("div", "detail-side");

  // 1. Thông tin cơ bản
  const infoBlock = el("section");
  infoBlock.append(el("h2", "panel-block-title", "Thông tin cơ bản"));
  const kv = el("dl", "kv-list");
  const addKV = (label: string, value: string, mono = false) => {
    kv.append(
      el("dt", undefined, label),
      el("dd", mono ? "mono" : undefined, value)
    );
  };
  addKV("Mục", categoryLabel(work.category));
  addKV("Trạng thái", statusLabel(work.status, work.category));
  if (work.category !== "game") {
    const relLbl = releaseStatusLabel(work.releaseStatus);
    if (relLbl) {
      addKV("Tình trạng phát hành", relLbl);
    }
  }
  addKV(yearLabel(work.category), work.year ? String(work.year) : "—", true);
  if (work.category === "anime") {
    addKV("Số tập", work.total ? `${work.total} tập` : "—", true);
  } else if (work.category === "manga" || work.category === "novel") {
    addKV("Số vol", work.total ? `${work.total} vol` : "Chưa rõ", true);
    addKV("Số chap", work.chapters ? `${work.chapters} chap` : "Chưa rõ", true);
  }
  if (work.siteUrl && work.source) {
    kv.append(el("dt", undefined, "Nguồn"));
    const srcDd = el("dd");
    const srcBtn = el("button", "source-origin-link", sourceLabel(work.source));
    srcBtn.type = "button";
    srcBtn.title = work.siteUrl;
    srcBtn.addEventListener("click", () => openExternalSafe(work.siteUrl));
    srcDd.append(srcBtn);
    kv.append(srcDd);
  } else {
    addKV("Nguồn", sourceLabel(work.source));
  }
  infoBlock.append(kv);
  side.append(infoBlock);

  // 2. Studio (Game, Anime) / Tác giả (Manga, Novel)
  const creatorBlock = el("section");
  creatorBlock.append(el("h2", "panel-block-title", creatorLabel(work.category)));
  if (work.creators.length > 0) {
    const chips = el("div", "chip-list");
    for (const name of work.creators) {
      const isFiltered = state.filters.creator.toLowerCase() === name.toLowerCase();
      const btn = el("button", isFiltered ? "chip-btn active" : "chip-btn", name);
      btn.type = "button";
      btn.title = isFiltered
        ? "Bấm để bỏ lọc"
        : `Xem tất cả tác phẩm của ${name}`;
      btn.addEventListener("click", async () => {
        await flushPendingNotes();
        if (isFiltered) {
          state.filters.creator = "";
        } else {
          state.filters.creator = name;
          state.activeCategory = "all";
          state.activeStatus = "all";
        }
        syncFilterPanelUI();
        await refreshLibrary(work.uuid);
      });
      chips.append(btn);
    }
    creatorBlock.append(chips);
  } else {
    creatorBlock.append(el("div", "muted-text", "Chưa có thông tin."));
  }
  side.append(creatorBlock);

  // 2b. Thể loại & Tag (Tag tự thêm hiện màu nhấn riêng + bấm lọc ngay + thêm nhanh tại chỗ)
  const tagBlock = el("section");
  tagBlock.append(el("h2", "panel-block-title", "Thể loại & Tag"));
  const tagChips = el("div", "chip-list");
  const limit = 12;
  let expanded = false;
  let currentUserTags = [...(work.userTags ?? [])];

  const toggleTagFilter = async (tagName: string) => {
    await flushPendingNotes();
    const exists = state.filters.tags.some((x) => x.toLowerCase() === tagName.toLowerCase());
    if (exists) {
      state.filters.tags = state.filters.tags.filter(
        (x) => x.toLowerCase() !== tagName.toLowerCase()
      );
    } else {
      state.filters.tags = [...state.filters.tags, tagName];
    }
    syncFilterPanelUI();
    await refreshLibrary(work.uuid);
  };

  const renderTags = () => {
    const tFrag = document.createDocumentFragment();
    const selectedTagSet = new Set(state.filters.tags.map((x) => x.toLowerCase()));
    const userTagLower = new Set(currentUserTags.map((x) => x.toLowerCase()));

    // Tag tự thêm hiện trước với màu nhấn (--accent) + nút × xóa nhanh
    for (const ut of currentUserTags) {
      const isActive = selectedTagSet.has(ut.toLowerCase());
      const pill = el("span", isActive ? "user-tag-pill active" : "user-tag-pill");
      const filterBtn = el("button", "user-tag-btn", ut);
      filterBtn.type = "button";
      filterBtn.title = isActive ? `Bỏ lọc tag "${ut}"` : `Lọc tác phẩm có tag "${ut}"`;
      filterBtn.addEventListener("click", () => void toggleTagFilter(ut));

      const delBtn = el("button", "user-tag-del");
      delBtn.type = "button";
      delBtn.title = `Xóa tag tự thêm "${ut}"`;
      delBtn.append(createIcon("close", 10));
      delBtn.addEventListener("click", async () => {
        try {
          currentUserTags = await api.removeWorkUserTag(work.uuid, ut);
          work.userTags = currentUserTags;
          renderTags();
          state.filterOptions = await api.getFilterOptions();
          syncFilterPanelUI();
        } catch (err) {
          alert(err instanceof Error ? err.message : "Không thể xóa tag.");
        }
      });

      pill.append(filterBtn, delBtn);
      tFrag.append(pill);
    }

    // Tag chính thức từ nguồn (bỏ trùng với tag tự thêm)
    const sourceTags = work.tags.filter((t) => !userTagLower.has(t.toLowerCase()));
    const visible = expanded ? sourceTags : sourceTags.slice(0, limit);
    for (const t of visible) {
      const isActive = selectedTagSet.has(t.toLowerCase());
      const btn = el("button", isActive ? "chip-btn active" : "chip-btn", t);
      btn.type = "button";
      btn.title = isActive ? `Bỏ lọc tag "${t}"` : `Lọc tác phẩm có tag "${t}"`;
      btn.addEventListener("click", () => void toggleTagFilter(t));
      tFrag.append(btn);
    }
    if (sourceTags.length > limit) {
      const moreBtn = el(
        "button",
        "tag-more-btn",
        expanded ? "Thu gọn" : `+${sourceTags.length - limit} nữa`
      );
      moreBtn.type = "button";
      moreBtn.addEventListener("click", () => {
        expanded = !expanded;
        renderTags();
      });
      tFrag.append(moreBtn);
    }

    if (currentUserTags.length === 0 && sourceTags.length === 0) {
      tFrag.append(el("span", "muted-text", "Chưa có tag nào."));
    }

    tagChips.replaceChildren(tFrag);
  };
  renderTags();

  const addTagForm = el("form", "inline-tag-form");
  const addTagInput = el("input", "input inline-tag-input");
  addTagInput.type = "text";
  addTagInput.placeholder = "Thêm tag tự đặt...";
  const addTagBtn = el("button", "btn btn-ghost btn-sm", "Thêm");
  addTagBtn.type = "submit";
  addTagForm.append(addTagInput, addTagBtn);
  addTagForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    const raw = addTagInput.value.trim();
    if (!raw) return;
    addTagBtn.disabled = true;
    try {
      const parts = raw
        .split(",")
        .map((s) => s.trim())
        .filter((s) => s.length > 0);
      for (const name of parts) {
        currentUserTags = await api.addWorkUserTag(work.uuid, name);
      }
      work.userTags = currentUserTags;
      addTagInput.value = "";
      renderTags();
      state.filterOptions = await api.getFilterOptions();
      syncFilterPanelUI();
    } catch (err) {
      alert(err instanceof Error ? err.message : "Không thể thêm tag.");
    } finally {
      addTagBtn.disabled = false;
    }
  });

  tagBlock.append(tagChips, addTagForm);
  side.append(tagBlock);

  // 3. Hệ máy đã chơi (chỉ Game — tick trực tiếp + thêm nhanh)
  if (work.category === "game") {
    const platBlock = el("section");
    platBlock.append(el("h2", "panel-block-title", "Hệ máy đã chơi"));

    const platContainer = el("div", "platform-checks");
    const renderPlatforms = () => {
      const playedMap = new Map<string, boolean>();
      const displayNames: string[] = [];
      const seen = new Set<string>();

      for (const p of work.platforms) {
        const key = p.name.toLowerCase();
        playedMap.set(key, p.played);
        if (!seen.has(key)) {
          seen.add(key);
          displayNames.push(p.name);
        }
      }
      for (const def of MANUAL_GAME_PLATFORMS) {
        const key = def.toLowerCase();
        if (!seen.has(key)) {
          seen.add(key);
          displayNames.push(def);
        }
      }

      const pFrag = document.createDocumentFragment();
      for (const name of displayNames) {
        const lbl = el("label", "checkbox-chip");
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = playedMap.get(name.toLowerCase()) === true;
        cb.addEventListener("change", async () => {
          cb.disabled = true;
          try {
            work.platforms = await api.toggleWorkPlatform(work.uuid, name, cb.checked);
            renderPlatforms();
          } catch (err) {
            cb.checked = !cb.checked;
            cb.disabled = false;
            alert(err instanceof Error ? err.message : "Không thể cập nhật hệ máy.");
          }
        });
        lbl.append(cb, el("span", undefined, name));
        pFrag.append(lbl);
      }
      platContainer.replaceChildren(pFrag);
    };
    renderPlatforms();

    const addPlatForm = el("form", "plat-add-form");
    const addPlatInput = el("input", "input");
    addPlatInput.type = "text";
    addPlatInput.placeholder = "Thêm hệ máy...";
    const addPlatBtn = el("button", "btn btn-ghost btn-sm", "Thêm");
    addPlatBtn.type = "submit";
    addPlatForm.append(addPlatInput, addPlatBtn);
    addPlatForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      const name = addPlatInput.value.trim();
      if (!name) return;
      addPlatBtn.disabled = true;
      try {
        work.platforms = await api.toggleWorkPlatform(work.uuid, name, true);
        addPlatInput.value = "";
        renderPlatforms();
      } catch (err) {
        alert(err instanceof Error ? err.message : "Không thể thêm hệ máy.");
      } finally {
        addPlatBtn.disabled = false;
      }
    });

    platBlock.append(platContainer, addPlatForm);
    side.append(platBlock);
  }

  // 4. Link cá nhân (xem / thêm / xóa nhanh, mở bằng trình duyệt mặc định)
  const linkBlock = el("section");
  linkBlock.append(el("h2", "panel-block-title", "Link cá nhân"));

  const linkListEl = el("div", "link-list");
  const linkErrEl = el("div", "link-error");
  linkErrEl.hidden = true;

  const renderLinks = () => {
    if (work.links.length === 0) {
      linkListEl.replaceChildren(el("div", "muted-text", "Chưa có link nào."));
      return;
    }
    const lFrag = document.createDocumentFragment();
    for (const item of work.links) {
      const row = el("div", "link-row");
      const openBtn = el("button", "link-open-btn");
      openBtn.type = "button";
      openBtn.title = item.url;
      openBtn.append(
        createIcon("externalLink", 12),
        el("span", "link-open-text", displayLinkLabel(item))
      );
      openBtn.addEventListener("click", async () => {
        linkErrEl.hidden = true;
        try {
          await api.openExternalURL(item.url);
        } catch (err) {
          linkErrEl.textContent =
            err instanceof Error ? err.message : "Không thể mở link.";
          linkErrEl.hidden = false;
        }
      });

      const delLinkBtn = el("button", "icon-btn");
      delLinkBtn.type = "button";
      delLinkBtn.title = "Xóa link";
      delLinkBtn.append(createIcon("close", 12));
      delLinkBtn.addEventListener("click", async () => {
        linkErrEl.hidden = true;
        delLinkBtn.disabled = true;
        try {
          work.links = await api.deleteWorkLink(work.uuid, item.uuid);
          renderLinks();
        } catch (err) {
          linkErrEl.textContent =
            err instanceof Error ? err.message : "Không thể xóa link.";
          linkErrEl.hidden = false;
          delLinkBtn.disabled = false;
        }
      });

      row.append(openBtn, delLinkBtn);
      lFrag.append(row);
    }
    linkListEl.replaceChildren(lFrag);
  };
  renderLinks();

  const linkForm = el("form", "link-add-form");
  const linkUrlInput = el("input", "input");
  linkUrlInput.type = "text";
  linkUrlInput.placeholder = "https://...";
  const linkAddRow = el("div", "link-add-row");
  const linkLabelInput = el("input", "input");
  linkLabelInput.type = "text";
  linkLabelInput.placeholder = "Tên hiển thị (vd: Link xem)";
  const linkAddBtn = el("button", "btn btn-ghost btn-sm", "Thêm");
  linkAddBtn.type = "submit";
  linkAddRow.append(linkLabelInput, linkAddBtn);
  linkForm.append(linkUrlInput, linkAddRow, linkErrEl);

  linkForm.addEventListener("submit", async (e) => {
    e.preventDefault();
    linkErrEl.hidden = true;
    const rawUrl = linkUrlInput.value.trim();
    if (!rawUrl) {
      linkErrEl.textContent = "Vui lòng dán đường dẫn http:// hoặc https://.";
      linkErrEl.hidden = false;
      linkUrlInput.focus();
      return;
    }
    linkAddBtn.disabled = true;
    try {
      work.links = await api.addWorkLink(work.uuid, linkLabelInput.value.trim(), rawUrl);
      linkUrlInput.value = "";
      linkLabelInput.value = "";
      renderLinks();
    } catch (err) {
      linkErrEl.textContent =
        err instanceof Error ? err.message : "Link không hợp lệ (chỉ nhận http/https).";
      linkErrEl.hidden = false;
    } finally {
      linkAddBtn.disabled = false;
    }
  });

  linkBlock.append(linkListEl, linkForm);
  side.append(linkBlock);

  // 5. Mốc thời gian
  const timeBlock = el("section");
  timeBlock.append(el("h2", "panel-block-title", "Mốc thời gian"));
  const timeKV = el("dl", "kv-list");
  const updatedDateDd = el("dd", "mono", formatLocalDate(work.updatedAt));
  timeKV.append(
    el("dt", undefined, "Ngày thêm"),
    el("dd", "mono", formatLocalDate(work.createdAt)),
    el("dt", undefined, "Cập nhật"),
    updatedDateDd
  );
  if (work.syncedAt) {
    timeKV.append(
      el("dt", undefined, "Đồng bộ nguồn"),
      el("dd", "mono", formatLocalDate(work.syncedAt))
    );
  }
  timeBlock.append(timeKV);
  side.append(timeBlock);

  // 6. Danh sách trường đã khóa (chỉ hiện với tác phẩm có nguồn và có ít nhất 1 trường bị sửa tay)
  if (work.source && work.lockedFields.length > 0) {
    const lockedBlock = el("section");
    const lockedTitleRow = el("div", "locked-section-head");
    lockedTitleRow.append(
      createIcon("lock", 12),
      el("h2", "panel-block-title", `Trường đã khóa (${work.lockedFields.length})`)
    );
    lockedBlock.append(lockedTitleRow);

    const lockedList = el("div", "locked-fields-list");
    for (const lf of work.lockedFields) {
      const row = el("div", "locked-field-row");
      const top = el("div", "locked-field-top");
      top.append(
        el("span", "locked-field-name", lockedFieldLabel(lf.field, work.category))
      );
      const undoBtn = el("button", "btn btn-ghost btn-xs");
      undoBtn.type = "button";
      undoBtn.title = "Mở khóa và quay về dữ liệu gốc của nguồn (chạy offline)";
      undoBtn.append(createIcon("undo", 11), el("span", undefined, "Hoàn tác"));
      undoBtn.addEventListener("click", async () => {
        undoBtn.disabled = true;
        try {
          await flushPendingNotes();
          const updated = await api.unlockWorkField(work.uuid, lf.field);
          state.selectedDetail = updated;
          await refreshLibrary(updated.uuid);
        } catch (err) {
          undoBtn.disabled = false;
          alert(err instanceof Error ? err.message : "Không thể hoàn tác trường về nguồn.");
        }
      });
      top.append(undoBtn);

      const preview = el("div", "locked-field-preview", `Gốc: ${lf.sourcePreview}`);
      preview.title = lf.sourcePreview;
      row.append(top, preview);
      lockedList.append(row);
    }
    lockedBlock.append(lockedList);
    side.append(lockedBlock);
  }

  // === Cột phải ===
  const main = el("div", "detail-main");

  // 1. Mô tả / Tóm tắt
  const descBlock = el("section");
  descBlock.append(
    el("h2", "panel-block-title", work.category === "game" ? "Mô tả" : "Tóm tắt")
  );
  if (work.description) {
    descBlock.append(el("p", "detail-description", work.description));
  } else {
    descBlock.append(el("p", "muted-text", "Chưa có mô tả cho tác phẩm này."));
  }
  main.append(descBlock);

  // 1b. Khối Tiến độ (bộ đếm tập/chương hoặc checklist Vol/DLC + gợi ý hoàn thành)
  main.append(buildProgressSection(work));

  // 1c. Khối Liên kết Series / Franchise (gợi ý nối tự động từ API + tác phẩm cùng nhóm)
  main.append(buildSeriesSection(work));

  // 2. Cùng Studio / Cùng tác giả
  if (work.sameCreatorWorks.length > 0) {
    const sameBlock = el("section");
    sameBlock.append(
      el(
        "h2",
        "panel-block-title",
        `${sameCreatorHeading(work.category)} (${work.sameCreatorWorks.length})`
      )
    );
    const list = el("div", "related-list");
    for (const rel of work.sameCreatorWorks) {
      const row = el("button", "related-row");
      row.type = "button";
      if (rel.coverFile) {
        const img = el("img", "related-thumb");
        img.src = coverUrl(rel.coverFile);
        img.alt = "";
        row.append(img);
      } else {
        const ph = el("div", "related-thumb-ph");
        ph.append(createIcon("image", 11));
        row.append(ph);
      }
      const info = el("div", "related-info");
      const subParts = [categoryLabel(rel.category)];
      if (rel.year) subParts.push(String(rel.year));
      subParts.push(statusLabel(rel.status, rel.category));
      info.append(
        el("div", "related-title", rel.title),
        el("div", "related-sub", subParts.join(" · "))
      );
      const dot = el("span", `status-dot status-dot-${rel.status}`);
      dot.title = statusLabel(rel.status, rel.category);
      row.append(info, dot);
      row.addEventListener("click", async () => {
        await flushPendingNotes();
        if (state.activeCategory !== "all" && state.activeCategory !== rel.category) {
          state.activeCategory = "all";
        }
        if (state.activeStatus !== "all" && state.activeStatus !== rel.status) {
          state.activeStatus = "all";
        }
        await refreshLibrary(rel.uuid);
      });
      list.append(row);
    }
    sameBlock.append(list);
    main.append(sameBlock);
  }

  // 2b. Khối "Gợi ý" (đặt dưới Cùng tác giả, chỉ tải khi bấm "Xem gợi ý")
  main.append(
    buildRecommendationsSection({
      work,
      onAdded: async (created) => {
        if (created.status === "completed" && hasIncompleteTrackableProgress(created)) {
          const choice = await promptCompleteProgressDetail(created);
          if (choice === "yes") {
            try {
              await api.markWorkProgressComplete(created.uuid);
            } catch (err) {
              alert(
                err instanceof Error
                  ? err.message
                  : "Đã thêm tác phẩm nhưng không đánh dấu tiến độ hết được."
              );
            }
          }
        }
        await refreshLibrary(work.uuid);
      },
      onOpenExternal: openExternalSafe,
    })
  );

  // 3. Ghi chú cá nhân (tự lưu sau khi ngừng gõ ~600ms hoặc khi rời ô)
  const notesBlock = el("section");
  const notesHeader = el("div", "notes-header");
  notesHeader.append(el("h2", "panel-block-title", "Ghi chú cá nhân"));
  const notesStatus = el("span", "notes-status");
  notesHeader.append(notesStatus);

  const notesArea = el("textarea", "notes-textarea");
  notesArea.value = work.notes;
  notesArea.placeholder = "Ghi chú riêng của bạn (tự lưu khi ngừng gõ)...";

  let savedNotes = work.notes;
  let notesTimer: number | undefined;
  let inFlightSave: Promise<void> | null = null;

  const saveNotesNow = async (): Promise<void> => {
    window.clearTimeout(notesTimer);
    if (inFlightSave) {
      await inFlightSave;
    }
    const current = notesArea.value;
    if (current === savedNotes) return;
    notesStatus.classList.remove("error");
    notesStatus.textContent = "Đang lưu...";
    const req = (async () => {
      try {
        const updatedAt = await api.updateWorkNotes(work.uuid, current);
        savedNotes = current;
        work.notes = current;
        work.updatedAt = updatedAt;
        updatedDateDd.textContent = formatLocalDate(updatedAt);
        notesStatus.textContent = "Đã lưu";
      } catch (err) {
        notesStatus.classList.add("error");
        notesStatus.textContent =
          err instanceof Error ? `Lỗi: ${err.message}` : "Không lưu được ghi chú";
      }
    })();
    inFlightSave = req;
    try {
      await req;
    } finally {
      if (inFlightSave === req) {
        inFlightSave = null;
      }
    }
  };

  const bindPendingNotesHandlers = () => {
    pendingNotesFlush = saveNotesNow;
    cancelPendingNotesTimer = () => {
      window.clearTimeout(notesTimer);
    };
  };
  bindPendingNotesHandlers();

  notesArea.addEventListener("input", () => {
    bindPendingNotesHandlers();
    window.clearTimeout(notesTimer);
    notesStatus.classList.remove("error");
    notesStatus.textContent = "Chưa lưu...";
    notesTimer = window.setTimeout(() => {
      void saveNotesNow();
    }, 600);
  });
  notesArea.addEventListener("blur", () => {
    void saveNotesNow();
  });

  notesBlock.append(notesHeader, notesArea);
  main.append(notesBlock);

  body.append(side, main);
  wrap.append(body);
  detailPaneEl.replaceChildren(wrap);
}

function buildProgressSection(work: WorkDetail): HTMLElement {
  const sec = el("section");
  const titleText = work.category === "game" ? "Tiến độ (DLC / Bản mở rộng)" : "Tiến độ";
  sec.append(el("h2", "panel-block-title", titleText));

  const box = el("div", "progress-box");

  // Banner gợi ý chuyển sang Đã hoàn thành khi vừa đạt đủ tiến độ (KHÔNG tự chuyển)
  if (state.suggestCompleteUUID === work.uuid && work.status !== "completed") {
    const banner = el("div", "complete-suggest-banner");
    const completedName = statusLabel("completed", work.category);
    banner.append(
      el("span", undefined, `Đã đủ tiến độ! Chuyển trạng thái sang "${completedName}"?`)
    );
    const actions = el("div", "complete-suggest-actions");
    const dismissBtn = el("button", "btn btn-ghost btn-sm", "Để sau");
    dismissBtn.type = "button";
    dismissBtn.addEventListener("click", async () => {
      await flushPendingNotes();
      state.suggestCompleteUUID = null;
      renderDetailPane();
    });
    const acceptBtn = el("button", "btn btn-primary btn-sm", `Chuyển sang ${completedName}`);
    acceptBtn.type = "button";
    acceptBtn.addEventListener("click", async () => {
      acceptBtn.disabled = true;
      try {
        await flushPendingNotes();
        const updated = await api.updateWorkStatus(work.uuid, "completed");
        state.suggestCompleteUUID = null;
        state.selectedDetail = updated;
        await refreshLibrary(updated.uuid);
      } catch (err) {
        acceptBtn.disabled = false;
        alert(err instanceof Error ? err.message : "Không đổi được trạng thái.");
      }
    });
    actions.append(dismissBtn, acceptBtn);
    banner.append(actions);
    box.append(banner);
  }

  // 1. Game: chỉ dùng Checklist DLC / bản mở rộng
  if (work.category === "game") {
    const total = work.parts.length;
    const doneCount = work.parts.filter((p) => p.done).length;

    if (total > 0) {
      const pct = Math.round((doneCount / total) * 100);
      const head = el("div", "progress-head-row");
      head.append(
        el("span", "progress-summary-text", `${doneCount} / ${total} DLC`),
        el("span", "progress-summary-text muted-text", `${pct}%`)
      );
      const track = el("div", "progress-bar-track");
      const fill = el("div", "progress-bar-fill");
      fill.style.width = `${pct}%`;
      track.append(fill);
      box.append(head, track);
    } else {
      box.append(el("div", "muted-text", "Chưa có DLC / bản mở rộng."));
    }

    if (total > 0) {
      const list = el("div", "dlc-list");
      for (const part of work.parts) {
        const row = el("div", part.done ? "dlc-row done" : "dlc-row");
        const lbl = el("label", "dlc-check");
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = part.done;
        cb.addEventListener("change", async () => {
          cb.disabled = true;
          try {
            await flushPendingNotes();
            const res = await api.toggleWorkPart(work.uuid, part.uuid, cb.checked);
            state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
            state.selectedDetail = res.detail;
            await refreshLibrary(work.uuid);
          } catch (err) {
            cb.checked = !cb.checked;
            cb.disabled = false;
            alert(err instanceof Error ? err.message : "Không cập nhật được DLC.");
          }
        });
        lbl.append(cb, el("span", "dlc-label-text", part.label));
        row.append(lbl);

        if (!part.done) {
          const hideBtn = el("button", "icon-btn");
          hideBtn.type = "button";
          hideBtn.title = part.sourcePartId
            ? "Ẩn mục thừa này (làm mới sẽ không tự thêm lại)"
            : "Xóa mục này";
          hideBtn.append(createIcon("close", 12));
          hideBtn.addEventListener("click", async () => {
            hideBtn.disabled = true;
            try {
              await flushPendingNotes();
              const updated = await api.removeWorkPart(work.uuid, part.uuid);
              state.selectedDetail = updated;
              await refreshLibrary(work.uuid);
            } catch (err) {
              hideBtn.disabled = false;
              alert(err instanceof Error ? err.message : "Không ẩn được mục này.");
            }
          });
          row.append(hideBtn);
        }
        list.append(row);
      }
      box.append(list);
    }

    const addForm = el("form", "dlc-add-form");
    const addInput = el("input", "input");
    addInput.type = "text";
    addInput.placeholder = "Thêm DLC / bản mở rộng...";
    const addBtn = el("button", "btn btn-ghost btn-sm", "Thêm");
    addBtn.type = "submit";
    addForm.append(addInput, addBtn);
    addForm.addEventListener("submit", async (e) => {
      e.preventDefault();
      const label = addInput.value.trim();
      if (!label) return;
      addBtn.disabled = true;
      try {
        await flushPendingNotes();
        const updated = await api.addWorkPart(work.uuid, label);
        state.selectedDetail = updated;
        await refreshLibrary(work.uuid);
      } catch (err) {
        addBtn.disabled = false;
        alert(err instanceof Error ? err.message : "Không thêm được DLC.");
      }
    });
    box.append(addForm);
    sec.append(box);
    return sec;
  }

  // 2. Manga / Novel: Tách riêng 2 mục độc lập — (A) Chương (đã đọc / tổng số chap) và (B) Checklist Vol
  if (work.category === "manga" || work.category === "novel") {
    // --- (A) Tiến độ Chương (điền được cả số đã đọc lẫn tổng số chap ngay tại chỗ) ---
    const chapSec = el("div", "progress-subblock");
    chapSec.append(el("div", "progress-sub-label", "Chương (đã đọc / tổng số chap)"));

    const maxChap = work.chapters && work.chapters > 0 ? work.chapters : null;
    const chapControls = el("div", "counter-controls");
    const minusBtn = el("button", "btn btn-ghost btn-sm", "-1");
    minusBtn.type = "button";
    minusBtn.disabled = work.progress <= 0;

    const numInput = el("input", "input input-mono counter-input");
    numInput.type = "number";
    numInput.min = "0";
    if (maxChap) numInput.max = String(maxChap);
    numInput.value = String(work.progress);
    numInput.title = "Số chương đã đọc (nhấn Enter để lưu)";

    const totalChapInput = el("input", "input input-mono counter-input");
    totalChapInput.type = "number";
    totalChapInput.min = "0";
    totalChapInput.max = "99999";
    totalChapInput.placeholder = "Tổng";
    totalChapInput.value = maxChap ? String(maxChap) : "";
    totalChapInput.title = "Tổng số chap (nhấn Enter để lưu, để trống để xóa)";

    let chapBusy = false;
    let plusBtn: HTMLButtonElement | null = null;
    let readAllBtn: HTMLButtonElement | null = null;
    const setChapBusy = (busy: boolean) => {
      chapBusy = busy;
      minusBtn.disabled = busy || work.progress <= 0;
      numInput.disabled = busy;
      totalChapInput.disabled = busy;
      if (plusBtn) plusBtn.disabled = busy;
      if (readAllBtn) readAllBtn.disabled = busy || (maxChap !== null && work.progress >= maxChap);
    };

    const applyChapter = async (nextVal: number) => {
      if (chapBusy) return;
      const clamped = Math.max(0, nextVal);
      setChapBusy(true);
      try {
        await flushPendingNotes();
        const res = await api.setWorkProgress(work.uuid, clamped, "chapter");
        state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
        state.selectedDetail = res.detail;
        await refreshLibrary(work.uuid);
      } catch (err) {
        numInput.value = String(work.progress);
        setChapBusy(false);
        alert(err instanceof Error ? err.message : "Không cập nhật được số chương.");
      }
    };

    const applyTotalChapters = async () => {
      if (chapBusy) return;
      const raw = totalChapInput.value.trim();
      const parsed = raw === "" ? 0 : Number.parseInt(raw, 10);
      if (Number.isNaN(parsed) || parsed < 0) {
        totalChapInput.value = maxChap ? String(maxChap) : "";
        return;
      }
      if (parsed === (maxChap ?? 0)) return;
      setChapBusy(true);
      try {
        await flushPendingNotes();
        const res = await api.setWorkTotalChapters(work.uuid, parsed);
        state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
        state.selectedDetail = res.detail;
        await refreshLibrary(work.uuid);
      } catch (err) {
        totalChapInput.value = maxChap ? String(maxChap) : "";
        setChapBusy(false);
        alert(err instanceof Error ? err.message : "Không cập nhật được tổng số chap.");
      }
    };

    const submitChapInput = () => {
      const parsed = Number.parseInt(numInput.value, 10);
      if (Number.isNaN(parsed)) {
        numInput.value = String(work.progress);
        return;
      }
      if (parsed === work.progress && work.unit === "chapter") return;
      void applyChapter(parsed);
    };

    minusBtn.addEventListener("click", () => void applyChapter(work.progress - 1));
    numInput.addEventListener("change", submitChapInput);
    numInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        numInput.blur();
      }
    });

    totalChapInput.addEventListener("change", () => void applyTotalChapters());
    totalChapInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        totalChapInput.blur();
      }
    });

    chapControls.append(
      minusBtn,
      numInput,
      el("span", "counter-total-text", "/"),
      totalChapInput,
      el("span", "counter-total-text", "chương")
    );

    if (!maxChap || work.progress < maxChap) {
      plusBtn = el("button", "btn btn-primary btn-sm", "+1");
      plusBtn.type = "button";
      plusBtn.addEventListener("click", () => void applyChapter(work.progress + 1));
      chapControls.append(plusBtn);
    }
    if (maxChap) {
      readAllBtn = el("button", "btn btn-ghost btn-sm", "Đọc hết");
      readAllBtn.type = "button";
      readAllBtn.disabled = work.progress >= maxChap;
      readAllBtn.title = `Đặt số chương đã đọc thành ${maxChap}/${maxChap}`;
      readAllBtn.addEventListener("click", () => void applyChapter(maxChap));
      chapControls.append(readAllBtn);
    }
    chapSec.append(chapControls);
    box.append(chapSec);

    // --- (B) Checklist Vol (tách riêng hoàn toàn khỏi số chương) ---
    const volSec = el("div", "progress-subblock progress-subblock-sep");
    if (work.parts.length > 0) {
      const totalVol = work.parts.length;
      const doneVol = work.parts.filter((p) => p.done).length;
      const mainParts = work.parts.filter((p) => isMainVolumePart(work.category, p));
      const allMainDone = mainParts.length === 0 || mainParts.every((p) => p.done);
      const pct = Math.round((doneVol / totalVol) * 100);
      const head = el("div", "progress-head-row");
      head.append(el("span", "progress-summary-text", `Vol: ${doneVol} / ${totalVol} vol`));

      const headRight = el("div", "vol-head-right");
      const volActions = el("div", "vol-head-actions");

      const tickAllBtn = el("button", "btn btn-ghost btn-xs", "Tick tất cả");
      tickAllBtn.type = "button";
      tickAllBtn.disabled = allMainDone;
      tickAllBtn.title = "Đánh dấu tất cả tập chính (không gồm ngoại truyện)";
      tickAllBtn.addEventListener("click", async () => {
        tickAllBtn.disabled = true;
        try {
          await flushPendingNotes();
          const res = await api.setAllMainVolumesDone(work.uuid, true);
          state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
          state.selectedDetail = res.detail;
          await refreshLibrary(work.uuid);
        } catch (err) {
          tickAllBtn.disabled = false;
          alert(err instanceof Error ? err.message : "Không thể đánh dấu tất cả Vol.");
        }
      });

      const untickAllBtn = el("button", "btn btn-ghost btn-xs", "Bỏ tick tất cả");
      untickAllBtn.type = "button";
      untickAllBtn.disabled = doneVol === 0;
      untickAllBtn.title = "Bỏ đánh dấu toàn bộ checklist Vol";
      untickAllBtn.addEventListener("click", () => {
        openConfirmActionModal({
          title: "Xác nhận bỏ tick tất cả",
          message: `Bạn có chắc muốn bỏ đánh dấu toàn bộ ${doneVol} tập Vol đã tick của "${work.title}"?`,
          confirmLabel: "Bỏ tick tất cả",
          confirmDanger: true,
          onConfirm: async () => {
            await flushPendingNotes();
            const res = await api.setAllMainVolumesDone(work.uuid, false);
            state.suggestCompleteUUID = null;
            state.selectedDetail = res.detail;
            await refreshLibrary(work.uuid);
          },
        });
      });

      volActions.append(tickAllBtn, untickAllBtn);
      headRight.append(volActions, el("span", "progress-summary-text muted-text", `${pct}%`));
      head.append(headRight);

      const track = el("div", "progress-bar-track");
      const fill = el("div", "progress-bar-fill");
      fill.style.width = `${pct}%`;
      track.append(fill);
      volSec.append(head, track);

      const grid = el("div", "vol-grid");
      for (const part of work.parts) {
        const lbl = el("label", part.done ? "vol-item done" : "vol-item");
        lbl.title = part.tooltip
          ? `${part.tooltip} (Chuột phải: Đánh dấu đến đây)`
          : `${part.label} (Chuột phải: Đánh dấu đến đây)`;
        lbl.addEventListener("contextmenu", (e) => {
          e.preventDefault();
          e.stopPropagation();
          openVolPartContextMenu(e.clientX, e.clientY, part.label, async () => {
            try {
              await flushPendingNotes();
              const res = await api.markVolumesUpTo(work.uuid, part.uuid);
              state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
              state.selectedDetail = res.detail;
              await refreshLibrary(work.uuid);
            } catch (err) {
              alert(err instanceof Error ? err.message : "Không thể đánh dấu đến Vol này.");
            }
          });
        });
        const cb = el("input");
        cb.type = "checkbox";
        cb.checked = part.done;
        cb.addEventListener("change", async () => {
          cb.disabled = true;
          try {
            await flushPendingNotes();
            const res = await api.toggleWorkPart(work.uuid, part.uuid, cb.checked);
            state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
            state.selectedDetail = res.detail;
            await refreshLibrary(work.uuid);
          } catch (err) {
            cb.checked = !cb.checked;
            cb.disabled = false;
            alert(err instanceof Error ? err.message : "Không cập nhật được Vol.");
          }
        });
        lbl.append(cb, el("span", "vol-item-label", part.label));
        grid.append(lbl);
      }
      volSec.append(grid);
    } else {
      volSec.append(el("div", "progress-sub-label", "Checklist Vol"));
      const volForm = el("form", "vol-setup-form");
      volForm.append(el("span", "vol-setup-label", "Tổng số vol:"));
      const volInput = el("input", "input input-mono vol-setup-input");
      volInput.type = "number";
      volInput.min = "1";
      volInput.max = "5000";
      volInput.placeholder = "Nhập số vol";
      const volBtn = el("button", "btn btn-ghost btn-sm", "Tạo checklist Vol");
      volBtn.type = "submit";
      volForm.append(volInput, volBtn);
      volForm.addEventListener("submit", async (e) => {
        e.preventDefault();
        const n = Number.parseInt(volInput.value, 10);
        if (Number.isNaN(n) || n <= 0) {
          volInput.focus();
          return;
        }
        volBtn.disabled = true;
        try {
          await flushPendingNotes();
          const res = await api.setWorkTotalVolumes(work.uuid, n);
          state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
          state.selectedDetail = res.detail;
          await refreshLibrary(work.uuid);
        } catch (err) {
          volBtn.disabled = false;
          alert(err instanceof Error ? err.message : "Không tạo được checklist Vol.");
        }
      });
      volSec.append(volForm);
    }
    box.append(volSec);
    sec.append(box);
    return sec;
  }

  // 3. Anime: Bộ đếm số tập
  if (work.total && work.total > 0) {
    const pct = Math.min(100, Math.round((work.progress / work.total) * 100));
    const head = el("div", "progress-head-row");
    head.append(
      el("span", "progress-summary-text", `${work.progress} / ${work.total} tập`),
      el("span", "progress-summary-text muted-text", `${pct}%`)
    );
    const track = el("div", "progress-bar-track");
    const fill = el("div", "progress-bar-fill");
    fill.style.width = `${pct}%`;
    track.append(fill);
    box.append(head, track);
  }

  const controls = el("div", "counter-controls");
  const minusBtn = el("button", "btn btn-ghost btn-sm", "-1");
  minusBtn.type = "button";
  minusBtn.disabled = work.progress <= 0;

  const numInput = el("input", "input input-mono counter-input");
  numInput.type = "number";
  numInput.min = "0";
  if (work.total && work.total > 0) numInput.max = String(work.total);
  numInput.value = String(work.progress);

  let epBusy = false;
  let epPlusBtn: HTMLButtonElement | null = null;
  const setEpBusy = (busy: boolean) => {
    epBusy = busy;
    minusBtn.disabled = busy || work.progress <= 0;
    numInput.disabled = busy;
    if (epPlusBtn) epPlusBtn.disabled = busy;
  };

  const applyCounter = async (nextVal: number) => {
    if (epBusy) return;
    const clamped = Math.max(0, nextVal);
    setEpBusy(true);
    try {
      await flushPendingNotes();
      const res = await api.setWorkProgress(work.uuid, clamped, "episode");
      state.suggestCompleteUUID = res.suggestComplete ? work.uuid : null;
      state.selectedDetail = res.detail;
      await refreshLibrary(work.uuid);
    } catch (err) {
      numInput.value = String(work.progress);
      setEpBusy(false);
      alert(err instanceof Error ? err.message : "Không cập nhật được tiến độ.");
    }
  };

  const submitAnimeInput = () => {
    const parsed = Number.parseInt(numInput.value, 10);
    if (Number.isNaN(parsed)) {
      numInput.value = String(work.progress);
      return;
    }
    if (parsed === work.progress) return;
    void applyCounter(parsed);
  };

  minusBtn.addEventListener("click", () => void applyCounter(work.progress - 1));
  numInput.addEventListener("change", submitAnimeInput);
  numInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      numInput.blur();
    }
  });

  controls.append(
    minusBtn,
    numInput,
    el("span", "counter-total-text", work.total && work.total > 0 ? `/ ${work.total} tập` : "tập")
  );

  const canPlus = !(work.total && work.total > 0 && work.progress >= work.total);
  if (canPlus) {
    epPlusBtn = el("button", "btn btn-primary btn-sm", "+1");
    epPlusBtn.type = "button";
    epPlusBtn.addEventListener("click", () => void applyCounter(work.progress + 1));
    controls.append(epPlusBtn);
  }

  box.append(controls);
  sec.append(box);
  return sec;
}

function buildSeriesSection(work: WorkDetail): HTMLElement {
  const sec = el("section");

  const head = el("div", "series-head-row");
  const titleText = work.series
    ? `Series / Franchise · ${work.series.name}`
    : "Series / Franchise";
  head.append(el("h2", "panel-block-title", titleText));

  const headActions = el("div", "series-head-actions");
  if (work.series) {
    const filterBtn = el("button", "btn btn-ghost btn-sm", "Lọc nhóm");
    filterBtn.type = "button";
    filterBtn.addEventListener("click", async () => {
      await flushPendingNotes();
      state.filters.seriesUuid = work.series!.uuid;
      state.activeCategory = "all";
      state.activeStatus = "all";
      syncFilterPanelUI();
      await refreshLibrary(work.uuid);
    });

    const manageBtn = el("button", "btn btn-ghost btn-sm", "Quản lý");
    manageBtn.type = "button";
    manageBtn.addEventListener("click", async () => {
      await flushPendingNotes();
      openSeriesModal({
        contextWork: work,
        onChanged: async () => {
          await refreshLibrary(work.uuid);
        },
      });
    });

    const leaveBtn = el("button", "btn btn-ghost btn-sm", "Gỡ");
    leaveBtn.type = "button";
    leaveBtn.title = "Gỡ tác phẩm này khỏi Series";
    leaveBtn.addEventListener("click", async () => {
      leaveBtn.disabled = true;
      try {
        await flushPendingNotes();
        await api.removeWorkFromSeries(work.series!.uuid, work.uuid);
        await refreshLibrary(work.uuid);
      } catch (err) {
        leaveBtn.disabled = false;
        alert(err instanceof Error ? err.message : "Không gỡ được khỏi Series.");
      }
    });

    headActions.append(filterBtn, manageBtn, leaveBtn);
  }
  head.append(headActions);
  sec.append(head);

  // Banner gợi ý nối từ relations của API (chỉ có hiệu lực khi người dùng bấm xác nhận)
  if (work.seriesSuggestions.length > 0) {
    const sBox = el("div", "series-suggest-box");
    sBox.append(el("div", "series-suggest-title", "Gợi ý nối Series từ nguồn dữ liệu:"));
    for (const sg of work.seriesSuggestions) {
      const row = el("div", "series-suggest-row");
      const info = el("div", "series-suggest-info");
      info.append(
        el("span", "series-role-badge", sg.relationLabel),
        el("strong", undefined, sg.targetWork.title),
        el("span", "muted-text", ` (${categoryLabel(sg.targetWork.category)})`)
      );
      const acceptBtn = el("button", "btn btn-primary btn-sm");
      acceptBtn.type = "button";
      acceptBtn.textContent = sg.targetSeriesName
        ? `Nối vào "${sg.targetSeriesName}"`
        : "Nối vào Series";
      acceptBtn.addEventListener("click", async () => {
        acceptBtn.disabled = true;
        acceptBtn.textContent = "Đang nối...";
        try {
          await flushPendingNotes();
          await api.acceptSeriesSuggestion(work.uuid, sg.targetWork.uuid, sg.relationLabel);
          await refreshLibrary(work.uuid);
        } catch (err) {
          acceptBtn.disabled = false;
          acceptBtn.textContent = "Nối vào Series";
          alert(err instanceof Error ? err.message : "Không nối được Series.");
        }
      });
      row.append(info, acceptBtn);
      sBox.append(row);
    }
    sec.append(sBox);
  }

  // Danh sách các tác phẩm cùng nhóm Series
  if (work.series && work.series.members.length > 0) {
    const list = el("div", "related-list");
    for (const m of work.series.members) {
      const isCurrent = m.work.uuid === work.uuid;
      const row = el("button", isCurrent ? "related-row is-current" : "related-row");
      row.type = "button";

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
      const titleRow = el("div", "related-title");
      if (m.role) {
        titleRow.append(el("span", "series-role-badge", m.role));
      }
      titleRow.append(document.createTextNode(m.work.title));

      const subParts = [categoryLabel(m.work.category)];
      if (m.work.year) subParts.push(String(m.work.year));
      subParts.push(statusLabel(m.work.status, m.work.category));
      if (isCurrent) subParts.push("Đang xem");

      info.append(titleRow, el("div", "related-sub", subParts.join(" · ")));

      const dot = el("span", `status-dot status-dot-${m.work.status}`);
      dot.title = statusLabel(m.work.status, m.work.category);
      row.append(info, dot);

      if (!isCurrent) {
        row.addEventListener("click", async () => {
          await flushPendingNotes();
          if (state.activeCategory !== "all" && state.activeCategory !== m.work.category) {
            state.activeCategory = "all";
          }
          if (state.activeStatus !== "all" && state.activeStatus !== m.work.status) {
            state.activeStatus = "all";
          }
          await refreshLibrary(m.work.uuid);
          pushNavSnapshot();
        });
      }
      list.append(row);
    }
    sec.append(list);
  } else {
    const emptyRow = el("div", "series-empty-row");
    emptyRow.append(el("span", "muted-text", "Chưa thuộc nhóm Series nào."));
    const addBtn = el("button", "btn btn-ghost btn-sm", "Thêm vào Series");
    addBtn.type = "button";
    addBtn.addEventListener("click", async () => {
      await flushPendingNotes();
      openSeriesModal({
        contextWork: work,
        onChanged: async () => {
          await refreshLibrary(work.uuid);
        },
      });
    });
    emptyRow.append(addBtn);
    sec.append(emptyRow);
  }

  return sec;
}

async function selectWork(uuid: string, skipHistory = false): Promise<void> {
  state.selectedUUID = uuid;
  state.suggestCompleteUUID = null;
  renderMasterList();
  if (!skipHistory) {
    pushNavSnapshot();
  }
  try {
    const detail = await api.getWorkDetail(uuid);
    if (state.selectedUUID === uuid) {
      state.selectedDetail = detail;
      renderDetailPane();
    }
  } catch (err) {
    if (state.selectedUUID !== uuid) return;
    state.selectedDetail = null;
    clearPendingNotesState();
    detailPaneEl.replaceChildren(
      el(
        "div",
        "inline-error",
        err instanceof Error ? err.message : "Không thể tải chi tiết tác phẩm."
      )
    );
  }
}

async function refreshLibrary(preferUUID?: string): Promise<void> {
  const mySeq = ++refreshSeq;
  window.clearTimeout(keyNavSelectTimer);
  state.errorMessage = "";
  try {
    const [counts, works, filterOptions] = await Promise.all([
      api.getCounts(state.activeCategory),
      api.queryWorks({
        category: state.activeCategory,
        status: state.activeStatus,
        query: state.searchQuery,
        source: state.filters.source,
        manualOnly: state.filters.manualOnly,
        hasLockedFields: state.filters.hasLockedFields,
        missingCover: state.filters.missingCover,
        releaseStatus: state.filters.releaseStatus,
        year: state.filters.year,
        platform: state.filters.platform,
        seriesUuid: state.filters.seriesUuid,
        creator: state.filters.creator,
        tags: state.filters.tags,
        sortBy: state.sortBy,
      }),
      api.getFilterOptions(),
    ]);
    if (mySeq !== refreshSeq) return;

    state.counts = counts;
    state.works = works;
    state.filterOptions = filterOptions;

    const target = preferUUID ?? state.selectedUUID;
    const exists = target && works.some((w) => w.uuid === target);
    if (exists && target) {
      state.selectedUUID = target;
    } else if (works.length > 0) {
      state.selectedUUID = works[0].uuid;
    } else {
      state.selectedUUID = null;
      state.selectedDetail = null;
    }

    renderSidebar();
    renderStatusTabs();
    renderActiveView();
    syncFilterPanelUI();

    if (state.viewMode === "details") {
      const detailUUID = state.selectedUUID;
      if (detailUUID) {
        const detail = await api.getWorkDetail(detailUUID);
        if (mySeq !== refreshSeq || state.selectedUUID !== detailUUID || state.viewMode !== "details") {
          return;
        }
        state.selectedDetail = detail;
      }
      renderDetailPane();
    } else {
      state.selectedDetail = null;
    }
  } catch (err) {
    if (mySeq !== refreshSeq) return;
    state.errorMessage =
      err instanceof Error ? err.message : "Không thể tải dữ liệu thư viện.";
    renderSidebar();
    renderStatusTabs();
    renderActiveView();
    syncFilterPanelUI();
    if (state.viewMode === "details") {
      renderDetailPane();
    }
  }
}

async function init(): Promise<void> {
  const root = document.getElementById("app");
  if (!root) return;

  // Áp dụng nhanh theme/accent/font lưu tạm trước khi tải config.json để tránh chớp màu hoặc giật font.
  try {
    const cachedTheme = window.localStorage.getItem("mv_theme") === "light" ? "light" : "dark";
    const cachedAccent = normalizeAccentHex(window.localStorage.getItem("mv_accent"));
    applyAppearance(cachedTheme, cachedAccent);
    applyUIFont(window.localStorage.getItem("mv_ui_font"));
  } catch {
    applyAppearance("dark", DEFAULT_ACCENT_HEX);
    applyUIFont(DEFAULT_UI_FONT);
  }

  buildShell(root);

  // Khi người dùng bấm đóng cửa sổ: lưu ngay ghi chú cá nhân đang gõ dở rồi báo Go đóng cửa sổ.
  api.onBeforeClose(() => {
    void (async () => {
      try {
        await flushPendingNotes();
      } finally {
        try {
          await api.confirmReadyToClose();
        } catch {
          // Backend có sẵn hẹn giờ dự phòng nên sẽ không bị treo.
        }
      }
    })();
  });
  window.addEventListener("beforeunload", () => {
    void flushPendingNotes();
  });

  try {
    const [info, settings] = await Promise.all([api.getAppInfo(), api.getSettings()]);
    state.version = info.version;
    versionBadgeEl.textContent = `v${info.version}`;
    applyAppearance(
      settings.theme === "light" ? "light" : "dark",
      normalizeAccentHex(settings.accent)
    );
    applyUIFont(settings.uiFont);
    renderAutoBackupAlert(settings.lastAutoBackupError, settings.lastAutoBackupErrorAt);
  } catch {
    // Tiếp tục thử tải thư viện để báo lỗi rõ ràng nếu thiếu cầu nối Wails.
  }

  await refreshLibrary();
  initNavHistory();

  // Kiểm tra bản mới âm thầm ở nền sau khi giao diện đã sẵn sàng (chỉ hiện thông báo nhẹ, không tự cài).
  window.setTimeout(() => {
    void checkForUpdateSilently();
  }, 1200);
}

void init();
