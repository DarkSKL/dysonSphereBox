// =============== 独立单文件资源 ===============
// 只有生成的单文件页面会提供本地 Blob 地址。常规网站和桌面程序始终走构建工具生成的资源路径。
export const embeddedAssets =
  import.meta.env.MODE === 'builder-preview'
    ? (
        window as Window & {
          __DSBOX_BUILDER__?: {
            detail: string
            codec: string
            wasm: ArrayBuffer
            '/encyclopedia-icons/icons.avif': string
          }
        }
      ).__DSBOX_BUILDER__
    : undefined

// 工具栏和三维标记使用同一张图。桌面、开发环境沿用图鉴，独立构建只保留建造必要的单元格。
export const itemAtlas =
  import.meta.env.MODE === 'builder-preview'
    ? (embeddedAssets?.['/encyclopedia-icons/icons.avif'] ?? '/encyclopedia-icons/icons.avif')
    : '/encyclopedia-icons/icons.webp'
