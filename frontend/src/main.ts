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
  displayLinkLabel,
  formatLocalDate,
  formatTotalLabel,
  MANUAL_GAME_PLATFORMS,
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
import { openAddWorkModal } from "./ui/addModal";
import { openAttachSourceModal } from "./ui/attachSourceModal";
import { openBackupModal } from "./ui/backupModal";
import { openConfirmDeleteModal } from "./ui/confirmModal";
import { createIcon, el } from "./ui/dom";
import { openEditModal } from "./ui/editModal";
import { openSettingsModal } from "./ui/settingsModal";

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

// Trạng thái tự lưu ghi chú để đảm bảo lưu trước khi chuyển tác phẩm khác.
let pendingNotesFlush: (() => Promise<void>) | null = null;

async function flushPendingNotes(): Promise<void> {
  if (pendingNotesFlush) {
    await pendingNotesFlush();
  }
}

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

  const sidebarFooter = el("div", "sidebar-footer");

  const backupBtn = el("button", "sidebar-action");
  backupBtn.type = "button";
  backupBtn.append(createIcon("archive", 14), el("span", undefined, "Sao lưu & Khôi phục"));
  backupBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openBackupModal({
      onRestored: async () => {
        state.activeCategory = "all";
        state.activeStatus = "all";
        state.activeCreator = "";
        state.selectedUUID = null;
        state.selectedDetail = null;
        await refreshLibrary();
      },
    });
  });

  const settingsBtn = el("button", "sidebar-action");
  settingsBtn.type = "button";
  settingsBtn.append(createIcon("settings", 14), el("span", undefined, "Cài đặt"));
  settingsBtn.addEventListener("click", () => {
    openSettingsModal();
  });

  sidebarFooter.append(backupBtn, settingsBtn);

  sidebar.append(sidebarNavEl, sidebarFooter);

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

  openAddWorkModal({
    defaultCategory,
    defaultStatus,
    onCreated: async (created) => {
      await flushPendingNotes();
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
    btn.addEventListener("click", async () => {
      if (state.activeCategory === item.id) return;
      await flushPendingNotes();
      state.activeCategory = item.id;
      await refreshLibrary();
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
      if (state.activeStatus === tab.id) return;
      await flushPendingNotes();
      state.activeStatus = tab.id;
      await refreshLibrary();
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
    clearBtn.addEventListener("click", async () => {
      await flushPendingNotes();
      state.activeCreator = "";
      await refreshLibrary();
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
    frag.append(row);
  }

  masterListEl.replaceChildren(frag);
}

function renderDetailPane(): void {
  pendingNotesFlush = null;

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
    // Tự nhận biết ảnh ngang (vd ảnh 16:9 từ RAWG) để mở khung 16:9 không bị cắt hai bên.
    const syncAspect = () => {
      const isLandscape =
        cover.naturalWidth > 0 &&
        cover.naturalHeight > 0 &&
        cover.naturalWidth > cover.naturalHeight * 1.15;
      header.classList.toggle("is-landscape", isLandscape);
      cover.classList.toggle("is-landscape", isLandscape);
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
      void api.openExternalURL(work.siteUrl);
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
      const updated = await api.updateWorkStatus(work.uuid, nextStatus);
      state.selectedDetail = updated;
      await refreshLibrary(updated.uuid);
    } catch (err) {
      statusSelect.value = work.status;
      statusSelect.disabled = false;
      alert(err instanceof Error ? err.message : "Không thể đổi trạng thái.");
    }
  });
  statusWrap.append(statusDot, statusSelect);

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

  const editBtn = el("button", "btn btn-ghost");
  editBtn.type = "button";
  editBtn.append(createIcon("edit", 13), el("span", undefined, "Chỉnh sửa"));
  editBtn.addEventListener("click", async () => {
    await flushPendingNotes();
    openEditModal({
      work: state.selectedDetail ?? work,
      onUpdated: async (updated) => {
        state.selectedDetail = updated;
        await refreshLibrary(updated.uuid);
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
        pendingNotesFlush = null;
        const currentIdx = state.works.findIndex((w) => w.uuid === work.uuid);
        const nextCandidate =
          state.works[currentIdx + 1]?.uuid ?? state.works[currentIdx - 1]?.uuid;
        await api.deleteWork(work.uuid);
        state.selectedUUID = null;
        state.selectedDetail = null;
        await refreshLibrary(nextCandidate);
      },
    });
  });

  actionBar.append(statusWrap, attachBtn, editBtn, deleteBtn);
  headInfo.append(actionBar);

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
  addKV(yearLabel(work.category), work.year ? String(work.year) : "—", true);
  if (work.category === "anime") {
    addKV("Số tập", work.total ? `${work.total} tập` : "—", true);
  } else if (work.category === "manga" || work.category === "novel") {
    addKV("Số vol", work.total ? `${work.total} vol` : "Chưa rõ", true);
  }
  addKV("Nguồn", sourceLabel(work.source));
  infoBlock.append(kv);
  side.append(infoBlock);

  // 2. Studio (Game, Anime) / Tác giả (Manga, Novel)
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
      btn.addEventListener("click", async () => {
        await flushPendingNotes();
        if (isFiltered) {
          state.activeCreator = "";
        } else {
          state.activeCreator = name;
          state.activeCategory = "all";
          state.activeStatus = "all";
        }
        await refreshLibrary(work.uuid);
      });
      chips.append(btn);
    }
    creatorBlock.append(chips);
  } else {
    creatorBlock.append(el("div", "muted-text", "Chưa có thông tin."));
  }
  side.append(creatorBlock);

  // 2b. Thể loại / Tag chính thức từ nguồn
  if (work.tags.length > 0) {
    const tagBlock = el("section");
    tagBlock.append(el("h2", "panel-block-title", "Thể loại & Tag"));
    const tagChips = el("div", "chip-list");
    const limit = 12;
    let expanded = false;
    const renderTags = () => {
      const tFrag = document.createDocumentFragment();
      const visible = expanded ? work.tags : work.tags.slice(0, limit);
      for (const t of visible) {
        tFrag.append(el("span", "chip", t));
      }
      if (work.tags.length > limit) {
        const moreBtn = el(
          "button",
          "tag-more-btn",
          expanded ? "Thu gọn" : `+${work.tags.length - limit} nữa`
        );
        moreBtn.type = "button";
        moreBtn.addEventListener("click", () => {
          expanded = !expanded;
          renderTags();
        });
        tFrag.append(moreBtn);
      }
      tagChips.replaceChildren(tFrag);
    };
    renderTags();
    tagBlock.append(tagChips);
    side.append(tagBlock);
  }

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
  timeBlock.append(timeKV);
  side.append(timeBlock);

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

  const saveNotesNow = async () => {
    window.clearTimeout(notesTimer);
    const current = notesArea.value;
    if (current === savedNotes) return;
    notesStatus.classList.remove("error");
    notesStatus.textContent = "Đang lưu...";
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
  };

  pendingNotesFlush = saveNotesNow;

  notesArea.addEventListener("input", () => {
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
    // Tiếp tục thử tải thư viện để báo lỗi rõ ràng nếu thiếu cầu nối Wails.
  }

  await refreshLibrary();
}

void init();
