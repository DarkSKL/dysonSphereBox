package cache

// 文件职责：读写 Thunderstore 市场索引的 SQLite 缓存。
// 使用：网络优先或缓存优先的目录加载流程。
// 边界：保留现有表和缓存键，只访问初始化后的应用缓存表。

import (
	"context"
	"encoding/json"
	"time"

	ts "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
	"DysonSphereBox/model/modDependence/installed"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	// thunderstorePackageCacheKeyDSP 职责：标识 DSP 市场缓存。使用：查找及更新现有行。边界：不同游戏使用独立缓存键。
	thunderstorePackageCacheKeyDSP = "dyson-sphere-program"
	// thunderstorePackageCacheTTL 职责：定义优先使用缓存的时效。使用：成功刷新时设置过期时间。边界：过期也可以作为离线兜底。
	thunderstorePackageCacheTTL = 6 * time.Hour
)

// ReadThunderstorePackages 职责：保留读取未过期索引的入口。使用：兼容已有调用。边界：离线回退通过带上下文入口选择。
func ReadThunderstorePackages() ([]ts.Package, bool) {
	return ReadThunderstorePackagesWithContext(context.Background(), false)
}

// ReadThunderstorePackagesWithContext 职责：读取并验证一个缓存快照。使用：加载器查询新鲜或过期目录。边界：取消、坏数据或未初始化 DB 视为无缓存。
func ReadThunderstorePackagesWithContext(ctx context.Context, allowExpired bool) ([]ts.Package, bool) {
	db := core.GLOBAL.DB
	if db == nil || ctx.Err() != nil {
		return nil, false
	}
	var row installed.ModRemotePackageCache
	query := db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Select("content").
		Where("source = ? AND cache_key = ? AND length(CAST(content AS BLOB)) <= ?", source.ModSourceThunderstore, thunderstorePackageCacheKeyDSP, thunderstoreview.MaxCatalogBytes)
	if !allowExpired {
		now := time.Now()
		query = query.Where("expires_at >= ? AND updated_at <= ?", now, now)
	}
	if err := query.Find(&row).Error; err != nil || ctx.Err() != nil || len(row.Content) == 0 {
		return nil, false
	}
	packages, err := thunderstoreview.DecodeCatalog(row.Content)
	return packages, err == nil && ctx.Err() == nil
}

// WriteThunderstorePackages 职责：保留写入已解码索引的入口。使用：兼容已有调用。边界：网络路径使用原始 JSON，无需再次序列化。
func WriteThunderstorePackages(packages []ts.Package) {
	if content, err := json.Marshal(packages); err == nil {
		if _, err := thunderstoreview.DecodeCatalog(content); err == nil {
			WriteThunderstoreCatalog(context.Background(), content, time.Now())
		}
	}
}

// WriteThunderstoreCatalog 职责：原子写入已验证的目录快照。使用：完整下载后调用。边界：上下文取消或较迟完成的旧请求不会覆盖更新快照。
func WriteThunderstoreCatalog(ctx context.Context, content []byte, fetched time.Time) {
	db := core.GLOBAL.DB
	if db == nil || ctx.Err() != nil || len(content) == 0 || len(content) > thunderstoreview.MaxCatalogBytes {
		return
	}
	now := time.Now()
	record := installed.ModRemotePackageCache{
		Source: string(source.ModSourceThunderstore), CacheKey: thunderstorePackageCacheKeyDSP,
		Content: content, UpdatedAt: fetched, ExpiresAt: now.Add(thunderstorePackageCacheTTL),
	}
	_ = db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "source"}, {Name: "cache_key"}},
		DoUpdates: clause.AssignmentColumns([]string{"content", "updated_at", "expires_at"}),
		Where: clause.Where{Exprs: []clause.Expression{clause.Or(
			clause.Lte{Column: clause.Column{Name: "updated_at"}, Value: fetched},
			clause.Gt{Column: clause.Column{Name: "updated_at"}, Value: now},
		)}},
	}).Create(&record).Error
}
