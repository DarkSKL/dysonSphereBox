//go:build !windows

package winver

// ReadWindowsFileVersion 在无法调用 version.dll 时返回空字符串，供调用方回退。
func ReadWindowsFileVersion(path string) string {
	return ""
}
