// 业务页的副本由同一个发布清单生成。仅正式使用时懒加载。
declare module 'virtual:dsbox-official' {
  const pages: Record<string, () => Promise<{default: import('vue').Component}>>
  export default pages
}
