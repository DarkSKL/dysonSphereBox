package forum

// 文件职责：统一论坛发帖、改帖与回复的附件槽位校验和文件分段。
// 使用：服务层准备 JSON 元数据后调用，随后按是否含文件选择传输方式。
// 边界：不处理请求和审计，正文语义与旧资源归属由服务端最终校验。

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	api "DysonSphereBox/apiDefinition/forum"
)

// publicationSlot 职责：提取合法编号槽位类型；使用：上传及内联资源；边界：旧单槽另行兼容。
var publicationSlot = regexp.MustCompile(`^(image|video|blueprint|mod|save)[1-9][0-9]{0,5}$`)

// replyRequestID 职责：识别 UUID 文本；使用：回复携带资源时预检；边界：不生成或修改幂等键。
var replyRequestID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// PublicationFiles 职责：合并兼容字段与编号附件；使用：三种发布入口共用；边界：不改写正文槽位，不将路径写入 JSON。
// 逻辑流：登记内联与市场引用，检查文件槽位冲突和类型，复核磁盘文件，最后添加独立封面。
func PublicationFiles(limits api.ForumLimits, payload api.PublicationPayload, reply bool, media []api.PublishMediaSlot, blueprintPath, modPath, savePath, cover string) ([]MultipartFilePart, error) {
	limits = NormalizeLimits(limits)
	unlimited, maxImages := limits.Post.UnlimitedResources, limits.Post.MaxImages
	if reply {
		unlimited, maxImages = limits.Reply.UnlimitedResources, limits.Reply.MaxImages
		if cover != "" {
			return nil, InvalidInput("回复不支持封面")
		}
	}
	seen, counts := map[string]bool{}, map[string]int{}
	claim := func(slot, expected string) (string, error) {
		kind := slot
		switch slot {
		case "video", "blueprint", "mod", "save":
		default:
			match := publicationSlot.FindStringSubmatch(slot)
			if match == nil {
				return "", InvalidInput("无效的资源槽位：" + slot)
			}
			kind = match[1]
		}
		if expected != "" && kind != expected {
			return "", InvalidInput("资源类型与槽位不符：" + slot)
		}
		if reply && (payload.BodyFormat != "markdown" || !replyRequestID.MatchString(payload.RequestID) || (kind != "image" && kind != "blueprint")) {
			return "", InvalidInput("带附件的回复仅支持图片和蓝图，请使用 Markdown 并提供有效请求标识")
		}
		if payload.BodyFormat == "plain" && (kind == "image" || kind == "video") {
			return "", InvalidInput("纯文本帖子不支持图片或视频")
		}
		if seen[slot] {
			return "", InvalidInput("重复的资源槽位：" + slot)
		}
		seen[slot] = true
		counts[kind]++
		if !unlimited {
			if kind == "image" {
				index, _ := strconv.Atoi(slot[len(kind):])
				if index > maxImages {
					return "", InvalidInput("图片编号不能超过 " + strconv.Itoa(maxImages))
				}
			} else if counts[kind] > 1 {
				return "", InvalidInput("当前服务器仅允许同类附件各一份")
			}
		}
		return kind, nil
	}
	checkBlueprint := func(slot, name, code string) error {
		if _, err := claim(slot, "blueprint"); err != nil {
			return err
		}
		if name = strings.TrimSpace(name); name == "" || utf8.RuneCountInString(name) > 120 {
			return InvalidInput("请填写不超过 120 字的蓝图名称")
		}
		if strings.TrimSpace(code) == "" || !utf8.ValidString(code) || strings.ContainsRune(code, 0) {
			return InvalidInput("内联蓝图必须为非空且不含 NUL 的 UTF-8 文本")
		}
		if !limits.Files.UnlimitedSingleFileSize && int64(len(code)) > limits.Files.MaxBlueprintBytes {
			return InvalidInput("内联蓝图不能超过 " + FormatByteLimit(limits.Files.MaxBlueprintBytes))
		}
		return nil
	}
	if b := payload.Blueprint; b != nil {
		if err := checkBlueprint("blueprint", b.Name, b.BlueprintCode); err != nil {
			return nil, err
		}
	}
	for _, b := range payload.Blueprints {
		if err := checkBlueprint(b.Slot, b.Name, b.BlueprintCode); err != nil {
			return nil, err
		}
	}
	if payload.Mod != nil {
		if _, err := claim("mod", "mod"); err != nil {
			return nil, err
		}
	}
	for _, m := range payload.Mods {
		if _, err := claim(m.Slot, "mod"); err != nil {
			return nil, err
		}
	}
	if counts["mod"] > limits.Post.MaxThunderstoreMods {
		return nil, InvalidInput("每篇帖子最多引用 " + strconv.Itoa(limits.Post.MaxThunderstoreMods) + " 个 Thunderstore 模组")
	}
	files := make([]MultipartFilePart, 0, len(media)+4)
	for _, legacy := range []api.PublishMediaSlot{{Slot: "blueprint", Path: blueprintPath}, {Slot: "mod", Path: modPath}, {Slot: "save", Path: savePath}} {
		if strings.TrimSpace(legacy.Path) != "" {
			media = append(media, legacy)
		}
	}
	for _, item := range media {
		slot := item.Slot
		if slot == "blueprintFile" || slot == "modFile" {
			slot = strings.TrimSuffix(slot, "File")
		}
		kind, err := claim(slot, "")
		if err != nil {
			return nil, err
		}
		file, err := InspectLocalFileWithLimits(kind, item.Path, limits)
		if err != nil {
			return nil, err
		}
		if slot == "blueprint" || slot == "mod" {
			slot += "File"
		}
		files = append(files, MultipartFilePart{FieldName: slot, File: file})
	}
	if cover != "" {
		part, err := CoverPartWithLimit(cover, limits.Files.MaxCoverBytes)
		if err != nil {
			return nil, err
		}
		files = append(files, part)
	}
	return files, nil
}
