import {
  api,
  categoryLabel,
  RecommendedItem,
  releaseStatusLabel,
  sourceLabel,
  STATUS_IDS,
  statusLabel,
  WorkDetail,
  WorkStatus,
} from "../api/client";
import { createIcon, el } from "./dom";
import { openConfirmActionModal } from "./confirmModal";

interface RecWorkState {
  loaded: boolean;
  loading: boolean;
  loadingMore: boolean;
  source: string;
  creatorName: string;
  creatorLabel: string;
  related: RecommendedItem[];
  creatorWorks: RecommendedItem[];
  creatorHasMore: boolean;
  notice: string;
}

const recCache = new Map<string, RecWorkState>();
const MAX_REC_CACHE = 24;

function recKey(item: RecommendedItem): string {
  return `${item.source}:${item.category}:${item.sourceId}`;
}

function setRecCache(workUUID: string, st: RecWorkState): void {
  if (recCache.size >= MAX_REC_CACHE && !recCache.has(workUUID)) {
    const oldest = recCache.keys().next().value;
    if (oldest !== undefined) recCache.delete(oldest);
  }
  recCache.set(workUUID, st);
}

function removeAddedFromAllCaches(added: RecommendedItem): void {
  const key = recKey(added);
  for (const st of recCache.values()) {
    st.related = st.related.filter((it) => recKey(it) !== key);
    st.creatorWorks = st.creatorWorks.filter((it) => recKey(it) !== key);
  }
}

export interface RecommendationsSectionOptions {
  work: WorkDetail;
  onAdded: (created: WorkDetail) => Promise<void>;
  onOpenExternal: (url: string) => void;
}

