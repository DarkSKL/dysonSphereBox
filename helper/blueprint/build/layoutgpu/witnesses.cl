// 每个工作项处理一对轮廓，把它们能够相交的整数平移写入候选表。
// 格点上优先选择序号靠前的形状对。主机用原始双精度几何复核后才排除候选。
typedef struct { float4 low; float4 high; } Bounds;
__kernel void witnesses(__global const Bounds *shapes, __global uint *result, uint4 dimensions) {
    uint movingCount = dimensions.x, fixedCount = dimensions.y, width = dimensions.z, height = dimensions.w;
    size_t i = get_global_id(0);
    Bounds a = shapes[i / fixedCount], b = shapes[movingCount + i % fixedCount];
    int ka = (int)a.low.w, kb = (int)b.low.w;
    // 分拣器只和分拣器或端口柱互斥。
    if ((ka == 1 && kb != 1 && kb != 2) || (kb == 1 && ka != 1 && ka != 2)) return;
    if (a.high.y <= b.low.y || b.high.y <= a.low.y) return;
    int left = max(0, convert_int_sat_rtp(b.low.x - a.high.x));
    int right = min((int)width - 1, convert_int_sat_rtn(b.high.x - a.low.x));
    int bottom = max(0, convert_int_sat_rtp(b.low.z - a.high.z));
    int top = min((int)height - 1, convert_int_sat_rtn(b.high.z - a.low.z));
    for (int y = bottom; y <= top; y++)
        for (int x = left; x <= right; x++)
            atomic_max(result + y * width + x, 0xffffffffu - (uint)i);
}
