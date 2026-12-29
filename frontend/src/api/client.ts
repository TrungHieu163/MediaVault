export type Category = "game" | "anime" | "manga" | "novel";
export type CategoryFilter = "all" | Category;

export type WorkStatus = "active" | "completed" | "planned" | "dropped";
export type StatusFilter = "all" | WorkStatus;
export type ReleaseStatus = "releasing" | "finished" | "upcoming" | "hiatus" | "cancelled";
export type ViewMode = "details" | "list" | "grid";
export type ThemeMode = "dark" | "light";
export type AccentColor = string;

export interface AppPaths {
  baseDir: string;
  dataDir: string;
  dbPath: string;
  configPath: string;
  coversDir: string;
  webviewDir: string;
  backupsDir: string;
}

export interface AppInfo {
  version: string;
  webViewVersion: string;
  dbSchemaVersion: number;
  paths: AppPaths;
}

export interface WorkSummary {
  uuid: string;
  category: Category;
  status: WorkStatus;
  title: string;
  year: number | null;
  coverFile: string;
  source: string;
  creator: string;
  seriesName: string;
  total: number | null;
  chapters: number | null;
  unit: string;
  progress: number;
  partsTotal: number;
  partsDone: number;
  createdAt: string;
  updatedAt: string;
}

export interface PartItem {
  uuid: string;
  position: number;
  label: string;
  tooltip?: string;
  sourcePartId: string;
  done: boolean;
}

export interface UnmatchedPartInfo {
  uuid: string;
  label: string;
  sourcePartId: string;
}

export interface ProgressActionResult {
  detail: WorkDetail;
  suggestComplete: boolean;
}

export interface AliasItem {
  name: string;
  origin: "source" | "user";
}

export interface PlatformItem {
  name: string;
  fromSource: boolean;
  played: boolean;
}

export interface LinkItem {
  uuid: string;
  label: string;
  url: string;
  position: number;
}

export interface LockedFieldInfo {
  field:
    | "title"
    | "year"
    | "total"
    | "chapters"
    | "release_status"
    | "description"
    | "cover"
    | "creators"
    | "tags"
    | string;
  sourcePreview: string;
}

export type RefreshScope = "active" | "category" | "all";

export interface RefreshScopeCounts {
  active: number;
  category: number;
  all: number;
}

export interface BatchRefreshProgress {
  current: number;
  total: number;
  succeeded: number;
  failed: number;
  title: string;
  source: string;
  message: string;
}

export interface BatchRefreshItemResult {
  workUuid: string;
  title: string;
  source: string;
  ok: boolean;
  error: string;
}

export interface BatchRefreshResult {
  total: number;
  succeeded: number;
  failed: number;
  canceled: boolean;
  items: BatchRefreshItemResult[];
}

export interface SeriesInfo {
  uuid: string;
  name: string;
  memberCount: number;
  updatedAt: string;
}

export interface SeriesMember {
  work: WorkSummary;
  role: string;
}

export interface SeriesDetail {
  uuid: string;
  name: string;
  updatedAt: string;
  members: SeriesMember[];
}

export interface SeriesSuggestion {
  targetWork: WorkSummary;
  relationCode: string;
  relationLabel: string;
  targetSeriesUuid: string;
  targetSeriesName: string;
}

export const SERIES_ROLE_PRESETS = [
  "Nguyên tác",
  "Chuyển thể",
  "Bản gốc",
  "Phần trước",
  "Phần tiếp theo",
  "Ngoại truyện",
];

export interface WorkDetail {
  uuid: string;
  category: Category;
  status: WorkStatus;
  title: string;
  year: number | null;
  description: string;
  coverFile: string;
  total: number | null;
  chapters: number | null;
  unit: string;
  releaseStatus: ReleaseStatus | "";
  progress: number;
  notes: string;
  source: string;
  sourceId: string;
  siteUrl: string;
  syncedAt: string;
  aliases: AliasItem[];
  tags: string[];
  userTags: string[];
  creators: string[];
  sameCreatorWorks: WorkSummary[];
  series: SeriesDetail | null;
  seriesSuggestions: SeriesSuggestion[];
  platforms: PlatformItem[];
  parts: PartItem[];
  links: LinkItem[];
  lockedFields: LockedFieldInfo[];
  createdAt: string;
  updatedAt: string;
}

export interface SearchSourceItem {
  source: string;
  sourceType: Category;
  sourceId: string;
  title: string;
  nativeTitle: string;
  year: number | null;
  coverUrl: string;
  siteUrl: string;
  total: number | null;
  unit: string;
  format: string;
  releaseStatus?: ReleaseStatus | "";
  platforms: string[];
  anilistId?: string;
  alreadyInDb: boolean;
  duplicateOf: string;
  duplicateSource?: string;
  matchedAnilist?: boolean;
}

