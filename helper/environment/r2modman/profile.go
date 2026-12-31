package r2modman

// 文件职责：解析独立 Profile 的 mods.yml 并保存可编辑 YAML 节点。
// 使用：实盘查看、变更计划和恢复证据验证。
// 边界：保留未知字段，失效版本不会被当作 0.0.0 使用。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"DysonSphereBox/helper/modDependence/fileops"
	"gopkg.in/yaml.v3"
)

// maxManifestBytes 职责：限制 mods.yml 的解析与恢复体积。使用：实盘读取和日志的清单证据。边界：不限制 R2 自身清单。
const maxManifestBytes int64 = 8 << 20

// manifestDocument 职责：保存清单原文、实盘身份和可编辑节点。使用：规划与提交复核。边界：每次操作独立读取。
type manifestDocument struct {
	path         string
	raw          []byte
	id           string
	rootID       string
	node         yaml.Node
	mods         []Mod
	enabledNodes []*yaml.Node
}

// 职责：从待提交节点中移除单条已定位的记录。使用：计划与旧移除计划的验证。边界：保留原文和解析后的记录作为变更前证据。
func (doc *manifestDocument) removeRecord(index int) {
	sequence := doc.node.Content[0]
	sequence.Content = append(sequence.Content[:index], sequence.Content[index+1:]...)
}

// 职责：避免切换启用值时连带改变其它 YAML 字段。使用：启停计划写入前。边界：只拦截实际被别名引用的启用节点。
func (doc *manifestDocument) checkEnabledAliases(indices []int) error {
	anchors := make(map[*yaml.Node]string)
	for _, index := range indices {
		node := doc.enabledNodes[index]
		if node.Anchor != "" {
			anchors[node] = doc.mods[index].Name
		}
	}
	if len(anchors) == 0 {
		return nil
	}
	nodes := []*yaml.Node{&doc.node}
	for len(nodes) > 0 {
		node := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		if name, exists := anchors[node.Alias]; exists {
			return fmt.Errorf("%s 的 enabled 值还被其它 YAML 字段引用，请先在 r2modman 中解除该引用", name)
		}
		nodes = append(nodes, node.Content...)
	}
	return nil
}

// manifestRecord 职责：描述映射到现有 DTO 的清单字段。使用：逐包节点读取。边界：未知字段留在原节点，版本错误单独处理。
type manifestRecord struct {
	Name         string    `yaml:"name"`
	DisplayName  string    `yaml:"displayName"`
	Author       string    `yaml:"authorName"`
	Description  string    `yaml:"description"`
	WebsiteURL   string    `yaml:"websiteUrl"`
	Dependencies []string  `yaml:"dependencies"`
	Enabled      *bool     `yaml:"enabled"`
	Version      yaml.Node `yaml:"versionNumber"`
}

// 职责：读取实盘清单并固定文件对象身份。使用：变更和只读扫描。边界：任何读取期替换都会阻止发布快照。
func readManifest(path string) (*manifestDocument, error) {
	root, err := ValidateProfile(path)
	if err != nil {
		return nil, err
	}
	rootID, err := fileops.FileIdentity(root)
	if err != nil {
		return nil, err
	}
	manifest := filepath.Join(root, "mods.yml")
	before, err := fileops.FileIdentity(manifest)
	if err != nil {
		return nil, err
	}
	data, err := readProfileFile(root, "mods.yml", maxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf("读取 mods.yml：%w", err)
	}
	if after, err := fileops.FileIdentity(manifest); err != nil || before != after {
		return nil, fmt.Errorf("mods.yml 对象在读取期间变化")
	}
	doc, err := decodeManifest(root, data)
	if err != nil {
		return nil, err
	}
	if err := checkRootIdentity(root, rootID); err != nil {
		return nil, err
	}
	doc.id, doc.rootID = before, rootID
	return doc, nil
}

