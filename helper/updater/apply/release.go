package apply

// 文件职责：下载、校验并暂存指定 Release 的可执行文件。
// 使用：updater.PrepareAppUpdate 在确认存在更新后调用。
// 边界：不替换当前程序；只有退出交接后的独立进程可以安装暂存文件。

import (
	"bytes"
	"context"
	"fmt"
	"io"

	"DysonSphereBox/helper/updater/progress"
	selfupdate "github.com/creativeprojects/go-selfupdate"
)

// PrepareRelease 职责：下载、校验、解压并准备更新；使用：系统更新准备流程调用；边界：返回成功也不修改当前程序，保留既有 checksum 校验。
// 逻辑流：1. 下载并报告真实进度 => 2. 校验资产 => 3. 解压目标命令 => 4. 写入独占暂存目录。
func PrepareRelease(ctx context.Context, source selfupdate.Source, release *selfupdate.Release, executablePath string, config Config) (*PreparedUpdate, error) {
	reader, err := source.DownloadReleaseAsset(ctx, release, release.AssetID)
	if err != nil {
		return nil, fmt.Errorf("download release asset %q: %w", release.AssetName, err)
	}
	defer reader.Close()

	assetData, err := progress.ReadAll(reader, int64(release.AssetByteSize), config.DownloadProgress)
	if err != nil {
		return nil, fmt.Errorf("read release asset %q: %w", release.AssetName, err)
	}
	if err := validateReleaseAsset(ctx, source, release, assetData, config.ChecksumName); err != nil {
		return nil, err
	}
	executableReader, err := selfupdate.DecompressCommand(
		updateContextReader{ctx: ctx, reader: bytes.NewReader(assetData)},
		release.AssetName, archiveExecutableName(config.CommandName), release.OS, release.Arch,
	)
	if err != nil {
		return nil, err
	}
	if closer, ok := executableReader.(io.Closer); ok {
		defer closer.Close()
	}
	prepared, err := prepareExecutable(updateContextReader{ctx: ctx, reader: executableReader}, executablePath)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		_ = prepared.Discard()
		return nil, err
	}
	return prepared, nil
}

// 职责：让解压与暂存读取遵循本次下载期限；使用：PrepareRelease 包装本地读取；边界：不接管底层流的关闭。
type updateContextReader struct {
	// ctx 职责：提供单渠道期限；使用：读前检查取消；边界：不改变原读取器。
	ctx context.Context
	// reader 职责：提供压缩包或程序字节；使用：解压与暂存；边界：底层读取仍同步执行。
	reader io.Reader
}

// Read 职责：检查期限后读取；使用：解压器和暂存文件 copy；边界：正常读取原样返回。
func (reader updateContextReader) Read(buffer []byte) (int, error) {
	if err := reader.ctx.Err(); err != nil {
		return 0, err
	}
	return reader.reader.Read(buffer)
}