export interface RecommendedItem {
  source: string;
  category: Category;
  sourceId: string;
  title: string;
  year: number | null;
  coverUrl: string;
  siteUrl: string;
  releaseStatus?: ReleaseStatus | "";
  relationCode?: string;
  relationLabel?: string;
  anilistId?: string;
  platforms?: string[];
  possibleDuplicateOf?: string;
}

export interface RecommendationsResponse {
  source: string;
  creatorName: string;
  creatorLabel: string;
  related: RecommendedItem[];
  creatorWorks: RecommendedItem[];
  creatorHasMore: boolean;
  notice?: string;
}

export interface LoadMoreRecommendationsResponse {
  items: RecommendedItem[];
  hasMore: boolean;
  notice?: string;
}

export interface AddFromSourceRequest {
  category: Category;
  status: WorkStatus;
  source: string;
  sourceId: string;
  playedPlatforms: string[];
}

export interface BatchProgressEvent {
  phase: "search" | "commit";
  current: number;
  total: number;
  query: string;
  message: string;
  succeeded: number;
  skipped: number;
  failed: number;
}

export interface BatchSearchRow {
  index: number;
  query: string;
  results: SearchSourceItem[];
  searchError: string;
  canceled: boolean;
}

export interface BatchSearchResponse {
  category: Category;
  source: string;
  total: number;
  canceled: boolean;
  rows: BatchSearchRow[];
}

export type BatchRowAction = "source" | "manual" | "skip";

export interface BatchCommitRow {
  index: number;
  query: string;
  action: BatchRowAction;
  category: Category;
  status: WorkStatus;
  source: string;
  sourceId: string;
  title: string;
  playedPlatforms: string[];
}

export interface BatchCommitRequest {
  category: Category;
  markCompletedFull?: boolean;
  rows: BatchCommitRow[];
}

export interface BatchCommitItemResult {
  index: number;
  query: string;
  title: string;
  outcome: "added" | "skipped" | "failed";
  workUuid: string;
  error: string;
}

export interface BatchCommitResult {
  total: number;
  added: number;
  skipped: number;
  failed: number;
  canceled: boolean;
  items: BatchCommitItemResult[];
}

export interface SettingsInfo {
  rawgApiKey: string;
  hasRawgKey: boolean;
  theme: string;
  accent: string;
  uiFont: string;
  autoBackupEnabled: boolean;
  autoBackupDir: string;
  effectiveAutoBackupDir: string;
  lastAutoBackupDay: string;
  lastAutoBackupAt: string;
  lastAutoBackupError: string;
  lastAutoBackupErrorAt: string;
  webViewSizeBytes: number;
  clearWebViewPending: boolean;
  version: string;
  repoUrl: string;
  dataDir: string;
  configPath: string;
}

export interface ClearWebViewCacheResult {
  freedBytes: number;
  remainingBytes: number;
  scheduledFullClean: boolean;
}

export interface UpdateCheckResult {
  currentVersion: string;
  latestVersion: string;
  updateAvailable: boolean;
  releaseName: string;
  releaseNotes: string;
  releaseUrl: string;
  publishedAt: string;
  assetName: string;
  assetSize: number;
  downloadUrl: string;
  expectedSha256: string;
  repoUrl: string;
}

export interface UpdateDownloadProgress {
  stage: "downloading" | "verifying" | "swapping" | "restarting";
  downloaded: number;
  total: number;
  percent: number;
  message: string;
}

export interface AttachFieldPreview {
  field: string;
  label: string;
  currentValue: string;
  sourceValue: string;
  changed: boolean;
  defaultKeepUser: boolean;
}

export interface AttachPreviewResponse {
  workUuid: string;
  source: string;
  sourceId: string;
  sourceName: string;
  siteUrl: string;
  coverUrl: string;
  fields: AttachFieldPreview[];
  matchedDoneVols: number;
  unmatchedDoneParts: UnmatchedPartInfo[];
  duplicateAnilistTitle?: string;
}

export interface AttachSourceRequest {
  workUuid: string;
  source: string;
  sourceId: string;
  keepFields: string[];
  unmatchedPartAction?: "keep" | "drop" | "";
}

export interface BackupExportResult {
  filePath: string;
  workCount: number;
  coverCount: number;
  sizeBytes: number;
  createdAt: string;
}

export interface BackupZIPSummary {
  filePath: string;
  fileName: string;
  formatVersion: number;
  schemaVersion: number;
  appVersion: string;
  createdAt: string;
  workCount: number;
  coverCount: number;
  sizeBytes: number;
}

export interface BackupRestoreResult {
  workCount: number;
  coverCount: number;
  safetyBackupPath: string;
}

export type MergeStrategy = "keep_local" | "use_newer" | "use_incoming";

export interface BackupFileSummary {
  filePath: string;
  fileName: string;
  format: "zip" | "json";
  formatVersion: number;
  schemaVersion: number;
  appVersion: string;
  createdAt: string;
  workCount: number;
  seriesCount: number;
  deletedCount: number;
  coverCount: number;
  sizeBytes: number;
}

