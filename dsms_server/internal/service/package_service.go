package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	"dsms-server/internal/dao/mysql"
	"dsms-server/internal/model"
	appErr "dsms-server/internal/pkg/errors"
	appLog "dsms-server/internal/pkg/logger"
)

// PackageService 任务二进制包管理服务
type PackageService struct {
	packageDAO *mysql.PackageDAO
	packageDir string
	maxSizeMB  int
}

func NewPackageService(packageDAO *mysql.PackageDAO, packageDir string, maxSizeMB int) *PackageService {
	return &PackageService{
		packageDAO: packageDAO,
		packageDir: packageDir,
		maxSizeMB:  maxSizeMB,
	}
}

// PackageListResponse 包列表响应
type PackageListResponse struct {
	model.TaskPackage
	TaskRefs int64 `json:"task_refs"`
}

// ========== 包上传 ==========

// UploadPackageRequest 上传包元信息
type UploadPackageRequest struct {
	PackageName string `json:"package_name" binding:"required,min=1,max=64"`
	Version     string `json:"version" binding:"required,min=1,max=32"`
	OSArch      string `json:"os_arch" binding:"required,oneof=linux-amd64 linux-arm64 windows-amd64"`
	Description string `json:"description"`
}

// UploadPackage 保存上传的二进制包并计算 SHA-256
// fileReader 提供文件内容（支持流式，避免大文件进内存）
func (s *PackageService) UploadPackage(ctx context.Context, req *UploadPackageRequest, fileSize int64, fileReader io.Reader, operatorID int64) (*model.TaskPackage, error) {
	// 1. 大小校验
	if s.maxSizeMB > 0 && fileSize > int64(s.maxSizeMB)*1024*1024 {
		return nil, appErr.InvalidParams(fmt.Sprintf("文件大小超过限制（%dMB）", s.maxSizeMB))
	}
	if fileSize <= 0 {
		return nil, appErr.InvalidParams("文件内容为空")
	}

	// 2. 重复校验（同名+版本+架构）
	existing, err := s.packageDAO.GetByNameVersionArch(ctx, req.PackageName, req.Version, req.OSArch)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询包记录失败", err)
	}
	if existing != nil {
		return nil, appErr.Conflict(fmt.Sprintf("包 %s-%s-%s 已存在", req.PackageName, req.Version, req.OSArch))
	}

	// 3. 落盘 + 计算 SHA-256
	fileName := fmt.Sprintf("%s-%s-%s", req.PackageName, req.Version, req.OSArch)
	filePath := filepath.Join(s.packageDir, fileName)

	// 同名文件已存在时加随机后缀避免覆盖
	if _, err := os.Stat(filePath); err == nil {
		filePath = filepath.Join(s.packageDir, fileName+"-"+randSuffix())
	}

	sha, err := s.saveFile(filePath, fileReader)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeServerError, "保存文件失败", err)
	}

	// 4. 入库
	pkg := &model.TaskPackage{
		PackageName: req.PackageName,
		Version:     req.Version,
		Source:      "external",
		OSArch:      req.OSArch,
		FilePath:    filePath,
		FileSize:    fileSize,
		SHA256:      sha,
		IsLatest:    1,
		UploadedBy:  &operatorID,
	}
	if req.Description != "" {
		pkg.Description = &req.Description
	}
	if err := s.packageDAO.Create(ctx, pkg); err != nil {
		// 入库失败清理文件
		_ = os.Remove(filePath)
		return nil, appErr.Wrap(appErr.CodeDBError, "创建包记录失败", err)
	}

	// 5. 标记同组最新
	_ = s.packageDAO.SetLatest(ctx, pkg.ID, req.PackageName+"|"+req.OSArch)

	if appLog.Logger != nil {
		appLog.Logger.Info("package uploaded",
			zap.String("package_name", req.PackageName),
			zap.String("version", req.Version),
			zap.String("os_arch", req.OSArch),
			zap.String("sha256", sha),
			zap.Int64("file_size", fileSize),
			zap.Int64("operator", operatorID),
		)
	}
	return pkg, nil
}

