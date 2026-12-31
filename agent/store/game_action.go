package store

// 文件职责：维护独立于聊天历史的游戏动作意图和单向回执。
// 使用：预演后保存 proposed，真实发包前同步提交 submitting。边界：所有状态转换都校验操作身份，禁止覆盖终态。

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	model "DysonSphereBox/agent/model"
	"gorm.io/gorm"
)

// unresolved 职责：汇集仍需核验的状态；使用：查回与进档写入互斥；边界：未决结果不能自动重试。
var unresolved = []string{"submitting", "unknown", "pending", "partial", "unverified"}

// CreateGameAction 职责：登记待审批动作；使用：预演完成后；边界：唯一操作号不允许覆盖。
func CreateGameAction(a model.GameAction) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	if a.Status != "proposed" {
		return errors.New("只能新建待审批记录")
	}
	return db.Create(&a).Error
}

// LoadGameAction 职责：读取当前玩家的动作；使用：审批、拒绝和查回；边界：不跨身份。
func LoadGameAction(owner, id string) (model.GameAction, error) {
	var a model.GameAction
	db, err := requireDB()
	if err != nil {
		return a, err
	}
	err = db.Where("owner = ? AND id = ?", owner, id).Take(&a).Error
	return a, err
}

// ListGameActions 职责：按对话读取动作；使用：界面恢复；边界：空会话读取本人的全部记录，不限定当前进档。
func ListGameActions(owner, chat string) ([]model.GameAction, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	q := db.Where("owner = ?", owner)
	if chat != "" {
		q = q.Where("chat_session_id = ?", chat)
	}
	var rows []model.GameAction
	err = q.Order("created_at DESC, id DESC").Find(&rows).Error
	return rows, err
}

// ProposedActions 职责：读取待确认行；使用：急停和失效处理；边界：仅返回未提交意图。
func ProposedActions() ([]model.GameAction, error) {
	db, err := requireDB()
	if err != nil {
		return nil, err
	}
	var rows []model.GameAction
	err = db.Where("status = ?", "proposed").Find(&rows).Error
	return rows, err
}

// changeProposal 职责：仅从 proposed 单向迁移；使用：落盘、拒绝与撤销；边界：提交需未过期、同身份、同进档和同审批批次。
func changeProposal(db *gorm.DB, a model.GameAction) error {
	q := db.Model(&model.GameAction{}).Where("id = ? AND owner = ? AND session_id = ? AND control_id = ? AND status = ?", a.ID, a.Owner, a.SessionID, a.ControlID, "proposed")
	if a.Status == "submitting" {
		q = q.Where("expires_at > ?", time.Now().UnixMilli())
	}
	result := q.Updates(map[string]any{"status": a.Status, "message": a.Message, "updated_at": a.UpdatedAt})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("审批已失效或已处理")
	}
	return nil
}

// CloseProposal 职责：关闭未发送的审批单；使用：拒绝或撤销；边界：不修改已发送的动作。
func CloseProposal(a model.GameAction) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	if a.Status != "rejected" && a.Status != "revoked" {
		return errors.New("无效的审批状态")
	}
	return changeProposal(db, a)
}

// SubmitGameAction 职责：提交唯一写入意图；使用：Manager.Execute 的 preSubmit；边界：事务成功前不得向 Mod 发 execute。
// 逻辑流：检查本进档所有未决动作，再通过审批 CAS 或创建自动意图，冲突时回滚。
func SubmitGameAction(a model.GameAction, approved bool) error {
	db, err := requireDB()
	if err != nil {
		return err
	}
	if a.Status != "submitting" {
		return errors.New("缺少游戏提交意图")
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&model.GameAction{}).Where("session_id = ? AND status IN ?", a.SessionID, unresolved).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return errors.New("本进档有未决游戏动作，请先查回原操作")
		}
		if approved {
			return changeProposal(tx, a)
		}
		return tx.Create(&a).Error
	})
}

