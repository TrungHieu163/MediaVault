import { createIcon, el } from "./dom";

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

  const cleanup = () => {
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      cleanup();
    }
  };

  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", cleanup);
  cancelBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) cleanup();
  });

  delBtn.addEventListener("click", async () => {
    errBox.hidden = true;
    delBtn.disabled = true;
    delBtn.textContent = "Đang xóa...";
    try {
      await opts.onConfirm();
      cleanup();
    } catch (err) {
      errBox.textContent =
        err instanceof Error ? err.message : "Không thể xóa tác phẩm.";
      errBox.hidden = false;
      delBtn.disabled = false;
      delBtn.textContent = "Xóa";
    }
  });

  document.body.append(backdrop);
  cancelBtn.focus();
}
