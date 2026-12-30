// =============== 单页离线包的文本传输 ===============
// 每两个可打印 ASCII 字符容纳 13 位。取 33–124 并跳过小于号，保证数据段内无法出现 HTML 结束标签。
// 91² > 2¹³。最后一对从高位补零，清单里的原始字节数用来截掉不足一组时的填充。
// encodePrintable 只在 Node 构建时运行，浏览器 Worker 只包含逆变换。
export function encodePrintable(bytes) {
  if (!bytes.length || bytes.length > 64 * 1024 * 1024) throw Error('离线资源长度无效')
  const encoded = Buffer.allocUnsafe(2 * Math.ceil((bytes.length * 8) / 13))
  const digit = (n) => (n < 27 ? 33 + n : 34 + n)
  let value = 0,
    bits = 0,
    next = 0
  for (let i = 0; i < bytes.length || bits > 0; ) {
    if (bits < 13 && i < bytes.length) {
      value |= bytes[i++] << bits
      bits += 8
      continue
    }
    const pair = value & 8191
    encoded[next++] = digit(Math.floor(pair / 91))
    encoded[next++] = digit(pair % 91)
    value >>>= 13
    bits -= 13
  }
  if (next !== encoded.length) throw Error('离线包编码长度不符')
  return encoded.toString('ascii')
}
export function decodePrintable(text, length) {
  if (
    !Number.isSafeInteger(length) ||
    length <= 0 ||
    length > 64 * 1024 * 1024 ||
    Math.ceil((length * 8) / 13) * 2 !== text.length
  )
    throw Error('离线包数据长度无效')
  const bytes = new Uint8Array(length)
  const digit = (c) => {
    if (c < 33 || c === 60 || c > 124) throw Error('离线包字符无效')
    return c - (c < 60 ? 33 : 34)
  }
  let value = 0,
    bits = 0,
    next = 0
  for (let i = 0; i < text.length; ) {
    const pair = digit(text.charCodeAt(i++)) * 91 + digit(text.charCodeAt(i++))
    if (pair > 8191) throw Error('离线包数据无效')
    value |= pair << bits
    bits += 13
    while (bits >= 8 && next < length) {
      bytes[next++] = value & 255
      value >>>= 8
      bits -= 8
    }
  }
  if (value || next !== length) throw Error('离线包结尾无效')
  return bytes
}
