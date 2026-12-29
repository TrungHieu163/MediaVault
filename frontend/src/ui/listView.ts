import {
  categoryLabel,
  coverUrl,
  formatLocalDate,
  formatProgressSummary,
  sourceLabel,
  statusLabel,
  WorkSummary,
} from "../api/client";
import { createIcon, el } from "./dom";

export type ListSortColumn =
  | "title"
  | "category"
  | "status"
  | "progress"
  | "year"
  | "source"
  | "series"
  | "updated";

export interface ListSortState {
  column: ListSortColumn;
  dir: "asc" | "desc";
}

export interface ListViewOptions {
  container: HTMLElement;
  works: WorkSummary[];
  selectedUUID: string | null;
  sortState: ListSortState | null;
  filterBar: HTMLElement | null;
  emptyState: HTMLElement | null;
  onSortColumn: (col: ListSortColumn) => void;
  onSelect: (work: WorkSummary) => void;
  onOpenDetail: (work: WorkSummary) => void;
  onContextMenu: (e: MouseEvent, work: WorkSummary) => void;
}

const STATUS_ORDER: Record<string, number> = {
  active: 0,
  completed: 1,
  planned: 2,
  dropped: 3,
};

const CATEGORY_ORDER: Record<string, number> = {
  game: 0,
  anime: 1,
  manga: 2,
  novel: 3,
};

function progressMetrics(w: WorkSummary): {
  hasTotal: boolean;
  done: number;
  total: number;
} {
  if (w.partsTotal > 0) {
    return { hasTotal: true, done: Math.max(0, w.partsDone), total: w.partsTotal };
  }
  if ((w.category === "manga" || w.category === "novel") && !(w.unit === "volume" && w.total && w.total > 0)) {
    if (w.chapters && w.chapters > 0) {
      return { hasTotal: true, done: Math.max(0, w.progress), total: w.chapters };
    }
    return { hasTotal: false, done: Math.max(0, w.progress), total: 0 };
  }
  if (w.total && w.total > 0) {
    return { hasTotal: true, done: Math.max(0, w.progress), total: w.total };
  }
  return { hasTotal: false, done: Math.max(0, w.progress), total: 0 };
}

function progressSortValue(w: WorkSummary): number {
  const { hasTotal, done, total } = progressMetrics(w);
  if (hasTotal) {
    const ratio = Math.min(1, done / total);
    if (ratio >= 1) {
      // Hoàn thành 100% luôn nằm trong [2, 3), vượt trên mọi tác phẩm chưa hoàn thành hoặc không có tổng.
      return 2 + done / (done + 1_000_000);
    }
    if (done > 0) {
      // Đang tiến độ có tổng: nằm chặt trong (1, 2) theo đúng tỷ lệ phần trăm.
      return 1 + ratio;
    }
    return 0;
  }
  if (done > 0) {
    // Có tiến độ nhưng chưa có tổng: nằm chặt trong (0, 1), không bao giờ vượt qua tỷ lệ có tổng.
    return done / (done + 1_000_000);
  }
  return -1;
}

export function sortWorksForListView(
  works: WorkSummary[],
  sortState: ListSortState | null
): WorkSummary[] {
  if (!sortState) return works;
  const mul = sortState.dir === "asc" ? 1 : -1;
  const copy = [...works];

  copy.sort((a, b) => {
    let cmp = 0;
    switch (sortState.column) {
      case "title":
        cmp = a.title.localeCompare(b.title, "vi", { sensitivity: "base" });
        break;
      case "category":
        cmp = (CATEGORY_ORDER[a.category] ?? 9) - (CATEGORY_ORDER[b.category] ?? 9);
        break;
      case "status":
        cmp = (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9);
        break;
      case "progress": {
        cmp = progressSortValue(a) - progressSortValue(b);
        if (cmp === 0) {
          cmp = progressMetrics(a).done - progressMetrics(b).done;
        }
        break;
      }
      case "year":
        cmp = (a.year ?? -1) - (b.year ?? -1);
        break;
      case "source":
        cmp = sourceLabel(a.source).localeCompare(sourceLabel(b.source), "vi");
        break;
      case "series":
        cmp = a.seriesName.localeCompare(b.seriesName, "vi", { sensitivity: "base" });
        break;
      case "updated":
        cmp = a.updatedAt.localeCompare(b.updatedAt);
        break;
    }
    if (cmp !== 0) return cmp * mul;
    return a.title.localeCompare(b.title, "vi", { sensitivity: "base" });
  });
  return copy;
}

