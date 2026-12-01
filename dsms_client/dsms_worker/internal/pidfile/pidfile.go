// Package pidfile Worker PID 文件管理（原子写 + 存活检测）
package pidfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Write 原子写 PID 文件（临时文件 + rename，0600）
func Write(path string, pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("mkdir pid dir: %w", err)
	}

	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(strconv.Itoa(pid)+"\n"), 0o600); err != nil {
		return fmt.Errorf("write pid tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("rename pid file: %w", err)
	}
	return nil
}

// Read 读取 PID 文件；不存在返回 -1, nil
func Read(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return -1, nil
		}
		return -1, err
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return -1, fmt.Errorf("invalid pid file %s content: %q", path, strings.TrimSpace(string(data)))
	}
	return pid, nil
}

// Remove 删除 PID 文件（不存在忽略）
func Remove(path string) error {
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Exists PID 文件是否存在且内容合法
func Exists(path string) bool {
	pid, err := Read(path)
	return err == nil && pid > 0
}

// IsAlive 进程是否存活（平台差异）
func IsAlive(pid int) bool {
	return platformIsProcessAlive(pid)
}

// Touch 更新 PID 文件的访问和修改时间（不修改内容）。
// Worker 运行期间周期性调用，让 Supervisor 通过 PID 文件 mtime 检测到 Worker 存活，
// 避免因 mtime 过期被误判为僵尸进程而触发不必要的重启。
func Touch(path string) error {
	now := time.Now()
	return os.Chtimes(path, now, now)
}
