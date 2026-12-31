package thunderstoreview

// 文件职责：解码受大小约束的原始目录快照。
// 使用：网络和 SQLite 缓存取得 JSON 后共用。
// 边界：拒绝空、损坏和完全不可用的目录，个别不完整记录由索引跳过。

import (
	"encoding/json"
	"fmt"
	"reflect"

	ts "DysonSphereBox/apiDefinition/modDependence/thunderstore"
)

// MaxCatalogBytes 职责：限制目录 JSON 体积。使用：网络正文和 SQLite 缓存读取。边界：按解码前字节数限制。
const MaxCatalogBytes = 64 << 20

// DecodeCatalog 职责：解析一份完整的 Thunderstore 目录。使用：网络下载及缓存。边界：拒绝多余 JSON 和无有效版本的目录。
func DecodeCatalog(data []byte) ([]ts.Package, error) {
	if len(data) == 0 || len(data) > MaxCatalogBytes {
		return nil, fmt.Errorf("Thunderstore 目录大小无效")
	}
	var packages []ts.Package
	if err := json.Unmarshal(data, &packages); err != nil {
		return nil, fmt.Errorf("Thunderstore 目录 JSON 不完整或格式错误：%w", err)
	}
	versions := make(map[string]*ts.Version)
	conflicts := 0
	for _, pack := range packages {
		for index := range pack.Versions {
			version := &pack.Versions[index]
			key := canonicalKey(PackageKey(pack, *version))
			if key == "" {
				continue
			}
			if previous, exists := versions[key]; !exists {
				versions[key] = version
			} else if previous != nil && !reflect.DeepEqual(previous, version) {
				versions[key] = nil
				conflicts++
			}
		}
	}
	if len(versions) == conflicts {
		return nil, fmt.Errorf("Thunderstore 目录没有可识别且无冲突的包版本")
	}
	return packages, nil
}
