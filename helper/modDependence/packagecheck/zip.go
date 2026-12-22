package packagecheck

// 文件职责：在解压前检查原始 ZIP 条目是否占用同一个 Windows 路径。
// 使用：预览和解压调用方完成条目数、大小及链接预检后调用。
// 边界：不解压到磁盘，不处理模组专属布局，也不判断合法的框架安装包。

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"
)

// UniqueZipEntries 职责：检查原始路径别名，保留首个同内容文件。使用：在临时文件系统合并大小写不同的条目前调用。
// 边界：返回的条目仍归原 Reader 所有；调用方先校验 ZIP 预算，目录不计入文件指纹。
func UniqueZipEntries(files []*zip.File) ([]*zip.File, error) {
	entries := make([]*zip.File, 0, len(files))
	seen := make(Targets)
	for _, entry := range files {
		name := strings.ReplaceAll(entry.Name, "\\", "/")
		if !filepath.IsLocal(filepath.FromSlash(name)) {
			return nil, fmt.Errorf("ZIP 条目路径越界: %s", entry.Name)
		}
		var digest func() (string, error)
		if !entry.FileInfo().IsDir() && !strings.HasSuffix(name, "/") {
			digest = func() (string, error) { return ZipDigest(entry) }
		}
		keep, err := seen.Add(path.Clean(name), entry.Name, digest)
		if err != nil {
			return nil, err
		}
		if keep {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// ZipDigest 职责：流式读取重复条目的 SHA-256。使用：原始路径或布局落点相同时调用。边界：仅用于已通过体积预检的条目，不信任 CRC 作为内容证据。
func ZipDigest(entry *zip.File) (string, error) {
	stream, err := entry.Open()
	if err != nil {
		return "", err
	}
	defer stream.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, stream); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