export interface MergeConflict {
  incomingUuid: string;
  localUuid: string;
  matchReason: "uuid" | "source";
  category: Category;
  localTitle: string;
  incomingTitle: string;
  localStatus: WorkStatus;
  incomingStatus: WorkStatus;
  localProgress: string;
  incomingProgress: string;
  localUpdatedAt: string;
  incomingUpdatedAt: string;
  newerSide: "local" | "incoming" | "equal";
  differences: string[];
}

export interface MergeDeletedItem {
  uuid: string;
  title: string;
  category: Category;
  deletedAt: string;
}

export interface MergePlan {
  newCount: number;
  unchangedCount: number;
  seriesNewCount?: number;
  seriesUpdatedCount?: number;
  conflicts: MergeConflict[];
  deletedItems: MergeDeletedItem[];
}

export interface BackupInspectPayload {
  summary: BackupFileSummary;
  mergePlan: MergePlan;
}

export interface MergeBackupRequest {
  filePath: string;
  defaultStrategy: MergeStrategy;
  perConflict: Record<string, MergeStrategy>;
  restoreDeleted: boolean;
  redownloadCovers: boolean;
}

export interface MergeResult {
  added: number;
  updated: number;
  keptLocal: number;
  unchanged: number;
  skippedDeleted: number;
  restoredDeleted: number;
  seriesAdded?: number;
  seriesUpdated?: number;
  coversRestored: number;
  coversFailed: number;
  safetyBackupPath: string;
}

export type SortBy =
  | "updated_desc"
  | "created_desc"
  | "title_asc"
  | "category_asc"
  | "year_desc"
  | "year_asc";

export interface WorkPageResult {
  items: WorkSummary[];
  total: number;
  page: number;
  pageSize: number;
  totalPages: number;
}

export interface ListWorksFilter {
  category: CategoryFilter;
  status: StatusFilter;
  query: string;
  source: string;
  manualOnly: boolean;
  hasLockedFields: boolean;
  missingCover: boolean;
  releaseStatus?: string;
  year: number | null;
  platform: string;
  seriesUuid: string;
  creator: string;
  tags: string[];
  sortBy: SortBy;
}

export interface SeriesOption {
  uuid: string;
  name: string;
}

export interface FilterOptions {
  years: number[];
  platforms: string[];
  series: SeriesOption[];
  creators: string[];
  tags: string[];
  userTags?: string[];
}

export interface CountsSummary {
  total: number;
  byCategory: Record<Category, number>;
  byStatus: Record<WorkStatus, number>;
  statusAll: number;
}

export interface CreateManualRequest {
  category: Category;
  status: WorkStatus;
  title: string;
  year: number | null;
  total: number | null;
  chapters?: number | null;
  unit?: string;
  releaseStatus?: ReleaseStatus | "";
  description: string;
  coverDataUrl: string;
  aliases: string[];
  userTags?: string[];
  creators: string[];
  platforms: string[];
}

export interface UpdateWorkRequest {
  uuid: string;
  status: WorkStatus;
  title: string;
  year: number | null;
  total: number | null;
  chapters?: number | null;
  unit?: string;
  releaseStatus?: ReleaseStatus | "";
  description: string;
  coverAction: "keep" | "replace" | "clear";
  coverDataUrl: string;
  aliases: string[];
  userTags?: string[];
  creators: string[];
  platforms: string[];
}

export const CATEGORIES: { id: Category; label: string }[] = [
  { id: "game", label: "Game" },
  { id: "anime", label: "Anime" },
  { id: "manga", label: "Manga" },
  { id: "novel", label: "Novel" },
];

export const STATUS_IDS: WorkStatus[] = ["active", "completed", "planned", "dropped"];

export const RELEASE_STATUS_OPTIONS: { id: ReleaseStatus; label: string }[] = [
  { id: "releasing", label: "Đang ra" },
  { id: "finished", label: "Hoàn thành" },
  { id: "upcoming", label: "Sắp ra" },
  { id: "hiatus", label: "Tạm ngưng" },
  { id: "cancelled", label: "Đã hủy" },
];

export function releaseStatusLabel(code?: string | null): string {
  if (!code) return "";
  return RELEASE_STATUS_OPTIONS.find((o) => o.id === code)?.label ?? "";
}

const STATUS_LABELS: Record<CategoryFilter, Record<WorkStatus, string>> = {
  all: {
    active: "Đang theo dõi/chơi",
    completed: "Đã hoàn thành",
    planned: "Dự định xem/chơi",
    dropped: "Dropped",
  },
  game: {
    active: "Đang chơi",
    completed: "Đã chơi",
    planned: "Dự định chơi",
    dropped: "Dropped",
  },
  anime: {
    active: "Đang xem",
    completed: "Đã xem",
    planned: "Dự định xem",
    dropped: "Dropped",
  },
  manga: {
    active: "Đang đọc",
    completed: "Đã đọc",
    planned: "Dự định đọc",
    dropped: "Dropped",
  },
  novel: {
    active: "Đang đọc",
    completed: "Đã đọc",
    planned: "Dự định đọc",
    dropped: "Dropped",
  },
};

