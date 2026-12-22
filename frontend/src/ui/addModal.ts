import {
  api,
  CATEGORIES,
  Category,
  creatorLabel,
  MANUAL_GAME_PLATFORMS,
  STATUS_IDS,
  statusLabel,
  WorkDetail,
  WorkStatus,
} from "../api/client";
import { createIcon, el } from "./dom";

export interface AddModalOptions {
  defaultCategory: Category;
  defaultStatus: WorkStatus;
  onCreated: (work: WorkDetail) => void;
}

const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

interface CategoryFormConfig {
  titleLabel: string;
  descLabel: string;
  showTotal: boolean;
  totalLabel: string;
}

const CATEGORY_CONFIG: Record<Category, CategoryFormConfig> = {
  game: {
    titleLabel: "Tên game *",
    descLabel: "Mô tả",
    showTotal: false,
    totalLabel: "",
  },
  anime: {
    titleLabel: "Tên anime *",
    descLabel: "Tóm tắt",
    showTotal: true,
    totalLabel: "Số tập",
  },
  manga: {
    titleLabel: "Tên manga *",
    descLabel: "Tóm tắt",
    showTotal: true,
    totalLabel: "Số vol",
  },
  novel: {
    titleLabel: "Tên novel *",
    descLabel: "Tóm tắt",
    showTotal: true,
    totalLabel: "Số vol",
  },
};

function readImageAsDataURL(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    if (file.size > MAX_IMAGE_BYTES) {
      reject(new Error("Ảnh bìa vượt quá giới hạn 10 MB."));
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") {
        resolve(reader.result);
      } else {
        reject(new Error("Không đọc được dữ liệu ảnh."));
      }
    };
    reader.onerror = () => reject(new Error("Lỗi đọc file ảnh."));
    reader.readAsDataURL(file);
  });
}

