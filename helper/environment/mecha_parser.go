package environment

// 文件职责：按游戏 BinaryWriter 字节布局读取机甲头部、配色、骨骼与材质摘要。
// 使用：资源列表仅读缓存头部，打开外观透视器时再解析装甲。
// 边界：文件头损坏直接报错，缩略图解码或装甲解析失败不影响其余已确认信息。

import (
	"bufio"
	"bytes"
	"container/list"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// MechaHeader 职责：展示机甲基础信息；使用：本机外观透视器；边界：只保留预览摘要。
type MechaHeader struct {
	// DisplayName 职责：游戏内覆盖名称；使用：展示机甲基础信息；边界：未命名时为空。
	DisplayName string `json:"displayName"`
	// Description 职责：皮肤描述；使用：展示机甲基础信息；边界：最多64KiB。
	Description string `json:"description"`
	// ThumbnailDataURL 职责：内嵌缩略图；使用：展示机甲基础信息；边界：仅PNG或JPEG。
	ThumbnailDataURL string `json:"thumbnailDataUrl"`
	// ThumbnailWidth 职责：原图宽度；使用：展示机甲基础信息；边界：无图时为零。
	ThumbnailWidth int `json:"thumbnailWidth"`
	// ThumbnailHeight 职责：原图高度；使用：展示机甲基础信息；边界：无图时为零。
	ThumbnailHeight int `json:"thumbnailHeight"`
}

// MechaColor 职责：显示颜色；使用：本机外观透视器；边界：只保留预览摘要。
type MechaColor struct {
	// Index 职责：调色板槽位；使用：显示颜色；边界：从零开始。
	Index int `json:"index"`
	// R 职责：红色分量；使用：显示颜色；边界：原始字节。
	R uint8 `json:"r"`
	// G 职责：绿色分量；使用：显示颜色；边界：原始字节。
	G uint8 `json:"g"`
	// B 职责：蓝色分量；使用：显示颜色；边界：原始字节。
	B uint8 `json:"b"`
	// A 职责：透明度；使用：显示颜色；边界：不混入十六进制色值。
	A uint8 `json:"a"`
	// Hex 职责：网页颜色；使用：显示颜色；边界：大写RGB。
	Hex string `json:"hex"`
}

// MechaBoneSummary 职责：展示装甲骨骼统计；使用：本机外观透视器；边界：只保留预览摘要。
type MechaBoneSummary struct {
	// BoneID 职责：游戏骨骼槽号；使用：展示装甲骨骼统计；边界：保留稀疏编号。
	BoneID int `json:"boneId"`
	// SizeX 职责：横向尺寸；使用：展示装甲骨骼统计；边界：不推断体素数量。
	SizeX int `json:"sizeX"`
	// SizeY 职责：纵向尺寸；使用：展示装甲骨骼统计；边界：不推断体素数量。
	SizeY int `json:"sizeY"`
	// SizeZ 职责：深度尺寸；使用：展示装甲骨骼统计；边界：不推断体素数量。
	SizeZ int `json:"sizeZ"`
	// VoxelSize 职责：体素大小；使用：展示装甲骨骼统计；边界：原始字节。
	VoxelSize int `json:"voxelSize"`
	// Hidden 职责：隐藏标记；使用：展示装甲骨骼统计；边界：与部件掩码独立。
	Hidden bool `json:"hidden"`
	// VoxelCount 职责：有效体素数量；使用：展示装甲骨骼统计；边界：仅统计非零形状。
	VoxelCount int `json:"voxelCount"`
	// FilterCount 职责：骨骼滤镜数；使用：展示装甲骨骼统计；边界：最多16个。
	FilterCount int `json:"filterCount"`
}

// MechaArmorMaterial 职责：展示装甲材质；使用：本机外观透视器；边界：只保留预览摘要。
type MechaArmorMaterial struct {
	// Channel 职责：材质通道；使用：展示装甲材质；边界：从零开始仅取前八个。
	Channel int `json:"channel"`
	// ProtoID 职责：原型编号；使用：展示装甲材质；边界：不解释游戏原型表。
	ProtoID int `json:"protoId"`
	// Colors 职责：通道配色；使用：展示装甲材质；边界：最多64组。
	Colors []MechaColor `json:"colors"`
}

// MechaAppearance 职责：汇总机甲外观；使用：本机外观透视器；边界：只保留预览摘要。
type MechaAppearance struct {
	// MechaHeader 职责：基础信息；使用：汇总机甲外观；边界：装甲失败时仍保留。
	MechaHeader
	// MainColors 职责：主配色；使用：汇总机甲外观；边界：最多八组。
	MainColors []MechaColor `json:"mainColors"`
	// ArmorMaterials 职责：装甲材质；使用：汇总机甲外观；边界：最多八个通道。
	ArmorMaterials []MechaArmorMaterial `json:"armorMaterials"`
	// HiddenPartCount 职责：隐藏部件数；使用：汇总机甲外观；边界：仅计算低63位。
	HiddenPartCount int `json:"hiddenPartCount"`
	// CustomPartColorCount 职责：自定义颜色部件数；使用：汇总机甲外观；边界：计算完整64位。
	CustomPartColorCount int `json:"customPartColorCount"`
	// BoneCount 职责：有效骨骼数；使用：汇总机甲外观；边界：不计空槽。
	BoneCount int `json:"boneCount"`
	// VisibleBoneCount 职责：可见骨骼数；使用：汇总机甲外观；边界：仅计算有效骨骼。
	VisibleBoneCount int `json:"visibleBoneCount"`
	// HiddenBoneCount 职责：隐藏骨骼数；使用：汇总机甲外观；边界：仅计算有效骨骼。
	HiddenBoneCount int `json:"hiddenBoneCount"`
	// TotalVoxelCount 职责：有效体素总数；使用：汇总机甲外观；边界：包含隐藏骨骼。
	TotalVoxelCount int `json:"totalVoxelCount"`
	// VisibleVoxelCount 职责：可见体素总数；使用：汇总机甲外观；边界：排除隐藏骨骼。
	VisibleVoxelCount int `json:"visibleVoxelCount"`
	// FilterCount 职责：滤镜总数；使用：汇总机甲外观；边界：仅计算有效骨骼。
	FilterCount int `json:"filterCount"`
	// CurveFilterCount 职责：曲线滤镜数；使用：汇总机甲外观；边界：仅计算有效骨骼。
	CurveFilterCount int `json:"curveFilterCount"`
	// FanFilterCount 职责：扇形滤镜数；使用：汇总机甲外观；边界：仅计算有效骨骼。
	FanFilterCount int `json:"fanFilterCount"`
	// ExtrudeFilterCount 职责：挤出滤镜数；使用：汇总机甲外观；边界：仅计算有效骨骼。
	ExtrudeFilterCount int `json:"extrudeFilterCount"`
	// Bones 职责：骨骼摘要；使用：汇总机甲外观；边界：按体素降序并以编号升序打破平局。
	Bones []MechaBoneSummary `json:"bones"`
	// ArmorParseWarning 职责：装甲解析提示；使用：汇总机甲外观；边界：正常时省略。
	ArmorParseWarning string `json:"armorParseWarning,omitempty"`
}

// mechaReader 职责：顺序读取已打开的机甲文件；使用：头部与装甲共用；边界：保留首次格式错误，后续操作不再推进。
type mechaReader struct {
	src       io.Reader
	remaining int64
	word      [8]byte
	err       error
}

// fail 职责：保留首个故障原因；使用：长度与格式检查；边界：不记录路径或二进制内容。
func (r *mechaReader) fail(message string) {
	if r.err == nil {
		r.err = fmt.Errorf("%s", message)
	}
}

// available 职责：在读取和分配前核对长度；使用：所有变长字段；边界：负数与越界一律拒绝。
func (r *mechaReader) available(n int) bool {
	if n < 0 || int64(n) > r.remaining {
		r.fail("机甲数据被截断或字段长度越界")
	}
	return r.err == nil
}

// read 职责：精确读取指定字节；使用：固定字段与分块体素；边界：短读后不复用旧值。
func (r *mechaReader) read(dst []byte) bool {
	if !r.available(len(dst)) {
		return false
	}
	if _, err := io.ReadFull(r.src, dst); err != nil {
		r.fail("读取机甲数据失败，文件可能已变更")
		return false
	}
	r.remaining -= int64(len(dst))
	return true
}

// skip 职责：消费无需显示的字节；使用：保留字段、变换与滤镜参数；边界：不能越过文件末尾。
func (r *mechaReader) skip(n int) {
	if !r.available(n) {
		return
	}
	if _, err := io.CopyN(io.Discard, r.src, int64(n)); err != nil {
		r.fail("机甲数据不完整")
		return
	}
	r.remaining -= int64(n)
}

// octet 职责：读取无符号字节；使用：版本、标记与尺寸；边界：失败时返回零。
func (r *mechaReader) octet() byte {
	if !r.read(r.word[:1]) {
		return 0
	}
	return r.word[0]
}

// integer 职责：读取小端有符号整数；使用：计数、原型及校验码；边界：保留符号供范围检查。
func (r *mechaReader) integer() int {
	if !r.read(r.word[:4]) {
		return 0
	}
	return int(int32(binary.LittleEndian.Uint32(r.word[:4])))
}

// mask 职责：读取小端部件掩码；使用：隐藏和自定义色统计；边界：不改变最高位。
func (r *mechaReader) mask() uint64 {
	if !r.read(r.word[:]) {
		return 0
	}
	return binary.LittleEndian.Uint64(r.word[:])
}

// count 职责：验证计数字段；使用：建立长度受限的循环；边界：无效时记错并返回零。
func (r *mechaReader) count(label string, lo, hi int) int {
	n := r.integer()
	if n < lo || n > hi {
		r.fail(label + "超出允许范围")
		return 0
	}
	return n
}

// text 职责：还原 BinaryReader.ReadString；使用：标识、名称和描述；边界：按 UTF-8 字节长而非字符数校验，最多五个长度字节。
func (r *mechaReader) text(limit int) string {
	var size uint32
	for shift := 0; shift < 35; shift += 7 {
		b := r.octet()
		if shift == 28 && b > 7 {
			r.fail("机甲字符串长度编码无效")
			return ""
		}
		size |= uint32(b&127) << shift
		if b&128 != 0 {
			continue
		}
		if size > uint32(limit) {
			r.fail("机甲字符串长度超限")
			return ""
		}
		if !r.available(int(size)) {
			return ""
		}
		data := make([]byte, int(size))
		if !r.read(data) || !utf8.Valid(data) {
			r.fail("机甲字符串不是有效的 UTF-8 文本")
			return ""
		}
		return string(data)
	}
	r.fail("机甲字符串长度编码无效")
	return ""
}

// header 职责：读取游戏外观文件头；使用：缩略图和详情；边界：仅消费到缩略图末尾，无法识别的图片不阻断元数据。
func (r *mechaReader) header() MechaHeader {
	var header MechaHeader
	const magic = "DSPMechaAppearance"
	if r.text(len(magic)) != magic {
		r.fail("机甲文件标识错误，需要 DSPMechaAppearance")
		return header
	}
	r.skip(4 * 4)
	version := r.integer()
	if version < 0 {
		r.fail("机甲外观版本无效")
	}
	if version < 1 || r.err != nil {
		return header
	}
	header.DisplayName = r.text(4 << 10)
	header.Description = r.text(64 << 10)
	size := r.count("缩略图长度", 0, 8<<20)
	if size == 0 || !r.available(size) {
		return header
	}
	thumb := make([]byte, size)
	if !r.read(thumb) {
		return header
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(thumb))
	if err == nil && (format == "png" || format == "jpeg") && config.Width > 0 && config.Height > 0 {
		header.ThumbnailWidth, header.ThumbnailHeight = config.Width, config.Height
		header.ThumbnailDataURL = "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(thumb)
	}
	return header
}

// mechaHeaderKey 职责：关联目录项与文件版本；使用：头部缓存；边界：文件大小或修改纳秒变化即失效。
type mechaHeaderKey struct {
	path           string
	size, modified int64
}

// mechaHeaderEntry 职责：保存已验收的只读头；使用：缓存淘汰；边界：不保留文件句柄或任何体素。
type mechaHeaderEntry struct {
	key    mechaHeaderKey
	header MechaHeader
	bytes  int
}

// mechaHeaders 职责：共享按最近访问顺序排列的头部；使用：并发扫描；边界：至多 512 项且字符串合计不超过 64 MiB，锁外执行磁盘读。
var mechaHeaders = struct {
	sync.Mutex
	byPath map[string]*list.Element
	order  list.List
	bytes  int
}{byPath: make(map[string]*list.Element)}

// cached 职责：按路径和文件指纹命中头部；使用：扫描前检查；边界：按值返回不可变字符串。
func (key mechaHeaderKey) cached() (MechaHeader, bool) {
	mechaHeaders.Lock()
	defer mechaHeaders.Unlock()
	if element := mechaHeaders.byPath[key.path]; element != nil {
		entry := element.Value.(mechaHeaderEntry)
		if entry.key == key {
			mechaHeaders.order.MoveToFront(element)
			return entry.header, true
		}
	}
	return MechaHeader{}, false
}

// remember 职责：替换同路径的旧版本并维持双重容量限制；使用：成功读头后；边界：淘汰不影响正在展示的值。
func (key mechaHeaderKey) remember(header MechaHeader) {
	mechaHeaders.Lock()
	defer mechaHeaders.Unlock()
	remove := func(element *list.Element) {
		entry := mechaHeaders.order.Remove(element).(mechaHeaderEntry)
		delete(mechaHeaders.byPath, entry.key.path)
		mechaHeaders.bytes -= entry.bytes
	}
	if old := mechaHeaders.byPath[key.path]; old != nil {
		remove(old)
	}
	size := len(key.path) + len(header.DisplayName) + len(header.Description) + len(header.ThumbnailDataURL)
	mechaHeaders.byPath[key.path] = mechaHeaders.order.PushFront(mechaHeaderEntry{key, header, size})
	mechaHeaders.bytes += size
	for mechaHeaders.order.Len() > 512 || mechaHeaders.bytes > 64<<20 {
		remove(mechaHeaders.order.Back())
	}
}

// mechaFileInfo 职责：标准化本机路径并检查普通文件；使用：打开机甲前；边界：拒绝链接和非机甲后缀。
func mechaFileInfo(path string) (mechaHeaderKey, os.FileInfo, error) {
	clean, err := filepath.Abs(path)
	if err != nil || !strings.EqualFold(filepath.Ext(clean), ".mecha") {
		return mechaHeaderKey{}, nil, fmt.Errorf("机甲文件路径或扩展名无效")
	}
	info, err := os.Lstat(clean)
	if err != nil || !info.Mode().IsRegular() {
		return mechaHeaderKey{}, nil, fmt.Errorf("机甲文件不存在或不是普通文件")
	}
	return mechaHeaderKey{clean, info.Size(), info.ModTime().UnixNano()}, info, nil
}

// openMecha 职责：确认打开的是探测到的同一普通文件；使用：列表缓存未命中或详情请求；边界：打开失败不向界面暴露磁盘路径。
func openMecha(key mechaHeaderKey, info os.FileInfo) (*os.File, error) {
	file, err := os.Open(key.path)
	if err != nil {
		return nil, fmt.Errorf("无法打开机甲文件")
	}
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) || current.Size() != key.size || current.ModTime().UnixNano() != key.modified {
		file.Close()
		return nil, fmt.Errorf("机甲文件已变更，请刷新列表")
	}
	return file, nil
}