// 职责：严格解码唯一的清单文档与显式启用节点。使用：实盘和日志证据共用。边界：禁用通过具体布尔节点修改，拒绝合并字段冒充包身份或状态。
func decodeManifest(root string, data []byte) (*manifestDocument, error) {
	if len(data) == 0 || int64(len(data)) > maxManifestBytes {
		return nil, fmt.Errorf("mods.yml 内容为空或超限")
	}
	doc := &manifestDocument{path: root, raw: data, mods: []Mod{}}
	reader := yaml.NewDecoder(bytes.NewReader(data))
	if err := reader.Decode(&doc.node); err != nil {
		return nil, fmt.Errorf("解析 mods.yml：%w", err)
	}
	var next yaml.Node
	if err := reader.Decode(&next); err != io.EOF {
		return nil, fmt.Errorf("mods.yml 存在额外或无效的 YAML 文档")
	}
	if len(doc.node.Content) != 1 || doc.node.Content[0].Kind != yaml.SequenceNode || len(doc.node.Content[0].Content) > fileops.MaxZipEntries {
		return nil, fmt.Errorf("mods.yml 必须是大小受限的 R2 模组列表")
	}
	seen := make(map[string]bool)
	for _, node := range doc.node.Content[0].Content {
		if node.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("mods.yml 包记录格式无效")
		}
		var record manifestRecord
		if err := node.Decode(&record); err != nil {
			return nil, fmt.Errorf("解析模组记录：%w", err)
		}
		var nameNode, enabledNode *yaml.Node
		for i := 0; i < len(node.Content); i += 2 {
			switch node.Content[i].Value {
			case "name":
				nameNode = node.Content[i+1]
			case "enabled":
				enabledNode = node.Content[i+1]
			}
		}
		key := modKey(record.Name)
		if !validPackageName(record.Name) || seen[key] || nameNode == nil || nameNode.Kind != yaml.ScalarNode || record.Enabled == nil || enabledNode == nil || enabledNode.Kind != yaml.ScalarNode || enabledNode.Tag != "!!bool" {
			return nil, fmt.Errorf("mods.yml 含无效或重复模组：%s", record.Name)
		}
		seen[key] = true
		name := record.DisplayName
		if name == "" {
			name = record.Name
		}
		if record.Dependencies == nil {
			record.Dependencies = []string{}
		}
		doc.mods = append(doc.mods, Mod{Name: record.Name, DisplayName: name, Author: record.Author, Version: manifestVersion(record.Version), Description: record.Description, WebsiteURL: record.WebsiteURL, Dependencies: record.Dependencies, Enabled: *record.Enabled})
		doc.enabledNodes = append(doc.enabledNodes, enabledNode)
	}
	return doc, nil
}

// 职责：从显式三段对象派生可验证版本。使用：清单读取。边界：缺失、负数和类型无效时保留未知版本。
func manifestVersion(node yaml.Node) string {
	if node.Kind != yaml.MappingNode {
		return ""
	}
	var parts [3]string
	for index := 0; index < len(node.Content); index += 2 {
		name, value := node.Content[index].Value, node.Content[index+1]
		var part int
		switch name {
		case "major":
			part = 0
		case "minor":
			part = 1
		case "patch":
			part = 2
		default:
			continue
		}
		if parts[part] != "" || value.Kind != yaml.ScalarNode || value.Tag != "!!int" {
			return ""
		}
		parts[part] = value.Value
	}
	version, known := parseVersion(parts[0] + "." + parts[1] + "." + parts[2])
	if !known {
		return ""
	}
	return version.String()
}

// ReadProfile 职责：读取选定 Profile 的清单、文件状态及联动权限。使用：显式同步与修改后刷新。边界：待恢复时返回错误且不写入目录。
func ReadProfile(path string) (ProfileState, error) {
	doc, err := readManifest(path)
	if err != nil {
		return ProfileState{}, err
	}
	if err := checkNoPendingChange(doc.path); err != nil {
		return ProfileState{}, err
	}
	digest := sha256.Sum256(doc.raw)
	profile := &Profile{
		Name: filepath.Base(doc.path), Path: doc.path, ModCount: len(doc.mods),
		stamp: profileStamp{RootID: doc.rootID, ManifestID: doc.id, Manifest: hex.EncodeToString(digest[:])},
	}
	for index := range doc.mods {
		mod := &doc.mods[index]
		if mod.Enabled {
			profile.EnabledCount++
		}
		_, err := packageFiles(doc.path, *mod)
		mod.CanManage = err == nil
		if err != nil {
			mod.Warning = err.Error()
		}
	}
	if err := checkManifestSnapshot(doc.path, doc.raw, doc.id); err != nil {
		return ProfileState{}, err
	}
	if err := checkRootIdentity(doc.path, doc.rootID); err != nil {
		return ProfileState{}, err
	}
	if err := checkNoPendingChange(doc.path); err != nil {
		return ProfileState{}, err
	}
	updateModPermissions(doc.mods)
	return ProfileState{Profile: profile, Mods: doc.mods}, nil
}

// 职责：检查外部盒子进程是否有待恢复变更。使用：扫描包文件前后。边界：发现日志时停止发布快照，恢复由显式操作处理。
func checkNoPendingChange(root string) error {
	pending, err := safeProfilePath(root, journalRelativePath)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(pending); !os.IsNotExist(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("Profile 有待恢复操作，请先在盒子中同步所选 Profile")
	}
	return nil
}
