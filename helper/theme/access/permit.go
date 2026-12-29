package access

// 文件职责：把本机主题库绑定到已核验的账号及服务器。使用：盒子与独立设计器的每次读写。边界：离线快照只允许使用已有作品。

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"

	systemConstant "DysonSphereBox/constant/system"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/theme/media"
	systemModel "DysonSphereBox/model/system"
	model "DysonSphereBox/model/theme"
	"gorm.io/gorm"
)

// ErrChanged 职责：标识账号或权限切换；使用：调用方立即清空旧状态；边界：与暂时的网络失败分开。
var ErrChanged = errors.New("主题访问资格已变化，请重新登录并验证赞助档位")

// digest 职责：构造固定长度的隔离键；使用：账户目录和本地身份比对；边界：不会把原始凭据发送到前端。
func digest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// Owner 职责：按实际服务器和稳定编号区分本地数据；使用：新会话核验；边界：不以昵称或外部传入的工作区作为所有者。
func Owner(server, subject string) string { return digest(server + "\n" + subject) }

// credentials 职责：读取本次事务内的登录和服务器；使用：在操作发生时核对；边界：不依赖跨进程的内存缓存。
func credentials(tx *gorm.DB) (server, token string, err error) {
	var cfg []systemModel.Config
	err = tx.Where(&systemModel.Config{Group: "Account", Key: "Token"}).Or(&systemModel.Config{Group: "System", Key: "ServerAddress"}).Order("id DESC").Find(&cfg).Error
	if err != nil {
		return
	}
	for _, r := range cfg {
		if r.Key == "Token" {
			token = r.Value
		} else {
			server = r.Value
		}
	}
	if token == "" {
		return "", "", ErrChanged
	}
	if server == "" {
		server = systemConstant.DefaultServerAddress
	}
	return
}

// currentCredential 职责：获取授权与对应令牌；使用：读取和独立进程重验；边界：仅用于后端内部。
func currentCredential(tx *gorm.DB) (model.ThemePermit, string, error) {
	var grant model.ThemePermit
	if err := tx.Limit(1).Find(&grant, 1).Error; err != nil {
		return grant, "", err
	}
	if grant.ID != 1 || grant.Session == "" || grant.Level < 1 || grant.Owner != Owner(grant.Server, grant.Subject) {
		return grant, "", ErrChanged
	}
	server, token, err := credentials(tx)
	if err != nil {
		return grant, "", err
	}
	if server != grant.Server {
		client, e := core.NewServerClient(server)
		if e != nil || client.BaseURL() != grant.Server {
			return grant, "", ErrChanged
		}
	}
	if grant.Proof != digest(token) {
		return grant, "", ErrChanged
	}
	return grant, token, nil
}

// Current 职责：校验本机登录仍是申请者；使用：调用方的读取或写入事务内；边界：签入初读时 expected 可为空。
func Current(tx *gorm.DB, expected string, level int64) (model.ThemePermit, error) {
	g, _, err := currentCredential(tx)
	if err == nil && (g.Level < level || expected != "" && g.Session != expected) {
		err = ErrChanged
	}
	if err != nil {
		return model.ThemePermit{}, err
	}
	return g, nil
}

// Remember 职责：保存刚经服务器确认的档位；使用：核验完成且请求代次仍有效；边界：令牌或服务器变更后不接纳旧结果。
func Remember(tx *gorm.DB, server, subject, token string, level int64) (model.ThemePermit, error) {
	var g model.ThemePermit
	if id, err := strconv.ParseUint(subject, 10, 64); err != nil || id == 0 || token == "" || level < 1 {
		return g, ErrChanged
	}
	address, current, err := credentials(tx)
	if err != nil {
		return g, err
	}
	client, err := core.NewServerClient(address)
	if err != nil || client.BaseURL() != server || token != current {
		return g, ErrChanged
	}
	if err = tx.Limit(1).Find(&g, 1).Error; err != nil {
		return g, err
	}
	if g.Owner != Owner(server, subject) || g.Proof != digest(token) || g.Session == "" || g.Level < 1 {
		g = model.ThemePermit{ID: 1, Session: media.RandomID(), Owner: Owner(server, subject), Server: server, Subject: subject, Proof: digest(token)}
	}
	if g.Level == level {
		return g, nil
	}
	g.Level = level
	err = tx.Save(&g).Error
	return g, err
}

// Renew 职责：同一登录续期时同步凭据摘要；使用：由账号令牌更新回调在同一事务调用；边界：只更新能匹配旧摘要的记录。
func Renew(tx *gorm.DB, previous, next string) error {
	if previous == "" || next == "" || previous == next {
		return nil
	}
	return tx.Model(&model.ThemePermit{}).Where("id = ? AND proof = ?", 1, digest(previous)).Update("proof", digest(next)).Error
}