const COLUMNS: { id: ListSortColumn; label: string; className?: string }[] = [
  { id: "title", label: "Tên", className: "col-title" },
  { id: "category", label: "Mục", className: "col-cat" },
  { id: "status", label: "Trạng thái", className: "col-status" },
  { id: "progress", label: "Tiến độ", className: "col-progress" },
  { id: "year", label: "Năm", className: "col-year" },
  { id: "source", label: "Nguồn", className: "col-source" },
  { id: "series", label: "Series", className: "col-series" },
  { id: "updated", label: "Cập nhật", className: "col-updated" },
];

export function renderListView(opts: ListViewOptions): void {
  const frag = document.createDocumentFragment();
  if (opts.filterBar) {
    frag.append(opts.filterBar);
  }
  if (opts.emptyState) {
    frag.append(opts.emptyState);
    opts.container.replaceChildren(frag);
    return;
  }

  const scrollWrap = el("div", "list-view-scroll");
  const table = el("table", "list-table");

  const thead = el("thead");
  const headRow = el("tr");
  for (const col of COLUMNS) {
    const th = el("th", col.className);
    const btn = el("button", "list-sort-btn");
    btn.type = "button";
    const isSorted = opts.sortState?.column === col.id;
    if (isSorted) btn.classList.add("sorted");
    btn.append(el("span", undefined, col.label));
    if (isSorted) {
      btn.append(
        el("span", "list-sort-arrow", opts.sortState!.dir === "asc" ? "▲" : "▼")
      );
    }
    btn.addEventListener("click", () => opts.onSortColumn(col.id));
    th.append(btn);
    headRow.append(th);
  }
  thead.append(headRow);

  const tbody = el("tbody");
  for (const item of opts.works) {
    const tr = el(
      "tr",
      item.uuid === opts.selectedUUID ? "list-row selected" : "list-row"
    );
    tr.dataset.uuid = item.uuid;

    // 1. Tên (kèm ảnh bìa nhỏ 20x30)
    const tdTitle = el("td", "col-title");
    const titleCell = el("div", "list-title-cell");
    if (item.coverFile) {
      const img = el("img", "list-thumb");
      img.src = coverUrl(item.coverFile);
      img.alt = "";
      img.loading = "lazy";
      titleCell.append(img);
    } else {
      const ph = el("div", "list-thumb-ph");
      ph.append(createIcon("image", 10));
      titleCell.append(ph);
    }
    const nameSpan = el("span", "list-title-text", item.title);
    nameSpan.title = item.creator ? `${item.title} — ${item.creator}` : item.title;
    titleCell.append(nameSpan);
    tdTitle.append(titleCell);

    // 2. Mục
    const tdCat = el("td", "col-cat", categoryLabel(item.category));

    // 3. Trạng thái
    const tdStatus = el("td", "col-status");
    const statusCell = el("span", "list-status-cell");
    statusCell.append(
      el("span", `status-dot status-dot-${item.status}`),
      el("span", undefined, statusLabel(item.status, item.category))
    );
    tdStatus.append(statusCell);

    // 4. Tiến độ
    const prog = formatProgressSummary(item);
    const tdProg = el("td", "col-progress mono", prog || "—");

    // 5. Năm
    const tdYear = el("td", "col-year mono", item.year ? String(item.year) : "—");

    // 6. Nguồn
    const tdSource = el("td", "col-source", sourceLabel(item.source));

    // 7. Series
    const tdSeries = el("td", "col-series", item.seriesName || "—");
    if (item.seriesName) tdSeries.title = item.seriesName;

    // 8. Cập nhật
    const tdUpdated = el("td", "col-updated mono", formatLocalDate(item.updatedAt));

    tr.append(tdTitle, tdCat, tdStatus, tdProg, tdYear, tdSource, tdSeries, tdUpdated);

    tr.addEventListener("click", () => opts.onSelect(item));
    tr.addEventListener("dblclick", () => opts.onOpenDetail(item));
    tr.addEventListener("contextmenu", (e) => {
      e.preventDefault();
      opts.onContextMenu(e, item);
    });

    tbody.append(tr);
  }

  table.append(thead, tbody);
  scrollWrap.append(table);
  frag.append(scrollWrap);
  opts.container.replaceChildren(frag);
}
