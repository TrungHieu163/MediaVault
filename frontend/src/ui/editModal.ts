import {
  api,
  categoryLabel,
  coverUrl,
  creatorLabel,
  MANUAL_GAME_PLATFORMS,
  RELEASE_STATUS_OPTIONS,
  ReleaseStatus,
  STATUS_IDS,
  statusLabel,
  WorkDetail,
  WorkStatus,
} from "../api/client";
import { createIcon, el } from "./dom";
import {
  bindBackdropOutsideClose,
  createCloseGuard,
  isTopmostModal,
} from "./modalGuard";
import { createTagPicker } from "./tagPicker";

export interface EditModalOptions {
  work: WorkDetail;
  onUpdated: (work: WorkDetail) => void;
}

const MAX_IMAGE_BYTES = 10 * 1024 * 1024;

function readImageAsDataURL(file: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    if (file.size > MAX_IMAGE_BYTES) {
      reject(new Error("Ảnh bìa vượt quá giới hạn 10 MB."));
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === "string") resolve(reader.result);
      else reject(new Error("Không đọc được dữ liệu ảnh."));
    };
    reader.onerror = () => reject(new Error("Lỗi đọc file ảnh."));
    reader.readAsDataURL(file);
  });
}

export function openEditModal(opts: EditModalOptions): void {
  const { work } = opts;
  const cat = work.category;
  const showTotal = cat !== "game";
  const hasSource = work.source !== "";
  const lockedSet = new Set(work.lockedFields.map((f) => f.field));

  const createFieldLabel = (text: string, lockKey: string, htmlFor?: string): HTMLElement => {
    const row = el("div", "field-label-row");
    const lbl = el("label", "field-label", text);
    if (htmlFor) lbl.htmlFor = htmlFor;
    row.append(lbl);
    if (hasSource && lockedSet.has(lockKey)) {
      const badge = el("span", "field-lock-badge");
      badge.title = "Trường này đã sửa tay và đang khóa (làm mới sẽ không ghi đè)";
      badge.append(createIcon("lock", 10), el("span", undefined, "Đã khóa"));
      row.append(badge);
    }
    return row;
  };

  const backdrop = el("div", "modal-backdrop");
  const modal = el("div", "modal");
  modal.setAttribute("role", "dialog");
  modal.setAttribute("aria-modal", "true");

  // Header
  const header = el("div", "modal-header");
  header.append(el("h2", "modal-title", `Chỉnh sửa · ${categoryLabel(cat)}`));
  const closeBtn = el("button", "icon-btn");
  closeBtn.type = "button";
  closeBtn.title = "Đóng (Esc)";
  closeBtn.append(createIcon("close", 14));
  header.append(closeBtn);

  const form = el("form", "modal-form");
  const body = el("div", "modal-body add-modal-grid");

  // === Cột trái: Ảnh bìa ===
  const coverCol = el("div", "cover-picker");
  if (hasSource && lockedSet.has("cover")) {
    coverCol.append(createFieldLabel("Ảnh bìa", "cover"));
  }
  const coverPreview = el("div", "cover-dropzone");
  const coverEmpty = el("div", "cover-dropzone-empty");
  coverEmpty.append(
    createIcon("image", 20),
    el("span", "cover-dropzone-title", "Chưa có bìa"),
    el("span", "cover-dropzone-hint", "Dán bằng Ctrl+V")
  );
  const coverImg = el("img", "cover-dropzone-img");
  coverImg.alt = "Ảnh bìa";
  coverImg.hidden = true;
  coverPreview.append(coverEmpty, coverImg);

  const fileInput = el("input");
  fileInput.type = "file";
  fileInput.accept = "image/png,image/jpeg,image/webp,image/gif";
  fileInput.hidden = true;

  const coverActions = el("div", "cover-actions");
  const pickBtn = el("button", "btn btn-ghost btn-sm");
  pickBtn.type = "button";
  pickBtn.append(createIcon("upload", 13), el("span", undefined, "Đổi ảnh"));
  const clearCoverBtn = el("button", "btn btn-ghost btn-sm");
  clearCoverBtn.type = "button";
  clearCoverBtn.append(createIcon("trash", 13), el("span", undefined, "Xóa"));
  coverActions.append(pickBtn, clearCoverBtn);
  coverCol.append(coverPreview, coverActions, fileInput);

  let coverAction: "keep" | "replace" | "clear" = "keep";
  let coverDataUrl = "";

  const showPreview = (src: string) => {
    coverPreview.classList.toggle("has-image", Boolean(src));
    if (src) {
      coverImg.src = src;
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
  showPreview(coverUrl(work.coverFile));

  // === Cột phải: Các trường chỉnh sửa ===
  const fieldsCol = el("div", "form-fields");

  // 1. Tên tác phẩm
  const titleGroup = el("div", "field");
  const titleInput = el("input", "input");
  titleInput.id = "mv-edit-title";
  titleInput.type = "text";
  titleInput.required = true;
  titleInput.value = work.title;
  titleGroup.append(
    createFieldLabel(`Tên ${categoryLabel(cat).toLowerCase()} *`, "title", "mv-edit-title"),
    titleInput
  );

  // 2. Hàng Trạng thái + Năm + Số tập / Số vol + Số chap (tách riêng cho Manga & Novel)
  const showChap = cat === "manga" || cat === "novel";
  const rowMeta = el(
    "div",
    showChap
      ? "field-row-meta has-vol-chap"
      : showTotal
        ? "field-row-meta has-total"
        : "field-row-meta"
  );

  const statusGroup = el("div", "field");
  const statusLbl = el("label", "field-label", "Trạng thái *");
  statusLbl.htmlFor = "mv-edit-status";
  const statusSelect = el("select", "select");
  statusSelect.id = "mv-edit-status";
  for (const st of STATUS_IDS) {
    const opt = el("option", undefined, statusLabel(st, cat));
    opt.value = st;
    if (st === work.status) opt.selected = true;
    statusSelect.append(opt);
  }
  statusGroup.append(statusLbl, statusSelect);

  const yearGroup = el("div", "field");
  const yearInput = el("input", "input input-mono");
  yearInput.id = "mv-edit-year";
  yearInput.type = "number";
  yearInput.min = "1900";
  yearInput.max = "2100";
  if (work.year) yearInput.value = String(work.year);
  yearGroup.append(createFieldLabel("Năm", "year", "mv-edit-year"), yearInput);

  const totalGroup = el("div", "field");
  totalGroup.hidden = !showTotal;
  const totalInput = el("input", "input input-mono");
  totalInput.id = "mv-edit-total";
  totalInput.type = "number";
  totalInput.min = "1";
  totalInput.max = "99999";
  const initialVolTotal =
    (cat === "manga" || cat === "novel") && work.unit === "chapter" ? null : work.total;
  if (initialVolTotal) totalInput.value = String(initialVolTotal);
  totalGroup.append(
    createFieldLabel(cat === "anime" ? "Số tập" : "Số vol", "total", "mv-edit-total"),
    totalInput
  );

  const chapGroup = el("div", "field");
  chapGroup.hidden = !showChap;
  const chapInput = el("input", "input input-mono");
  chapInput.id = "mv-edit-chapters";
  chapInput.type = "number";
  chapInput.min = "1";
  chapInput.max = "99999";
  if (work.chapters) chapInput.value = String(work.chapters);
  chapGroup.append(
    createFieldLabel("Số chap", "chapters", "mv-edit-chapters"),
    chapInput
  );

  rowMeta.append(statusGroup, yearGroup, totalGroup, chapGroup);

  // 2b. Tình trạng phát hành (chỉ Anime, Manga, Novel — tách khỏi trạng thái xem/đọc)
  const relStatusGroup = el("div", "field");
  relStatusGroup.hidden = cat === "game";
  const relStatusSelect = el("select", "select");
  relStatusSelect.id = "mv-edit-release-status";
  const rsEmptyOpt = el("option", undefined, "— (Để trống)");
  rsEmptyOpt.value = "";
  relStatusSelect.append(rsEmptyOpt);
  for (const rs of RELEASE_STATUS_OPTIONS) {
    const opt = el("option", undefined, rs.label);
    opt.value = rs.id;
    if (rs.id === work.releaseStatus) opt.selected = true;
    relStatusSelect.append(opt);
  }
  relStatusGroup.append(
    createFieldLabel("Tình trạng phát hành", "release_status", "mv-edit-release-status"),
    relStatusSelect
  );

  // 3. Studio / Tác giả
  const creatorGroup = el("div", "field");
  const creatorInput = el("input", "input");
  creatorInput.id = "mv-edit-creators";
  creatorInput.type = "text";
  creatorInput.placeholder = "Cách nhau bằng dấu phẩy";
  creatorInput.value = work.creators.join(", ");
  creatorGroup.append(
    createFieldLabel(creatorLabel(cat), "creators", "mv-edit-creators"),
    creatorInput
  );

  // 4. Hệ máy đã chơi (chỉ Game)
  const platGroup = el("div", "field");
  platGroup.hidden = cat !== "game";
  const platformCheckboxes: HTMLInputElement[] = [];
  const extraPlatInput = el("input", "input");
  if (cat === "game") {
    platGroup.append(el("span", "field-label", "Hệ máy đã chơi"));
    const platChecks = el("div", "platform-checks");
    const playedSet = new Set(work.platforms.filter((p) => p.played).map((p) => p.name.toLowerCase()));
    const knownNames = new Set(MANUAL_GAME_PLATFORMS.map((p) => p.toLowerCase()));
    const allCheckboxNames = [...MANUAL_GAME_PLATFORMS];
    for (const p of work.platforms) {
      if (!knownNames.has(p.name.toLowerCase())) {
        allCheckboxNames.push(p.name);
        knownNames.add(p.name.toLowerCase());
      }
    }
    for (const name of allCheckboxNames) {
      const lbl = el("label", "checkbox-chip");
      const cb = el("input");
      cb.type = "checkbox";
      cb.value = name;
      cb.checked = playedSet.has(name.toLowerCase());
      platformCheckboxes.push(cb);
      lbl.append(cb, el("span", undefined, name));
      platChecks.append(lbl);
    }
    extraPlatInput.type = "text";
    extraPlatInput.placeholder = "Hệ máy khác...";
    platGroup.append(platChecks, extraPlatInput);
  }

  // 5. Tên phụ (phần tự nhập)
  const aliasGroup = el("div", "field");
  const aliasLbl = el("label", "field-label", "Tên phụ");
  aliasLbl.htmlFor = "mv-edit-aliases";
  const aliasInput = el("input", "input");
  aliasInput.id = "mv-edit-aliases";
  aliasInput.type = "text";
  aliasInput.placeholder = "Cách nhau bằng dấu phẩy";
  const userAliases = work.aliases.filter((a) => a.origin === "user").map((a) => a.name);
  aliasInput.value = userAliases.join(", ");
  aliasGroup.append(aliasLbl, aliasInput);

  // 5b. Tag tự thêm (màu nhấn riêng, có chọn nhanh từ tag có sẵn)
  const userTagsGroup = el("div", "field");
  const userTagsLbl = el("label", "field-label", "Tag tự thêm");
  userTagsLbl.htmlFor = "mv-edit-user-tags";
  const userTagPicker = createTagPicker("mv-edit-user-tags", work.userTags ?? []);
  userTagsGroup.append(userTagsLbl, userTagPicker.container);

  // 6. Mô tả / Tóm tắt
  const descGroup = el("div", "field");
  const descInput = el("textarea", "textarea");
  descInput.id = "mv-edit-desc";
  descInput.rows = 4;
  descInput.value = work.description;
  descGroup.append(
    createFieldLabel(cat === "game" ? "Mô tả" : "Tóm tắt", "description", "mv-edit-desc"),
    descInput
  );

  const errorBanner = el("div", "form-error");
  errorBanner.hidden = true;

  fieldsCol.append(
    titleGroup,
    rowMeta,
    relStatusGroup,
    creatorGroup,
    platGroup,
    aliasGroup,
    userTagsGroup,
    descGroup,
    errorBanner
  );
  body.append(coverCol, fieldsCol);

  // Footer
  const footer = el("div", "modal-footer");
  const hint = el(
    "span",
    "modal-footer-hint",
    hasSource
      ? "Chỉ trường bạn sửa đổi mới bị khóa · Ctrl+V dán bìa · Esc đóng"
      : "Ctrl+V dán bìa · Enter lưu · Esc đóng"
  );
  const footerBtns = el("div", "modal-footer-actions");
  const cancelBtn = el("button", "btn btn-ghost", "Hủy");
  cancelBtn.type = "button";
  const submitBtn = el("button", "btn btn-primary", "Lưu thay đổi");
  submitBtn.type = "submit";
  footerBtns.append(cancelBtn, submitBtn);
  footer.append(hint, footerBtns);

  form.append(body, footer);
  modal.append(header, form);
  backdrop.append(modal);

  // Chọn ảnh / xóa ảnh / dán Ctrl+V
  pickBtn.addEventListener("click", () => fileInput.click());
  fileInput.addEventListener("change", async () => {
    const file = fileInput.files?.[0];
    if (!file) return;
    try {
      errorBanner.hidden = true;
      const dataUrl = await readImageAsDataURL(file);
      coverAction = "replace";
      coverDataUrl = dataUrl;
      showPreview(dataUrl);
    } catch (err) {
      errorBanner.textContent = err instanceof Error ? err.message : "Không đọc được ảnh.";
      errorBanner.hidden = false;
    } finally {
      fileInput.value = "";
    }
  });
  clearCoverBtn.addEventListener("click", () => {
    coverAction = "clear";
    coverDataUrl = "";
    showPreview("");
  });

  const onPaste = async (e: ClipboardEvent) => {
    if (!isTopmostModal(backdrop)) return;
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
          coverAction = "replace";
          coverDataUrl = dataUrl;
          showPreview(dataUrl);
        } catch (err) {
          errorBanner.textContent = err instanceof Error ? err.message : "Không dán được ảnh.";
          errorBanner.hidden = false;
        }
        return;
      }
    }
  };

  const getFormSnapshot = (): string =>
    JSON.stringify({
      status: statusSelect.value,
      title: titleInput.value,
      year: yearInput.value,
      total: totalInput.value,
      chapters: chapInput.value,
      releaseStatus: relStatusSelect.value,
      creators: creatorInput.value,
      aliases: aliasInput.value,
      desc: descInput.value,
      extraPlat: extraPlatInput.value,
      platforms: platformCheckboxes.map((cb) => cb.checked),
      userTags: userTagPicker.getTags(),
      coverAction,
      coverDataUrl,
    });
  const initialSnapshot = getFormSnapshot();

  const guardClose = createCloseGuard(() => getFormSnapshot() !== initialSnapshot, {
    title: "Bỏ thay đổi chưa lưu?",
    message: "Bạn đã chỉnh sửa thông tin tác phẩm nhưng chưa lưu.",
    subtext: "Nếu đóng ngay, các thay đổi vừa sửa sẽ không được lưu lại.",
    confirmLabel: "Đóng và bỏ",
    cancelLabel: "Tiếp tục sửa",
  });

  let saving = false;
  let closed = false;

  const requestClose = () => {
    if (saving) return;
    void guardClose(cleanup);
  };

  const unbindBackdrop = bindBackdropOutsideClose(backdrop, requestClose);

  const cleanup = () => {
    closed = true;
    unbindBackdrop();
    window.removeEventListener("paste", onPaste);
    window.removeEventListener("keydown", onKeyDown);
    backdrop.remove();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape" && isTopmostModal(backdrop)) {
      e.preventDefault();
      requestClose();
    }
  };

  window.addEventListener("paste", onPaste);
  window.addEventListener("keydown", onKeyDown);
  closeBtn.addEventListener("click", requestClose);
  cancelBtn.addEventListener("click", requestClose);

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (saving || closed) return;
    errorBanner.hidden = true;

    const title = titleInput.value.trim();
    if (!title) {
      errorBanner.textContent = "Tên tác phẩm không được để trống.";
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
    if (showTotal) {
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

    let chapters: number | null = null;
    if (showChap) {
      const rawChap = chapInput.value.trim();
      if (rawChap !== "") {
        const parsed = Number.parseInt(rawChap, 10);
        if (Number.isNaN(parsed) || parsed <= 0) {
          errorBanner.textContent = "Số chap phải lớn hơn 0.";
          errorBanner.hidden = false;
          chapInput.focus();
          return;
        }
        chapters = parsed;
      }
    }

    const aliases = aliasInput.value
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.length > 0);

    const userTags = userTagPicker.getTags();

    const creators = creatorInput.value
      .split(",")
      .map((s) => s.trim())
      .filter((s) => s.length > 0);

    const platforms: string[] = [];
    if (cat === "game") {
      for (const cb of platformCheckboxes) {
        if (cb.checked) platforms.push(cb.value);
      }
      for (const extra of extraPlatInput.value.split(",")) {
        const trimmed = extra.trim();
        if (trimmed) platforms.push(trimmed);
      }
    }

    saving = true;
    submitBtn.disabled = true;
    cancelBtn.disabled = true;
    closeBtn.disabled = true;
    submitBtn.textContent = "Đang lưu...";
    try {
      const updated = await api.updateWork({
        uuid: work.uuid,
        status: statusSelect.value as WorkStatus,
        title,
        year,
        total,
        chapters,
        releaseStatus: cat === "game" ? "" : (relStatusSelect.value as ReleaseStatus | ""),
        description: descInput.value.trim(),
        coverAction,
        coverDataUrl,
        aliases,
        userTags,
        creators,
        platforms,
      });
      saving = false;
      if (closed) return;
      cleanup();
      opts.onUpdated(updated);
    } catch (err) {
      saving = false;
      if (closed) return;
      errorBanner.textContent =
        err instanceof Error ? err.message : "Không thể cập nhật tác phẩm.";
      errorBanner.hidden = false;
      submitBtn.disabled = false;
      cancelBtn.disabled = false;
      closeBtn.disabled = false;
      submitBtn.textContent = "Lưu thay đổi";
    }
  });

  document.body.append(backdrop);
  titleInput.focus();
}
