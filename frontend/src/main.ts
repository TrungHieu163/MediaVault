import "./styles/tokens.css";
import "./styles/layout.css";
import "./styles/components.css";

import {
  api,
  CATEGORIES,
  Category,
  CategoryFilter,
  categoryLabel,
  CountsSummary,
  coverUrl,
  creatorLabel,
  formatLocalDate,
  formatTotalLabel,
  sameCreatorHeading,
  sourceLabel,
  STATUS_IDS,
  StatusFilter,
  statusLabel,
  WorkDetail,
  WorkStatus,
  WorkSummary,
  yearLabel,
} from "./api/client";
import { openManualAddModal } from "./ui/addModal";
import { createIcon, el } from "./ui/dom";

interface AppState {
  version: string;
  activeCategory: CategoryFilter;
  activeStatus: StatusFilter;
  activeCreator: string;
  works: WorkSummary[];
  selectedUUID: string | null;
  selectedDetail: WorkDetail | null;
  counts: CountsSummary;
  errorMessage: string;
}

const state: AppState = {
  version: "0.1.0",
  activeCategory: "all",
  activeStatus: "all",
  activeCreator: "",
  works: [],
  selectedUUID: null,
  selectedDetail: null,
  counts: {
    total: 0,
    byCategory: { game: 0, anime: 0, manga: 0, novel: 0 },
    byStatus: { active: 0, completed: 0, planned: 0, dropped: 0 },
    statusAll: 0,
  },
  errorMessage: "",
};

let versionBadgeEl: HTMLElement;
let sidebarNavEl: HTMLElement;
let statusTabsEl: HTMLElement;
let masterListEl: HTMLElement;
let detailPaneEl: HTMLElement;

function buildShell(root: HTMLElement): void {
  const shell = el("div", "shell");

  // 1. Toolbar trên cùng (42px)
  const toolbar = el("header", "toolbar");
  const brand = el("div", "brand");
  versionBadgeEl = el("span", "brand-version", `v${state.version}`);
  brand.append(
    el("span", "brand-mark", "MV"),
    el("span", "brand-name", "MediaVault"),
    versionBadgeEl
  );

  const actions = el("div", "toolbar-actions");
  const addBtn = el("button", "btn btn-primary");
  addBtn.type = "button";
  addBtn.append(createIcon("plus", 14), el("span", undefined, "Thêm"));
  addBtn.addEventListener("click", openAddDialog);
  actions.append(addBtn);

  toolbar.append(brand, actions);

  // 2. Thân ứng dụng: Sidebar trái (168px) + Vùng giữa
  const workspace = el("div", "workspace");

  const sidebar = el("aside", "sidebar");
  sidebarNavEl = el("nav");
  sidebar.append(sidebarNavEl);

  const center = el("div", "center-region");
  statusTabsEl = el("div", "status-tabs");

  const detailsLayout = el("div", "details-layout");
  masterListEl = el("section", "master-list");
  detailPaneEl = el("main", "detail-pane");
  detailsLayout.append(masterListEl, detailPaneEl);

  center.append(statusTabsEl, detailsLayout);
  workspace.append(sidebar, center);
  shell.append(toolbar, workspace);
  root.replaceChildren(shell);
}

