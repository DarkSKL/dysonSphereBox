import {make, param} from './catalog'
import {armCenter, endpoint, armLevel} from './connections'
import {bearing, clamp, offset, point, snap} from './planet'
import type {Design, Entity, Example, Site} from './types'

export const examples: Record<Example, string> = {
  line: '磁线圈生产线',
  connect: '三带接驳练习',
  sorter: '分拣器接驳练习',
  ramp: '爬坡与分流',
  station: '物流站供需',
  polar: '极地施工',
  new: '未命名蓝图',
}

// =============== 可编辑的练习图纸 ===============
// 示例按真实槽位编号和单向带流建立。所有额定产量从配方实时计算，不在场景里写死统计值。
export function example(key: Example): Design {
  const entities: Entity[] = []
  const put = (item: number, site: Site): Entity => {
    const n = make(item, snap(site), entities.length + 1)
    entities.push(n)
    return n
  }
  function lane(x: number, y: number, count: number, item = 2003, level: (i: number) => number = () => 0): Entity[] {
    const list: Entity[] = []
    for (let i = 0; i < count; i++) {
      const n = put(item, point(x + i, y, level(i)))
      n.yaw = 90
      if (i) list[i - 1].output = {id: n.id, slot: 1}
      list.push(n)
    }
    return list
  }
  const machine = (x: number, y: number) => {
    const o = put(2305, point(x, y))
    o.recipe = 6
    o.params = [0]
    return o
  }
  const join = (a: Entity, sa: number, b: Entity, sb: number) => {
    const from = endpoint(a, sa)!,
      to = endpoint(b, sb)!
    const n = make(2013, armCenter(from, to), entities.length + 1, bearing(from, to))
    n.input = {id: a.id, slot: sa}
    n.output = {id: b.id, slot: sb}
    n.params = [armLevel(from, to)]
    entities.push(n)
  }
  if (key === 'line') {
    const out = lane(-10, 2, 20),
      near = lane(-10, -2, 19),
      far = lane(-10, -3, 19, 2002)
    near[0].params = [1102, 0]
    far[0].params = [1104, 0]
    out[0].params = [1202, 0]
    for (const x of [-5, -1, 3, 7]) {
      const n = machine(x, 0)
      join(near[x + 9], -1, n, 8)
      join(far[x + 11], -1, n, 6)
      join(n, 1, out[x + 10], -1)
    }
    put(2210, point(-10, 5))
    put(2201, point(0, 4))
    put(2201, point(9, -1))
    const split = put(2020, point(11, 2))
    out[19].output = {id: split.id, slot: 3}
    lane(13, 2, 3)[0].input = {id: split.id, slot: 1}
  } else if (key === 'connect') {
    machine(-2, 1)
    for (let i = 1; i <= 3; i++) lane(-3, -i, 11)
  } else if (key === 'sorter') {
    const chem = put(2317, point(0, 1))
    chem.recipe = 32
    chem.params = [0]
    for (const y of [-1, -2, -3]) lane(-6, y, 13)
  } else if (key === 'ramp') {
    lane(-11, 3, 16, 2001)
    const split = put(2020, point(-10, -1))
    lane(-8, -1, 21, 2003, (i) => clamp(i - 8, 0, 2) + clamp(i - 15, 0, 2))[0].input = {id: split.id, slot: 1}
    lane(-14, -1, 3)[2].output = {id: split.id, slot: 3}
    let previous = split
    for (let i = 0; i < 4; i++) {
      const n = put(2003, point(-10, -3 - i))
      n.yaw = 180
      if (!i) n.input = {id: split.id, slot: 2}
      else previous.output = {id: n.id, slot: 1}
      previous = n
    }
  } else if (key === 'station') {
    for (const supply of [true, false]) {
      const n = put(supply ? 2104 : 2103, point(supply ? -16 : 16, 3))
      n.params = param(n, {
        0: 1101,
        1: supply ? 1 : 2,
        2: supply ? 2 : 0,
        3: 4000,
        6: 1104,
        7: supply ? 2 : 1,
        8: supply ? 1 : 0,
        9: 3000,
      })
    }
    const chem = put(2317, point(0, -1))
    chem.recipe = 32
    chem.params = [0]
    put(2212, point(1, 4))
    lane(-7, -4, 15)
    lane(-7, -5, 15)
  } else if (key === 'polar') {
    put(2212, point(0, 250))
    const row = point(0, 231)
    for (let i = -12; i <= 12; i += 3) put(2205, offset(row, i, 0))
    const west = point(498, 218)
    let prev: Entity | undefined
    for (let i = 0; i < 12; i++) {
      const n = put(2002, offset(west, i, 0))
      n.yaw = 90
      if (prev) prev.output = {id: n.id, slot: 1}
      prev = n
    }
  }
  return {name: examples[key], description: '', entities}
}