export const MANUAL_GAME_PLATFORMS = [
  "PC",
  "Nintendo DS",
  "Nintendo 3DS",
  "PSP",
  "Nintendo Switch",
];

export function categoryLabel(cat: Category): string {
  return CATEGORIES.find((c) => c.id === cat)?.label ?? cat;
}

export function statusLabel(st: WorkStatus, cat: CategoryFilter = "all"): string {
  return STATUS_LABELS[cat]?.[st] ?? STATUS_LABELS.all[st];
}

export function creatorLabel(cat: Category): string {
  if (cat === "game" || cat === "anime") return "Studio";
  return "Tác giả";
}

export function sameCreatorHeading(cat: Category): string {
  if (cat === "game" || cat === "anime") return "Cùng Studio";
  return "Cùng tác giả";
}

export function yearLabel(cat: Category): string {
  return cat === "anime" ? "Năm phát sóng" : "Năm phát hành";
}

export function formatTotalLabel(total: number | null, unit: string, cat: Category): string {
  if (!total || total <= 0) return "";
  if (unit === "episode" || cat === "anime") return `${total} tập`;
  if (unit === "chapter") return `${total} chương`;
  return `${total} vol`;
}

export function formatProgressSummary(item: WorkSummary): string {
  if (item.partsTotal > 0) {
    const unit = item.category === "game" ? "DLC" : "vol";
    return `${item.partsDone}/${item.partsTotal} ${unit}`;
  }
  if (item.category === "anime") {
    if (item.total && item.total > 0) return `${item.progress}/${item.total} tập`;
    if (item.progress > 0) return `${item.progress} tập`;
    return "";
  }
  if (item.category === "manga" || item.category === "novel") {
    if (item.unit === "volume" && item.total && item.total > 0) {
      return `${item.progress}/${item.total} vol`;
    }
    if (item.chapters && item.chapters > 0) {
      return `${item.progress}/${item.chapters} chương`;
    }
    if (item.progress > 0) {
      const unit = item.unit === "volume" ? "vol" : "chương";
      return `${item.progress} ${unit}`;
    }
    return "";
  }
  return "";
}

export function getIncrementAction(work: WorkDetail): { allowed: boolean; label: string } {
  if (work.parts.length > 0) {
    const hasPending = work.parts.some((p) => !p.done);
    if (!hasPending) return { allowed: false, label: "" };
    return {
      allowed: true,
      label: work.category === "game" ? "+1 DLC" : "+1 Vol",
    };
  }
  if (work.category === "game") {
    return { allowed: false, label: "" };
  }
  if (work.category === "anime") {
    if (work.total && work.total > 0 && work.progress >= work.total) {
      return { allowed: false, label: "" };
    }
    return { allowed: true, label: "+1 tập" };
  }
  if (work.unit === "volume" && work.total && work.total > 0) {
    if (work.progress >= work.total) return { allowed: false, label: "" };
    return { allowed: true, label: "+1 vol" };
  }
  if (work.chapters && work.chapters > 0 && work.progress >= work.chapters) {
    return { allowed: false, label: "" };
  }
  return { allowed: true, label: "+1 chương" };
}

export function getSummaryIncrementAction(item: WorkSummary): { allowed: boolean; label: string } {
  if (item.partsTotal > 0) {
    if (item.partsDone >= item.partsTotal) return { allowed: false, label: "" };
    return {
      allowed: true,
      label: item.category === "game" ? "+1 DLC" : "+1 Vol",
    };
  }
  if (item.category === "game") {
    return { allowed: false, label: "" };
  }
  if (item.category === "anime") {
    if (item.total && item.total > 0 && item.progress >= item.total) {
      return { allowed: false, label: "" };
    }
    return { allowed: true, label: "+1 tập" };
  }
  if (item.unit === "volume" && item.total && item.total > 0) {
    if (item.progress >= item.total) return { allowed: false, label: "" };
    return { allowed: true, label: "+1 vol" };
  }
  if (item.chapters && item.chapters > 0 && item.progress >= item.chapters) {
    return { allowed: false, label: "" };
  }
  return { allowed: true, label: "+1 chương" };
}

const RE_MAIN_VOL_LABEL = /^vol(?:\.|ume)?\s*(\d+)$/i;

export function isMainVolumePart(category: Category, part: PartItem): boolean {
  if (category !== "manga" && category !== "novel") return false;
  const spid = (part.sourcePartId || "").trim().toLowerCase();
  if (spid.startsWith("vol-")) {
    const n = Number.parseInt(spid.slice(4), 10);
    if (!Number.isNaN(n) && n > 0) return true;
  }
  return RE_MAIN_VOL_LABEL.test((part.label || "").trim());
}

