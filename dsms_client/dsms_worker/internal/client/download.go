// Package client 客户端 HTTP 与包下载工具
package client

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dsms_worker/pkg/models"

	"go.uber.org/zap"
)

// DownloadPackage 从服务端下载任务二进制包，校验 SHA-256，写入 tasks 目录
// 返回完整的二进制路径（供 IPC SpawnTask 使用）
// 若本地已存在且 SHA-256 匹配则跳过下载
func (h *HttpClient) DownloadPackage(tasksDir string, pkg *models.ClientPackageInfo, logger *zap.Logger) (string, error) {
	dest := filepath.Join(tasksDir, pkg.PackageName)

	// 已存在且 SHA-256 匹配（或 SHA-256 为空跳过校验）→ 复用
	if data, err := os.ReadFile(dest); err == nil {
		if pkg.SHA256 == "" {
			logger.Info("package exists, skip download (sha256 empty, skip verify)",
				zap.String("path", dest),
				zap.String("package", pkg.PackageName),
			)
			return dest, nil
		}
		hash := sha256.Sum256(data)
		if hex.EncodeToString(hash[:]) == pkg.SHA256 {
			logger.Info("package exists and sha256 matches, skip download",
				zap.String("path", dest),
				zap.String("package", pkg.PackageName),
			)
			return dest, nil
		}
		logger.Info("package exists but sha256 mismatch, re-downloading",
				zap.String("package", pkg.PackageName))
	}

	// 下载路径：服务端 DownloadURL 含 /api/v1/ 前缀，需剥离后通过 HttpClient.Get 使用
	downloadPath := strings.TrimPrefix(pkg.DownloadURL, "/api/v1")
	resp, err := h.Get(downloadPath, nil)
	if err != nil {
		return "", fmt.Errorf("download package %s: %w", pkg.PackageName, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return "", fmt.Errorf("download package %s: server returned %d", pkg.PackageName, resp.StatusCode)
	}

	// 读取并校验 SHA-256（最大 500MB）
	data, err := io.ReadAll(io.LimitReader(resp.Body, 500<<20))
	if err != nil {
		return "", fmt.Errorf("read package %s: %w", pkg.PackageName, err)
	}

	hash := sha256.Sum256(data)
	got := hex.EncodeToString(hash[:])
	// SHA-256 为空时跳过校验（兼容内置包初始未设置 hash 的情况）
	if pkg.SHA256 != "" && got != pkg.SHA256 {
		return "", fmt.Errorf("sha256 mismatch for %s: expected %s, got %s",
			pkg.PackageName, pkg.SHA256, got)
	}

	// 确保目录存在
	if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
		return "", fmt.Errorf("mkdir tasks dir: %w", err)
	}

	// 写入文件（可执行权限）
	if err := os.WriteFile(dest, data, 0755); err != nil {
		return "", fmt.Errorf("write package %s: %w", pkg.PackageName, err)
	}

	logger.Info("package downloaded and verified",
		zap.String("package", pkg.PackageName),
		zap.String("path", dest),
		zap.Int64("size", pkg.FileSize),
		zap.String("sha256", got),
	)

	return dest, nil
}

// RemovePackage 删除任务二进制包（任务结束后清理）
func RemovePackage(tasksDir string, pkg *models.ClientPackageInfo, logger *zap.Logger) {
	if pkg == nil || pkg.PackageName == "" {
		return
	}
	path := filepath.Join(tasksDir, pkg.PackageName)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		logger.Warn("remove package failed",
			zap.String("path", path),
			zap.Error(err))
	} else {
		logger.Info("package removed",
			zap.String("path", path),
			zap.String("package", pkg.PackageName))
	}
}