// ParseMechaHeader 职责：只读文件头并缓存缩略图；使用：本机机甲实时扫描；边界：不预读装甲，坏头不写缓存。
func ParseMechaHeader(path string) (MechaHeader, error) {
	key, info, err := mechaFileInfo(path)
	if err != nil {
		return MechaHeader{}, err
	}
	if header, ok := key.cached(); ok {
		return header, nil
	}
	file, err := openMecha(key, info)
	if err != nil {
		return MechaHeader{}, err
	}
	defer file.Close()
	r := mechaReader{src: file, remaining: key.size}
	header := r.header()
	if r.err != nil {
		return MechaHeader{}, fmt.Errorf("机甲文件头损坏：%w", r.err)
	}
	key.remember(header)
	return header, nil
}

// colors 职责：按 RGBA 顺序读取色板；使用：主配色及材质；边界：跳过展示上限之外的颜色但保持后续字段对齐。
func (r *mechaReader) colors(count, limit int) []MechaColor {
	result := make([]MechaColor, 0, min(count, limit))
	for i := 0; i < min(count, limit); i++ {
		if !r.read(r.word[:4]) {
			return result
		}
		result = append(result, MechaColor{Index: i, R: r.word[0], G: r.word[1], B: r.word[2], A: r.word[3], Hex: fmt.Sprintf("#%X", r.word[:3])})
	}
	if count > limit {
		r.skip(4 * (count - limit))
	}
	return result
}

