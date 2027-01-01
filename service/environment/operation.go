package environment

// 文件职责：维护环境操作的状态、详情、执行记录与事件。
// 使用：各资源工作流登记操作后按实际结果收尾并通知主窗。
// 边界：区分业务失败和已生效操作的收尾失败，不自行撤销资源。

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"DysonSphereBox/constant/logging"
	"DysonSphereBox/core"
	"DysonSphereBox/core/diagnostics"
	environmentModel "DysonSphereBox/model/environment"

	"github.com/wailsapp/wails/v2/pkg/runtime"
	"gorm.io/datatypes"
)

// 环境操作状态常量集中描述 operation 生命周期。
// 职责：统一 environment_operations.status 的稳定文本。
// 使用：记录创建、完成、失败以及前端查询时复用。
// 边界：不替代数据库事务；失败恢复状态后续可继续扩展。
const (
	// envOperationStatusPending 职责：表示操作记录已创建但尚未执行；使用：需要先落操作计划的流程；边界：当前同步方法创建后立即切到 running。
	envOperationStatusPending = "pending"
	// envOperationStatusRunning 职责：表示操作正在执行；使用：前端展示同步中状态；边界：进程异常退出时后续启动恢复负责复核。
	envOperationStatusRunning = "running"
	// envOperationStatusCommitted 职责：表示文件阶段已提交但尚需复核；使用：后续更完整事务流程扩展；边界：当前恢复流程会把它纳入未完成状态复核。
	envOperationStatusCommitted = "committed"
	// envOperationStatusRollback 职责：表示操作进入回滚阶段；使用：后续快照恢复流程扩展；边界：当前恢复流程会把它纳入未完成状态复核。
	envOperationStatusRollback = "rollback"
	// envOperationStatusSuccess 职责：表示操作已完成；使用：前端展示成功和服务层审计；边界：只说明当前方法返回成功。
	envOperationStatusSuccess = "success"
	// envOperationStatusFailed 职责：表示操作失败；使用：前端展示失败和后续冲突恢复；边界：不自动回滚文件，回滚由具体流程负责。
	envOperationStatusFailed = "failed"
	// envOperationStatusRecovered 职责：表示启动恢复已复核并收束旧操作；使用：恢复 pending/running/rollback 操作后写入；边界：不代表冲突自动解决。
	envOperationStatusRecovered = "recovered"
)

// 环境操作事件常量集中描述 Wails 事件名称。
// 职责：统一前后端 operation 事件通道。
// 使用：recordEnvironmentOperationStart、finishEnvironmentOperation 和 emitEnvironmentOperationEvent 调用。
// 边界：RuntimeContext 不存在时静默跳过，不影响测试和命令行构建。
const (
	// environmentOperationStartedEvent 职责：通知前端操作开始；使用：资源写入流程创建记录后发出；边界：不保证前端一定订阅。
	environmentOperationStartedEvent = "environment:operation-started"
	// environmentOperationProgressEvent 职责：通知前端操作进度；使用：状态复核或批量操作扩展时发出；边界：当前只发送粗粒度阶段。
	environmentOperationProgressEvent = "environment:operation-progress"
	// environmentOperationCompletedEvent 职责：通知前端操作完成；使用：写入流程成功后发出；边界：不携带大体积列表数据。
	environmentOperationCompletedEvent = "environment:operation-completed"
	// environmentOperationFailedEvent 职责：通知前端操作失败；使用：写入流程返回错误时发出；边界：错误详情仍以 operation.Detail 为准。
	environmentOperationFailedEvent = "environment:operation-failed"
)

// operationDetailPayload 描述写入 operation.detail_json 的通用结构。
// 职责：保存操作计划、结果、失败原因和附加证据。
// 使用：operation 记录助手和 RefreshManagedState 复核结果写入。
// 边界：字段为宽松 JSON 映射，具体业务只写自己拥有的证据。
type operationDetailPayload struct {
	// Plan 职责：保存执行前计划；使用：启动恢复和诊断；边界：不得保存大体积文件内容。
	Plan map[string]interface{} `json:"plan,omitempty"`
	// Result 职责：保存执行后结果摘要；使用：操作详情展示；边界：不替代具体资源列表接口。
	Result map[string]interface{} `json:"result,omitempty"`
	// Failure 职责：保存失败原因；使用：排错和后续恢复；边界：不保存堆栈。
	Failure map[string]interface{} `json:"failure,omitempty"`
	// Issues 职责：保存复核问题；使用：RefreshManagedState 证据链；边界：只记录摘要，不授权自动覆盖。
	Issues []EnvironmentManagedStateIssue `json:"issues,omitempty"`
}

