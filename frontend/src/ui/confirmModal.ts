import { createIcon, el } from "./dom";
import { isTopmostModal } from "./modalGuard";

export interface ConfirmDeleteOptions {
  workTitle: string;
  onConfirm: () => Promise<void>;
}

export function openConfirmDeleteModal(opts: ConfirmDeleteOptions): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-sm");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Xác nhận xóa"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const body = el("div", "modal-body confirm-body");
  const msg = el("p", "confirm-text");
  msg.append(
    document.createTextNode("Bạn có chắc muốn xóa "),
    el("strong", undefined, opts.workTitle),
    document.createTextNode(" khỏi thư viện?")
  );
  const sub = el(
    "p",
    "confirm-sub",
    "Tác phẩm sẽ bị xóa cùng ghi chú, link và ảnh bìa cục bộ (nếu đang thuộc Series sẽ tự gỡ khỏi nhóm)."
  );
  const errBox = el("div", "form-error");
  errBox.hidden = true;
  body.append(msg, sub, errBox);

  const footer = el("div", "modal-footer");
  const spacer = el("span");
  const actions = el("div", "modal-footer-actions");
  const cancelBtn = el("button", "btn btn-ghost", "Hủy");
  cancelBtn.type = "button";
  const delBtn = el("button", "btn btn-danger", "Xóa");
  delBtn.type = "button";
  actions.append(cancelBtn, delBtn);
  footer.append(spacer, actions);

  modal.append(header, body, footer);
  backdrop.append(modal);

  let inFlight = false;

  const cleanup = () => {
    if (inFlight) return;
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
  cancelBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop && !inFlight) cleanup();
  });

  delBtn.addEventListener("click", async () => {
    if (inFlight) return;
    inFlight = true;
    errBox.hidden = true;
    delBtn.disabled = true;
    cancelBtn.disabled = true;
    closeBtn.disabled = true;
    delBtn.textContent = "Đang xóa...";
    try {
      await opts.onConfirm();
      inFlight = false;
      cleanup();
    } catch (err) {
      inFlight = false;
      errBox.textContent =
        err instanceof Error ? err.message : "Không thể xóa tác phẩm.";
      errBox.hidden = false;
      delBtn.disabled = false;
      cancelBtn.disabled = false;
      closeBtn.disabled = false;
      delBtn.textContent = "Xóa";
    }
  });

  document.body.append(backdrop);
  cancelBtn.focus();
}

export interface ConfirmActionOptions {
  title: string;
  message: string;
  subtext?: string;
  confirmLabel: string;
  confirmDanger?: boolean;
  cancelLabel?: string;
  onConfirm: () => Promise<void> | void;
}

export function openConfirmActionModal(opts: ConfirmActionOptions): void {
  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal modal-sm");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", opts.title));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const body = el("div", "modal-body confirm-body");
  body.append(el("p", "confirm-text", opts.message));
  if (opts.subtext) {
    body.append(el("p", "confirm-sub", opts.subtext));
  }
  const errBox = el("div", "form-error");
  errBox.hidden = true;
  body.append(errBox);

  const footer = el("div", "modal-footer");
  const actions = el("div", "modal-footer-actions");
  const cancelBtn = el("button", "btn btn-ghost", opts.cancelLabel ?? "Hủy");
  cancelBtn.type = "button";
  const okBtn = el(
    "button",
    opts.confirmDanger ? "btn btn-danger" : "btn btn-primary",
    opts.confirmLabel
  );
  okBtn.type = "button";
  actions.append(cancelBtn, okBtn);
  footer.append(el("span"), actions);

  modal.append(header, body, footer);
  backdrop.append(modal);

  let inFlight = false;

  const cleanup = () => {
    if (inFlight) return;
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
  cancelBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop && !inFlight) cleanup();
  });

  okBtn.addEventListener("click", async () => {
    if (inFlight) return;
    inFlight = true;
    errBox.hidden = true;
    okBtn.disabled = true;
    cancelBtn.disabled = true;
    closeBtn.disabled = true;
    try {
      await opts.onConfirm();
      inFlight = false;
      cleanup();
    } catch (err) {
      inFlight = false;
      errBox.textContent = err instanceof Error ? err.message : "Thao tác thất bại.";
      errBox.hidden = false;
      okBtn.disabled = false;
      cancelBtn.disabled = false;
      closeBtn.disabled = false;
    }
  });

  document.body.append(backdrop);
  cancelBtn.focus();
}

export interface YesNoChoiceOptions {
  title: string;
  message: string;
  subtext?: string;
  yesLabel?: string;
  noLabel?: string;
  showCancel?: boolean;
}

export function askYesNoChoice(opts: YesNoChoiceOptions): Promise<"yes" | "no" | "cancel"> {
  return new Promise((resolve) => {
    let settled = false;
    const finish = (choice: "yes" | "no" | "cancel") => {
      if (settled) return;
      settled = true;
      window.removeEventListener("keydown", onKeyDown);
      backdrop.remove();
      resolve(choice);
    };

    const backdrop = el("div", "modal-backdrop");
    const modal = el("div", "modal modal-sm");
    modal.setAttribute("role", "dialog");
    modal.setAttribute("aria-modal", "true");

    const header = el("div", "modal-header");
    header.append(el("h2", "modal-title", opts.title));
    const closeBtn = el("button", "icon-btn");
    closeBtn.type = "button";
    closeBtn.title = "Đóng (Esc)";
    closeBtn.append(createIcon("close", 14));
    header.append(closeBtn);

    const body = el("div", "modal-body confirm-body");
    body.append(el("p", "confirm-text", opts.message));
    if (opts.subtext) {
      body.append(el("p", "confirm-sub", opts.subtext));
    }

    const footer = el("div", "modal-footer");
    const leftSlot = el("div");
    if (opts.showCancel) {
      const cancelBtn = el("button", "btn btn-ghost", "Hủy");
      cancelBtn.type = "button";
      cancelBtn.addEventListener("click", () => finish("cancel"));
      leftSlot.append(cancelBtn);
    }
    const actions = el("div", "modal-footer-actions");
    const noBtn = el("button", "btn btn-ghost", opts.noLabel ?? "Không");
    noBtn.type = "button";
    const yesBtn = el("button", "btn btn-primary", opts.yesLabel ?? "Có");
    yesBtn.type = "button";
    actions.append(noBtn, yesBtn);
    footer.append(leftSlot, actions);

    modal.append(header, body, footer);
    backdrop.append(modal);

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape" && isTopmostModal(backdrop)) {
        e.preventDefault();
        finish("cancel");
      }
    };

    window.addEventListener("keydown", onKeyDown);
    closeBtn.addEventListener("click", () => finish("cancel"));
    backdrop.addEventListener("click", (e) => {
      if (e.target === backdrop) finish("cancel");
    });
    noBtn.addEventListener("click", () => finish("no"));
    yesBtn.addEventListener("click", () => finish("yes"));

    document.body.append(backdrop);
    yesBtn.focus();
  });
}
