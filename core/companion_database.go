package core

// 文件职责：为独立工具打开同目录现有数据库。使用：主题设计器启动。边界：不复制模板、不迁移主库、不创建主程序会话。

import (
	"errors"
	"fmt"
	"os"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// OpenCompanionDatabase 职责：以现有库为前提建立附属进程连接；使用：仅在独立进程初始化一次；边界：主窗口独占结构迁移。
func OpenCompanionDatabase() error {
	p, err := databasePath()
	if err != nil {
		return err
	}
	if info, e := os.Lstat(p); e != nil || !info.Mode().IsRegular() {
		return errors.New("请先在同目录的盒子中登录并核验设计器权益")
	}
	db, err := gorm.Open(sqlite.Open(p), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return fmt.Errorf("无法访问本机主题库：%w", err)
	}
	conn, err := db.DB()
	if err != nil {
		return err
	}
	conn.SetMaxOpenConns(1)
	conn.SetMaxIdleConns(1)
	if err = db.Exec("PRAGMA busy_timeout = 5000").Error; err != nil {
		_ = conn.Close()
		return err
	}
	GLOBAL.DB, GLOBAL.DBPath = db, p
	return nil
}
