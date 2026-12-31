module.exports = {
  plugins: {
    // 通过本配置定位 Tailwind，兼容从客户端根目录启动构建。
    tailwindcss: {config: require.resolve('./tailwind.config.cjs')},
    autoprefixer: {},
  },
}