// environmentOperationEventPayload 描述发送给前端的操作事件负载。
// 职责：提供前端识别操作 ID、动作、状态和消息的最小信息。
// 使用：emitEnvironmentOperationEvent 发送 Wails 事件时构建。
// 边界：事件丢失不影响数据库 operation 记录作为权威。
type environmentOperationEventPayload struct {
	// ID 职责：保存操作记录 ID；使用：前端后续调用 GetOperation；边界：数据库不可用时可为 0。
	ID uint `json:"id"`
	// Operation 职责：保存操作动作；使用：前端展示当前动作；边界：原样透传。
	Operation string `json:"operation"`
	// Kind 职责：保存资源类型；使用：前端筛选标签页；边界：原样透传。
	Kind string `json:"kind"`
	// ItemID 职责：保存关联资源 ID；使用：前端标记操作中的卡片；边界：批量操作可为空。
	ItemID string `json:"itemId"`
	// Status 职责：保存操作状态；使用：前端更新进度；边界：不替代 GetOperation。
	Status string `json:"status"`
	// Message 职责：保存用户可读消息；使用：前端提示；边界：不用于业务判断。
	Message string `json:"message"`
}

// GetOperation 查询单个环境管理操作。
// 职责：按 ID 返回 operation 表中的状态、消息和 detail_json。
// 使用：前端在收到 operationId 或事件后查询完整证据。
// 边界：数据库未初始化或记录不存在时返回错误，不扫描文件系统。
// @MCP:tool
// @MCP:name get_environment_operation
// @MCP:group system
// @MCP:description 按操作 ID 查询环境管理操作的状态、消息与结果摘要；detail 过长时截断
// @MCP:displayName 查询环境操作
// @MCP:prompt 适用场景：当用户需要「查询环境操作」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetEnvironmentOperation
// @MCP:param id {"minimum":1,"type":"integer"}
// @MCP:required id
func (service *EnvironmentManagerService) GetOperation(id uint) (EnvironmentOperation, error) {
	if id == 0 {
		return EnvironmentOperation{}, fmt.Errorf("操作 ID 不能为空")
	}
	if core.GLOBAL.DB == nil {
		return EnvironmentOperation{}, fmt.Errorf("database is not initialized")
	}

	record := environmentModel.EnvOperation{}
	if err := core.GLOBAL.DB.First(&record, "id = ?", id).Error; err != nil {
		return EnvironmentOperation{}, err
	}
	// 保留原始 JSON，空详情仍按 null 返回。
	detail := json.RawMessage("null")
	if len(record.DetailJSON) > 0 {
		detail = json.RawMessage(record.DetailJSON)
	}
	return EnvironmentOperation{
		ID:        record.ID,
		Operation: record.Operation,
		Kind:      record.Kind,
		ItemID:    record.ItemID,
		Status:    record.Status,
		Message:   record.Message,
		Detail:    detail,
		CreatedAt: record.CreatedAt,
	}, nil
}

// recordEnvironmentOperationStart 创建并启动环境操作记录。
// 职责：向进程级协调器登记在途操作槽位，把操作计划写入 environment_operations，并发出 started/progress 事件。
// 使用：写入类 Wails 方法进入真实文件操作前调用。
// 边界：数据库不可用时返回错误；创建失败自动释放槽位，成功后由 finishEnvironmentOperation 或外层 defer 幂等释放。
func (service *EnvironmentManagerService) recordEnvironmentOperationStart(operation string, kind string, itemID string, plan map[string]interface{}) (uint, error) {
	if core.GLOBAL.DB == nil {
		return 0, fmt.Errorf("database is not initialized")
	}

	detailJSON, err := operationDetailPayload{Plan: plan}.marshal()
	if err != nil {
		return 0, err
	}

	activeEnvironmentOperations.acquireOperationSlot()
	bound := false
	defer func() {
		if !bound {
			activeEnvironmentOperations.releaseOperationSlot()
		}
	}()

	record := environmentModel.EnvOperation{
		Operation:  operation,
		Kind:       kind,
		ItemID:     itemID,
		Status:     envOperationStatusPending,
		Message:    "操作已创建",
		DetailJSON: detailJSON,
		CreatedAt:  time.Now(),
	}
	if err := core.GLOBAL.DB.Create(&record).Error; err != nil {
		return 0, err
	}
	if err := core.GLOBAL.DB.Model(&environmentModel.EnvOperation{}).Where("id = ?", record.ID).Updates(map[string]interface{}{
		"status":  envOperationStatusRunning,
		"message": "操作执行中",
	}).Error; err != nil {
		return 0, err
	}
	activeEnvironmentOperations.bindOperation(record.ID)
	bound = true

	service.emitEnvironmentOperationEvent(environmentOperationStartedEvent, record.ID, operation, kind, itemID, envOperationStatusRunning, "操作执行中")
	service.emitEnvironmentOperationEvent(environmentOperationProgressEvent, record.ID, operation, kind, itemID, envOperationStatusRunning, "正在处理文件与状态")
	return record.ID, nil
}