export function hasIncompleteTrackableProgress(work: WorkDetail): boolean {
  if (work.category === "game") return false;
  if (work.category === "anime") {
    return Boolean(work.total && work.total > 0 && work.progress < work.total);
  }
  const hasUncheckedMainVol = work.parts.some(
    (p) => isMainVolumePart(work.category, p) && !p.done
  );
  const hasRemainingChapters = Boolean(
    work.chapters && work.chapters > 0 && work.progress < work.chapters
  );
  return hasUncheckedMainVol || hasRemainingChapters;
}

export function sourceLabel(source: string): string {
  if (source === "anilist") return "AniList";
  if (source === "ranobedb") return "RanobeDB";
  if (source === "rawg") return "RAWG";
  return "Nhập tay";
}

export function lockedFieldLabel(field: string, cat: Category): string {
  switch (field) {
    case "title":
      return "Tên chính";
    case "year":
      return yearLabel(cat);
    case "total":
      return cat === "anime" ? "Số tập" : "Số vol";
    case "chapters":
      return "Số chap";
    case "release_status":
      return "Tình trạng phát hành";
    case "description":
      return cat === "game" ? "Mô tả" : "Tóm tắt";
    case "cover":
      return "Ảnh bìa";
    case "creators":
      return creatorLabel(cat);
    case "tags":
      return "Thể loại & Tag";
    default:
      return field;
  }
}

export function coverUrl(coverFile: string): string {
  if (!coverFile) return "";
  return `/covers/${encodeURIComponent(coverFile)}`;
}

export function formatLocalDate(iso: string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getDate())}/${pad(d.getMonth() + 1)}/${d.getFullYear()} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function displayLinkLabel(link: LinkItem): string {
  if (link.label.trim()) return link.label.trim();
  try {
    const u = new URL(link.url);
    return u.hostname.replace(/^www\./, "");
  } catch {
    return link.url;
  }
}