export function openManualAddModal(opts: AddModalOptions): void {
  let selectedCategory: Category = opts.defaultCategory;

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  // Header
  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", "Thêm tác phẩm"));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  // Thanh chọn nhanh 4 loại ngay đầu hộp thoại
  const catBar = el("div", "category-tabs");
  const catButtons = new Map<Category, HTMLButtonElement>();
  for (const c of CATEGORIES) {
    const btn = el("button", "category-tab", c.label);
    btn.type = "button";
    catButtons.set(c.id, btn);
    catBar.append(btn);
  }

  // Form
  const form = el("form", "modal-form");
  const body = el("div", "modal-body add-modal-grid");

  // === Cột trái: Khu vực ảnh bìa 2:3 (hỗ trợ Ctrl+V và chọn file) ===
  const coverCol = el("div", "cover-picker");
  const coverPreview = el("div", "cover-dropzone");
  const coverEmpty = el("div", "cover-dropzone-empty");
  coverEmpty.append(
    createIcon("image", 20),
    el("span", "cover-dropzone-title", "Chưa có bìa"),
    el("span", "cover-dropzone-hint", "Dán bằng Ctrl+V")
  );
  const coverImg = el("img", "cover-dropzone-img");
  coverImg.alt = "Xem trước ảnh bìa";
  coverImg.hidden = true;
  coverPreview.append(coverEmpty, coverImg);

  const fileInput = el("input");
  fileInput.type = "file";
  fileInput.accept = "image/png,image/jpeg,image/webp,image/gif";
  fileInput.hidden = true;

  const coverActions = el("div", "cover-actions");
  const pickBtn = el("button", "btn btn-ghost btn-sm");
  pickBtn.type = "button";
  pickBtn.append(createIcon("upload", 13), el("span", undefined, "Chọn ảnh"));
  const clearCoverBtn = el("button", "btn btn-ghost btn-sm");
  clearCoverBtn.type = "button";
  clearCoverBtn.append(createIcon("trash", 13), el("span", undefined, "Xóa"));
  clearCoverBtn.disabled = true;
  coverActions.append(pickBtn, clearCoverBtn);

  coverCol.append(coverPreview, coverActions, fileInput);

  let coverDataUrl = "";
  const setCover = (dataUrl: string) => {
    coverDataUrl = dataUrl;
    if (dataUrl) {
      coverImg.src = dataUrl;
      coverImg.hidden = false;
      coverEmpty.hidden = true;
      clearCoverBtn.disabled = false;
    } else {
      coverImg.removeAttribute("src");
      coverImg.hidden = true;
      coverEmpty.hidden = false;
      clearCoverBtn.disabled = true;
    }
  };

  // === Cột phải: Các trường thông tin đổi theo mục đang chọn ===
  const fieldsCol = el("div", "form-fields");

  // 1. Tên tác phẩm (bắt buộc)
  const titleGroup = el("div", "field");
  const titleLabel = el("label", "field-label");
  titleLabel.htmlFor = "mv-add-title";
  const titleInput = el("input", "input");
  titleInput.id = "mv-add-title";
  titleInput.type = "text";
  titleInput.required = true;
  const dupWarn = el("div", "dup-warning");
  dupWarn.hidden = true;
  titleGroup.append(titleLabel, titleInput, dupWarn);

  // 2. Hàng Trạng thái + Năm + Số tập/vol (chỉ hiện với Anime/Manga/Novel)
  const rowMeta = el("div", "field-row-meta");

  const statusGroup = el("div", "field");
  const statusLabelEl = el("label", "field-label", "Trạng thái *");
  statusLabelEl.htmlFor = "mv-add-status";
  const statusSelect = el("select", "select");
  statusSelect.id = "mv-add-status";
  const statusOptions = new Map<WorkStatus, HTMLOptionElement>();
  for (const st of STATUS_IDS) {
    const opt = el("option", undefined, statusLabel(st, selectedCategory));
    opt.value = st;
    if (st === opts.defaultStatus) opt.selected = true;
    statusOptions.set(st, opt);
    statusSelect.append(opt);
  }
  statusGroup.append(statusLabelEl, statusSelect);

  const yearGroup = el("div", "field");
  const yearLabelEl = el("label", "field-label", "Năm");
  yearLabelEl.htmlFor = "mv-add-year";
  const yearInput = el("input", "input input-mono");
  yearInput.id = "mv-add-year";
  yearInput.type = "number";
  yearInput.min = "1900";
  yearInput.max = "2100";
  yearGroup.append(yearLabelEl, yearInput);

  const totalGroup = el("div", "field");
  const totalLabelEl = el("label", "field-label");
  totalLabelEl.htmlFor = "mv-add-total";
  const totalInput = el("input", "input input-mono");
  totalInput.id = "mv-add-total";
  totalInput.type = "number";
  totalInput.min = "1";
  totalInput.max = "99999";
  totalGroup.append(totalLabelEl, totalInput);

  rowMeta.append(statusGroup, yearGroup, totalGroup);

  // 3. Studio (Game, Anime) / Tác giả (Manga, Novel)
  const creatorGroup = el("div", "field");
  const creatorLabelEl = el("label", "field-label");
  creatorLabelEl.htmlFor = "mv-add-creators";
  const creatorInput = el("input", "input");
  creatorInput.id = "mv-add-creators";
  creatorInput.type = "text";
  creatorInput.placeholder = "Cách nhau bằng dấu phẩy";
  creatorGroup.append(creatorLabelEl, creatorInput);

  // 4. Hệ máy đã chơi (chỉ hiện khi chọn Game)
  const platGroup = el("div", "field");
  platGroup.append(el("span", "field-label", "Hệ máy đã chơi"));
  const platChecks = el("div", "platform-checks");
  const platformCheckboxes: HTMLInputElement[] = [];
  for (const name of MANUAL_GAME_PLATFORMS) {
    const lbl = el("label", "checkbox-chip");
    const cb = el("input");
    cb.type = "checkbox";
    cb.value = name;
    platformCheckboxes.push(cb);
    lbl.append(cb, el("span", undefined, name));
    platChecks.append(lbl);
  }
  const extraPlatInput = el("input", "input");
  extraPlatInput.type = "text";
  extraPlatInput.placeholder = "Hệ máy khác...";
  platGroup.append(platChecks, extraPlatInput);

  // 5. Tên phụ
  const aliasGroup = el("div", "field");
  const aliasLabel = el("label", "field-label", "Tên phụ");
  aliasLabel.htmlFor = "mv-add-aliases";
  const aliasInput = el("input", "input");
  aliasInput.id = "mv-add-aliases";
  aliasInput.type = "text";
  aliasInput.placeholder = "Cách nhau bằng dấu phẩy";
  aliasGroup.append(aliasLabel, aliasInput);

  // 6. Mô tả / Tóm tắt
  const descGroup = el("div", "field");
  const descLabelEl = el("label", "field-label");
  descLabelEl.htmlFor = "mv-add-desc";
  const descInput = el("textarea", "textarea");
  descInput.id = "mv-add-desc";
  descInput.rows = 3;
  descGroup.append(descLabelEl, descInput);

  const errorBanner = el("div", "form-error");
  errorBanner.hidden = true;

  fieldsCol.append(titleGroup, rowMeta, creatorGroup, platGroup, aliasGroup, descGroup, errorBanner);
  body.append(coverCol, fieldsCol);

  // Footer
  const footer = el("div", "modal-footer");
  const hint = el("span", "modal-footer-hint", "Ctrl+V dán bìa · Enter lưu · Esc đóng");
  const footerBtns = el("div", "modal-footer-actions");
  const cancelBtn = el("button", "btn btn-ghost");
  cancelBtn.type = "button";
  cancelBtn.textContent = "Hủy";
  const submitBtn = el("button", "btn btn-primary");
  submitBtn.type = "submit";
  submitBtn.textContent = "Thêm";
  footerBtns.append(cancelBtn, submitBtn);
  footer.append(hint, footerBtns);

  form.append(body, footer);
  modal.append(header, catBar, form);
  backdrop.append(modal);

  // Cập nhật toàn bộ nhãn và trường hiển thị khi đổi giữa Game / Anime / Manga / Novel.
  const applyCategoryUI = (cat: Category) => {
    selectedCategory = cat;
    const cfg = CATEGORY_CONFIG[cat];

    for (const [id, btn] of catButtons.entries()) {
      btn.classList.toggle("active", id === cat);
    }

    titleLabel.textContent = cfg.titleLabel;

    for (const st of STATUS_IDS) {
      const opt = statusOptions.get(st);
      if (opt) opt.textContent = statusLabel(st, cat);
    }

    totalGroup.hidden = !cfg.showTotal;
    rowMeta.classList.toggle("has-total", cfg.showTotal);
    if (cfg.showTotal) {
      totalLabelEl.textContent = cfg.totalLabel;
    }

    creatorLabelEl.textContent = creatorLabel(cat);
    platGroup.hidden = cat !== "game";
    descLabelEl.textContent = cfg.descLabel;
  };

  // Kiểm tra trùng tên trong cùng mục (debounce nhẹ 250ms).
  let dupTimer: number | undefined;
  const checkDup = () => {
    window.clearTimeout(dupTimer);
    const title = titleInput.value.trim();
    if (!title) {
      dupWarn.hidden = true;
      return;
    }
    const targetCat = selectedCategory;
    dupTimer = window.setTimeout(async () => {
      try {
        const matches = await api.checkDuplicateTitle(targetCat, title);
        if (matches.length > 0 && titleInput.value.trim() === title && selectedCategory === targetCat) {
          dupWarn.replaceChildren(
            createIcon("alert", 13),
            el(
              "span",
              undefined,
              `Đã có tác phẩm trùng tên trong mục này: "${matches[0].title}" (vẫn có thể thêm).`
            )
          );
          dupWarn.hidden = false;
        } else {
          dupWarn.hidden = true;
        }
      } catch {
        dupWarn.hidden = true;
      }
    }, 250);
  };

  for (const [id, btn] of catButtons.entries()) {
    btn.addEventListener("click", () => {
      if (selectedCategory === id) return;
      applyCategoryUI(id);
      checkDup();
    });
  }
  applyCategoryUI(selectedCategory);

  titleInput.addEventListener("input", checkDup);

  // Chọn file ảnh
  pickBtn.addEventListener("click", () => fileInput.click());
  fileInput.addEventListener("change", async () => {
    const file = fileInput.files?.[0];
    if (!file) return;
    try {
      errorBanner.hidden = true;
      const dataUrl = await readImageAsDataURL(file);
      setCover(dataUrl);
    } catch (err) {
      errorBanner.textContent = err instanceof Error ? err.message : "Không đọc được ảnh.";
      errorBanner.hidden = false;
    } finally {
      fileInput.value = "";
    }
  });
  clearCoverBtn.addEventListener("click", () => setCover(""));

  // Hỗ trợ dán ảnh bìa trực tiếp bằng Ctrl+V khi modal đang mở.
  const onPaste = async (e: ClipboardEvent) => {
    const items = e.clipboardData?.items;
    if (!items) return;
    for (const item of Array.from(items)) {
      if (item.type.startsWith("image/")) {
        const blob = item.getAsFile();
        if (!blob) continue;
        e.preventDefault();
        try {
          errorBanner.hidden = true;
          const dataUrl = await readImageAsDataURL(blob);
          setCover(dataUrl);
        } catch (err) {
          errorBanner.textContent = err instanceof Error ? err.message : "Không dán được ảnh bìa.";
          errorBanner.hidden = false;
        }
        return;
      }
    }
  };

  const cleanup = () => {
    window.clearTimeout(dupTimer);
    window.removeEventListener("paste", onPaste);
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      cleanup();
    }
  };

  window.addEventListener("paste", onPaste);
  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", cleanup);
  cancelBtn.addEventListener("click", cleanup);
  backdrop.addEventListener("click", (e) => {
    if (e.target === backdrop) cleanup();
  });

  // Lưu tác phẩm
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    errorBanner.hidden = true;

    const title = titleInput.value.trim();
    if (!title) {
      errorBanner.textContent = "Vui lòng nhập tên tác phẩm.";
      errorBanner.hidden = false;
      titleInput.focus();
      return;
    }

    let year: number | null = null;
    const rawYear = yearInput.value.trim();
    if (rawYear !== "") {
      const parsed = Number.parseInt(rawYear, 10);
      if (Number.isNaN(parsed) || parsed < 1900 || parsed > 2100) {
        errorBanner.textContent = "Năm phải nằm trong khoảng 1900–2100.";
        errorBanner.hidden = false;
        yearInput.focus();
        return;
      }
      year = parsed;
    }

    let total: number | null = null;
    if (CATEGORY_CONFIG[selectedCategory].showTotal) {
      const rawTotal = totalInput.value.trim();
      if (rawTotal !== "") {
        const parsed = Number.parseInt(rawTotal, 10);
        if (Number.isNaN(parsed) || parsed <= 0) {
          errorBanner.textContent = "Số tập/vol phải lớn hơn 0.";
          errorBanner.hidden = false;
          totalInput.focus();
          return;
        }
        total = parsed;
      }
    }

    const aliases = aliasInput.value
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.length > 0);

    const creators = creatorInput.value
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.length > 0);

    const platforms: string[] = [];
    if (selectedCategory === "game") {
      for (const cb of platformCheckboxes) {
        if (cb.checked) platforms.push(cb.value);
      }
      for (const extra of extraPlatInput.value.split(",")) {
        const trimmed = extra.trim();
        if (trimmed) platforms.push(trimmed);
      }
    }

    submitBtn.disabled = true;
    submitBtn.textContent = "Đang lưu...";
    try {
      const created = await api.createManualWork({
        category: selectedCategory,
        status: statusSelect.value as WorkStatus,
        title,
        year,
        total,
        description: descInput.value.trim(),
        coverDataUrl,
        aliases,
        creators,
        platforms,
      });
      cleanup();
      opts.onCreated(created);
    } catch (err) {
      errorBanner.textContent =
        err instanceof Error ? err.message : "Không thể lưu tác phẩm. Vui lòng thử lại.";
      errorBanner.hidden = false;
      submitBtn.disabled = false;
      submitBtn.textContent = "Thêm";
    }
  });

  document.body.append(backdrop);
  titleInput.focus();
}
