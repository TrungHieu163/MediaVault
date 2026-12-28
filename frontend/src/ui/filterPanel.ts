import { FilterOptions, RELEASE_STATUS_OPTIONS } from "../api/client";
import { createIcon, el } from "./dom";

export interface FilterState {
  source: string; // "" | "anilist" | "rawg" | "manual"
  manualOnly: boolean;
  hasLockedFields: boolean;
  missingCover: boolean;
  releaseStatus: string; // "" | "releasing" | "finished" | "upcoming" | "hiatus" | "cancelled"
  year: number | null;
  platform: string;
  seriesUuid: string;
  creator: string;
  tags: string[];
}

export function createEmptyFilterState(): FilterState {
  return {
    source: "",
    manualOnly: false,
    hasLockedFields: false,
    missingCover: false,
    releaseStatus: "",
    year: null,
    platform: "",
    seriesUuid: "",
    creator: "",
    tags: [],
  };
}

export function countActiveFilters(f: FilterState): number {
  let n = 0;
  if (f.source) n++;
  if (f.manualOnly) n++;
  if (f.hasLockedFields) n++;
  if (f.missingCover) n++;
  if (f.releaseStatus) n++;
  if (f.year !== null) n++;
  if (f.platform) n++;
  if (f.seriesUuid) n++;
  if (f.creator) n++;
  n += f.tags.length;
  return n;
}

export interface RenderFilterPanelParams {
  container: HTMLElement;
  filters: FilterState;
  options: FilterOptions;
  tagSearch: string;
  onTagSearchChange: (q: string) => void;
  onChange: () => void;
  onClearAll: () => void;
  onClose: () => void;
}

