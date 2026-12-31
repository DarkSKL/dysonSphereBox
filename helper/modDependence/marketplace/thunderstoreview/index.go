package thunderstoreview

// 文件职责：构建可重复查询的 Thunderstore 包、版本和依赖索引。
// 使用：市场列表、依赖解析和更新在各自操作内共用一个实例。
// 边界：只使用输入快照，格式错误及相互冲突的版本不进入目录。

import (
	"reflect"
	"strings"

	api "DysonSphereBox/apiDefinition/modDependence"
	ts "DysonSphereBox/apiDefinition/modDependence/thunderstore"
	"DysonSphereBox/helper/modDependence/engine/domain"
	"DysonSphereBox/helper/modDependence/marketplace/thunderstoremeta"
)

// Index 职责：保存可复用的包、版本及已解析依赖。使用：每份目录快照构建一次。边界：查询返回的原始切片仅供读取。
type Index struct {
	packages []ts.Package
	owners   map[[2]string]int
	prefixes map[string][]int
	versions map[string]versionRef
	latest   map[int]ts.Version
	deps     map[string]api.RemoteModDependencyDTO
	ready    map[string]bool
}

// versionRef 职责：定位所属包和版本。使用：按完整版本 key 精确查找。边界：下标对应当前索引。
type versionRef struct{ pack, version int }

// NewIndex 职责：一次遍历建立包和版本查找表，再解析依赖。使用：生产目录和离线快照。边界：相同内容折叠，冲突版本隔离，保留可用的其他版本。
func NewIndex(packages []ts.Package) *Index {
	i := &Index{
		owners: make(map[[2]string]int, len(packages)), prefixes: make(map[string][]int, len(packages)),
		versions: make(map[string]versionRef), latest: make(map[int]ts.Version, len(packages)),
		deps: make(map[string]api.RemoteModDependencyDTO), ready: make(map[string]bool),
	}
	conflicts := make(map[string]bool)
	for _, pack := range packages {
		if domain.Identity(PackageKey(pack, ts.Version{VersionNumber: "0"})) == "" {
			continue
		}
		identity := pair(pack.Owner, pack.Name)
		id, found := i.owners[identity]
		if !found {
			id = len(i.packages)
			i.owners[identity] = id
			copy := pack
			copy.Versions = nil
			i.packages = append(i.packages, copy)
			prefix := strings.ToLower(fullName(pack))
			i.prefixes[prefix] = append(i.prefixes[prefix], id)
		}
		dst := &i.packages[id]
		for _, version := range pack.Versions {
			key := canonicalKey(PackageKey(pack, version))
			if key == "" || conflicts[key] {
				continue
			}
			if old, exists := i.versions[key]; exists {
				if !reflect.DeepEqual(dst.Versions[old.version], version) {
					conflicts[key] = true
				}
				continue
			}
			i.versions[key] = versionRef{pack: id, version: len(dst.Versions)}
			dst.Versions = append(dst.Versions, version)
		}
	}
	for id := range i.packages {
		pack := &i.packages[id]
		versions := pack.Versions[:0]
		for _, version := range pack.Versions {
			key := canonicalKey(PackageKey(*pack, version))
			if conflicts[key] {
				delete(i.versions, key)
				continue
			}
			i.versions[key] = versionRef{pack: id, version: len(versions)}
			versions = append(versions, version)
		}
		pack.Versions = versions
		if latest, ok := thunderstoremeta.LatestActiveVersion(versions); ok {
			i.latest[id] = latest
		}
	}
	i.buildGraph()
	return i
}

// Packages 职责：返回去重后的包列表。使用：市场分页或离线指标。边界：返回值及其切片内容仅供读取。
func (i *Index) Packages() []ts.Package { return i.packages }

// Latest 职责：查询指定身份的最新 active 版本。使用：普通依赖、列表和更新。边界：命名空间和名称忽略大小写，不过滤废弃标记。
func (i *Index) Latest(owner, name string) (ts.Package, ts.Version, bool) {
	id, ok := i.owners[pair(owner, name)]
	if !ok {
		return ts.Package{}, ts.Version{}, false
	}
	v, ok := i.latest[id]
	return i.packages[id], v, ok
}

// Exact 职责：按完整 key 查询实际包和指定版本。使用：整合包、历史恢复和更新目标查询。边界：允许读取 inactive 历史版本，安装策略由调用方决定。
func (i *Index) Exact(key string) (ts.Package, ts.Version, bool) {
	ref, ok := i.versions[canonicalKey(key)]
	if !ok {
		return ts.Package{}, ts.Version{}, false
	}
	pack := i.packages[ref.pack]
	return pack, pack.Versions[ref.version], true
}

// DependsOnBepInEx 职责：判断所选版本能否沿 active 依赖到达框架。使用：市场列表筛选。边界：循环或深链统一通过迭代图处理。
func (i *Index) DependsOnBepInEx(pack ts.Package, version ts.Version) bool {
	return i.ready[canonicalKey(PackageKey(pack, version))]
}

// 职责：以反向图一次求出所有可到达框架的版本。使用：建立市场筛选结果。边界：缺失或 inactive 的中间版本不连边。
func (i *Index) buildGraph() {
	parents := make(map[string][]string, len(i.versions))
	queue := make([]string, 0, len(i.versions))
	for _, pack := range i.packages {
		for _, version := range pack.Versions {
			key := canonicalKey(PackageKey(pack, version))
			for _, raw := range version.Dependencies {
				dep, seen := i.deps[raw]
				if !seen {
					dep = i.parseDependency(raw)
					i.deps[raw] = dep
				}
				if domain.IsBepInEx(dep.Namespace, dep.Name) {
					if !i.ready[key] {
						i.ready[key] = true
						queue = append(queue, key)
					}
				} else if _, v, found := i.Exact(dep.Key); found && v.IsActive {
					edge := canonicalKey(dep.Key)
					parents[edge] = append(parents[edge], key)
				}
			}
		}
	}
	for head := 0; head < len(queue); head++ {
		for _, parent := range parents[queue[head]] {
			if !i.ready[parent] {
				i.ready[parent] = true
				queue = append(queue, parent)
			}
		}
	}
}

// 职责：构造无版本的双字段身份。使用：按包名查找。边界：保留作者和名称之间的边界。
func pair(owner, name string) [2]string {
	return [2]string{strings.ToLower(owner), strings.ToLower(name)}
}

// 职责：归一化完整版本 key 的作者及名称。使用：精确版本查找和图索引。边界：版本文本保持原样。
func canonicalKey(key string) string {
	key = strings.TrimSpace(key)
	if domain.Identity(key) == "" {
		return ""
	}
	last := strings.LastIndexByte(key, ':')
	return strings.ToLower(key[:last]) + key[last:]
}
