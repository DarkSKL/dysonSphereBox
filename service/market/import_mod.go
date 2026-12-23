package market

// 文件职责：将已核验的社区模组交给环境会话并生成市场回执。
// 使用：市场下载校验和会话复核后；边界：发布、恢复及启用状态由环境会话管理。

import (
	"context"

	api "DysonSphereBox/apiDefinition/market"
	"DysonSphereBox/helper/forum"
	"DysonSphereBox/service/environment"
)

// importVerifiedMod 职责：运行一次环境导入并格式化市场回执；使用：已核验的社区模组下载；边界：已提交但待收尾的信息随回执返回。
func (s *MarketService) importVerifiedMod(ctx context.Context, server string, resource api.ResourceSummaryDTO, file *forum.VerifiedDownload) (ImportResult, error) {
	session := environment.ModImportSession{}
	imported, err := session.Import(ctx, environment.MarketModImportRequest{
		Server: server, Resource: resource, Download: file,
	})
	return ImportResult{Count: imported.Count, Message: imported.Message}, err
}
