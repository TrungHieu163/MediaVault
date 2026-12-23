import {
  categoryLabel,
  coverUrl,
  formatProgressSummary,
  statusLabel,
  WorkSummary,
} from "../api/client";
import { createIcon, el } from "./dom";

export interface GridViewOptions {
  container: HTMLElement;
  works: WorkSummary[];
  selectedUUID: string | null;
  filterBar: HTMLElement | null;
  emptyState: HTMLElement | null;
  onSelect: (work: WorkSummary) => void;
  onOpenDetail: (work: WorkSummary) => void;
  onContextMenu: (e: MouseEvent, work: WorkSummary) => void;
}

export function renderGridView(opts: GridViewOptions): void {
  const frag = document.createDocumentFragment();
  if (opts.filterBar) {
    frag.append(opts.filterBar);
  }
  if (opts.emptyState) {
    frag.append(opts.emptyState);
    opts.container.replaceChildren(frag);
    return;
  }

  const grid = el("div", "poster-grid");
  for (const item of opts.works) {
    const tile = el(
      "button",
      item.uuid === opts.selectedUUID ? "poster-tile selected" : "poster-tile"
    );
    tile.type = "button";
    tile.dataset.uuid = item.uuid;

    // Ảnh bìa đặt thẳng lên nền (không bọc khung card dày theo docs/UI.md)
    const coverBox = el("div", "poster-cover-box");
    if (item.coverFile) {
      const img = el("img", "poster-cover");
      img.src = coverUrl(item.coverFile);
      img.alt = item.title;
      img.loading = "lazy";
      coverBox.append(img);
    } else {
      const ph = el("div", "poster-cover-ph");
      ph.append(createIcon("image", 20), el("span", undefined, categoryLabel(item.category)));
      coverBox.append(ph);
    }

    const titleRow = el("div", "poster-title-row");
    const dot = el("span", `status-dot status-dot-${item.status}`);
    dot.title = statusLabel(item.status, item.category);
    const titleEl = el("span", "poster-title", item.title);
    titleEl.title = item.title;
    titleRow.append(dot, titleEl);

    const subParts = [categoryLabel(item.category)];
    const prog = formatProgressSummary(item);
    if (prog) subParts.push(prog);
    else if (item.year) subParts.push(String(item.year));
    const subEl = el("div", "poster-sub", subParts.join(" · "));

    tile.append(coverBox, titleRow, subEl);

    tile.addEventListener("click", () => opts.onSelect(item));
    tile.addEventListener("dblclick", () => opts.onOpenDetail(item));
    tile.addEventListener("contextmenu", (e) => {
      e.preventDefault();
      opts.onContextMenu(e, item);
    });

    grid.append(tile);
  }

  frag.append(grid);
  opts.container.replaceChildren(frag);
}
