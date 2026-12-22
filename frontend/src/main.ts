import "./styles/tokens.css";
import "./styles/layout.css";

interface AppPaths {
  baseDir: string;
  dataDir: string;
  dbPath: string;
  configPath: string;
  coversDir: string;
  webviewDir: string;
  backupsDir: string;
}

interface AppInfo {
  version: string;
  webViewVersion: string;
  dbSchemaVersion: number;
  paths: AppPaths;
}

// Wails v2 tự gắn window.go.main.App khi chạy trong ứng dụng desktop.
declare global {
  interface Window {
    go?: {
      main?: {
        App?: {
          GetAppInfo: () => Promise<AppInfo>;
        };
      };
    };
  }
}

function el<K extends keyof HTMLElementTagNameMap>(
  tag: K,
  className?: string,
  text?: string
): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function addRow(tbody: HTMLTableSectionElement, label: string, value: string): void {
  const tr = el("tr");
  tr.append(el("th", undefined, label), el("td", undefined, value));
  tbody.append(tr);
}

async function init(): Promise<void> {
  const root = document.getElementById("app");
  if (!root) return;

  const shell = el("div", "shell");

  // Toolbar trên cùng (42px)
  const toolbar = el("header", "toolbar");
  const brand = el("div", "brand");
  const versionBadge = el("span", "brand-version", "v0.1.0");
  brand.append(
    el("span", "brand-mark", "MV"),
    el("span", "brand-name", "MediaVault"),
    versionBadge
  );
  const sizeBadge = el("span", "toolbar-meta");
  const updateSize = () => {
    sizeBadge.textContent = `${window.innerWidth} × ${window.innerHeight}px`;
  };
  updateSize();
  window.addEventListener("resize", updateSize);
  toolbar.append(brand, sizeBadge);

  // Thân chính: Sidebar trái (168px) + Vùng nội dung
  const workspace = el("div", "workspace");

  const sidebar = el("aside", "sidebar");
  const navGroup = el("div");
  navGroup.append(el("div", "sidebar-heading", "Thư viện"));
  const categories = ["Tất cả", "Game", "Anime", "Manga", "Novel"];
  categories.forEach((name, idx) => {
    const item = el("div", idx === 0 ? "nav-item active" : "nav-item");
    item.append(el("span", undefined, name), el("span", "nav-count", "0"));
    navGroup.append(item);
  });
  sidebar.append(navGroup);

  const mainPane = el("main", "main-pane");
  mainPane.append(
    el("h1", "section-title", "Khung ứng dụng Portable đã sẵn sàng"),
    el(
      "p",
      "section-sub",
      "Mọi dữ liệu ứng dụng (SQLite, cấu hình, ảnh bìa, WebView2, sao lưu) đều nằm gọn trong thư mục data/ cạnh file chạy."
    )
  );

  const table = el("table", "kv-table");
  const tbody = el("tbody");
  table.append(tbody);
  mainPane.append(table);

  const statusLine = el("div", "status-line");
  const statusDot = el("span", "status-dot");
  const statusText = el("span", undefined, "Đang đọc thông tin đường dẫn từ Go...");
  statusLine.append(statusDot, statusText);
  mainPane.append(statusLine);

  workspace.append(sidebar, mainPane);
  shell.append(toolbar, workspace);
  root.replaceChildren(shell);

  try {
    const getInfo = window.go?.main?.App?.GetAppInfo;
    if (!getInfo) {
      throw new Error("Không tìm thấy cầu nối Wails (hãy chạy qua MediaVault.exe hoặc wails dev).");
    }
    const info = await getInfo();
    versionBadge.textContent = `v${info.version}`;
    addRow(tbody, "Thư mục ứng dụng", info.paths.baseDir);
    addRow(tbody, "Thư mục data/", info.paths.dataDir);
    addRow(tbody, "Database SQLite", info.paths.dbPath);
    addRow(tbody, "Cấu hình máy", info.paths.configPath);
    addRow(tbody, "Thư mục ảnh bìa", info.paths.coversDir);
    addRow(tbody, "Dữ liệu WebView2", info.paths.webviewDir);
    addRow(tbody, "Thư mục sao lưu", info.paths.backupsDir);
    addRow(tbody, "Schema SQLite", `v${info.dbSchemaVersion} (PRAGMA user_version)`);
    addRow(tbody, "WebView2 Runtime", info.webViewVersion);
    statusText.textContent = "Đã khởi tạo SQLite library.db, kiểm tra quyền ghi data/ và kích hoạt WebView2 portable thành công.";
  } catch (err) {
    statusDot.classList.add("error");
    statusText.textContent =
      err instanceof Error ? `Lỗi: ${err.message}` : "Không đọc được thông tin ứng dụng.";
  }
}

void init();
