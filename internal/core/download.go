package core

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"prxtui/internal/model"
)

// ReleaseAsset 是 GitHub Release 中的下载资源。
type ReleaseAsset struct {
	Name        string `json:"name"`
	DownloadURL string `json:"browser_download_url"`
	Size        int64  `json:"size"`
}

// Release 是 GitHub Release 信息。
type Release struct {
	Version string         `json:"tag_name"`
	Assets  []ReleaseAsset `json:"assets"`
}

// ProgressFunc 下载进度回调，total 为 -1 表示未知。
type ProgressFunc func(done, total int64, stage string)

// CoreRepo 返回核心对应的 GitHub 仓库。
func CoreRepo(coreType string) string {
	if coreType == model.CoreSingBox {
		return "SagerNet/sing-box"
	}
	return "XTLS/Xray-core"
}

// DownloadDir 返回核心下载安装目录。
func DownloadDir(home string) string {
	return BinDir(home)
}

func githubProxy() string {
	p := strings.TrimSpace(os.Getenv("PRXTUI_GH_PROXY"))
	return strings.TrimSuffix(p, "/")
}

func withProxy(u string) string {
	p := githubProxy()
	if p == "" {
		return u
	}
	return p + "/" + u
}

func httpClient() *http.Client {
	return &http.Client{Timeout: 120 * time.Second}
}

// LatestRelease 查询仓库最新 Release。
func LatestRelease(repo string) (*Release, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", repo)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "prxtui/1.0")
	resp, err := httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("查询最新版本失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("查询最新版本失败: HTTP %d", resp.StatusCode)
	}
	var rel Release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&rel); err != nil {
		return nil, fmt.Errorf("解析版本信息失败: %w", err)
	}
	if rel.Version == "" {
		return nil, errors.New("未获取到版本号")
	}
	return &rel, nil
}

// ExpectedAssetName 根据当前平台生成 Release 资源名称。
func ExpectedAssetName(coreType, version, goos, goarch string) string {
	if coreType == model.CoreSingBox {
		osName := goos
		archName := goarch
		ext := "tar.gz"
		if goos == "windows" {
			ext = "zip"
		}
		return fmt.Sprintf("sing-box-%s-%s-%s.%s", strings.TrimPrefix(version, "v"), osName, archName, ext)
	}
	osName := goos
	switch goos {
	case "darwin":
		osName = "macos"
	}
	archName := "64"
	switch goarch {
	case "arm64":
		archName = "arm64-v8a"
	case "arm":
		archName = "arm32-v7a"
	case "386":
		archName = "32"
	}
	return fmt.Sprintf("Xray-%s-%s.zip", osName, archName)
}

func pickAsset(rel *Release, coreType string) (ReleaseAsset, error) {
	want := ExpectedAssetName(coreType, rel.Version, runtime.GOOS, runtime.GOARCH)
	for _, a := range rel.Assets {
		if a.Name == want {
			return a, nil
		}
	}
	for _, a := range rel.Assets {
		if strings.EqualFold(a.Name, want) {
			return a, nil
		}
	}
	return ReleaseAsset{}, fmt.Errorf("Release %s 中未找到适配当前平台的资源 %s", rel.Version, want)
}

func downloadToFile(url, dest string, fn ProgressFunc) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "prxtui/1.0")
	resp, err := httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 64*1024)
	var done int64
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			if fn != nil {
				fn(done, resp.ContentLength, "下载中")
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return rerr
		}
	}
	return f.Sync()
}

// UpdateCore 下载并安装最新核心，返回最新版本与安装路径。
func UpdateCore(coreType, home string, fn ProgressFunc) (string, string, error) {
	if coreType != model.CoreXray && coreType != model.CoreSingBox {
		return "", "", fmt.Errorf("未知核心类型: %s", coreType)
	}
	repo := CoreRepo(coreType)
	if fn != nil {
		fn(0, -1, "查询最新版本...")
	}
	rel, err := LatestRelease(repo)
	if err != nil {
		return "", "", err
	}
	asset, err := pickAsset(rel, coreType)
	if err != nil {
		return "", "", err
	}
	tmpDir, err := os.MkdirTemp("", "prxtui-core-*")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tmpDir)
	archive := filepath.Join(tmpDir, asset.Name)
	if err := downloadToFile(withProxy(asset.DownloadURL), archive, fn); err != nil {
		return "", "", err
	}
	binDir := DownloadDir(home)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", "", err
	}
	if fn != nil {
		fn(0, -1, "解压中...")
	}
	var installed string
	switch {
	case strings.HasSuffix(asset.Name, ".zip"):
		installed, err = extractZip(archive, binDir, coreType)
	case strings.HasSuffix(asset.Name, ".tar.gz") || strings.HasSuffix(asset.Name, ".tgz"):
		installed, err = extractTarGz(archive, binDir, coreType)
	default:
		err = fmt.Errorf("不支持的压缩格式: %s", asset.Name)
	}
	if err != nil {
		return "", "", err
	}
	// 预下载 sing-box rule-set 到本地缓存，避免核心启动时联网下载失败。
	if fn != nil {
		fn(0, -1, "下载规则集...")
	}
	_ = DownloadRuleSets(home, DefaultRuleSetTags, fn)
	return strings.TrimPrefix(rel.Version, "v"), installed, nil
}

func binaryFileName(coreType string) string {
	name := "xray"
	if coreType == model.CoreSingBox {
		name = "sing-box"
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

func shouldExtract(name, coreType string) bool {
	base := strings.ToLower(filepath.Base(name))
	if base == binaryFileName(coreType) {
		return true
	}
	// Xray 的 geoip/geosite 数据文件用于路由与 DNS 规则。
	if coreType == model.CoreXray && strings.HasSuffix(base, ".dat") {
		return true
	}
	return false
}

func extractZip(archive, destDir, coreType string) (string, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return "", fmt.Errorf("打开压缩包失败: %w", err)
	}
	defer zr.Close()
	installed := ""
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !shouldExtract(f.Name, coreType) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return "", err
		}
		target := filepath.Join(destDir, strings.ToLower(filepath.Base(f.Name)))
		err = writeExtracted(target, rc)
		rc.Close()
		if err != nil {
			return "", err
		}
		if strings.EqualFold(filepath.Base(f.Name), binaryFileName(coreType)) {
			installed = target
		}
	}
	if installed == "" {
		return "", fmt.Errorf("压缩包中未找到 %s 可执行文件", binaryFileName(coreType))
	}
	return installed, nil
}

func extractTarGz(archive, destDir, coreType string) (string, error) {
	f, err := os.Open(archive)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", fmt.Errorf("解压失败: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	installed := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		if hdr.Typeflag != tar.TypeReg || !shouldExtract(hdr.Name, coreType) {
			continue
		}
		target := filepath.Join(destDir, strings.ToLower(filepath.Base(hdr.Name)))
		if err := writeExtracted(target, tr); err != nil {
			return "", err
		}
		if strings.EqualFold(filepath.Base(hdr.Name), binaryFileName(coreType)) {
			installed = target
		}
	}
	if installed == "" {
		return "", fmt.Errorf("压缩包中未找到 %s 可执行文件", binaryFileName(coreType))
	}
	return installed, nil
}

func writeExtracted(target string, r io.Reader) error {
	tmp := target + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o755)
	return os.Rename(tmp, target)
}
