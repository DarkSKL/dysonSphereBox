package resolve

// 文件职责：约束外部目录查询并为修复补齐组件产物信息。
// 使用：解析或原版本重新准备时调用。
// 边界：保留所选组件和依赖清单，目录返回值须与请求一致。

import (
	"context"
	"fmt"

	api "DysonSphereBox/apiDefinition/modDependence"
	"DysonSphereBox/constant/modDependence/artifact"
	"DysonSphereBox/constant/modDependence/source"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreindex"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoreview"
)

// Catalog 职责：提供精确版本及最新可用版本的目录读取。使用：ResolveWithCatalog 和 RepairWithCatalog。边界：解析器会独立核对返回身份。
type Catalog interface {
	// Exact 职责：查询指定版本；使用：整合包、历史清单恢复和修复；边界：输入是完整 Thunderstore key。
	Exact(ctx context.Context, key string) (*api.RemoteModPackageDTO, error)
	// Latest 职责：查询最新 active 版本；使用：普通包缺少已安装候选时；边界：命名空间与名称必须匹配请求。
	Latest(ctx context.Context, namespace, name string) (*api.RemoteModPackageDTO, error)
}

// marketCatalog 职责：为一次解析延迟加载索引快照。使用：生产安装及修复。边界：已知本地依赖不访问目录，实例不跨安装共享。
type marketCatalog struct {
	index  *thunderstoreview.Index
	err    error
	loaded bool
}

// NewCatalog 职责：创建一次安装的惰性目录。使用：将同一实例传给 ResolveWithCatalog 及后续 RepairWithCatalog。边界：单次顺序安装流程使用。
func NewCatalog() Catalog {
	return &marketCatalog{}
}

// Exact 职责：从本次快照查询精确版本。使用：锁版、历史清单和修复。边界：结果由 lookup 校验。
func (m *marketCatalog) Exact(ctx context.Context, key string) (*api.RemoteModPackageDTO, error) {
	index, err := m.load(ctx)
	if err != nil {
		return nil, err
	}
	pack, version, ok := index.Exact(key)
	if !ok {
		return nil, fmt.Errorf("找不到 Thunderstore 版本：%q", key)
	}
	result := index.Remote(pack, version)
	return &result, nil
}

// Latest 职责：从本次快照查询最新 active 版本。使用：普通依赖解析。边界：结果由 lookup 校验。
func (m *marketCatalog) Latest(ctx context.Context, namespace, name string) (*api.RemoteModPackageDTO, error) {
	index, err := m.load(ctx)
	if err != nil {
		return nil, err
	}
	pack, version, ok := index.Latest(namespace, name)
	if !ok {
		return nil, fmt.Errorf("Thunderstore 包没有可用版本：%s-%s", namespace, name)
	}
	result := index.Remote(pack, version)
	return &result, nil
}

// 职责：首次查询时获取快照并在后续查询复用。使用：默认目录的两个查询方法。边界：一次解析顺序使用同一实例。
func (m *marketCatalog) load(ctx context.Context) (*thunderstoreview.Index, error) {
	if m.loaded || m.index != nil {
		return m.index, m.err
	}
	m.index, m.err = thunderstoreindex.LoadIndex(ctx, true)
	m.loaded = true
	return m.index, m.err
}

// queryKey 职责：区分目录中的包名查询及指定版本查询。使用：一次安装图内的查询缓存。边界：身份保留作者和名称的分界。
type queryKey struct {
	identity, version string
	exact             bool
}

// queryResult 职责：保存一次目录读取结果。使用：闭包重算时复用。边界：只在当前解析调用内使用。
type queryResult struct {
	pack *api.RemoteModPackageDTO
	err  error
}

