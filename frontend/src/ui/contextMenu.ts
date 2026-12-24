import {
  getSummaryIncrementAction,
  STATUS_IDS,
  statusLabel,
  WorkStatus,
  WorkSummary,
} from "../api/client";
import { createIcon, el, IconName } from "./dom";

export interface ContextMenuActions {
  onOpenDetail: (work: WorkSummary) => void;
  onChangeStatus: (work: WorkSummary, status: WorkStatus) => void;
  onIncrementProgress: (work: WorkSummary) => void;
  onRefreshSource: (work: WorkSummary) => void;
  onAttachSource: (work: WorkSummary) => void;
  onManageSeries: (work: WorkSummary) => void;
  onEdit: (work: WorkSummary) => void;
  onDelete: (work: WorkSummary) => void;
}

let activeMenuEl: HTMLElement | null = null;
let detachListeners: (() => void) | null = null;

export function isContextMenuOpen(): boolean {
  return activeMenuEl !== null;
}

export function closeContextMenu(): void {
  if (detachListeners) {
    detachListeners();
    detachListeners = null;
  }
  if (activeMenuEl) {
    activeMenuEl.remove();
    activeMenuEl = null;
  }
}

export function openWorkContextMenu(
  x: number,
  y: number,
  work: WorkSummary,
  actions: ContextMenuActions
): void {
  closeContextMenu();

  const menu = el("div", "ctx-menu");
  menu.setAttribute("role", "menu");

  const addAction = (
    label: string,
    icon: IconName,
    onClick: () => void,
    danger = false
  ) => {
    const btn = el("button", danger ? "ctx-item danger" : "ctx-item");
    btn.type = "button";
    btn.setAttribute("role", "menuitem");
    btn.append(createIcon(icon, 13), el("span", "ctx-item-label", label));
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      closeContextMenu();
      onClick();
    });
    menu.append(btn);
  };

  // 1. Xem chi tiết
  addAction("Xem chi tiết", "viewDetails", () => actions.onOpenDetail(work));

  // 2. Đổi trạng thái (4 mục với nhãn tự nhiên theo thể loại)
  menu.append(el("div", "ctx-sep"));
  menu.append(el("div", "ctx-group-label", "Đổi trạng thái"));
  for (const st of STATUS_IDS) {
    const isCurrent = work.status === st;
    const btn = el("button", isCurrent ? "ctx-item ctx-status-item active" : "ctx-item ctx-status-item");
    btn.type = "button";
    btn.setAttribute("role", "menuitem");
    btn.append(
      el("span", `status-dot status-dot-${st}`),
      el("span", "ctx-item-label", statusLabel(st, work.category))
    );
    if (isCurrent) {
      btn.append(createIcon("check", 12));
    }
    btn.addEventListener("click", (e) => {
      e.stopPropagation();
      closeContextMenu();
      if (!isCurrent) {
        actions.onChangeStatus(work, st);
      }
    });
    menu.append(btn);
  }

  menu.append(el("div", "ctx-sep"));

  // 3. +1 Tiến độ (chỉ hiện khi có thể tăng)
  const inc = getSummaryIncrementAction(work);
  if (inc.allowed) {
    addAction(`${inc.label} (Tiến độ)`, "plus", () => actions.onIncrementProgress(work));
  }

  // 4. Làm mới từ nguồn (chỉ hiện khi tác phẩm có gắn nguồn)
  if (work.source) {
    addAction("Làm mới từ nguồn", "refresh", () => actions.onRefreshSource(work));
  }

  // 5. Gắn / Đổi nguồn
  addAction(work.source ? "Đổi nguồn" : "Gắn nguồn", "link", () => actions.onAttachSource(work));

  // 6. Thêm vào / Quản lý Series
  addAction(
    work.seriesName ? "Quản lý Series" : "Thêm vào Series",
    "layers",
    () => actions.onManageSeries(work)
  );

  // 7. Chỉnh sửa thông tin
  addAction("Chỉnh sửa thông tin", "edit", () => actions.onEdit(work));

  // 8. Xóa khỏi thư viện
  menu.append(el("div", "ctx-sep"));
  addAction("Xóa khỏi thư viện", "trash", () => actions.onDelete(work), true);

  // Tạm ẩn ngoài khung để đo kích thước thật rồi đặt vị trí không bị tràn mép cửa sổ.
  menu.style.visibility = "hidden";
  menu.style.left = "0px";
  menu.style.top = "0px";
  document.body.append(menu);

  const rect = menu.getBoundingClientRect();
  const pad = 8;
  const maxX = Math.max(pad, window.innerWidth - rect.width - pad);
  const maxY = Math.max(pad, window.innerHeight - rect.height - pad);
  const left = Math.min(Math.max(pad, x), maxX);
  const top = Math.min(Math.max(pad, y), maxY);

  menu.style.left = `${left}px`;
  menu.style.top = `${top}px`;
  menu.style.visibility = "visible";

  activeMenuEl = menu;

  const onPointerDown = (e: MouseEvent) => {
    if (activeMenuEl && !activeMenuEl.contains(e.target as Node)) {
      closeContextMenu();
    }
  };
  const onDismiss = () => closeContextMenu();

  window.addEventListener("mousedown", onPointerDown, true);
  window.addEventListener("resize", onDismiss);
  window.addEventListener("blur", onDismiss);
  window.addEventListener("scroll", onDismiss, true);

  detachListeners = () => {
    window.removeEventListener("mousedown", onPointerDown, true);
    window.removeEventListener("resize", onDismiss);
    window.removeEventListener("blur", onDismiss);
    window.removeEventListener("scroll", onDismiss, true);
  };
}

export function openVolPartContextMenu(
  x: number,
  y: number,
  partLabel: string,
  onMarkUpToHere: () => void
): void {
  closeContextMenu();

  const menu = el("div", "ctx-menu");
  menu.setAttribute("role", "menu");

  const btn = el("button", "ctx-item");
  btn.type = "button";
  btn.setAttribute("role", "menuitem");
  btn.title = `Đánh dấu tất cả tập chính đến ${partLabel}`;
  btn.append(createIcon("check", 13), el("span", "ctx-item-label", "Đánh dấu đến đây"));
  btn.addEventListener("click", (e) => {
    e.stopPropagation();
    closeContextMenu();
    onMarkUpToHere();
  });
  menu.append(btn);

  menu.style.visibility = "hidden";
  menu.style.left = "0px";
  menu.style.top = "0px";
  document.body.append(menu);

  const rect = menu.getBoundingClientRect();
  const pad = 8;
  const maxX = Math.max(pad, window.innerWidth - rect.width - pad);
  const maxY = Math.max(pad, window.innerHeight - rect.height - pad);
  menu.style.left = `${Math.min(Math.max(pad, x), maxX)}px`;
  menu.style.top = `${Math.min(Math.max(pad, y), maxY)}px`;
  menu.style.visibility = "visible";

  activeMenuEl = menu;

  const onPointerDown = (e: MouseEvent) => {
    if (activeMenuEl && !activeMenuEl.contains(e.target as Node)) {
      closeContextMenu();
    }
  };
  const onDismiss = () => closeContextMenu();

  window.addEventListener("mousedown", onPointerDown, true);
  window.addEventListener("resize", onDismiss);
  window.addEventListener("blur", onDismiss);
  window.addEventListener("scroll", onDismiss, true);

  detachListeners = () => {
    window.removeEventListener("mousedown", onPointerDown, true);
    window.removeEventListener("resize", onDismiss);
    window.removeEventListener("blur", onDismiss);
    window.removeEventListener("scroll", onDismiss, true);
  };
}