// voxels 职责：统计非空形状；使用：逐骨骼消费形状和样式字节对；边界：缓冲区长度为偶数，不把样式或末尾孤字节计入体素。
func (r *mechaReader) voxels(scratch []byte) int {
	size := r.count("骨骼体素字节数", 0, 16<<20)
	if !r.available(size) {
		return 0
	}
	count := 0
	for size > 0 {
		part := scratch[:min(size, len(scratch))]
		if !r.read(part) {
			return 0
		}
		for i := 0; i+1 < len(part); i += 2 {
			if part[i] > 0 {
				count++
			}
		}
		size -= len(part)
	}
	return count
}

// bone 职责：解析一个存在的骨骼及滤镜；使用：按原槽号校验尾标；边界：通过完整性和有效性判断后才合并统计。
// 逻辑流：读取尺寸与隐藏标志 => 越过变换 => 统计体素和滤镜 => 检查材质索引与尾标 => 提交有效骨骼。
func (r *mechaReader) bone(id int, out *MechaAppearance, scratch []byte) {
	version := r.octet()
	bone := MechaBoneSummary{BoneID: id, SizeX: int(r.octet()), SizeY: int(r.octet()), SizeZ: int(r.octet()), VoxelSize: int(r.octet()), Hidden: r.octet() != 0}
	r.skip(40)
	bone.VoxelCount = r.voxels(scratch)
	bone.FilterCount = r.count("骨骼滤镜数", 0, 16)
	var curves, fans, extrudes int
	for i := 0; i < bone.FilterCount && r.err == nil; i++ {
		switch kind := r.integer(); kind {
		case 1, 3:
			r.skip(2)
			size := int(r.octet())
			if kind == 3 {
				r.skip(1)
				extrudes++
			} else {
				curves++
			}
			r.skip(12 * (size + 1))
		case 2:
			r.skip(8)
			fans++
		default:
			r.fail(fmt.Sprintf("骨骼 %d 含未知滤镜类型 %d", id, kind))
		}
	}
	if version >= 1 {
		r.skip(8 * 4)
	}
	delta := int64(r.integer()) - 1048231936 - int64(id)
	if delta < -256 || delta > 256 {
		r.fail(fmt.Sprintf("骨骼 %d 结尾校验码无效", id))
	}
	if r.err != nil || (bone.SizeX <= 1 && bone.SizeY <= 1 && bone.SizeZ <= 1 && bone.VoxelCount == 0) {
		return
	}
	out.Bones = append(out.Bones, bone)
	out.BoneCount++
	out.TotalVoxelCount += bone.VoxelCount
	if bone.Hidden {
		out.HiddenBoneCount++
	} else {
		out.VisibleBoneCount++
		out.VisibleVoxelCount += bone.VoxelCount
	}
	out.FilterCount += bone.FilterCount
	out.CurveFilterCount += curves
	out.FanFilterCount += fans
	out.ExtrudeFilterCount += extrudes
}