// 职责：复用同一身份或精确版本的目录查询。使用：普通依赖闭包重算及已装历史清单读取。边界：每次解析独立，取消仍优先返回。
func (g *graph) query(key string, exact bool) (*api.RemoteModPackageDTO, error) {
	if err := domain.Check(g.ctx); err != nil {
		return nil, err
	}
	parsed, ok := domain.ParseThunderstoreKey(key)
	if !ok {
		return nil, fmt.Errorf("无效的 Thunderstore 组件键：%q", key)
	}
	id := queryKey{identity: parsed.Identity(), exact: exact}
	if exact {
		id.version = parsed.Version
	}
	if cached, exists := g.queries[id]; exists {
		return cached.pack, cached.err
	}
	if len(g.queries) >= maxEdges {
		g.limitErr = fmt.Errorf("依赖目录查询超过 %d 条", maxEdges)
		return nil, g.limitErr
	}
	pack, err := lookup(g.ctx, g.catalog, key, exact)
	g.queries[id] = queryResult{pack: pack, err: err}
	return pack, err
}

// 职责：调用外部目录并校验返回 DTO。使用：依赖解析和修复共用。边界：即使目录忽略取消信号也会丢弃其结果。
func lookup(ctx context.Context, catalog Catalog, key string, exact bool) (*api.RemoteModPackageDTO, error) {
	if err := domain.Check(ctx); err != nil {
		return nil, err
	}
	if catalog == nil {
		return nil, fmt.Errorf("缺少 Thunderstore 目录：%q", key)
	}
	var pack *api.RemoteModPackageDTO
	var err error
	if exact {
		pack, err = catalog.Exact(ctx, key)
	} else {
		parsed, ok := domain.ParseThunderstoreKey(key)
		if !ok {
			return nil, fmt.Errorf("无效的 Thunderstore 组件键：%q", key)
		}
		pack, err = catalog.Latest(ctx, parsed.Namespace, parsed.Name)
	}
	if cancelled := domain.Check(ctx); cancelled != nil {
		return nil, cancelled
	}
	if err != nil {
		return nil, fmt.Errorf("查询 Thunderstore 组件 %q：%w", key, err)
	}
	if pack == nil || pack.Source != source.ModSourceThunderstore || !domain.SamePackage(pack.Key, key) || (exact && !domain.SameThunderstoreVersion(pack.Key, key)) {
		return nil, fmt.Errorf("Thunderstore 目录返回与请求不符的组件：%q", key)
	}
	if err := domain.Validate(*pack); err != nil {
		return nil, err
	}
	return pack, nil
}

// RepairWithCatalog 职责：用指定目录补齐原版本下载信息。使用：离线恢复和确定性测试。边界：有本地产物或有效下载信息时保留原输入。
func RepairWithCatalog(ctx context.Context, c domain.Component, catalog Catalog) (domain.Component, error) {
	if err := domain.Check(ctx); err != nil {
		return domain.Component{}, err
	}
	if err := domain.Validate(componentPackage(c)); err != nil {
		return domain.Component{}, err
	}
	local := c.ArtifactKind == artifact.ArtifactKindLocalDir || c.ArtifactKind == artifact.ArtifactKindLocalZip
	if !local && c.DownloadURL == "" {
		if c.Source != source.ModSourceThunderstore {
			return domain.Component{}, fmt.Errorf("组件缺少可用于修复的本地文件或下载地址：%q", c.ComponentKey)
		}
		pack, err := lookup(ctx, catalog, c.ComponentKey, true)
		if err != nil {
			return domain.Component{}, err
		}
		// 空下载地址仍可交给准备层尝试旧缓存。
		c.DownloadURL, c.ArtifactKind, c.LocalPath = pack.DownloadURL, pack.ArtifactKind, pack.LocalPath
	}
	c.ReuseExisting = false
	return c, nil
}

// 职责：将组件身份和产物字段映射回输入校验结构。使用：复用候选及修复检查。边界：不访问或修改依赖切片。
func componentPackage(c domain.Component) api.RemoteModPackageDTO {
	return api.RemoteModPackageDTO{
		Key: c.ComponentKey, Source: c.Source, Namespace: c.Namespace, Name: c.Name, Version: c.Version,
		DownloadURL: c.DownloadURL, ArtifactKind: c.ArtifactKind, LocalPath: c.LocalPath,
	}
}
