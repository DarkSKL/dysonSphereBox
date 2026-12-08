package industryplan

// 文件职责：识别先试的新直采工艺没有新联合矿源进展时的让步。
// 使用：充分开发的自动备选；边界：只取消该次推测试排，完整后备不受限，也不构成矿源上界。

import (
	"context"
	"errors"
)

type organicOpeningSurveyKey struct{}

const organicOpeningStagnantBatches = 3

type organicOpeningSurvey struct {
	limits     map[resourceSite]float64
	bestFailed int
	stagnant   int
	passed     bool
	yielded    bool
	cancel     context.CancelFunc
}

func (s *organicOpeningSurvey) scope(parent context.Context) (context.Context, context.CancelFunc) {
	child, cancel := context.WithCancel(parent)
	s.cancel = cancel
	return context.WithValue(child, organicOpeningSurveyKey{}, s), cancel
}

// observe 只比较已完成的实际联合预检。新退件不算进展；同一受阻口确实接出更多或更少工地失败才算进展。
func (s *organicOpeningSurvey) observe(id int64, cause error) {
	if s.passed || s.yielded {
		return
	}
	if cause == nil {
		s.passed = true
		return
	}
	failures := 0
	improved := false
	if s.limits == nil {
		s.limits = make(map[resourceSite]float64)
	}
	add := func(planetID int64, err error) {
		var e *SourcePlacementError
		if !errors.As(err, &e) {
			return
		}
		failures++
		key := resourceSite{planetID: planetID, itemID: e.ItemID}
		if old, known := s.limits[key]; !known || significant(e.AvailableRatePerMinute-old) {
			s.limits[key] = e.AvailableRatePerMinute
			improved = improved || known
		}
	}
	add(id, cause)
	var batch *siteFeedbackBatch
	if errors.As(cause, &batch) {
		for _, other := range batch.others {
			add(other.planetID, other.err)
		}
	}
	if failures == 0 {
		return
	}
	if s.bestFailed == 0 || failures < s.bestFailed {
		s.bestFailed, improved = failures, true
	}
	if improved {
		s.stagnant = 0
	} else {
		s.stagnant++
		if s.stagnant >= organicOpeningStagnantBatches {
			s.yielded = true
			s.cancel()
		}
	}
}
