//go:build js && wasm

// 仅独立浏览器开发预览使用。把现有严格编解码器放到本地 Worker，不让开发服务器接触用户蓝图。
package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"

	"DysonSphereBox/helper/blueprint"
)

// transform 负责单次转换。传入 / 返回与桌面服务相同的文档 JSON，绝不绕过校验失败。
func transform(op, data string) (string, error) {
	switch op {
	case "decode":
		document, err := blueprint.Decode(data, true)
		if err != nil {
			return "", err
		}
		result, err := json.Marshal(document)
		return string(result), err
	case "encode":
		var document blueprint.Document
		if err := json.Unmarshal([]byte(data), &document); err != nil {
			return "", err
		}
		result, err := blueprint.Encode(document, document.EnvelopeVersion)
		return result.Blueprint, err
	default:
		return "", fmt.Errorf("未知的蓝图操作")
	}
}

// main 在当前 Worker 生命周期内注册一个固定入口。关闭页面或超时由前端终止 Worker 并释放整个堆。
func main() {
	callback := js.FuncOf(func(_ js.Value, args []js.Value) interface{} {
		if len(args) != 2 {
			return map[string]interface{}{"error": "蓝图参数不完整"}
		}
		value, err := transform(args[0].String(), args[1].String())
		if err != nil {
			return map[string]interface{}{"error": err.Error()}
		}
		return map[string]interface{}{"value": value}
	})
	defer callback.Release()
	js.Global().Set("convertLocalBlueprint", callback)
	select {}
}