interface WailsAppAPI {
  GetAppInfo: () => Promise<AppInfo>;
  ListWorks: (category: string, status: string, creator: string) => Promise<WorkSummary[]>;
  QueryWorks: (filter: ListWorksFilter) => Promise<WorkSummary[]>;
  QueryWorksPage: (filter: ListWorksFilter, page: number, pageSize: number) => Promise<WorkPageResult>;
  GetFilterOptions: () => Promise<FilterOptions>;
  GetWorkDetail: (workUUID: string) => Promise<WorkDetail>;
  GetCounts: (activeCategory: string) => Promise<CountsSummary>;
  CheckDuplicateTitle: (category: string, title: string) => Promise<WorkSummary[]>;
  CreateManualWork: (req: CreateManualRequest) => Promise<WorkDetail>;
  UpdateWork: (req: UpdateWorkRequest) => Promise<WorkDetail>;
  UpdateWorkStatus: (workUUID: string, status: string) => Promise<WorkDetail>;
  UpdateWorkNotes: (workUUID: string, notes: string) => Promise<string>;
  IncrementWorkProgress: (workUUID: string) => Promise<ProgressActionResult>;
  SetWorkProgress: (
    workUUID: string,
    progress: number,
    unit: string
  ) => Promise<ProgressActionResult>;
  SetWorkTotalVolumes: (workUUID: string, totalVol: number) => Promise<ProgressActionResult>;
  SetWorkTotalChapters: (workUUID: string, totalChapters: number) => Promise<ProgressActionResult>;
  ToggleWorkPart: (
    workUUID: string,
    partUUID: string,
    done: boolean
  ) => Promise<ProgressActionResult>;
  SetAllMainVolumesDone: (workUUID: string, done: boolean) => Promise<ProgressActionResult>;
  MarkVolumesUpTo: (workUUID: string, targetPartUUID: string) => Promise<ProgressActionResult>;
  MarkWorkProgressComplete: (workUUID: string) => Promise<WorkDetail>;
  CompleteWorkWithOption: (workUUID: string, markAllProgress: boolean) => Promise<WorkDetail>;
  AddWorkPart: (workUUID: string, label: string) => Promise<WorkDetail>;
  RemoveWorkPart: (workUUID: string, partUUID: string) => Promise<WorkDetail>;
  ListSeries: () => Promise<SeriesInfo[]>;
  GetSeriesDetail: (seriesUUID: string) => Promise<SeriesDetail>;
  CreateSeries: (name: string) => Promise<SeriesDetail>;
  RenameSeries: (seriesUUID: string, newName: string) => Promise<SeriesDetail>;
  DeleteSeries: (seriesUUID: string) => Promise<void>;
  AddWorkToSeries: (seriesUUID: string, workUUID: string, role: string) => Promise<SeriesDetail>;
  UpdateSeriesMemberRole: (
    seriesUUID: string,
    workUUID: string,
    role: string
  ) => Promise<SeriesDetail>;
  RemoveWorkFromSeries: (seriesUUID: string, workUUID: string) => Promise<SeriesDetail>;
  AcceptSeriesSuggestion: (
    workUUID: string,
    targetWorkUUID: string,
    suggestedRole: string
  ) => Promise<SeriesDetail>;
  ToggleWorkPlatform: (workUUID: string, name: string, played: boolean) => Promise<PlatformItem[]>;
  AddWorkLink: (workUUID: string, label: string, rawURL: string) => Promise<LinkItem[]>;
  DeleteWorkLink: (workUUID: string, linkUUID: string) => Promise<LinkItem[]>;
  AddWorkUserTag: (workUUID: string, tagName: string) => Promise<string[]>;
  RemoveWorkUserTag: (workUUID: string, tagName: string) => Promise<string[]>;
  DeleteWork: (workUUID: string) => Promise<void>;
  CreatePreDeleteBackup: () => Promise<string>;
  OpenExternalURL: (rawURL: string) => Promise<void>;
  SearchSource: (category: string, query: string, sourceName: string) => Promise<SearchSourceItem[]>;
  SearchSourceByCreator: (category: string, creator: string, sourceName: string) => Promise<SearchSourceItem[]>;
  SearchSourceForAttach: (workUUID: string, sourceName: string, manualQuery: string) => Promise<SearchSourceItem[]>;
  GetWorkRecommendations: (workUUID: string) => Promise<RecommendationsResponse>;
  LoadMoreCreatorRecommendations: (workUUID: string) => Promise<LoadMoreRecommendationsResponse>;
  AddWorkFromSource: (req: AddFromSourceRequest) => Promise<WorkDetail>;
  BatchSearchNames: (category: string, sourceName: string, lines: string[]) => Promise<BatchSearchResponse>;
  BatchCommitAdd: (req: BatchCommitRequest) => Promise<BatchCommitResult>;
  CancelBatchAdd: () => Promise<void>;
  GetSettings: () => Promise<SettingsInfo>;
  SaveRAWGAPIKey: (apiKey: string) => Promise<SettingsInfo>;
  SaveAppearance: (theme: string, accent: string) => Promise<SettingsInfo>;
  SaveUIFont: (font: string) => Promise<SettingsInfo>;
  PickAutoBackupDir: () => Promise<string>;
  SaveAutoBackupSettings: (enabled: boolean, dir: string) => Promise<SettingsInfo>;
  DismissAutoBackupError: () => Promise<void>;
  ClearWebViewCache: () => Promise<ClearWebViewCacheResult>;
  ConfirmReadyToClose: () => Promise<void>;
  TestRAWGAPIKey: (apiKey: string) => Promise<void>;
  PreviewAttachSource: (
    workUUID: string,
    sourceName: string,
    sourceID: string
  ) => Promise<AttachPreviewResponse>;
  AttachSourceToWork: (req: AttachSourceRequest) => Promise<WorkDetail>;
  RefreshWorkFromSource: (workUUID: string) => Promise<WorkDetail>;
  UnlockWorkField: (workUUID: string, field: string) => Promise<WorkDetail>;
  GetRefreshScopeCounts: (activeCategory: string) => Promise<RefreshScopeCounts>;
  RefreshGroupFromSource: (scope: string, activeCategory: string) => Promise<BatchRefreshResult>;
  CancelBatchRefresh: () => Promise<void>;
  ExportBackupZIP: () => Promise<BackupExportResult | null>;
  ExportBackupJSON: () => Promise<BackupExportResult | null>;
  PickAndInspectBackupZIP: () => Promise<BackupZIPSummary | null>;
  PickAndInspectBackupFile: () => Promise<BackupInspectPayload | null>;
  RestoreBackupZIPOverwrite: (zipPath: string) => Promise<BackupRestoreResult>;
  RestoreBackupJSONOverwrite: (
    jsonPath: string,
    redownloadCovers: boolean
  ) => Promise<BackupRestoreResult>;
  MergeBackupFile: (req: MergeBackupRequest) => Promise<MergeResult>;
  CheckForUpdate: () => Promise<UpdateCheckResult>;
  DownloadAndApplyUpdate: (
    downloadURL: string,
    expectedSHA256: string,
    expectedSize: number
  ) => Promise<void>;
}

interface WailsRuntimeAPI {
  EventsOnMultiple?: (
    eventName: string,
    callback: (...data: unknown[]) => void,
    maxCallbacks: number
  ) => () => void;
  EventsOff?: (eventName: string) => void;
}

declare global {
  interface Window {
    go?: {
      main?: {
        App?: WailsAppAPI;
      };
    };
    runtime?: WailsRuntimeAPI;
  }
}

function getBackend(): WailsAppAPI {
  const backend = window.go?.main?.App;
  if (!backend) {
    throw new Error("Không tìm thấy cầu nối Wails (hãy chạy qua MediaVault.exe hoặc wails dev).");
  }
  return backend;
}

