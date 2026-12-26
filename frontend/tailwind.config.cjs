/** @type {import('tailwindcss').Config} */
module.exports = {
  content: {
    // 所有扫描与排除路径相对本配置文件解析。
    relative: true,
    files: [
      './index.html',
      './src/**/*.{vue,js,ts,jsx,tsx}',
      '!./src/packages/dsp-blueprint-editor/**',
    ],
  },
  theme: {
    extend: {
      fontFamily: {
        sans: ['var(--ds-font-ui)'],
        display: ['var(--ds-font-display)'],
        mono: ['var(--ds-font-mono)'],
      },
    },
  },
  plugins: [],
}
