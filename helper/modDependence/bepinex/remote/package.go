package remote

// 文件职责：解析并下载 Thunderstore 上的 BepInEx 官方安装包。
// 使用：BepInEx 安装流程需要最新可用包与 zip 缓存路径时调用。
// 边界：只处理远端元数据、版本选择和 zip 下载，不解压、不复制到游戏目录、不修改 Doorstop 配置。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	thunderstoreAPI "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	bepinexConstant "DysonSphereBox/constant/modDependence/bepinex"
	bepinexArchive "DysonSphereBox/helper/modDependence/bepinex/archive"
	"DysonSphereBox/helper/modDependence/bepinex/contract"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/marketplace/cachelease"
	"DysonSphereBox/helper/modDependence/marketplace/publichttp"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoremeta"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
	"DysonSphereBox/helper/modDependence/packagecheck"
	"DysonSphereBox/utils"
)

// ResolveLatestBepInExPackage 从 Thunderstore 解析最新可用的 BepInEx 包。
// 职责：定位 BepInEx 包并选择最新 active 版本。
// 使用：框架安装在需要下载安装包时调用。
// 边界：只选择 active 版本；远端缺失或没有可用版本时返回错误，不使用本地缓存兜底。
// 逻辑流：1. 查询单包详情 => 2. 详情不可用时查询社区索引 => 3. 转换成安装器需要的包信息。
func ResolveLatestBepInExPackage() (*contract.BepInExPackage, error) {
	return ResolveLatestBepInExPackageWithContext(context.Background())
}

// ResolveLatestBepInExPackageWithContext 解析框架版本并响应取消。
// 职责：使首次框架安装的索引请求可取消；使用：Mod 安装准备阶段；边界：仍只选择官方 active 版本。
func ResolveLatestBepInExPackageWithContext(ctx context.Context) (*contract.BepInExPackage, error) {
	path, err := utils.ResolveAPIPath(thunderstoreAPI.PackageDetailPath, struct{ Owner, Name string }{
		Owner: bepinexConstant.Owner,
		Name:  bepinexConstant.Name,
	})
	if err != nil {
		return nil, err
	}

	return resolvePackage(ctx, thunderstoreAPI.BaseURL+path, thunderstoreAPI.IndexURL)
}

// 职责：从详情或社区索引选择可下载的官方版本。使用：公开端点和本机夹具。边界：详情 URL 不可用时才转查备选索引，取消即停止。
func resolvePackage(ctx context.Context, detailURL, indexURL string) (*contract.BepInExPackage, error) {
	var detail thunderstoreAPI.PackageDetail
	err := fetchThunderstoreJSON(ctx, detailURL, 8*time.Second, &detail)
	version := detail.Latest
	downloadURL, invalidURL := publicDownloadURL(version.DownloadURL)
	if err != nil || !version.IsActive || version.VersionNumber == "" || invalidURL != nil {
		if ctx.Err() != nil {
			return nil, fileops.ErrInstallCancelled
		}
		version, err = resolveVersionFromIndex(ctx, indexURL)
		if err != nil {
			return nil, fmt.Errorf("无法从 Thunderstore 获取 BepInEx 版本：%w", err)
		}
		downloadURL, err = publicDownloadURL(version.DownloadURL)
	}

	if err != nil {
		return nil, err
	}
	return &contract.BepInExPackage{
		Owner:        bepinexConstant.Owner,
		Name:         bepinexConstant.Name,
		FullName:     version.FullName,
		Version:      version.VersionNumber,
		DownloadURL:  downloadURL,
		Dependencies: append([]string(nil), version.Dependencies...),
	}, nil
}

// resolveVersionFromIndex 从社区索引选择 BepInEx 版本。
// 职责：在详情不可用时沿用索引的版本选择；使用：BepInEx 版本解析回退；边界：没有可下载的 active 版本时返回错误。
func resolveVersionFromIndex(ctx context.Context, endpoint string) (thunderstoreAPI.Version, error) {
	var packages []thunderstoreAPI.Package
	if err := fetchThunderstoreJSON(ctx, endpoint, 60*time.Second, &packages); err != nil {
		return thunderstoreAPI.Version{}, err
	}

	for _, pkg := range packages {
		if pkg.Owner != bepinexConstant.Owner || pkg.Name != bepinexConstant.Name {
			continue
		}

		version, ok := thunderstoremeta.LatestActiveVersion(pkg.Versions)
		if !ok || version.VersionNumber == "" || version.DownloadURL == "" {
			return thunderstoreAPI.Version{}, fmt.Errorf("没有可下载的 BepInEx 版本")
		}

		return version, nil
	}

	return thunderstoreAPI.Version{}, fmt.Errorf("找不到安装包 %s/%s", bepinexConstant.Owner, bepinexConstant.Name)
}

// fetchThunderstoreJSON 请求并解析 BepInEx 版本查询所需的元数据。
// 职责：统一处理详情和索引的 HTTP 请求；使用：传入响应类型指针与请求时限；边界：响应失败时返回错误，不写缓存。
func fetchThunderstoreJSON(ctx context.Context, endpoint string, timeout time.Duration, result any) error {
	response, err := publichttp.Get(ctx, endpoint, timeout, "application/json", publichttp.ThunderstoreHost)
	if err != nil {
		return frameworkRequestError(ctx, err)
	}
	defer response.Body.Close()
	const limit = thunderstoreview.MaxCatalogBytes
	if err := publichttp.CheckResponse(response, limit, false); err != nil {
		return err
	}
	var body bytes.Buffer
	if _, err := publichttp.CopyBody(&body, response.Body, response.ContentLength, limit); err != nil {
		return frameworkRequestError(ctx, err)
	}
	if ctx.Err() != nil {
		return fileops.ErrInstallCancelled
	}
	return json.Unmarshal(body.Bytes(), result)
}

