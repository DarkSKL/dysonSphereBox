package system

// 文件职责：统一桌面单文件选取与保存对话框的过滤条件。
// 使用：业务服务传入已就绪的桌面上下文和允许的文件类型。
// 边界：只返回原生对话框结果，文件内容与写入权限由调用方复核。

import (
	"context"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// FileDialog 职责：描述单组文件过滤条件；使用：打开文件或选择保存路径；边界：不直接绑定到前端。
type FileDialog struct {
	// Title 职责：描述操作；使用：显示窗口标题；边界：由业务服务指定。
	Title string
	// FileType 职责：说明可选文件类型；使用：显示在过滤列表；边界：不参与文件校验。
	FileType string
	// Pattern 职责：限定可选后缀；使用：原生文件筛选；边界：只使用业务白名单。
	Pattern string
}

// filters 职责：生成系统文件筛选项；使用：选择和保存对话框；边界：每次生成独立配置。
func (d FileDialog) filters() []runtime.FileFilter {
	return []runtime.FileFilter{{DisplayName: d.FileType, Pattern: d.Pattern}}
}

// Open 职责：选取一个文件；使用：读取本机来源；边界：取消时路径为空。
func (d FileDialog) Open(ctx context.Context) (string, error) {
	return runtime.OpenFileDialog(ctx, runtime.OpenDialogOptions{Title: d.Title, Filters: d.filters()})
}

// Save 职责：选择保存位置；使用：调用方提供已净化的建议文件名；边界：不创建或覆盖文件。
func (d FileDialog) Save(ctx context.Context, name string) (string, error) {
	return runtime.SaveFileDialog(ctx, runtime.SaveDialogOptions{Title: d.Title, DefaultFilename: name, Filters: d.filters()})
}