// SettleGameAction 职责：按真实进档和操作号原子结算；使用：同步回执、异步推送和查回共用；边界：重复或迟到的 pending、unknown 永不回退已知结果。
func SettleGameAction(session, id, status, message string, receipt []byte) (row model.GameAction, changed bool, err error) {
	db, err := requireDB()
	if err != nil {
		return row, false, err
	}
	var from []string
	switch status {
	case "unknown":
		from = []string{"submitting"}
	case "pending":
		from = []string{"submitting", "unknown"}
	case "partial", "unverified":
		from = []string{"submitting", "unknown", "pending"}
	case "applied", "unchanged", "satisfied", "rejected":
		// 部分生效必须由玩家原号核实，不接受普通通道迟到的终态覆盖。
		from = []string{"submitting", "unknown", "pending", "unverified"}
	default:
		return row, false, errors.New("无效的游戏回执状态")
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		update := map[string]any{"status": status, "message": message, "updated_at": time.Now().UnixMilli()}
		if len(receipt) > 0 {
			update["receipt"] = string(receipt)
		}
		result := tx.Model(&model.GameAction{}).Where("id = ? AND session_id = ? AND status IN ?", id, session, from).Updates(update)
		if result.Error != nil {
			return result.Error
		}
		changed = result.RowsAffected == 1
		return tx.Where("id = ? AND session_id = ?", id, session).Take(&row).Error
	})
	return row, changed, err
}

// ConfirmPartialGameAction 只由显式原号查回调用。原状态、玩家、进档、操作和已观测回执共同构成 CAS。
// 只生成本地终态，原始 receipt 仍为游戏下发的 partial。迟到通知无权改变决定或重发操作。
func ConfirmPartialGameAction(original model.GameAction, raw []byte) (model.GameAction, error) {
	var empty model.GameAction
	if original.ID == "" || original.SessionID == "" || original.Owner == "" || original.Status != "partial" {
		return empty, errors.New("仅可核实原号部分执行的动作")
	}
	// Opcode 5 只证明这次重新读取；不能从普通 ACK、事件或本地状态推导玩家确认。
	prior, err := partialEvidence(original.Receipt, original.SessionID, original.ID)
	if err != nil {
		return empty, err
	}
	check, err := partialEvidence(raw, original.SessionID, original.ID)
	if err != nil {
		return empty, err
	}
	if prior.Reason != check.Reason || !reflect.DeepEqual(prior.Facts, check.Facts) {
		return empty, errors.New("原操作号返回的原因或事实不一致，仍需核实")
	}
	db, err := requireDB()
	if err != nil {
		return empty, err
	}
	row := original
	row.Status = "partial_confirmed"
	row.UpdatedAt = time.Now().UnixMilli()

	row.Message = strings.TrimSpace(prior.Message)
	if row.Message == "" {
		row.Message = original.Message
	}
	row.Message = strings.TrimSpace(row.Message + " 已按原号核实部分执行。请保留已有成果，禁止重放原操作。可发起新的独立意图。")
	result := db.Model(&model.GameAction{}).Where("id = ? AND session_id = ? AND owner = ? AND status = ? AND updated_at = ? AND receipt = ?", original.ID, original.SessionID, original.Owner, "partial", original.UpdatedAt, string(original.Receipt)).Updates(map[string]any{"status": row.Status, "updated_at": row.UpdatedAt, "message": row.Message})
	if result.Error != nil {
		return empty, result.Error
	}
	if result.RowsAffected != 1 {
		return empty, errors.New("动作记录已变化，请刷新原回执")
	}
	return row, nil
}

// partialProof 仅解析协议规定的证据。保留原始证据和说明，消息展示文案不作为授权依据。
type partialProof struct {
	Reason, Message string
	Facts           map[string]any
}

func partialEvidence(raw []byte, session, id string) (partialProof, error) {
	var proof partialProof
	var reply map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if !json.Valid(raw) || decoder.Decode(&reply) != nil || reply["sessionId"] != session || reply["operationId"] != id || reply["status"] != "partial" {
		return proof, errors.New("缺少同一进档原操作号的部分回执")
	}
	proof.Reason, _ = reply["reason"].(string)
	proof.Message, _ = reply["message"].(string)
	proof.Facts, _ = reply["facts"].(map[string]any)
	if strings.TrimSpace(proof.Reason) == "" || proof.Facts == nil {
		return proof, errors.New("部分回执缺少原始原因或执行事实")
	}
	return proof, nil
}
