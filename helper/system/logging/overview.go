package logging

// 文件职责：在分页前将 AI 日志归入用户提问。使用：日志主列表的索引和文件查询。边界：仅展示有提问的组，不改写事件。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/constant/logging"
	"DysonSphereBox/helper/system"
	model "DysonSphereBox/model/system"
	"strings"

	"gorm.io/gorm"
)

// question 职责：识别提问；使用：索引与文件共用；边界：不依赖动作文案。
const question = agentConstant.LogNamespaceChat + "." + agentConstant.LogEventUserInput

// agentEvent 职责：限定 AI 事件；使用：索引筛选；边界：同关联号的其他模块独立展示。
const agentEvent = "namespace GLOB 'agent.*'"

// unfiltered 职责：识别默认全选；使用：定时刷新跳过全表命中子查询；边界：显式空数组仍表示无结果。
func unfiltered(q system.LogQuery) bool {
	return q.Namespaces == nil && q.Levels == nil && q.Handlers == nil &&
		q.Namespace == "" && q.Level == "" && q.Handler == "" && q.Source == "" &&
		q.OperationID == "" && q.SessionID == "" && q.Keyword == "" && q.From == "" && q.To == ""
}

// overviewQuery 职责：选出普通命中行及命中组的提问；使用：计数和分页前；边界：无关联号的提问独立参与筛选。
func overviewQuery(db *gorm.DB, q system.LogQuery) *gorm.DB {
	if unfiltered(q) {
		return db.Model(&model.LogEntry{}).Where("NOT ("+agentEvent+") OR namespace = ?", question)
	}
	ordinary := ApplyQuery(db.Model(&model.LogEntry{}), q).
		Where("NOT ("+agentEvent+") OR (namespace = ? AND operation_id = '')", question).Select("id")
	groups := ApplyQuery(db.Model(&model.LogEntry{}), q).
		Where(agentEvent + " AND operation_id <> ''").Select("operation_id")
	return db.Model(&model.LogEntry{}).Where("id IN (?) OR (namespace = ? AND operation_id IN (?))", ordinary, question, groups)
}

// addGroup 职责：附加当前页摘要；使用：两种查询路径；边界：无分组时省略映射。
func addGroup(result *system.LogListResult, id string, group system.LogGroup) {
	if result.Groups == nil {
		result.Groups = make(map[string]system.LogGroup)
	}
	result.Groups[id] = group
}

// loadGroups 职责：统计当前页关联事件并定位首个命中项；使用：索引分页后；边界：仅查询标识，避免加载模型请求正文。
func loadGroups(db *gorm.DB, q system.LogQuery, result *system.LogListResult) error {
	if !q.GroupAgent {
		return nil
	}
	ids := []string{}
	for _, item := range result.Items {
		if item.Namespace == question && item.OperationID != "" {
			ids = append(ids, item.OperationID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	events := func() *gorm.DB {
		return db.Model(&model.LogEntry{}).Where(agentEvent+" AND operation_id IN ?", ids)
	}
	var rows []struct {
		OperationID string
		ID          string
		Matched     bool
		Count       int
	}
	// 默认列表仅需计数。筛选时按时间倒序覆盖，最终保留最早命中。
	var query *gorm.DB
	if unfiltered(q) {
		query = events().Select("operation_id, count(*) AS count").Group("operation_id")
	} else {
		query = events().Select("operation_id, id, 1 AS count, id IN (?) AS matched", ApplyQuery(events(), q).Select("id")).
			Order("event_time DESC, id DESC")
	}
	if err := query.Scan(&rows).Error; err != nil {
		return err
	}
	groups := make(map[string]system.LogGroup)
	for _, row := range rows {
		group := groups[row.OperationID]
		group.Count += row.Count
		if row.Matched {
			group.MatchID = row.ID
		}
		groups[row.OperationID] = group
	}
	for _, item := range result.Items {
		if item.Namespace == question && item.OperationID != "" {
			group := groups[item.OperationID]
			if group.MatchID == "" {
				group.MatchID = item.ID
			}
			addGroup(result, item.ID, group)
		}
	}
	return nil
}

// filterEntries 职责：按索引规则筛选降级文件；使用：传入已排除删除和噪声的倒序日志；边界：先统计完整组再分页。
func filterEntries(items []logging.Entry, q system.LogQuery) ([]logging.Entry, map[string]system.LogGroup) {
	groups := make(map[string]system.LogGroup)
	if q.GroupAgent {
		for _, item := range items {
			if !strings.HasPrefix(item.Namespace, "agent.") || item.OperationID == "" {
				continue
			}
			group := groups[item.OperationID]
			group.Count++
			if Match(item, q) {
				group.MatchID = item.ID
			}
			groups[item.OperationID] = group
		}
	}
	matched := []logging.Entry{}
	for _, item := range items {
		if q.GroupAgent && strings.HasPrefix(item.Namespace, "agent.") {
			if item.Namespace != question {
				continue
			}
			if item.OperationID != "" {
				if groups[item.OperationID].MatchID != "" {
					matched = append(matched, item)
				}
				continue
			}
		}
		if Match(item, q) {
			matched = append(matched, item)
		}
	}
	return matched, groups
}
