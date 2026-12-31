package planet

// 文件职责：限定制造模板保留的数据。使用：新模板与旋转模板入库前。边界：原版蓝图的公开读写仍保留完整信封。

import (
	"strings"

	"DysonSphereBox/helper/blueprint"
)

// decodeModulePlacement 严格核验后只保留落位所需的文档。游戏版本是原文子串，须独立复制才能释放整张蓝图。
func decodeModulePlacement(code string) (blueprint.Document, error) {
	doc, err := blueprint.Decode(code, true)
	if err != nil {
		return blueprint.Document{}, err
	}
	doc.GameVersion = strings.Clone(doc.GameVersion)
	doc.EnvelopeFields, doc.OriginalGzip = nil, nil
	doc.Name, doc.Description, doc.Author, doc.CreatedAt, doc.Checksum = "", "", "", "", ""
	return doc, nil
}