// appearance 职责：解析主配色、掩码及装甲摘要；使用：完整预览；边界：按已知版本分支消费字节，遇错停止并保留已完成部分。
func (r *mechaReader) appearance(out *MechaAppearance) {
	count := r.count("主配色数量", 0, 1024)
	out.MainColors = r.colors(count, 8)
	r.skip(64 * count * 4)
	out.HiddenPartCount = bits.OnesCount64(r.mask() & ((uint64(1) << 63) - 1))
	out.CustomPartColorCount = bits.OnesCount64(r.mask())
	version := r.integer()
	if version < 0 {
		r.fail("装甲版本无效")
	}
	slots := r.count("装甲骨骼槽数", 1, 1024)
	scratch := make([]byte, 32<<10)
	for id := 1; id < slots && r.err == nil; id++ {
		if r.integer() != 0 {
			r.bone(id, out, scratch)
		}
	}
	if r.err != nil || version < 1 {
		return
	}
	materials := r.count("装甲材质数量", 0, 64)
	for channel := 0; channel < materials && r.err == nil; channel++ {
		r.skip(4) // 材质版本暂不改变颜色布局。
		proto := r.integer()
		n := r.count("材质配色数量", 0, 64)
		if channel >= 8 {
			r.skip(4 * n)
			continue
		}
		colors := r.colors(n, 64)
		if r.err == nil {
			out.ArmorMaterials = append(out.ArmorMaterials, MechaArmorMaterial{Channel: channel, ProtoID: proto, Colors: colors})
		}
	}
}