// operationFinishError 职责：区分业务已经完成但成功状态落库失败；使用：通知外层事务补偿已生效的操作；边界：开始或业务回调失败不包装为此类型。
type operationFinishError struct {
	// operationID 职责：标识收尾失败的操作；使用：外层按操作编号分类提示；边界：不透传给 Wails。
	operationID uint
	// cause 职责：保留收尾错误；使用：呈现给调用方及错误链检查；边界：不保存业务对象。
	cause error
}

// Error 职责：呈现原收尾错误；使用：环境操作结果；边界：保留既有用户错误文案。
func (err *operationFinishError) Error() string { return err.cause.Error() }

// Unwrap 职责：保留原错误链；使用：诊断与错误判断；边界：只返回状态落库的错误。
func (err *operationFinishError) Unwrap() error { return err.cause }

// OperationApplied 职责：确认环境业务回调已完成；使用：市场更新跟踪实际启停；边界：开始失败或回调失败均返回 false。
func OperationApplied(err error) bool {
	var finish *operationFinishError
	return err == nil || errors.As(err, &finish)
}

// FailedOperationFinishID 职责：识别收尾失败对应的操作编号；使用：市场仅为本次导入的记录写入失败生成专用提示；边界：其它错误返回零。
func FailedOperationFinishID(err error) uint {
	var finish *operationFinishError
	if errors.As(err, &finish) {
		return finish.operationID
	}
	return 0
}

// runRecordedEnvironmentOperation 包装带统一结果 DTO 的环境写操作。
// 职责：为启用、禁用、导入、删除、重命名等流程统一创建和收尾 operation 记录。
// 使用：EnvironmentManagerService 的公开写入方法以闭包传入真实业务逻辑。
// 边界：不改变业务闭包的文件和数据库行为；异常退出也会通过 defer 释放活跃操作登记；收尾记录失败会作为方法错误返回。
func (service *EnvironmentManagerService) runRecordedEnvironmentOperation(operation string, kind string, itemID string, plan map[string]interface{}, action func() (EnvironmentOperationResult, error)) (EnvironmentOperationResult, error) {
	operationID, err := service.recordEnvironmentOperationStart(operation, kind, itemID, plan)
	if err != nil {
		return EnvironmentOperationResult{}, err
	}
	defer activeEnvironmentOperations.releaseOperation(operationID)

	result, actionErr := action()
	if actionErr != nil {
		finishErr := service.finishEnvironmentOperation(operationID, envOperationStatusFailed, actionErr.Error(), operationDetailPayload{
			Plan:    plan,
			Failure: map[string]interface{}{"message": actionErr.Error()},
		})
		if finishErr != nil {
			actionErr = errors.Join(actionErr, fmt.Errorf("环境操作 %d 收尾失败：%w", operationID, finishErr))
		}
		return EnvironmentOperationResult{}, actionErr
	}

	result.OperationID = operationID
	message := result.Message
	if strings.TrimSpace(message) == "" {
		message = "操作已完成"
	}
	if err := service.finishEnvironmentOperation(operationID, envOperationStatusSuccess, message, operationDetailPayload{
		Plan: plan,
		Result: map[string]interface{}{
			"message": message,
		},
	}); err != nil {
		return result, &operationFinishError{operationID: operationID, cause: err}
	}
	return result, nil
}

// runRecordedLocalResourceOperation 职责：本机模组已经生效时把实际结果交还资源页；使用：本机写入入口及模组与蓝图共用的修复入口；边界：只处理本次模组操作的成功收尾失败。
func (service *EnvironmentManagerService) runRecordedLocalResourceOperation(operation, kind, itemID string, plan map[string]interface{}, action func() (EnvironmentOperationResult, error)) (EnvironmentOperationResult, error) {
	result, err := service.runRecordedEnvironmentOperation(operation, kind, itemID, plan, action)
	if kind == "mod" && result.OperationID != 0 && FailedOperationFinishID(err) == result.OperationID {
		result.Message = service.reportAppliedModFinishFailure(result.OperationID, operation, itemID, result.Message, err)
		return result, nil
	}
	return result, err
}

