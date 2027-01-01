package build

import "context"

// PlanetStaticConflict 记录原版静态终检报告的两个重编号建筑，不改变原错误或碰撞判据。
type PlanetStaticConflict struct {
	First, Second int
	Found         bool
}

type planetStaticConflictKey struct{}

// WithPlanetStaticConflict 允许同一调用栈的离锚装配识别具体撞对。不要跨并行工位共享结果指针。
func WithPlanetStaticConflict(ctx context.Context, conflict *PlanetStaticConflict) context.Context {
	return context.WithValue(ctx, planetStaticConflictKey{}, conflict)
}

func reportPlanetStaticConflict(ctx context.Context, first, second int) {
	if hit, _ := ctx.Value(planetStaticConflictKey{}).(*PlanetStaticConflict); hit != nil {
		*hit = PlanetStaticConflict{First: first, Second: second, Found: true}
	}
}
