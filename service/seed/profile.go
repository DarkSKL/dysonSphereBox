package seed

// 文件职责：编排搜索档案与命中分页。使用：桌面档案管理与扫描启动共用。边界：数据库操作集中在存储层。

import (
	"DysonSphereBox/constant/seed"
	"DysonSphereBox/helper/seed/audit"
	contract "DysonSphereBox/helper/seed/contract"
	"DysonSphereBox/helper/seed/engine"
	"DysonSphereBox/helper/seed/exchange"
	"DysonSphereBox/helper/seed/store"
	model "DysonSphereBox/model/seed"
	"bytes"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"slices"
	"strings"
	"time"
)

// ListProfiles 职责：查询指定模式的搜索档案。使用：页面初始化与刷新时调用。边界：中断的未终结任务按暂停展示。
func (s *Service) ListProfiles(mode string) contract.ProfileListResponse {
	if mode != "star" && mode != "galaxy" {
		return contract.ProfileListResponse{Status: audit.Status(errors.New("搜索模式无效"))}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := store.ListProfiles(mode)
	for i := range list {
		if list[i].Status == "running" && (s.active == nil || s.state.ProfileID != list[i].ID) {
			list[i].Status = "paused"
		}
	}
	return contract.ProfileListResponse{Status: audit.Status(err), Data: list}
}

// listValues 职责：解析种子表来源。使用：保存、另存和导出使用。边界：令牌不存在时禁止隐式退回区间。
func (s *Service) listValues(token, id string) ([]int32, error) {
	if token != "" {
		if values, ok := s.lists.get(token); ok {
			return values, nil
		}
		return nil, errors.New("导入的种子表已过期，请重新导入")
	}
	if id == "" {
		return nil, errors.New("缺少种子表来源")
	}
	return store.GetSeeds(id)
}

// save 职责：创建或更新一份档案。使用：调用方持有服务互斥锁。边界：仅计算条件变化时清空进度。
// 逻辑流：解析独立种子表，校验规则，对比原快照和表内容，选择替换或只更新元数据。
func (s *Service) save(req contract.SaveProfileRequest) (p model.Profile, compiled *engine.Plan, values []int32, err error) {
	if req.ProfileID != "" && s.active != nil && req.ProfileID == s.state.ProfileID {
		return p, nil, nil, errors.New("请先暂停正在运行的档案")
	}
	meta := s.GetMeta().Data
	if req.Concurrency == 0 {
		req.Concurrency = meta.DefaultConcurrency
	}
	if req.Concurrency < 1 || req.Concurrency > meta.MaxConcurrency {
		return p, nil, nil, errors.New("并发数量超出设备上限")
	}
	if req.ProfileID != "" {
		p, err = store.GetProfile(req.ProfileID)
		if err != nil {
			return
		}
	}
	if req.Plan.HasSeedList {
		source := req.SourceProfileID
		if source == "" {
			source = req.ProfileID
		}
		values, err = s.listValues(req.SeedListToken, source)
		if err != nil {
			return
		}
	} else if req.SeedListToken != "" {
		err = errors.New("区间扫描不能挂载种子表")
		return
	}
	var total int64
	compiled, total, err = exchange.ValidatePlan(req.Plan, values)
	if err != nil {
		return
	}
	var data []byte
	data, err = json.Marshal(req.Plan)
	if err != nil {
		return
	}
	replace := p.ID == "" || p.EngineVersion != seed.EngineVersion || p.RuleVersion != seed.RuleVersion || !bytes.Equal(p.PlanJSON, data)
	if !replace && req.Plan.HasSeedList && (req.SeedListToken != "" || req.SourceProfileID != "") {
		var old []int32
		old, err = store.GetSeeds(p.ID)
		if err != nil {
			return
		}
		replace = !slices.Equal(old, values)
	}
	if p.ID == "" {
		p.ID = uuid.NewString()
	}
	if name := strings.TrimSpace(req.Name); name != "" {
		p.Name = name
	}
	if p.Name == "" {
		prefix := "恒星 "
		if req.Plan.Mode == "galaxy" {
			prefix = "星系 "
		}
		p.Name = prefix + time.Now().Format("2006-01-02 15:04:05")
	}
	p.Mode, p.Concurrency, p.PlanJSON, p.TotalCount = req.Plan.Mode, req.Concurrency, data, total
	p.EngineVersion, p.RuleVersion = seed.EngineVersion, seed.RuleVersion
	if replace {
		err = store.ReplaceProfile(&p, values)
	} else {
		if p.Status == "running" {
			p.Status = "paused"
		}
		err = store.UpdateProfile(&p)
	}
	return
}

// SaveProfile 职责：保存编辑草稿。使用：档案面板调用。边界：失败不移除现有记录。
func (s *Service) SaveProfile(req contract.SaveProfileRequest) contract.ProfileResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, _, _, err := s.save(req)
	var v contract.ProfileDTO
	if err == nil {
		v, err = store.Project(p)
	}
	return contract.ProfileResponse{Status: audit.RecordFailure("saveProfile", err), Data: v}
}

// DeleteProfile 职责：级联删除档案。使用：档案面板确认后调用。边界：不允许删除活动任务。
func (s *Service) DeleteProfile(profileID string) contract.StatusResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	var err error
	if s.active != nil && s.state.ProfileID == profileID {
		err = errors.New("请先暂停正在运行的档案")
	} else {
		err = store.DeleteProfile(profileID)
	}
	if err == nil && profileID == s.state.ProfileID {
		s.state = contract.SearchProgressEvent{}
	}
	return contract.StatusResponse{Status: audit.RecordFailure("deleteProfile", err)}
}

// GetHitsPage 职责：读取一页已确认的命中。使用：底部结果带翻页时调用。边界：不暴露在途结果。
func (s *Service) GetHitsPage(profileID string, page int) contract.HitPageResponse {
	data, err := store.GetHitsPage(profileID, page)
	return contract.HitPageResponse{Status: audit.Status(err), Data: data}
}

// ImportLegacyProfiles 职责：接收首次迁移的历史分块。使用：兼容迁移助手使用。边界：重复编号不覆盖原档案。
func (s *Service) ImportLegacyProfiles(req contract.LegacyProfileImportRequest) contract.LegacyProfileImportResponse {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := store.ImportLegacyProfiles(req)
	return contract.LegacyProfileImportResponse{Status: audit.RecordFailure("importLegacy", err), Data: data}
}
