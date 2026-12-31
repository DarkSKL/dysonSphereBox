package gamebridge

import "encoding/json"

// ReplyError 保留已配对应答的错误码和原始数据，不赋予载荷任何控制含义。
type ReplyError struct {
	Opcode  int
	Code    int
	Data    json.RawMessage
	message string
}

func (e *ReplyError) Error() string { return e.message }

// NoRecord 仅识别原号查回通道的显式无记录，拒绝从任意第三方错误消息推断。
func (e *ReplyError) NoRecord() bool {
	if e.Opcode != 5 {
		return false
	}
	var info struct {
		Reason string `json:"reason"`
		Code   string `json:"code"`
	}
	return json.Unmarshal(e.Data, &info) == nil && (info.Reason == "NO_RECORD" || info.Code == "NO_RECORD")
}
