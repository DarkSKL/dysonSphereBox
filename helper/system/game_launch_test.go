package system

import (
	"DysonSphereBox/utils/dysonsphere"
	"os"
	"path/filepath"
	"testing"
)

// TestGameLaunchCommand 验证 Steam 与独立副本的启动选择，不执行真实程序。
func TestGameLaunchCommand(t *testing.T) {
	root := t.TempDir()
	game := filepath.Join(root, "steamapps", "common", dysonsphere.DirName)
	if err := os.MkdirAll(game, 0755); err != nil {
		t.Fatal(err)
	}
	client := filepath.Join(root, "steam.exe")
	for _, file := range []string{client, filepath.Join(game, dysonsphere.ExeName)} {
		if err := os.WriteFile(file, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd, steam := gameLaunchCommand(game, []string{root})
	if !steam || cmd.Path != client || cmd.Dir != root || len(cmd.Args) != 3 || cmd.Args[1] != "-applaunch" || cmd.Args[2] != "1366540" {
		t.Fatalf("Steam 命令异常 %v", cmd)
	}
	copyDir := t.TempDir()
	cmd, steam = gameLaunchCommand(copyDir, []string{root})
	if steam || cmd.Path != filepath.Join(copyDir, dysonsphere.ExeName) || cmd.Dir != copyDir || len(cmd.Args) != 1 {
		t.Fatalf("独立副本命令异常 %v", cmd)
	}
	if _, err := LaunchGame(copyDir); err == nil {
		t.Fatal("缺少游戏文件时应拒绝启动")
	}
}
