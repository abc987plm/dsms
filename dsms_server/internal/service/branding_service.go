package service

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.uber.org/zap"

	appErr "dsms-server/internal/pkg/errors"
	appLog "dsms-server/internal/pkg/logger"
)

const (
	// BrandingDir 品牌图片存储目录（相对于 dsms-server 工作目录）
	BrandingDir = "./static/branding"

	// LogoMaxSize Logo 上传大小限制（500KB）
	LogoMaxSize = 500 * 1024

	// FaviconMaxSize Favicon 上传大小限制（100KB）
	FaviconMaxSize = 100 * 1024
)

// allowedLogoMimes Logo 允许的 MIME 类型
var allowedLogoMimes = map[string]bool{
	"image/png":     true,
	"image/jpeg":    true,
	"image/svg+xml": true,
}

// allowedFaviconMimes Favicon 允许的 MIME 类型
var allowedFaviconMimes = map[string]bool{
	"image/png":                true,
	"image/x-icon":             true,
	"image/vnd.microsoft.icon": true,
}

// BrandingService 品牌图片存储服务
type BrandingService struct{}

// NewBrandingService 创建品牌服务实例
func NewBrandingService() *BrandingService {
	return &BrandingService{}
}

// UploadBrandingImageResponse 图片上传响应
type UploadBrandingImageResponse struct {
	URL string `json:"url"`
}

// SaveImage 保存上传的品牌图片到本地文件系统
// imageType: "logo" 或 "favicon"
// 返回可访问的相对 URL 路径
func (s *BrandingService) SaveImage(fileHeader *multipart.FileHeader, imageType string) (*UploadBrandingImageResponse, error) {
	// 1. 校验 imageType
	imageType = strings.TrimSpace(imageType)
	if imageType != "logo" && imageType != "favicon" {
		return nil, appErr.InvalidParams("type 必须为 logo 或 favicon")
	}

	// 2. 根据类型选择大小限制和允许的 MIME
	maxSize := int64(LogoMaxSize)
	allowedMimes := allowedLogoMimes
	if imageType == "favicon" {
		maxSize = int64(FaviconMaxSize)
		allowedMimes = allowedFaviconMimes
	}

	if fileHeader.Size > maxSize {
		return nil, appErr.InvalidParams(fmt.Sprintf("文件大小超过限制（%dKB）", maxSize/1024))
	}
	if fileHeader.Size <= 0 {
		return nil, appErr.InvalidParams("文件内容为空")
	}

	// 3. 校验 MIME 类型
	contentType := fileHeader.Header.Get("Content-Type")
	// 去除 charset 后缀（如 "image/png; charset=binary"）
	if idx := strings.Index(contentType, ";"); idx != -1 {
		contentType = strings.TrimSpace(contentType[:idx])
	}
	if !allowedMimes[contentType] {
		return nil, appErr.InvalidParams(fmt.Sprintf("不支持的文件类型: %s", contentType))
	}

	// 4. 打开上传文件
	src, err := fileHeader.Open()
	if err != nil {
		return nil, appErr.ServerError("读取上传文件失败")
	}
	defer src.Close()

	// 5. 确保存储目录存在
	if err := os.MkdirAll(BrandingDir, 0755); err != nil {
		return nil, appErr.ServerError("创建存储目录失败")
	}

	// 6. 生成唯一文件名
	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext == "" {
		ext = mimeToExt(contentType)
	}

	dateStr := time.Now().Format("20060102")
	uid := randHex(8)
	filename := fmt.Sprintf("%s_%s_%s%s", imageType, dateStr, uid, ext)
	filePath := filepath.Join(BrandingDir, filename)

	// 7. 写入文件
	dst, err := os.Create(filePath)
	if err != nil {
		return nil, appErr.ServerError("保存文件失败")
	}
	defer dst.Close()

	if _, err := io.Copy(dst, src); err != nil {
		_ = os.Remove(filePath)
		return nil, appErr.ServerError("写入文件失败")
	}

	url := "/static/branding/" + filename

	if appLog.Logger != nil {
		appLog.Logger.Info("branding image saved",
			zap.String("type", imageType),
			zap.String("url", url),
			zap.Int64("size", fileHeader.Size),
		)
	}

	return &UploadBrandingImageResponse{URL: url}, nil
}

// mimeToExt 根据 MIME 类型推导文件扩展名
func mimeToExt(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/svg+xml":
		return ".svg"
	case "image/x-icon", "image/vnd.microsoft.icon":
		return ".ico"
	default:
		return ".bin"
	}
}

// randHex 生成 n 位十六进制随机字符串
func randHex(n int) string {
	b := make([]byte, (n+1)/2)
	if _, err := rand.Read(b); err != nil {
		// fallback: 使用时间戳
		return fmt.Sprintf("%08x", time.Now().UnixNano()&0xffffffff)[:n]
	}
	return hex.EncodeToString(b)[:n]
}
