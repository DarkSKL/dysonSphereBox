// =============== 建造参数校验 ===============
// 宿主和界面使用相同的范围。拒绝字符串隐式转换、意外字段和非有限数，不静默写成原生默认值。
export function fields(value: unknown, allowed: string): void {
  if (!value || typeof value !== 'object' || ![Object.prototype, null].includes(Object.getPrototypeOf(value)))
    throw Error('请传入参数对象')
  const names = allowed.split(' ')
  for (const key of Object.keys(value)) if (!names.includes(key) || key === '') throw Error('未知参数 ' + key)
}
export function numberIn(value: unknown, min: number, max: number, step = 0): number {
  if (
    typeof value !== 'number' ||
    !Number.isFinite(value) ||
    value < min ||
    value > max ||
    (step === 1 && !Number.isInteger(value)) ||
    (step && Math.abs((value - min) / step - Math.round((value - min) / step)) > 1e-7)
  )
    throw Error(`数值应在 ${min} 到 ${max} 之间` + (step ? `，步长 ${step}` : ''))
  return value
}
export function integer(value: unknown, min: number, max: number): number {
  return numberIn(value, min, max, 1)
}
export function bool(value: unknown): boolean {
  if (typeof value !== 'boolean') throw Error('需要布尔值')
  return value
}
export function oneOf<const T extends readonly (number | string)[]>(value: unknown, options: T): T[number] {
  if (!options.some((item) => item === value)) throw Error('可选值为 ' + options.join(' / '))
  return value as T[number]
}
export function list<T>(value: readonly T[], max: number): readonly T[] {
  if (!Array.isArray(value) || value.length > max) throw Error('请传入列表，最多 ' + max + ' 项')
  return value
}