function openAddDialog(): void {
  const defaultCategory: Category =
    state.activeCategory === "all" ? "game" : state.activeCategory;
  const defaultStatus: WorkStatus =
    state.activeStatus === "all" ? "active" : state.activeStatus;

  openManualAddModal({
    defaultCategory,
    defaultStatus,
    onCreated: async (created) => {
      // Nếu đang lọc ở mục/trạng thái/tác giả khác với tác phẩm vừa tạo, mở đúng ngữ cảnh để thấy ngay.
      state.activeCreator = "";
      if (state.activeCategory !== "all" && state.activeCategory !== created.category) {
        state.activeCategory = created.category;
      }
      if (state.activeStatus !== "all" && state.activeStatus !== created.status) {
        state.activeStatus = created.status;
      }
      state.selectedUUID = created.uuid;
      state.selectedDetail = created;
      await refreshLibrary(created.uuid);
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
    btn.addEventListener("click", () => {
      if (state.activeCategory === item.id) return;
      state.activeCategory = item.id;
      void refreshLibrary();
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
    btn.addEventListener("click", () => {
      if (state.activeStatus === tab.id) return;
      state.activeStatus = tab.id;
      void refreshLibrary();
    });
    frag.append(btn);
  }

  statusTabsEl.replaceChildren(frag);
}

function renderMasterList(): void {
  if (state.errorMessage) {
    masterListEl.replaceChildren(el("div", "inline-error", state.errorMessage));
    return;
  }

  const frag = document.createDocumentFragment();

  if (state.activeCreator) {
    const bar = el("div", "active-filter-bar");
    const txt = el("span", "active-filter-text", `Đang lọc: ${state.activeCreator}`);
    txt.title = state.activeCreator;
    const clearBtn = el("button", "active-filter-clear", "Bỏ lọc");
    clearBtn.type = "button";
    clearBtn.addEventListener("click", () => {
      state.activeCreator = "";
      void refreshLibrary();
    });
    bar.append(txt, clearBtn);
    frag.append(bar);
  }

  if (state.works.length === 0) {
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
    const totalText = formatTotalLabel(item.total, item.unit, item.category);
    if (totalText) subParts.push(totalText);
    else if (item.year) subParts.push(String(item.year));
    subParts.push(sourceLabel(item.source));
    info.append(
      el("div", "master-row-title", item.title),
      el("div", "master-row-sub", subParts.join(" · "))
    );

    const dot = el("span", `status-dot status-dot-${item.status}`);
    dot.title = statusLabel(item.status, item.category);

    row.append(info, dot);
    row.addEventListener("click", () => {
      if (state.selectedUUID === item.uuid) return;
      void selectWork(item.uuid);
    });
    frag.append(row);
  }

  masterListEl.replaceChildren(frag);
}

function renderDetailPane(): void {
  const work = state.selectedDetail;
  if (!work) {
    const empty = el("div", "empty-state");
    if (state.counts.total === 0) {
      empty.append(
        el("p", "empty-state-title", "Chưa có tác phẩm nào trong MediaVault"),
        el(
          "p",
          "empty-state-desc",
          "Nhấn nút \"+ Thêm\" ở góc trên phải để nhập tay Game, Anime, Manga hoặc Novel (hỗ trợ dán ảnh bìa trực tiếp bằng Ctrl+V)."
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

  // Phần đầu phẳng: bìa 130x195 + metadata 1 dòng + tiêu đề 20px + tên phụ + trạng thái
  const header = el("div", "detail-header");

  if (work.coverFile) {
    const cover = el("img", "detail-cover");
    cover.src = coverUrl(work.coverFile);
    cover.alt = work.title;
    header.append(cover);
  } else {
    const ph = el("div", "detail-cover-placeholder");
    ph.append(createIcon("image", 22), el("span", undefined, "Chưa có ảnh bìa"));
    header.append(ph);
  }

  const headInfo = el("div", "detail-head-info");
  const metaParts = [categoryLabel(work.category)];
  if (work.year) metaParts.push(String(work.year));
  metaParts.push(
    work.source && work.sourceId
      ? `${sourceLabel(work.source)} #${work.sourceId}`
      : sourceLabel(work.source)
  );
  headInfo.append(
    el("div", "detail-meta-line", metaParts.join(" · ")),
    el("h1", "detail-title", work.title)
  );

  if (work.aliases.length > 0) {
    headInfo.append(
      el(
        "div",
        "detail-aliases",
        work.aliases.map((a) => a.name).join(" · ")
      )
    );
  }

  const statusRow = el("div", "detail-status-row");
  statusRow.append(
    el("span", `status-dot status-dot-${work.status}`),
    el("span", undefined, statusLabel(work.status, work.category))
  );
  headInfo.append(statusRow);

  header.append(headInfo);
  wrap.append(header);

  // Phần thân 2 cột kiểu Playnite (cột trái 260px Key-Value, cột phải 1fr)
  const body = el("div", "detail-body");

  // Cột trái
  const side = el("div", "detail-side");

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
  addKV(yearLabel(work.category), work.year ? String(work.year) : "—", true);
  if (work.category === "anime") {
    addKV("Số tập", work.total ? `${work.total} tập` : "—", true);
  } else if (work.category === "manga" || work.category === "novel") {
    addKV("Số vol", work.total ? `${work.total} vol` : "Chưa rõ", true);
  }
  addKV("Nguồn", sourceLabel(work.source));
  infoBlock.append(kv);
  side.append(infoBlock);

  // Hãng phát triển (Game) / Studio (Anime) / Tác giả (Manga, Novel) — bấm để lọc toàn thư viện
  const creatorBlock = el("section");
  creatorBlock.append(el("h2", "panel-block-title", creatorLabel(work.category)));
  if (work.creators.length > 0) {
    const chips = el("div", "chip-list");
    for (const name of work.creators) {
      const isFiltered = state.activeCreator.toLowerCase() === name.toLowerCase();
      const btn = el("button", isFiltered ? "chip-btn active" : "chip-btn", name);
      btn.type = "button";
      btn.title = isFiltered
        ? "Bấm để bỏ lọc"
        : `Xem tất cả tác phẩm của ${name}`;
      btn.addEventListener("click", () => {
        if (isFiltered) {
          state.activeCreator = "";
        } else {
          state.activeCreator = name;
          // Mở rộng sang Tất cả mục/trạng thái để thấy đủ các tác phẩm cùng tác giả/studio.
          state.activeCategory = "all";
          state.activeStatus = "all";
        }
        void refreshLibrary(work.uuid);
      });
      chips.append(btn);
    }
    creatorBlock.append(chips);
  } else {
    creatorBlock.append(el("div", "muted-text", "Chưa có thông tin."));
  }
  side.append(creatorBlock);

  if (work.category === "game") {
    const platBlock = el("section");
    platBlock.append(el("h2", "panel-block-title", "Hệ máy đã chơi"));
    const played = work.platforms.filter((p) => p.played);
    if (played.length > 0) {
      const chips = el("div", "chip-list");
      for (const p of played) {
        chips.append(el("span", "chip", p.name));
      }
      platBlock.append(chips);
    } else {
      platBlock.append(el("div", "muted-text", "Chưa đánh dấu hệ máy nào."));
    }
    side.append(platBlock);
  }

  const timeBlock = el("section");
  timeBlock.append(el("h2", "panel-block-title", "Mốc thời gian"));
  const timeKV = el("dl", "kv-list");
  timeKV.append(
    el("dt", undefined, "Ngày thêm"),
    el("dd", "mono", formatLocalDate(work.createdAt)),
    el("dt", undefined, "Cập nhật"),
    el("dd", "mono", formatLocalDate(work.updatedAt))
  );
  timeBlock.append(timeKV);
  side.append(timeBlock);

  // Cột phải
  const main = el("div", "detail-main");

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

  // Tác phẩm khác cùng tác giả / Studio / Hãng phát triển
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
      row.addEventListener("click", () => {
        // Nhảy thẳng sang tác phẩm cùng tác giả/studio đó.
        if (state.activeCategory !== "all" && state.activeCategory !== rel.category) {
          state.activeCategory = "all";
        }
        if (state.activeStatus !== "all" && state.activeStatus !== rel.status) {
          state.activeStatus = "all";
        }
        void refreshLibrary(rel.uuid);
      });
      list.append(row);
    }
    sameBlock.append(list);
    main.append(sameBlock);
  }

  body.append(side, main);
  wrap.append(body);
  detailPaneEl.replaceChildren(wrap);
}

async function selectWork(uuid: string): Promise<void> {
  state.selectedUUID = uuid;
  renderMasterList();
  try {
    const detail = await api.getWorkDetail(uuid);
    if (state.selectedUUID === uuid) {
      state.selectedDetail = detail;
      renderDetailPane();
    }
  } catch (err) {
    state.selectedDetail = null;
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
  state.errorMessage = "";
  try {
    const [counts, works] = await Promise.all([
      api.getCounts(state.activeCategory),
      api.listWorks(state.activeCategory, state.activeStatus, state.activeCreator),
    ]);
    state.counts = counts;
    state.works = works;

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
    renderMasterList();

    if (state.selectedUUID) {
      state.selectedDetail = await api.getWorkDetail(state.selectedUUID);
    }
    renderDetailPane();
  } catch (err) {
    state.errorMessage =
      err instanceof Error ? err.message : "Không thể tải dữ liệu thư viện.";
    renderSidebar();
    renderStatusTabs();
    renderMasterList();
    renderDetailPane();
  }
}

async function init(): Promise<void> {
  const root = document.getElementById("app");
  if (!root) return;
  buildShell(root);

  try {
    const info = await api.getAppInfo();
    state.version = info.version;
    versionBadgeEl.textContent = `v${info.version}`;
  } catch {
    // Nếu chưa có thông tin phiên bản vẫn tiếp tục thử tải thư viện để báo lỗi rõ.
  }

  await refreshLibrary();
}

void init();