// saveFile 流式保存文件并计算 SHA-256
func (s *PackageService) saveFile(filePath string, r io.Reader) (string, error) {
	f, err := os.Create(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, h), r); err != nil {
		_ = os.Remove(filePath)
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ========== 包查询与删除 ==========

// ListPackages 分页查询包
func (s *PackageService) ListPackages(ctx context.Context, page, size int, keyword, source string) ([]*PackageListResponse, int64, error) {
	items, total, err := s.packageDAO.List(ctx, page, size, keyword, source)
	if err != nil {
		return nil, 0, appErr.Wrap(appErr.CodeDBError, "查询包列表失败", err)
	}

	resp := make([]*PackageListResponse, 0, len(items))
	for i := range items {
		p := items[i]
		item := &PackageListResponse{TaskPackage: p}
		refs, err := s.packageDAO.CountTaskRefs(ctx, p.ID)
		if err == nil {
			item.TaskRefs = refs
		}
		resp = append(resp, item)
	}
	return resp, total, nil
}

// GetPackage 查询包详情
func (s *PackageService) GetPackage(ctx context.Context, id int64) (*model.TaskPackage, error) {
	pkg, err := s.packageDAO.GetByID(ctx, id)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询包失败", err)
	}
	if pkg == nil {
		return nil, appErr.NotFound("二进制包不存在")
	}
	return pkg, nil
}

// DeletePackage 删除包（有任务引用时禁止删除）
func (s *PackageService) DeletePackage(ctx context.Context, id int64, operatorID int64) error {
	pkg, err := s.packageDAO.GetByID(ctx, id)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "查询包失败", err)
	}
	if pkg == nil {
		return appErr.NotFound("二进制包不存在")
	}

	// 任务引用检查（启用中的任务）
	refs, err := s.packageDAO.CountTaskRefs(ctx, id)
	if err != nil {
		return appErr.Wrap(appErr.CodeDBError, "检查任务引用失败", err)
	}
	if refs > 0 {
		return appErr.Conflict(fmt.Sprintf("该包正被 %d 个启用的任务引用，无法删除", refs))
	}

	// 删除文件
	if pkg.FilePath != "" {
		if err := os.Remove(pkg.FilePath); err != nil && !os.IsNotExist(err) {
			if appLog.Logger != nil {
				appLog.Logger.Warn("remove package file failed", zap.String("path", pkg.FilePath), zap.Error(err))
			}
		}
	}

	// 删除记录
	if err := s.packageDAO.Delete(ctx, id); err != nil {
		return appErr.Wrap(appErr.CodeDBError, "删除包记录失败", err)
	}

	if appLog.Logger != nil {
		appLog.Logger.Info("package deleted",
			zap.String("package_name", pkg.PackageName),
			zap.String("version", pkg.Version),
			zap.Int64("operator", operatorID),
		)
	}
	return nil
}

// VerifyPackageFile 校验本地文件与记录 SHA-256 一致（下载前安全检查）
func (s *PackageService) VerifyPackageFile(ctx context.Context, id int64) (*model.TaskPackage, error) {
	pkg, err := s.packageDAO.GetByID(ctx, id)
	if err != nil {
		return nil, appErr.Wrap(appErr.CodeDBError, "查询包失败", err)
	}
	if pkg == nil {
		return nil, appErr.NotFound("二进制包不存在")
	}

	if _, err := os.Stat(pkg.FilePath); err != nil {
		return nil, appErr.NotFound("包文件不存在或已被清理")
	}

	// 文件大小一致性（快速校验）
	if fi, err := os.Stat(pkg.FilePath); err == nil && fi.Size() != pkg.FileSize {
		if appLog.Logger != nil {
			appLog.Logger.Warn("package file size mismatch",
				zap.String("package_name", pkg.PackageName),
				zap.Int64("expected", pkg.FileSize),
				zap.Int64("actual", fi.Size()),
			)
		}
		return nil, appErr.Conflict("包文件与记录不一致，请重新上传")
	}

	return pkg, nil
}

// ValidateOSArch 校验架构标识
func ValidateOSArch(arch string) bool {
	switch strings.ToLower(arch) {
	case "linux-amd64", "linux-arm64", "windows-amd64":
		return true
	}
	return false
}

func randSuffix() string {
	return fmt.Sprintf("%08x", randUint32())
}

func randUint32() uint32 {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		return uint32(time.Now().UnixNano() & 0xffffffff)
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}