// frameworkArchives 职责：协调同版框架 ZIP 的复用和发布。使用：同一个缓存目录的重复下载。边界：等待方可以主动取消。
var frameworkArchives cachelease.Group

// DownloadPackage 职责：下载或复用已验证的框架 ZIP。使用：框架安装。边界：损坏缓存只在新归档完整验证后被替换。
func DownloadPackage(bufferDir string, pkg *contract.BepInExPackage) (string, error) {
	return DownloadPackageWithContext(context.Background(), bufferDir, pkg)
}

// DownloadPackageWithContext 职责：验证和下载框架 ZIP，并保留可取消语义。使用：可取消的前置安装。
// 边界：只发布完整归档；下载或写入失败时回收半成品，保留原状态供重试。
// 逻辑流：1. 确认缓存路径并取得许可 => 2. 校验缓存内容和布局 => 3. 下载到同卷私有文件 => 4. 校验并替换。
func DownloadPackageWithContext(ctx context.Context, bufferDir string, pkg *contract.BepInExPackage) (string, error) {
	if ctx.Err() != nil {
		return "", fileops.ErrInstallCancelled
	}
	name, err := bepinexArchive.PackageName(pkg)
	if err != nil {
		return "", err
	}
	if bufferDir == "" {
		return "", fmt.Errorf("缺少 BepInEx 缓存目录")
	}
	downloadDir, err := bepinexArchive.CacheDirectory(filepath.Join(bufferDir, "downloads"))
	if err != nil {
		return "", err
	}
	zipPath := filepath.Join(downloadDir, name+".zip")
	unlock, err := frameworkArchives.Lock(ctx, zipPath, pkg.DownloadURL)
	if err != nil {
		return "", frameworkRequestError(ctx, err)
	}
	var downloadFailure error
	defer func() { unlock(downloadFailure) }()

	if err := bepinexArchive.ValidatePackage(ctx, zipPath, pkg); err == nil {
		return zipPath, nil
	}
	if ctx.Err() != nil {
		return "", fileops.ErrInstallCancelled
	}
	if info, err := os.Lstat(zipPath); err == nil && !info.Mode().IsRegular() {
		return "", fmt.Errorf("框架缓存路径已被非普通文件占用：%s", zipPath)
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}

	deadline := time.Now().Add(180 * time.Second)
	partialPath, err := downloadValidated(ctx, downloadDir, pkg.DownloadURL, pkg, time.Until(deadline))
	var pathErr *os.PathError
	if err != nil && ctx.Err() == nil && !errors.As(err, &pathErr) && time.Until(deadline) > 0 {
		key := fmt.Sprintf("thunderstore:%s:%s:%s", pkg.Owner, pkg.Name, pkg.Version)
		if alt := thunderstoreindex.CachedAlternateURL(ctx, key, pkg.DownloadURL); alt != "" {
			var alternateErr error
			partialPath, alternateErr = downloadValidated(ctx, downloadDir, alt, pkg, time.Until(deadline))
			if alternateErr == nil {
				err = nil
			} else {
				err = errors.Join(err, alternateErr)
			}
		}
	}
	if ctx.Err() != nil {
		if partialPath != "" {
			_ = os.Remove(partialPath)
		}
		return "", fileops.ErrInstallCancelled
	}
	if err != nil {
		if !errors.As(err, &pathErr) {
			downloadFailure = err
		}
		return "", err
	}
	defer os.Remove(partialPath)
	if info, err := os.Lstat(zipPath); os.IsNotExist(err) {
		err = fileops.MoveNew(partialPath, zipPath)
		if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	} else if !info.Mode().IsRegular() {
		return "", fmt.Errorf("框架缓存路径已被非普通文件占用：%s", zipPath)
	} else if err := os.Rename(partialPath, zipPath); err != nil {
		return "", err
	}
	return zipPath, nil
}

// 职责：将单个地址的完整框架 ZIP 下载到同卷私有文件。使用：主地址和备用地址共用。边界：成功后转交清理责任，任何失败都回收半成品。
func downloadValidated(ctx context.Context, directory, endpoint string, pkg *contract.BepInExPackage, remaining time.Duration) (string, error) {
	if remaining <= 0 {
		return "", context.DeadlineExceeded
	}
	response, err := get(ctx, endpoint, remaining)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if err := publichttp.CheckResponse(response, packagecheck.MaxArchiveBytes, true); err != nil {
		return "", err
	}
	partialFile, err := os.CreateTemp(directory, ".dsbox-bepinex-*.partial")
	if err != nil {
		return "", err
	}
	partialPath := partialFile.Name()
	complete := false
	defer func() {
		if !complete {
			_ = os.Remove(partialPath)
		}
	}()
	_, copyErr := publichttp.CopyBody(partialFile, response.Body, response.ContentLength, packagecheck.MaxArchiveBytes)
	closeErr := partialFile.Close()
	if ctx.Err() != nil {
		return "", fileops.ErrInstallCancelled
	}
	if copyErr != nil || closeErr != nil {
		return "", fmt.Errorf("BepInEx 安装包下载未完成：%w", errors.Join(copyErr, closeErr))
	}
	if err := bepinexArchive.ValidatePackage(ctx, partialPath, pkg); err != nil {
		return "", fmt.Errorf("BepInEx ZIP 校验失败：%w", err)
	}
	complete = true
	return partialPath, nil
}
