import { api } from "../api/client";
import { el } from "./dom";

export interface TagPickerControl {
  container: HTMLElement;
  getTags: () => string[];
}

function parseTagList(raw: string): string[] {
  const seen = new Set<string>();
  const out: string[] = [];
  for (const part of raw.split(",")) {
    const trimmed = part.trim();
    if (!trimmed) continue;
    const key = trimmed.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(trimmed);
  }
  return out;
}

/**
 * Tạo ô nhập Tag tự thêm kèm danh sách tag có sẵn trong thư viện để tick chọn nhanh.
 * Tag tự thêm đã dùng trước đó sẽ được đưa lên đầu và tô màu nhấn.
 */
export function createTagPicker(inputId: string, initialTags: string[] = []): TagPickerControl {
  const wrap = el("div", "tag-picker-wrap");

  const input = el("input", "input");
  input.id = inputId;
  input.type = "text";
  input.placeholder = "Cách nhau bằng dấu phẩy (vd: Yêu thích, Đọc lại)";
  input.value = initialTags.join(", ");

  const box = el("div", "tag-picker-box");
  box.hidden = true;

  const filterInput = el("input", "input tag-picker-filter");
  filterInput.type = "text";
  filterInput.placeholder = "Lọc nhanh tag có sẵn...";
  filterInput.hidden = true;

  const listEl = el("div", "tag-picker-chips");
  box.append(filterInput, listEl);
  wrap.append(input, box);

  let allCandidates: { name: string; isUser: boolean }[] = [];
  const cbMap = new Map<string, HTMLInputElement>();

  const syncCheckboxesFromInput = () => {
    const selected = new Set(parseTagList(input.value).map((s) => s.toLowerCase()));
    for (const [key, cb] of cbMap.entries()) {
      cb.checked = selected.has(key);
    }
  };

  const toggleTagInInput = (name: string, checked: boolean) => {
    const list = parseTagList(input.value);
    const key = name.toLowerCase();
    if (checked) {
      if (!list.some((x) => x.toLowerCase() === key)) {
        list.push(name);
      }
    } else {
      const idx = list.findIndex((x) => x.toLowerCase() === key);
      if (idx >= 0) list.splice(idx, 1);
    }
    input.value = list.join(", ");
  };

  const renderCandidates = () => {
    const q = filterInput.value.trim().toLowerCase();
    const selected = new Set(parseTagList(input.value).map((s) => s.toLowerCase()));
    cbMap.clear();

    const filtered = q
      ? allCandidates.filter((c) => c.name.toLowerCase().includes(q))
      : allCandidates;

    if (filtered.length === 0) {
      listEl.replaceChildren(el("span", "muted-text", "Không có tag khớp."));
      return;
    }

    const frag = document.createDocumentFragment();
    for (const cand of filtered) {
      const key = cand.name.toLowerCase();
      const lbl = el(
        "label",
        cand.isUser ? "checkbox-chip tag-picker-chip is-user" : "checkbox-chip tag-picker-chip"
      );
      const cb = el("input");
      cb.type = "checkbox";
      cb.checked = selected.has(key);
      cb.addEventListener("change", () => {
        toggleTagInInput(cand.name, cb.checked);
      });
      cbMap.set(key, cb);
      lbl.append(cb, el("span", undefined, cand.name));
      frag.append(lbl);
    }
    listEl.replaceChildren(frag);
  };

  input.addEventListener("input", syncCheckboxesFromInput);
  filterInput.addEventListener("input", renderCandidates);

  // Tải danh sách tag hiện có trong thư viện (ưu tiên tag tự thêm lên đầu).
  void api
    .getFilterOptions()
    .then((opts) => {
      const userSet = new Set((opts.userTags ?? []).map((s) => s.toLowerCase()));
      const seen = new Set<string>();
      const merged: { name: string; isUser: boolean }[] = [];

      for (const ut of opts.userTags ?? []) {
        const k = ut.toLowerCase();
        if (!seen.has(k)) {
          seen.add(k);
          merged.push({ name: ut, isUser: true });
        }
      }
      for (const t of opts.tags ?? []) {
        const k = t.toLowerCase();
        if (!seen.has(k)) {
          seen.add(k);
          merged.push({ name: t, isUser: userSet.has(k) });
        }
      }

      if (merged.length === 0) {
        box.hidden = true;
        return;
      }
      allCandidates = merged;
      filterInput.hidden = merged.length <= 10;
      box.hidden = false;
      renderCandidates();
    })
    .catch(() => {
      box.hidden = true;
    });

  return {
    container: wrap,
    getTags: () => parseTagList(input.value),
  };
}
