// 说明：发布脚本为两个 Windows 架构复用前端构建。一次性生成两个极小的原生入口，设计器界面由同版本主程序提供。
// 边界：只在构建树写入受 Go 嵌入的二进制，不在开发者桌面或解压目录分发。
import {execFileSync} from 'node:child_process'
import {fileURLToPath} from 'node:url'

const root = fileURLToPath(new URL('../../', import.meta.url))
for (const arch of ['amd64', 'arm64']) {
  execFileSync('go', ['build', '-trimpath', '-buildvcs=false', '-ldflags', '-H windowsgui -s -w -buildid=',
    '-o', `helper/theme/entry/payload/${arch}.bin`, './cmd/theme-entry'], {
    cwd: root, stdio: 'inherit', windowsHide: true, env: {...process.env, GOOS: 'windows', GOARCH: arch, CGO_ENABLED: '0'},
  })
}
