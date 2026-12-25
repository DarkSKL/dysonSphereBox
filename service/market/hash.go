package market

import h "DysonSphereBox/helper/market"

// CheckFileMatchesSHA256 职责：预检本机文件内容摘要；使用：创作台选文件后的实时提示；边界：不回传路径，不读取目录。
func (s *MarketService) CheckFileMatchesSHA256(filePath, expectedSHA256 string) (bool, error) {
	return h.SHA256Matches(filePath, expectedSHA256)
}