export const api = {
  getAppInfo: () => getBackend().GetAppInfo(),
  listWorks: (category: CategoryFilter, status: StatusFilter, creator = "") =>
    getBackend().ListWorks(category, status, creator),
  queryWorks: (filter: ListWorksFilter) => getBackend().QueryWorks(filter),
  queryWorksPage: (filter: ListWorksFilter, page: number, pageSize: number) =>
    getBackend().QueryWorksPage(filter, page, pageSize),
  getFilterOptions: () => getBackend().GetFilterOptions(),
  getWorkDetail: (uuid: string) => getBackend().GetWorkDetail(uuid),
  getCounts: (activeCategory: CategoryFilter) => getBackend().GetCounts(activeCategory),
  checkDuplicateTitle: (category: Category, title: string) =>
    getBackend().CheckDuplicateTitle(category, title),
  createManualWork: (req: CreateManualRequest) => getBackend().CreateManualWork(req),
  updateWork: (req: UpdateWorkRequest) => getBackend().UpdateWork(req),
  updateWorkStatus: (uuid: string, status: WorkStatus) =>
    getBackend().UpdateWorkStatus(uuid, status),
  updateWorkNotes: (uuid: string, notes: string) => getBackend().UpdateWorkNotes(uuid, notes),
  incrementWorkProgress: (uuid: string) => getBackend().IncrementWorkProgress(uuid),
  setWorkProgress: (uuid: string, progress: number, unit = "") =>
    getBackend().SetWorkProgress(uuid, progress, unit),
  setWorkTotalVolumes: (uuid: string, totalVol: number) =>
    getBackend().SetWorkTotalVolumes(uuid, totalVol),
  setWorkTotalChapters: (uuid: string, totalChapters: number) =>
    getBackend().SetWorkTotalChapters(uuid, totalChapters),
  toggleWorkPart: (uuid: string, partUUID: string, done: boolean) =>
    getBackend().ToggleWorkPart(uuid, partUUID, done),
  setAllMainVolumesDone: (uuid: string, done: boolean) =>
    getBackend().SetAllMainVolumesDone(uuid, done),
  markVolumesUpTo: (uuid: string, targetPartUUID: string) =>
    getBackend().MarkVolumesUpTo(uuid, targetPartUUID),
  markWorkProgressComplete: (uuid: string) =>
    getBackend().MarkWorkProgressComplete(uuid),
  completeWorkWithOption: (uuid: string, markAllProgress: boolean) =>
    getBackend().CompleteWorkWithOption(uuid, markAllProgress),
  addWorkPart: (uuid: string, label: string) => getBackend().AddWorkPart(uuid, label),
  removeWorkPart: (uuid: string, partUUID: string) => getBackend().RemoveWorkPart(uuid, partUUID),
  listSeries: () => getBackend().ListSeries(),
  getSeriesDetail: (seriesUUID: string) => getBackend().GetSeriesDetail(seriesUUID),
  createSeries: (name: string) => getBackend().CreateSeries(name),
  renameSeries: (seriesUUID: string, newName: string) =>
    getBackend().RenameSeries(seriesUUID, newName),
  deleteSeries: (seriesUUID: string) => getBackend().DeleteSeries(seriesUUID),
  addWorkToSeries: (seriesUUID: string, workUUID: string, role: string) =>
    getBackend().AddWorkToSeries(seriesUUID, workUUID, role),
  updateSeriesMemberRole: (seriesUUID: string, workUUID: string, role: string) =>
    getBackend().UpdateSeriesMemberRole(seriesUUID, workUUID, role),
  removeWorkFromSeries: (seriesUUID: string, workUUID: string) =>
    getBackend().RemoveWorkFromSeries(seriesUUID, workUUID),
  acceptSeriesSuggestion: (workUUID: string, targetWorkUUID: string, suggestedRole: string) =>
    getBackend().AcceptSeriesSuggestion(workUUID, targetWorkUUID, suggestedRole),
  toggleWorkPlatform: (uuid: string, name: string, played: boolean) =>
    getBackend().ToggleWorkPlatform(uuid, name, played),
  addWorkLink: (uuid: string, label: string, rawURL: string) =>
    getBackend().AddWorkLink(uuid, label, rawURL),
  deleteWorkLink: (uuid: string, linkUUID: string) =>
    getBackend().DeleteWorkLink(uuid, linkUUID),
  addWorkUserTag: (uuid: string, tagName: string) =>
    getBackend().AddWorkUserTag(uuid, tagName),
  removeWorkUserTag: (uuid: string, tagName: string) =>
    getBackend().RemoveWorkUserTag(uuid, tagName),
  deleteWork: (uuid: string) => getBackend().DeleteWork(uuid),
  createPreDeleteBackup: () => getBackend().CreatePreDeleteBackup(),
  openExternalURL: (rawURL: string) => getBackend().OpenExternalURL(rawURL),
  searchSource: (category: Category, query: string, sourceName = "") =>
    getBackend().SearchSource(category, query, sourceName),
  searchSourceByCreator: (category: Category, creator: string, sourceName = "") =>
    getBackend().SearchSourceByCreator(category, creator, sourceName),
  searchSourceForAttach: (workUUID: string, sourceName: string, manualQuery = "") =>
    getBackend().SearchSourceForAttach(workUUID, sourceName, manualQuery),
  getWorkRecommendations: (workUUID: string) => getBackend().GetWorkRecommendations(workUUID),
  loadMoreCreatorRecommendations: (workUUID: string) =>
    getBackend().LoadMoreCreatorRecommendations(workUUID),
  addWorkFromSource: (req: AddFromSourceRequest) => getBackend().AddWorkFromSource(req),
  batchSearchNames: (category: Category, lines: string[], sourceName = "") =>
    getBackend().BatchSearchNames(category, sourceName, lines),
  batchCommitAdd: (req: BatchCommitRequest) => getBackend().BatchCommitAdd(req),
  cancelBatchAdd: () => getBackend().CancelBatchAdd(),
  onBatchProgress: (cb: (ev: BatchProgressEvent) => void): (() => void) => {
    const rt = window.runtime;
    if (rt?.EventsOnMultiple) {
      return rt.EventsOnMultiple(
        "batch:progress",
        (data: unknown) => {
          if (data && typeof data === "object") {
            cb(data as BatchProgressEvent);
          }
        },
        -1
      );
    }
    return () => {};
  },
  getSettings: () => getBackend().GetSettings(),
  saveRAWGAPIKey: (apiKey: string) => getBackend().SaveRAWGAPIKey(apiKey),
  saveAppearance: (theme: ThemeMode, accent: AccentColor) =>
    getBackend().SaveAppearance(theme, accent),
  saveUIFont: (font: string) => getBackend().SaveUIFont(font),
  pickAutoBackupDir: () => getBackend().PickAutoBackupDir(),
  saveAutoBackupSettings: (enabled: boolean, dir: string) =>
    getBackend().SaveAutoBackupSettings(enabled, dir),
  dismissAutoBackupError: () => getBackend().DismissAutoBackupError(),
  clearWebViewCache: () => getBackend().ClearWebViewCache(),
  confirmReadyToClose: () => getBackend().ConfirmReadyToClose(),
  onBeforeClose: (cb: () => void): (() => void) => {
    const rt = window.runtime;
    if (rt?.EventsOnMultiple) {
      return rt.EventsOnMultiple("app:before-close", () => cb(), -1);
    }
    return () => {};
  },
  testRAWGAPIKey: (apiKey: string) => getBackend().TestRAWGAPIKey(apiKey),
  previewAttachSource: (workUUID: string, sourceName: string, sourceID: string) =>
    getBackend().PreviewAttachSource(workUUID, sourceName, sourceID),
  attachSourceToWork: (req: AttachSourceRequest) => getBackend().AttachSourceToWork(req),
  refreshWorkFromSource: (workUUID: string) => getBackend().RefreshWorkFromSource(workUUID),
  unlockWorkField: (workUUID: string, field: string) =>
    getBackend().UnlockWorkField(workUUID, field),
  getRefreshScopeCounts: (activeCategory: CategoryFilter) =>
    getBackend().GetRefreshScopeCounts(activeCategory),
  refreshGroupFromSource: (scope: RefreshScope, activeCategory: CategoryFilter) =>
    getBackend().RefreshGroupFromSource(scope, activeCategory),
  cancelBatchRefresh: () => getBackend().CancelBatchRefresh(),
  onRefreshProgress: (cb: (p: BatchRefreshProgress) => void): (() => void) => {
    const rt = window.runtime;
    if (rt?.EventsOnMultiple) {
      return rt.EventsOnMultiple(
        "refresh:progress",
        (data: unknown) => {
          if (data && typeof data === "object") {
            cb(data as BatchRefreshProgress);
          }
        },
        -1
      );
    }
    return () => {};
  },
  exportBackupZIP: () => getBackend().ExportBackupZIP(),
  exportBackupJSON: () => getBackend().ExportBackupJSON(),
  pickAndInspectBackupZIP: () => getBackend().PickAndInspectBackupZIP(),
  pickAndInspectBackupFile: () => getBackend().PickAndInspectBackupFile(),
  restoreBackupZIPOverwrite: (zipPath: string) =>
    getBackend().RestoreBackupZIPOverwrite(zipPath),
  restoreBackupJSONOverwrite: (jsonPath: string, redownloadCovers: boolean) =>
    getBackend().RestoreBackupJSONOverwrite(jsonPath, redownloadCovers),
  mergeBackupFile: (req: MergeBackupRequest) => getBackend().MergeBackupFile(req),
  checkForUpdate: () => getBackend().CheckForUpdate(),
  downloadAndApplyUpdate: (
    downloadURL: string,
    expectedSHA256: string,
    expectedSize: number
  ) => getBackend().DownloadAndApplyUpdate(downloadURL, expectedSHA256, expectedSize),
  onUpdateProgress: (cb: (p: UpdateDownloadProgress) => void): (() => void) => {
    const rt = window.runtime;
    if (rt?.EventsOnMultiple) {
      return rt.EventsOnMultiple(
        "update:progress",
        (data: unknown) => {
          if (data && typeof data === "object") {
            cb(data as UpdateDownloadProgress);
          }
        },
        -1
      );
    }
    return () => {};
  },
};
