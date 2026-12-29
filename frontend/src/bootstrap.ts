// 两个宿主使用不同的服务绑定。这里只选择前端入口，任何权限都由 Go 端独立复核。
// 设计器不能初始化账号同步、深链、托盘、游戏、宠物或应用更新。
const host = (window as Window & {go?: {main?: {App?: unknown}; theme?: {ThemeService?: unknown}}}).go
if (host?.theme?.ThemeService && !host.main?.App) void import('./theme-designer')
else void import('./main')