export function renderFilterPanel(p: RenderFilterPanelParams): void {
  const { container, filters, options } = p;
  const frag = document.createDocumentFragment();

  // Header
  const head = el("div", "filter-panel-header");
  head.append(el("span", "filter-panel-title", "Bộ lọc"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 13));
  closeBtn.addEventListener("click", p.onClose);
  head.append(closeBtn);
  frag.append(head);

  // Body (cuộn độc lập)
  const body = el("div", "filter-panel-body");

  // 1. Nguồn dữ liệu
  const srcGroup = el("div", "filter-group");
  srcGroup.append(el("label", "filter-label", "Nguồn dữ liệu"));
  const srcSelect = el("select", "select filter-select");
  const srcChoices: [string, string][] = [
    ["", "Tất cả"],
    ["anilist", "AniList"],
    ["ranobedb", "RanobeDB"],
    ["rawg", "RAWG"],
    ["manual", "Nhập tay"],
  ];
  for (const [val, label] of srcChoices) {
    const opt = el("option", undefined, label);
    opt.value = val;
    if (filters.source === val) opt.selected = true;
    srcSelect.append(opt);
  }
  srcSelect.addEventListener("change", () => {
    filters.source = srcSelect.value;
    if (filters.source === "manual") filters.manualOnly = false;
    p.onChange();
  });
  srcGroup.append(srcSelect);
  body.append(srcGroup);

  // 1b. Tình trạng phát hành (chỉ áp dụng cho Anime, Manga, Novel)
  const relStatusGroup = el("div", "filter-group");
  relStatusGroup.append(el("label", "filter-label", "Tình trạng phát hành"));
  const relStatusSelect = el("select", "select filter-select");
  const rsAll = el("option", undefined, "Tất cả");
  rsAll.value = "";
  relStatusSelect.append(rsAll);
  for (const item of RELEASE_STATUS_OPTIONS) {
    const opt = el("option", undefined, item.label);
    opt.value = item.id;
    if (filters.releaseStatus === item.id) opt.selected = true;
    relStatusSelect.append(opt);
  }
  relStatusSelect.addEventListener("change", () => {
    filters.releaseStatus = relStatusSelect.value;
    p.onChange();
  });
  relStatusGroup.append(relStatusSelect);
  body.append(relStatusGroup);

  // 2. Checkbox lọc nhanh
  const quickGroup = el("div", "filter-group");
  quickGroup.append(el("span", "filter-label", "Lọc nhanh"));

  const mkCheck = (label: string, checked: boolean, onToggle: (v: boolean) => void) => {
    const lbl = el("label", "filter-check");
    const cb = el("input");
    cb.type = "checkbox";
    cb.checked = checked;
    cb.addEventListener("change", () => onToggle(cb.checked));
    lbl.append(cb, el("span", undefined, label));
    return lbl;
  };

  quickGroup.append(
    mkCheck("Chỉ hiện nhập tay", filters.manualOnly, (v) => {
      filters.manualOnly = v;
      if (v) filters.source = "";
      p.onChange();
    }),
    mkCheck("Có trường đã khóa", filters.hasLockedFields, (v) => {
      filters.hasLockedFields = v;
      p.onChange();
    }),
    mkCheck("Chưa có ảnh bìa", filters.missingCover, (v) => {
      filters.missingCover = v;
      p.onChange();
    })
  );
  body.append(quickGroup);

  // 3. Năm phát hành
  const yearGroup = el("div", "filter-group");
  yearGroup.append(el("label", "filter-label", "Năm phát hành"));
  const yearSelect = el("select", "select filter-select");
  const yAll = el("option", undefined, "Tất cả");
  yAll.value = "";
  yearSelect.append(yAll);
  for (const y of options.years) {
    const opt = el("option", undefined, String(y));
    opt.value = String(y);
    if (filters.year === y) opt.selected = true;
    yearSelect.append(opt);
  }
  yearSelect.addEventListener("change", () => {
    filters.year = yearSelect.value ? Number.parseInt(yearSelect.value, 10) : null;
    p.onChange();
  });
  yearGroup.append(yearSelect);
  body.append(yearGroup);

  // 4. Studio / Tác giả
  const creatorGroup = el("div", "filter-group");
  creatorGroup.append(el("label", "filter-label", "Studio / Tác giả"));
  const creatorSelect = el("select", "select filter-select");
  const cAll = el("option", undefined, "Tất cả");
  cAll.value = "";
  creatorSelect.append(cAll);
  for (const c of options.creators) {
    const opt = el("option", undefined, c);
    opt.value = c;
    if (filters.creator.toLowerCase() === c.toLowerCase()) opt.selected = true;
    creatorSelect.append(opt);
  }
  creatorSelect.addEventListener("change", () => {
    filters.creator = creatorSelect.value;
    p.onChange();
  });
  creatorGroup.append(creatorSelect);
  body.append(creatorGroup);

  // 5. Hệ máy đã chơi (Game)
  const platGroup = el("div", "filter-group");
  platGroup.append(el("label", "filter-label", "Hệ máy đã chơi"));
  const platSelect = el("select", "select filter-select");
  const pAll = el("option", undefined, "Tất cả");
  pAll.value = "";
  platSelect.append(pAll);
  for (const pl of options.platforms) {
    const opt = el("option", undefined, pl);
    opt.value = pl;
    if (filters.platform.toLowerCase() === pl.toLowerCase()) opt.selected = true;
    platSelect.append(opt);
  }
  platSelect.addEventListener("change", () => {
    filters.platform = platSelect.value;
    p.onChange();
  });
  platGroup.append(platSelect);
  body.append(platGroup);

  // 6. Nhóm Series
  const serGroup = el("div", "filter-group");
  serGroup.append(el("label", "filter-label", "Nhóm Series"));
  const serSelect = el("select", "select filter-select");
  const sAll = el("option", undefined, options.series.length > 0 ? "Tất cả" : "Chưa có Series nào");
  sAll.value = "";
  serSelect.append(sAll);
  serSelect.disabled = options.series.length === 0;
  for (const s of options.series) {
    const opt = el("option", undefined, s.name);
    opt.value = s.uuid;
    if (filters.seriesUuid === s.uuid) opt.selected = true;
    serSelect.append(opt);
  }
  serSelect.addEventListener("change", () => {
    filters.seriesUuid = serSelect.value;
    p.onChange();
  });
  serGroup.append(serSelect);
  body.append(serGroup);

  // 7. Thể loại / Tag chính thức (có ô tìm nhanh tag)
  const tagGroup = el("div", "filter-group filter-group-tags");
  const tagHead = el("div", "filter-tag-head");
  tagHead.append(el("span", "filter-label", "Thể loại & Tag"));
  if (filters.tags.length > 0) {
    tagHead.append(el("span", "filter-tag-count", `${filters.tags.length} đang chọn`));
  }
  tagGroup.append(tagHead);

  const tagSearchInput = el("input", "input filter-tag-search");
  tagSearchInput.type = "text";
  tagSearchInput.placeholder = "Tìm nhanh tag...";
  tagSearchInput.value = p.tagSearch;

  const tagListEl = el("div", "filter-tag-list");

  const renderTagList = (needle: string) => {
    const q = needle.trim().toLowerCase();
    const selectedSet = new Set(filters.tags.map((t) => t.toLowerCase()));

    // Sắp xếp tag đang chọn lên đầu để dễ thấy và bỏ tick.
    const matched = options.tags
      .filter((t) => !q || t.toLowerCase().includes(q))
      .sort((a, b) => {
        const aSel = selectedSet.has(a.toLowerCase()) ? 0 : 1;
        const bSel = selectedSet.has(b.toLowerCase()) ? 0 : 1;
        if (aSel !== bSel) return aSel - bSel;
        return a.localeCompare(b);
      });

    if (matched.length === 0) {
      tagListEl.replaceChildren(
        el(
          "div",
          "muted-text filter-tag-empty",
          options.tags.length === 0 ? "Chưa có tag nào." : "Không khớp tag nào."
        )
      );
      return;
    }

    const tFrag = document.createDocumentFragment();
    for (const tag of matched) {
      const isChecked = selectedSet.has(tag.toLowerCase());
      const lbl = el("label", isChecked ? "filter-check active" : "filter-check");
      const cb = el("input");
      cb.type = "checkbox";
      cb.checked = isChecked;
      cb.addEventListener("change", () => {
        if (cb.checked) {
          if (!selectedSet.has(tag.toLowerCase())) {
            filters.tags = [...filters.tags, tag];
          }
        } else {
          filters.tags = filters.tags.filter((x) => x.toLowerCase() !== tag.toLowerCase());
        }
        p.onChange();
      });
      lbl.append(cb, el("span", undefined, tag));
      tFrag.append(lbl);
    }
    tagListEl.replaceChildren(tFrag);
  };

  tagSearchInput.addEventListener("input", () => {
    p.onTagSearchChange(tagSearchInput.value);
    renderTagList(tagSearchInput.value);
  });
  renderTagList(p.tagSearch);

  tagGroup.append(tagSearchInput, tagListEl);
  body.append(tagGroup);
  frag.append(body);

  // Footer: Xóa toàn bộ bộ lọc
  const foot = el("div", "filter-panel-footer");
  const clearBtn = el("button", "btn btn-ghost filter-clear-btn", "Xóa toàn bộ bộ lọc");
  clearBtn.type = "button";
  clearBtn.disabled = countActiveFilters(filters) === 0;
  clearBtn.addEventListener("click", p.onClearAll);
  foot.append(clearBtn);
  frag.append(foot);

  container.replaceChildren(frag);
}
