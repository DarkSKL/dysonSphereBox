import type {GlobalThemeOverrides} from 'naive-ui'

// =============== 主题组件映射 ===============
// 说明：让 Naive UI 控件跟随全局色彩（日间白灰黑无彩色、夜间深邃黑加炫蓝），色值需与 style.scss 中的 --ds-* Token 保持同步。
export function desktopOverrides(dark: boolean): GlobalThemeOverrides {
  const brand = dark ? '#4cc2ff' : '#1c1c1e'
  const brandHover = dark ? '#7dd4ff' : '#3a3a3d'
  const brandPressed = dark ? '#2a9be6' : '#000000'
  const brandContrast = dark ? '#03101f' : '#f5f5f5'
  const textPrimary = dark ? '#eceef8' : '#18181a'
  const textSecondary = dark ? 'rgba(214, 216, 236, 0.76)' : 'rgba(24, 24, 26, 0.74)'
  const textMuted = dark ? 'rgba(170, 172, 200, 0.6)' : '#707072'
  const border = dark ? 'rgba(140, 170, 230, 0.15)' : 'rgba(0, 0, 0, 0.13)'
  const surface = dark ? '#0a0f1a' : '#f3f3f3'
  const surfaceRaised = dark ? '#0f1624' : '#f8f8f8'
  const page = dark ? '#03060d' : '#ebebeb'
  const input = dark ? '#060a13' : '#f8f8f8'

  return {
    common: {
      primaryColor: brand,
      primaryColorHover: brandHover,
      primaryColorPressed: brandPressed,
      primaryColorSuppl: brand,
      successColor: dark ? '#3ee0b0' : '#4a7560',
      infoColor: dark ? '#6aa8ff' : '#5a5a5e',
      warningColor: dark ? '#ffc15a' : '#94682a',
      errorColor: dark ? '#ff6b7f' : '#a8434a',
      bodyColor: page,
      cardColor: surface,
      modalColor: surfaceRaised,
      popoverColor: surfaceRaised,
      tableColor: surface,
      baseColor: page,
      borderColor: border,
      dividerColor: dark ? 'rgba(140, 170, 230, 0.09)' : 'rgba(0, 0, 0, 0.07)',
      textColorBase: textPrimary,
      textColor1: textPrimary,
      textColor2: textSecondary,
      textColor3: textMuted,
      placeholderColor: dark ? 'rgba(170, 172, 200, 0.4)' : 'rgba(24, 24, 26, 0.4)',
      inputColor: input,
      inputColorDisabled: surface,
      hoverColor: dark ? 'rgba(190, 190, 255, 0.06)' : 'rgba(0, 0, 0, 0.045)',
      fontFamily: "'Source Han Sans SC', 'Microsoft YaHei', 'PingFang SC', sans-serif",
      fontFamilyMono: "'JetBrains Mono', ui-monospace, 'Source Han Sans SC', 'Microsoft YaHei', monospace",
    },
    Button: {
      borderRadiusMedium: '4px',
      borderRadiusSmall: '4px',
      textColorPrimary: brandContrast,
      textColorHoverPrimary: brandContrast,
      textColorPressedPrimary: brandContrast,
      textColorFocusPrimary: brandContrast,
      colorPrimary: brand,
      colorHoverPrimary: brandHover,
      colorPressedPrimary: brandPressed,
      borderPrimary: `1px solid ${brand}`,
      borderHoverPrimary: `1px solid ${brandHover}`,
      borderPressedPrimary: `1px solid ${brandPressed}`,
    },
    Card: {
      borderRadius: '4px',
      color: surface,
      borderColor: border,
      titleTextColor: textPrimary,
      textColor: textSecondary,
    },
    Input: {
      borderRadius: '4px',
      color: input,
      colorFocus: input,
      border: `1px solid ${border}`,
      borderHover: `1px solid ${dark ? 'rgba(76, 194, 255, 0.45)' : 'rgba(0, 0, 0, 0.36)'}`,
      borderFocus: `1px solid ${brand}`,
      boxShadowFocus: `0 0 0 2px ${dark ? 'rgba(76, 194, 255, 0.28)' : 'rgba(0, 0, 0, 0.12)'}`,
      textColor: textPrimary,
      placeholderColor: textMuted,
    },
    Dialog: {
      borderRadius: '4px',
      color: surfaceRaised,
      titleTextColor: textPrimary,
      textColor: textSecondary,
    },
  }
}