// reportAppliedModFinishFailure 职责：保留已生效操作的收尾故障诊断并生成提示；使用：成功提交后的资源页返回值；边界：不重新执行业务或改写待恢复记录。
func (service *EnvironmentManagerService) reportAppliedModFinishFailure(operationID uint, operation, itemID, message string, err error) string {
	diagnostics.Default.RecordEvidence(logging.Entry{
		Action: "模组变更已生效，操作记录收尾失败", Level: logging.Warn, Source: "backend.environment",
		Reason:    "本机模组操作已有提交结果，操作记录由环境恢复流程复核",
		Namespace: "environment.resource." + operation, Handler: logging.System, OperationID: fmt.Sprintf("environment-%d", operationID),
		Data: map[string]interface{}{"kind": "mod", "itemId": itemID, "businessResult": message, "error": diagnostics.ErrorData(err)},
	})
	notice := "模组变更已生效，记录收尾待恢复，请重新进入资源页核对"
	if strings.TrimSpace(message) == "" {
		return notice
	}
	return message + "。" + notice
}

// finishEnvironmentOperation 完成环境操作记录。
// 职责：把操作状态、消息和结构化结果写回 operation 表，发出完成或失败事件，并在落库后释放进程内活跃操作守卫。
// 使用：写入类方法 defer 或显式分支调用。
// 边界：operationID 为 0 时直接跳过；对非本进程登记的旧操作 ID（如启动恢复收尾历史记录）释放守卫为安全空操作。
func (service *EnvironmentManagerService) finishEnvironmentOperation(operationID uint, status string, message string, detail operationDetailPayload) error {
	defer activeEnvironmentOperations.releaseOperation(operationID)
	if operationID == 0 {
		return nil
	}
	db := core.GLOBAL.DB
	if db == nil {
		return errors.New("环境管理数据库未初始化")
	}
	detailJSON, err := detail.marshal()
	if err != nil {
		return err
	}
	updated := db.Model(&environmentModel.EnvOperation{}).Where("id = ?", operationID).Updates(map[string]interface{}{
		"status":      status,
		"message":     message,
		"detail_json": detailJSON,
	})
	if updated.Error != nil {
		return updated.Error
	}
	if updated.RowsAffected != 1 {
		return fmt.Errorf("环境操作 %d 的记录已不存在", operationID)
	}

	record := environmentModel.EnvOperation{}
	if err := db.First(&record, "id = ?", operationID).Error; err == nil {
		level, handler := logging.Info, logging.Unknown
		if status == envOperationStatusFailed {
			level = logging.Error
		}
		if status == envOperationStatusRecovered {
			handler = logging.System
		}
		diagnostics.Default.Record(logging.Entry{Action: message, Level: level, Source: "backend.environment", Reason: "环境操作收尾状态已写入，文件复核证据见 data", Namespace: "environment.resource." + record.Operation, Handler: handler, OperationID: fmt.Sprintf("environment-%d", record.ID), Data: map[string]interface{}{"result": status, "kind": record.Kind, "itemId": record.ItemID, "plan": detail.Plan, "evidence": detail.Result, "error": detail.Failure, "issues": detail.Issues, "durationMs": time.Since(record.CreatedAt).Milliseconds()}})
		eventName := environmentOperationCompletedEvent
		if status == envOperationStatusFailed {
			eventName = environmentOperationFailedEvent
		}
		service.emitEnvironmentOperationEvent(eventName, record.ID, record.Operation, record.Kind, record.ItemID, status, message)
	}
	return nil
}

// emitEnvironmentOperationEvent 发送环境操作 Wails 事件。
// 职责：在 Wails RuntimeContext 可用时通知前端 operation 状态变化。
// 使用：operation 生命周期助手调用。
// 边界：测试、构建或无前端上下文时静默跳过，不影响数据库结果。
func (service *EnvironmentManagerService) emitEnvironmentOperationEvent(eventName string, operationID uint, operation string, kind string, itemID string, status string, message string) {
	if core.GLOBAL.RuntimeContext == nil {
		return
	}
	runtime.EventsEmit(core.GLOBAL.RuntimeContext, eventName, environmentOperationEventPayload{
		ID:        operationID,
		Operation: operation,
		Kind:      kind,
		ItemID:    itemID,
		Status:    status,
		Message:   message,
	})
}

// marshal 序列化操作详情。
// 职责：把结构化计划、结果和失败摘要转为 datatypes.JSON。
// 使用：创建和完成 operation 时调用。
// 边界：序列化失败返回错误；空结构会写入合法 JSON 对象。
func (detail operationDetailPayload) marshal() (datatypes.JSON, error) {
	content, err := json.Marshal(detail)
	if err != nil {
		return nil, fmt.Errorf("序列化操作详情失败: %w", err)
	}
	return datatypes.JSON(content), nil
}
