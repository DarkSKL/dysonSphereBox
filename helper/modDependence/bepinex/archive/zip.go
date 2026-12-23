package archive

// 文件职责：验证框架归档的完整性与必要文件布局。
// 使用：下载缓存检查和实际解压共用。
// 边界：不读写游戏目录，验证包内容时只做流式读取。

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	bepinex "DysonSphereBox/constant/modDependence/bepinex"
	"DysonSphereBox/helper/modDependence/bepinex/contract"
	"DysonSphereBox/helper/modDependence/fileops"
	"DysonSphereBox/helper/modDependence/packagecheck"
)

// ValidatePackage 职责：确认框架 ZIP 可以完整解出且具备安装所需的内容。使用：缓存命中及新下载发布前。边界：不向磁盘写入解压副本。
func ValidatePackage(ctx context.Context, path string, pkg *contract.BepInExPackage) error {
	reader, entries, err := openPackage(ctx, path, pkg)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range entries {
		if !packagecheck.IsZipDirectory(entry) {
			if err := packagecheck.CopyZipEntry(ctx, entry, io.Discard); err != nil {
				if ctx.Err() != nil {
					return fileops.ErrInstallCancelled
				}
				return fmt.Errorf("读取 ZIP 条目 %q：%w", entry.Name, err)
			}
		}
	}
	if ctx.Err() != nil {
		return fileops.ErrInstallCancelled
	}
	return nil
}

// 职责：打开受容量限制的普通 ZIP 并校验条目与框架布局。使用：完整验证和解压。边界：成功时由调用方关闭文件。
func openPackage(ctx context.Context, path string, pkg *contract.BepInExPackage) (*os.File, []*zip.File, error) {
	if ctx.Err() != nil {
		return nil, nil, fileops.ErrInstallCancelled
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > packagecheck.MaxArchiveBytes {
		return nil, nil, fmt.Errorf("框架缓存不是普通 ZIP 文件或已超出大小上限")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	actual, err := file.Stat()
	if err != nil || !os.SameFile(info, actual) || info.Size() != actual.Size() {
		file.Close()
		return nil, nil, fmt.Errorf("打开框架 ZIP 时归档已发生变化")
	}
	reader, err := zip.NewReader(file, info.Size())
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if err := fileops.ValidateZipEntries(reader.File); err != nil {
		file.Close()
		return nil, nil, err
	}
	entries, err := packagecheck.UniquePortableZipEntries(ctx, reader.File)
	if err == nil {
		err = checkLayout(entries, pkg)
	}
	if err != nil {
		file.Close()
		if ctx.Err() != nil {
			return nil, nil, fileops.ErrInstallCancelled
		}
		return nil, nil, err
	}
	return file, entries, nil
}

// 职责：核对官方 DSP 框架包的必要文件。使用：缓存和解压前的布局验证。边界：仅官方包采用对应的安装布局要求。
func checkLayout(entries []*zip.File, pkg *contract.BepInExPackage) error {
	if pkg == nil || !strings.EqualFold(pkg.Owner, bepinex.Owner) || !strings.EqualFold(pkg.Name, bepinex.Name) {
		return nil
	}
	required := map[string]bool{
		"bepinexpack/bepinex/core/bepinex.dll":           false,
		"bepinexpack/bepinex/core/bepinex.preloader.dll": false,
		"bepinexpack/doorstop_config.ini":                false,
		"bepinexpack/winhttp.dll":                        false,
	}
	for _, entry := range entries {
		if !packagecheck.IsZipDirectory(entry) {
			name := strings.ToLower(strings.TrimPrefix(fileops.NormalizeZipEntryName(entry.Name), "./"))
			if _, ok := required[name]; ok {
				required[name] = true
			}
		}
	}
	for name, found := range required {
		if !found {
			return fmt.Errorf("框架 ZIP 缺少必要文件：%s", name)
		}
	}
	return nil
}