// ParseMechaFile 职责：读取机甲外观与自定义装甲摘要；使用：按扫描编号打开详情；边界：仅头部或打开失败返回错误，后续损坏通过警告呈现。
// 逻辑流：复核普通文件 => 独立解析头部 => 分块消费装甲 => 保留已验证字段并排序骨骼。
func ParseMechaFile(path string) (MechaAppearance, error) {
	key, info, err := mechaFileInfo(path)
	if err != nil {
		return MechaAppearance{}, err
	}
	file, err := openMecha(key, info)
	if err != nil {
		return MechaAppearance{}, err
	}
	defer file.Close()
	r := mechaReader{src: file, remaining: key.size}
	header := r.header()
	if r.err != nil {
		return MechaAppearance{}, fmt.Errorf("机甲文件头损坏：%w", r.err)
	}
	key.remember(header)
	out := MechaAppearance{MechaHeader: header, ArmorMaterials: []MechaArmorMaterial{}, Bones: []MechaBoneSummary{}}
	r.src = bufio.NewReader(file)
	r.appearance(&out)
	if r.err != nil {
		out.ArmorParseWarning = "机甲装甲数据未能完整解析：" + r.err.Error()
	}
	sort.Slice(out.Bones, func(i, j int) bool {
		a, b := out.Bones[i], out.Bones[j]
		if a.VoxelCount != b.VoxelCount {
			return a.VoxelCount > b.VoxelCount
		}
		return a.BoneID < b.BoneID
	})
	return out, nil
}
