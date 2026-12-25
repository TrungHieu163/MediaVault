import { askYesNoChoice } from "./confirmModal";

/**
 * Kiểm tra xem backdrop này có đang là hộp thoại nằm trên cùng hay không
 * (tránh phím Esc đóng nhầm hộp thoại phía dưới khi đang mở hộp thoại xác nhận hoặc Cài đặt).
 */
export function isTopmostModal(backdrop: HTMLElement): boolean {
  const all = document.querySelectorAll(".modal-backdrop");
  return all.length > 0 && all[all.length - 1] === backdrop;
}

/**
 * Chỉ kích hoạt đóng hộp thoại khi CẢ thao tác nhấn chuột (mousedown) LẪN thả chuột (mouseup)
 * đều diễn ra ở ngoài khung hộp thoại (trực tiếp trên lớp nền backdrop).
 * Tránh đóng nhầm khi người dùng bôi đen chữ trong ô nhập rồi kéo chuột ra ngoài khung.
 */
export function bindBackdropOutsideClose(
  backdrop: HTMLElement,
  onOutsideClose: () => void
): () => void {
  let pressedOutside = false;

  const onBackdropMouseDown = (e: MouseEvent) => {
    pressedOutside = e.button === 0 && e.target === backdrop;
  };

  const onBackdropMouseUp = (e: MouseEvent) => {
    const shouldClose = pressedOutside && e.button === 0 && e.target === backdrop;
    pressedOutside = false;
    if (shouldClose && isTopmostModal(backdrop)) {
      onOutsideClose();
    }
  };

  const onWindowMouseUp = () => {
    pressedOutside = false;
  };

  backdrop.addEventListener("mousedown", onBackdropMouseDown);
  backdrop.addEventListener("mouseup", onBackdropMouseUp);
  window.addEventListener("mouseup", onWindowMouseUp);

  return () => {
    backdrop.removeEventListener("mousedown", onBackdropMouseDown);
    backdrop.removeEventListener("mouseup", onBackdropMouseUp);
    window.removeEventListener("mouseup", onWindowMouseUp);
  };
}

export interface DiscardGuardOptions {
  title?: string;
  message: string;
  subtext?: string;
  confirmLabel?: string;
  cancelLabel?: string;
}

/**
 * Tạo hàm kiểm tra dữ liệu chưa lưu/kết quả đang có trước khi đóng hộp thoại.
 * Tự chống mở trùng hộp thoại hỏi nếu người dùng bấm Esc hoặc click nền nhiều lần liên tiếp.
 */
export function createCloseGuard(
  isDirty: () => boolean,
  promptOpts: DiscardGuardOptions
): (onProceed: () => void) => Promise<void> {
  let prompting = false;
  return async (onProceed: () => void): Promise<void> => {
    if (prompting) return;
    if (!isDirty()) {
      onProceed();
      return;
    }
    prompting = true;
    try {
      const choice = await askYesNoChoice({
        title: promptOpts.title ?? "Đóng hộp thoại?",
        message: promptOpts.message,
        subtext: promptOpts.subtext,
        yesLabel: promptOpts.confirmLabel ?? "Đóng và bỏ",
        noLabel: promptOpts.cancelLabel ?? "Tiếp tục",
      });
      if (choice === "yes") {
        onProceed();
      }
    } finally {
      prompting = false;
    }
  };
}
