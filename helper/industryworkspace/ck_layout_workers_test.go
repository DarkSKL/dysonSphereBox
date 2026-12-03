package industryworkspace

import (
	"testing"

	"DysonSphereBox/helper/industryplan"
)

func TestCKLayoutWorkerPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, profile        string
		procs                int
		limited              bool
		injected, base, wide int
	}{
		{"one", "normal", 1, false, 0, 0, 0},
		{"seven", "normal", 7, false, 0, 1, 0},
		{"eight", "normal", 8, false, 0, 2, 0},
		{"fifteen", "normal", 15, false, 0, 3, 0},
		{"sixteen", "normal", 16, false, 0, 4, 8},
		{"above cap", "normal", 32, false, 0, 4, 8},
		{"low", "low", 16, false, 2, 2, 0},
		{"restricted", "normal", 16, true, 3, 3, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			world := industryplan.World{LayoutWorkers: tc.injected}
			configureLayoutWorkers(&world, tc.profile, tc.limited, tc.procs)
			if world.LayoutWorkers != tc.base || world.LayoutVerificationWorkers != tc.wide {
				t.Fatalf("原派工 %d，施工上限 %d，预期 %d/%d",
					world.LayoutWorkers, world.LayoutVerificationWorkers, tc.base, tc.wide)
			}
		})
	}
}
