package agent

// 文件职责：预览和提交同一批 Markdown。边界：无 Markdown 渲染、脚本求值、链接解析、来源引用或可信度迁移。

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"DysonSphereBox/agent/model"
	"DysonSphereBox/agent/store"
)

// importFiles 职责：逐个检查本机选择，去重并冻结有效文件。确认时任一文件变动即整批撤销。
func (p *transferPlan) importFiles(db store.ContextStore, confirm bool) error {
	if confirm {
		for i := range p.files {
			if err := p.files[i].read(); err != nil {
				return store.Conflict
			}
		}
		if !p.authorized() {
			return store.Unavailable
		}
		s := p.scope.service
		s.contextInvalidate()
		defer s.contextInvalidate()
		if !s.contextAllowed(db.Owner, p.request.Kind, true) || s.contextHost.epoch.Load() != p.scope.epoch+1 {
			return store.Unavailable
		}
		return p.insert(db)
	}

	var preview strings.Builder
	for i := range p.files {
		f := &p.files[i]
		if err := f.read(); err != nil {
			return store.Invalid
		}
		for j := 0; j < i; j++ {
			if os.SameFile(f.original, p.files[j].original) {
				return store.Invalid
			}
		}
		fmt.Fprintf(&preview, "第 %d 份 · %d 字节 · %d 条记录\n%s\n\n", i+1, len(f.text), len(f.fragments()), f.text)
	}
	p.result.Count = len(p.files)
	p.result.Preview = preview.String()
	p.result.Reasons = []string{"仅保存纯文本，不加载附件。外部内容不继承原有权限、引用或可信标记。"}
	return nil
}

// fragments 职责：按 UTF-8 完整字符分段。召回与编辑只接收不超过 8 KiB 的独立正文。
func (f *transferFile) fragments() []string {
	text := f.text
	var parts []string
	for len(text) > 8192 {
		end := 8192
		for !utf8.RuneStart(text[end]) {
			end--
		}
		if line := strings.LastIndexByte(text[:end], '\n'); line >= 4096 {
			end = line + 1
		}
		parts = append(parts, text[:end])
		text = text[end:]
	}
	return append(parts, text)
}

// insert 职责：全部写入新记录或回滚，事务内仅复核内存授权，不通过其他连接查询配置。
func (p *transferPlan) insert(db store.ContextStore) error {
	status := "active"
	if p.request.Kind == "experience" {
		status = "candidate"
	}
	return db.Transaction(func(tx store.ContextStore) error {
		for i := range p.files {
			for _, body := range p.files[i].fragments() {
				row := model.ContextRecord{Kind: p.request.Kind, Body: body, Source: "import", Status: status}
				if err := tx.Write(&row); err != nil {
					return err
				}
			}
		}
		// 事务内复核内存，不再次进入策略和数据库。
		if !p.scope.validCommit() {
			return store.Unavailable
		}
		return nil
	})
}

// transferPrivate 只检测需要整行丢弃的标识与证据；永不尝试反推账号或还原日志。
var transferPrivate = regexp.MustCompile(
	`(?i)(账号|帐号|角色|主机|密文|网址|邮箱|轨迹|标识|原始|签名|设备|登录|用户|姓名|名称|玩家|昵称|身份|电话|密码|口令|密钥|令牌|` +
		`坐标|经度|纬度|经纬|位置|星球号|星系号|存档|回执|动作|证据|原文|引用|日志|会话|路径|凭据|服务器|手机号|来源|编号|我叫|我的|验证|客服|联系|地址|` +
		`user|name|account|owner|player|token|bearer|secret|key|password|auth|action|proof|evidence|session|source|receipt|coord|planet|latitude|longitude|save|uid|\bid\b|https?|www|` +
		`[^\p{Han}a-z ,.;!?，。；！？、·-])`)

// markdown 职责：只投影正文中的通用说明，去掉可能标识身份或定位实机的行。
// 边界：不序列化结构化记录；不向外传递来源、证据、会话、可信标记或位置。
func (p *transferPlan) markdown(row model.ContextRecord) string {
	body := strings.ReplaceAll(row.Body, "\r", "\n")
	if !utf8.ValidString(body) || len(body) > transferLimit {
		return ""
	}
	if row.Owner != "" {
		body = strings.ReplaceAll(body, row.Owner, "[已移除]")
	}
	for _, secret := range []string{row.Evidence, row.SourceRef, row.SessionID, row.ID, row.Fingerprint} {
		if secret != "" {
			body = strings.ReplaceAll(body, secret, "[已移除]")
		}
	}
	// 多行证据可能在正文以节选方式出现，逐行排除而非仅匹配完整证据串。
	evidence := strings.ToLower(row.Evidence)
	var safe []string
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || transferPrivate.MatchString(line) || strings.Contains(evidence, strings.ToLower(line)) {
			continue
		}
		safe = append(safe, line)
	}
	return strings.Join(safe, "\n")
}

// snapshot 职责：先检查选择的所有权，再绑定原始顺序和全部版本。跳过条目也不能在确认阶段被替换。
func (p *transferPlan) snapshot(db store.ContextStore) (ContextTransferResult, []uint64, error) {
	var result ContextTransferResult
	var versions []uint64
	var text strings.Builder
	visible := p.scope.service.contextSources("")
	for i, id := range p.request.IDs {
		row, err := db.Get(p.request.Kind, id)
		if err != nil || !p.scope.service.contextVisible(db, visible, row) {
			return result, nil, store.Unavailable
		}
		versions = append(versions, row.Revision)
		body := p.markdown(row)
		if body == "" {
			result.Skipped++
			result.Reasons = append(result.Reasons, fmt.Sprintf("第 %d 项没有可安全导出的内容", i+1))
			continue
		}
		if result.Count > 0 {
			text.WriteString("\n---\n\n")
		}
		text.WriteString(body)
		text.WriteString("\n")
		if text.Len() > transferLimit {
			return result, nil, store.Invalid
		}
		result.Count++
	}
	result.Preview = text.String()
	if result.Count > 0 {
		result.Reasons = append(result.Reasons, "仅导出一般说明。含标识、位置、证据、数字或链接的行会被剔除。")
	}
	return result, versions, nil
}

// exportFile 职责：按选中版本重取数据，核对脱敏结果。只输出首次预览的字节。
func (p *transferPlan) exportFile(db store.ContextStore, confirm bool) error {
	if len(p.files) != 1 {
		return store.Invalid
	}
	result, versions, err := p.snapshot(db)
	if err != nil {
		return err
	}
	if !confirm {
		p.result, p.versions = result, versions
		return p.files[0].create("", false)
	}
	if !slices.Equal(p.versions, versions) || p.result.Preview != result.Preview || result.Count == 0 {
		return store.Conflict
	}
	if !p.authorized() {
		return store.Unavailable
	}
	return p.files[0].create(p.result.Preview, true)
}