export function buildRecommendationsSection(opts: RecommendationsSectionOptions): HTMLElement {
  const { work } = opts;
  const sec = el("section", "rec-section");

  const render = () => {
    const st = recCache.get(work.uuid);
    const frag = document.createDocumentFragment();

    const head = el("div", "rec-section-head");
    head.append(el("h2", "panel-block-title", "Gợi ý"));
    if (st?.loaded && !st.loading) {
      const reloadBtn = el("button", "btn btn-ghost btn-xs");
      reloadBtn.type = "button";
      reloadBtn.title = "Tải lại gợi ý";
      reloadBtn.append(createIcon("refresh", 11), el("span", undefined, "Tải lại"));
      reloadBtn.addEventListener("click", () => void loadRecommendations());
      head.append(reloadBtn);
    }
    frag.append(head);

    if (!st || (!st.loaded && !st.loading)) {
      const triggerRow = el("div", "series-empty-row");
      triggerRow.append(
        el("span", "muted-text", "Tìm các tác phẩm liên quan và cùng tác giả/studio chưa có trong thư viện.")
      );
      const loadBtn = el("button", "btn btn-ghost btn-sm", "Xem gợi ý");
      loadBtn.type = "button";
      loadBtn.addEventListener("click", () => void loadRecommendations());
      triggerRow.append(loadBtn);
      frag.append(triggerRow);
      sec.replaceChildren(frag);
      return;
    }

    if (st.loading) {
      const loadingBox = el("div", "rec-state-box");
      const spinIcon = createIcon("refresh", 13);
      spinIcon.classList.add("spin");
      loadingBox.append(spinIcon, el("span", undefined, "Đang tải gợi ý từ nguồn..."));
      frag.append(loadingBox);
      sec.replaceChildren(frag);
      return;
    }

    if (st.notice) {
      const noticeBox = el("div", "rec-notice");
      noticeBox.append(createIcon("alert", 13), el("span", "rec-notice-text", st.notice));
      frag.append(noticeBox);
    }

    const hasRelated = st.related.length > 0;
    const hasCreator = st.creatorWorks.length > 0;

    if (!hasRelated && !hasCreator && !st.notice) {
      frag.append(
        el("div", "rec-empty-note", "Không tìm thấy tác phẩm gợi ý nào chưa có trong thư viện.")
      );
      sec.replaceChildren(frag);
      return;
    }

    if (hasRelated) {
      frag.append(
        buildRecGroup(`Liên quan (${st.related.length})`, st.related, true)
      );
    }

    if (hasCreator) {
      const groupTitle = st.creatorName
        ? `${st.creatorLabel} · ${st.creatorName} (${st.creatorWorks.length})`
        : `${st.creatorLabel} (${st.creatorWorks.length})`;
      const groupEl = buildRecGroup(groupTitle, st.creatorWorks, false);

      if (st.creatorHasMore) {
        const moreWrap = el("div", "rec-more-wrap");
        const moreBtn = el(
          "button",
          "btn btn-ghost btn-sm",
          st.loadingMore ? "Đang tải thêm..." : "Xem thêm"
        );
        moreBtn.type = "button";
        moreBtn.disabled = st.loadingMore;
        moreBtn.addEventListener("click", () => void loadMoreCreator());
        moreWrap.append(moreBtn);
        groupEl.append(moreWrap);
      }

      frag.append(groupEl);
    }

    // Ghi nguồn bắt buộc với RAWG và RanobeDB
    if (st.source === "rawg" || st.source === "ranobedb") {
      const attr = el("div", "rec-attribution");
      const link = el(
        "button",
        "source-origin-link",
        st.source === "rawg" ? "Dữ liệu từ RAWG" : "Dữ liệu từ RanobeDB"
      );
      link.type = "button";
      link.addEventListener("click", () =>
        opts.onOpenExternal(st.source === "rawg" ? "https://rawg.io" : "https://ranobedb.org")
      );
      attr.append(link);
      frag.append(attr);
    }

    sec.replaceChildren(frag);
  };

  const buildRecGroup = (
    heading: string,
    items: RecommendedItem[],
    showRelation: boolean
  ): HTMLElement => {
    const group = el("div", "rec-group");
    group.append(el("div", "rec-group-title", heading));

    const list = el("div", "rec-list");
    for (const item of items) {
      const row = el("div", "rec-row");

      const isWide = item.source === "rawg";
      if (item.coverUrl) {
        const img = el("img", isWide ? "rec-thumb is-wide" : "rec-thumb");
        img.src = item.coverUrl;
        img.alt = "";
        img.loading = "lazy";
        img.addEventListener("error", () => {
          const ph = el("div", isWide ? "rec-thumb-ph is-wide" : "rec-thumb-ph");
          ph.append(createIcon("image", 12));
          img.replaceWith(ph);
        });
        row.append(img);
      } else {
        const ph = el("div", isWide ? "rec-thumb-ph is-wide" : "rec-thumb-ph");
        ph.append(createIcon("image", 12));
        row.append(ph);
      }

      const info = el("div", "rec-info");
      const titleRow = el("div", "rec-title-row");
      if (showRelation && item.relationLabel) {
        titleRow.append(el("span", "series-role-badge", item.relationLabel));
      }
      const titleSpan = el("span", "rec-title", item.title);
      titleSpan.title = item.title;
      titleRow.append(titleSpan);
      if (item.possibleDuplicateOf) {
        const dupBadge = el("span", "source-badge-dup", "Có thể đã có");
        dupBadge.title = `Có thể trùng với "${item.possibleDuplicateOf}" đang có trong thư viện`;
        titleRow.append(dupBadge);
      }
      info.append(titleRow);

      const metaParts: string[] = [categoryLabel(item.category)];
      if (item.year) metaParts.push(String(item.year));
      if (item.category !== "game" && item.releaseStatus) {
        const rsLbl = releaseStatusLabel(item.releaseStatus);
        if (rsLbl) metaParts.push(rsLbl);
      }
      info.append(el("div", "rec-sub", metaParts.join(" · ")));

      const itemErr = el("div", "rec-item-error");
      itemErr.hidden = true;
      info.append(itemErr);

      const controls = el("div", "rec-actions");
      const statusSel = el("select", "select rec-status-select");
      statusSel.title = `Trạng thái khi thêm (${sourceLabel(item.source)})`;
      for (const stId of STATUS_IDS) {
        const opt = el("option", undefined, statusLabel(stId, item.category));
        opt.value = stId;
        if (stId === "planned") opt.selected = true;
        statusSel.append(opt);
      }

      const doAdd = async () => {
        itemErr.hidden = true;
        addBtn.disabled = true;
        statusSel.disabled = true;
        addBtn.textContent = "Đang thêm...";
        try {
          const created = await api.addWorkFromSource({
            category: item.category,
            status: statusSel.value as WorkStatus,
            source: item.source,
            sourceId: item.sourceId,
            playedPlatforms: [],
          });
          removeAddedFromAllCaches(item);
          render();
          await opts.onAdded(created);
        } catch (err) {
          addBtn.disabled = false;
          statusSel.disabled = false;
          addBtn.replaceChildren(createIcon("plus", 11), el("span", undefined, "Thêm"));
          itemErr.textContent =
            err instanceof Error ? err.message : "Không thể thêm tác phẩm này.";
          itemErr.hidden = false;
        }
      };

      const addBtn = el("button", "btn btn-primary btn-xs");
      addBtn.type = "button";
      addBtn.append(createIcon("plus", 11), el("span", undefined, "Thêm"));
      addBtn.addEventListener("click", () => {
        if (item.possibleDuplicateOf) {
          openConfirmActionModal({
            title: "Có thể đã có trong thư viện",
            message: `Tác phẩm "${item.title}" có thể đã có trong thư viện với tên "${item.possibleDuplicateOf}". Bạn vẫn muốn thêm chứ?`,
            confirmLabel: "Vẫn thêm",
            cancelLabel: "Hủy",
            onConfirm: () => doAdd(),
          });
          return;
        }
        void doAdd();
      });

      controls.append(statusSel, addBtn);
      row.append(info, controls);
      list.append(row);
    }

    group.append(list);
    return group;
  };

  const loadRecommendations = async () => {
    const prev = recCache.get(work.uuid);
    if (prev?.loading) return;

    setRecCache(work.uuid, {
      loaded: false,
      loading: true,
      loadingMore: false,
      source: "",
      creatorName: "",
      creatorLabel: "",
      related: [],
      creatorWorks: [],
      creatorHasMore: false,
      notice: "",
    });
    render();

    try {
      const res = await api.getWorkRecommendations(work.uuid);
      setRecCache(work.uuid, {
        loaded: true,
        loading: false,
        loadingMore: false,
        source: res.source ?? "",
        creatorName: res.creatorName ?? "",
        creatorLabel: res.creatorLabel ?? "Cùng tác giả",
        related: res.related ?? [],
        creatorWorks: res.creatorWorks ?? [],
        creatorHasMore: Boolean(res.creatorHasMore),
        notice: res.notice ?? "",
      });
    } catch (err) {
      setRecCache(work.uuid, {
        loaded: true,
        loading: false,
        loadingMore: false,
        source: "",
        creatorName: "",
        creatorLabel: "",
        related: [],
        creatorWorks: [],
        creatorHasMore: false,
        notice:
          err instanceof Error
            ? err.message
            : "Không tải được gợi ý lúc này (hãy kiểm tra kết nối mạng).",
      });
    }
    if (sec.isConnected) render();
  };

  const loadMoreCreator = async () => {
    const st = recCache.get(work.uuid);
    if (!st || st.loadingMore || !st.creatorHasMore) return;

    st.loadingMore = true;
    render();

    try {
      const res = await api.loadMoreCreatorRecommendations(work.uuid);
      const existing = new Set([
        ...st.related.map(recKey),
        ...st.creatorWorks.map(recKey),
      ]);
      for (const it of res.items ?? []) {
        const k = recKey(it);
        if (!existing.has(k)) {
          existing.add(k);
          st.creatorWorks.push(it);
        }
      }
      st.creatorHasMore = Boolean(res.hasMore);
      if (res.notice) st.notice = res.notice;
    } catch (err) {
      st.notice =
        err instanceof Error
          ? err.message
          : "Không tải thêm được gợi ý lúc này.";
    } finally {
      st.loadingMore = false;
    }
    if (sec.isConnected) render();
  };

  render();
  return sec;
}
