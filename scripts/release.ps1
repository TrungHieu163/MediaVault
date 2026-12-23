param(
    [Parameter(Mandatory = $true)]
    [string]$Version
)

$ErrorActionPreference = "Stop"

# Chuẩn hóa chuỗi phiên bản (bỏ chữ 'v' ở đầu nếu có)
$CleanVersion = $Version.Trim().TrimStart("v", "V")
if (-not ($CleanVersion -match '^\d+\.\d+\.\d+$')) {
    Write-Error "Phiên bản phải có dạng X.Y.Z (ví dụ: 1.0.0). Đã nhận: $Version"
    exit 1
}

Write-Host "==> 1. Kiểm tra an toàn Git (chắc chắn không có thư mục data/ hay config.json)..." -ForegroundColor Cyan
$trackedSensitive = git ls-files | Select-String -Pattern "^data/|library\.db|\.exe$"
if ($trackedSensitive) {
    Write-Error "PHÁT HIỆN FILE NHẠY CẢM TRONG GIT:`n$trackedSensitive"
    exit 1
}
Write-Host "    An toàn: không có data/ hay file .exe nào bị theo dõi bởi Git." -ForegroundColor Green

Write-Host "==> 2. Chạy toàn bộ Go unit tests..." -ForegroundColor Cyan
go test -count=1 ./...
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

Write-Host "==> 3. Build MediaVault.exe phiên bản v$CleanVersion..." -ForegroundColor Cyan
wails build -ldflags "-X main.appVersion=$CleanVersion"
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }

$ReleaseDir = Join-Path (Get-Location) "dist-release"
if (-not (Test-Path $ReleaseDir)) {
    New-Item -ItemType Directory -Path $ReleaseDir | Out-Null
}

$OutExe = Join-Path $ReleaseDir "MediaVault.exe"
Copy-Item -Path (Join-Path (Get-Location) "build\bin\MediaVault.exe") -Destination $OutExe -Force

Write-Host "==> 4. Tính mã SHA-256 (SHA256SUMS.txt)..." -ForegroundColor Cyan
$Hash = (Get-FileHash -Path $OutExe -Algorithm SHA256).Hash.ToLower()
$SumFile = Join-Path $ReleaseDir "SHA256SUMS.txt"
"$Hash  MediaVault.exe" | Out-File -FilePath $SumFile -Encoding ascii -NoNewline
"`n" | Out-File -FilePath $SumFile -Encoding ascii -Append -NoNewline

Write-Host ""
Write-Host "HOÀN TẤT BẢN PHÁT HÀNH v$CleanVersion!" -ForegroundColor Green
Write-Host "  - File chạy: $OutExe"
Write-Host "  - Checksum : $SumFile"
Write-Host "  - SHA-256  : $Hash"
Write-Host ""
Write-Host "Bước tiếp theo trên GitHub (https://github.com/TrungHieu163/MediaVault/releases/new):" -ForegroundColor Yellow
Write-Host "  1. Tạo Tag: v$CleanVersion"
Write-Host "  2. Đính kèm cả 2 file: MediaVault.exe và SHA256SUMS.txt"
Write-Host "  3. Bấm Publish release"
