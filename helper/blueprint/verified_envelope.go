package blueprint

import "strings"

// VerifiedEnvelope 职责：持有同一已严格解析的蓝图文本；使用：只更新标题与描述；边界：与可变 Document 分离。
type VerifiedEnvelope struct {
	text, name, description string
	first, last, desc       int
}

// ReadVerifiedEnvelope 严格读取一次，同时返回读取建筑的文档和改写原信封的凭据。
func ReadVerifiedEnvelope(text string) (Document, VerifiedEnvelope, error) {
	text = strings.TrimSpace(text)
	doc, err := Decode(text, true)
	if err != nil {
		return Document{}, VerifiedEnvelope{}, err
	}
	desc := 11
	if doc.EnvelopeVersion == 1 {
		desc = 14
	}
	return doc, VerifiedEnvelope{
		text: text, name: doc.Name, description: doc.Description,
		first: strings.IndexByte(text, '"'), last: len(text) - 33, desc: desc,
	}, nil
}

// Rewrite 描述和标题之外的字节沿用严格输入；重新计算 MD5F，保持原 gzip 和 Base64 表示。
func (e VerifiedEnvelope) Rewrite(name, description string) (EncodeResult, error) {
	if e.text == "" {
		return EncodeResult{}, fail("BP_E_ENVELOPE", "缺少已严格核验的原始信封")
	}
	if name == e.name && description == e.description {
		return EncodeResult{Blueprint: e.text, Length: len(e.text), Checksum: e.text[e.last+1:], Verified: true}, nil
	}
	const prefix = "BLUEPRINT:"
	fields := strings.Split(e.text[len(prefix):e.first], ",")
	if name != e.name {
		fields[10] = escapeText(name)
	}
	if description != e.description {
		fields = append(fields[:e.desc], escapeText(description))
	}
	header := prefix + strings.Join(fields, ",")
	length := len(header) + e.last - e.first + 33
	if length > MaxTextBytes {
		return EncodeResult{}, fail("BP_E_TOO_LARGE", "编码结果超过 8 MiB")
	}
	signed := header + e.text[e.first:e.last]
	sum := MD5F([]byte(signed))
	return EncodeResult{Blueprint: signed + "\"" + sum, Length: length, Checksum: sum, Verified: true}, nil
}
