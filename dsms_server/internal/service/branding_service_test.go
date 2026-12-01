package service

import (
	"bytes"
	"mime/multipart"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// createTestFileHeader creates a multipart.FileHeader for testing
func createTestFileHeader(filename, contentType string, content []byte) *multipart.FileHeader {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)

	// Create a custom part header with Content-Type
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="file"; filename="`+filename+`"`)
	h.Set("Content-Type", contentType)
	part, _ := w.CreatePart(h)
	part.Write(content)
	w.Close()

	reader := multipart.NewReader(&b, w.Boundary())
	form, _ := reader.ReadForm(10 * 1024 * 1024)
	for _, fh := range form.File {
		return fh[0]
	}
	return nil
}

func TestBrandingService_SaveImage_Logo_Success(t *testing.T) {
	// Since BrandingDir is a const we can't change it in test.
	// We'll test using the real directory but clean up after.
	BrandingDirConst := "./static/branding"
	defer os.RemoveAll(BrandingDirConst)
	os.MkdirAll(BrandingDirConst, 0755)

	svc := NewBrandingService()

	pngContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	fh := createTestFileHeader("logo.png", "image/png", pngContent)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	result, err := svc.SaveImage(fh, "logo")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.URL == "" {
		t.Error("expected non-empty URL")
	}
	if !strings.HasPrefix(result.URL, "/static/branding/logo") {
		t.Errorf("expected URL to start with /static/branding/logo, got: %s", result.URL)
	}

	// Verify file was created
	fullPath := "." + result.URL
	if _, err := os.Stat(fullPath); os.IsNotExist(err) {
		t.Errorf("expected file to exist at %s", fullPath)
	}
	os.Remove(fullPath)
	os.RemoveAll(BrandingDirConst)
}

func TestBrandingService_SaveImage_Favicon_Success(t *testing.T) {
	BrandingDirConst := "./static/branding"
	os.MkdirAll(BrandingDirConst, 0755)
	defer os.RemoveAll(BrandingDirConst)

	svc := NewBrandingService()

	icoContent := []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00} // minimal ICO header
	fh := createTestFileHeader("favicon.ico", "image/x-icon", icoContent)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	result, err := svc.SaveImage(fh, "favicon")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if !strings.HasPrefix(result.URL, "/static/branding/favicon") {
		t.Errorf("expected URL to start with /static/branding/favicon, got: %s", result.URL)
	}

	// Cleanup
	fullPath := "." + result.URL
	os.Remove(fullPath)
	os.RemoveAll(BrandingDirConst)
}

func TestBrandingService_SaveImage_InvalidType(t *testing.T) {
	svc := NewBrandingService()

	fh := createTestFileHeader("test.png", "image/png", []byte("test"))
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "banner")
	if err == nil {
		t.Error("expected error for invalid image type")
	}
}

func TestBrandingService_SaveImage_EmptyType(t *testing.T) {
	svc := NewBrandingService()

	fh := createTestFileHeader("test.png", "image/png", []byte("test"))
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "")
	if err == nil {
		t.Error("expected error for empty image type")
	}
}

func TestBrandingService_SaveImage_Logo_Oversized(t *testing.T) {
	svc := NewBrandingService()

	// Create content larger than 500KB
	oversized := make([]byte, LogoMaxSize+1)
	for i := range oversized {
		oversized[i] = 0x00
	}
	fh := createTestFileHeader("logo.png", "image/png", oversized)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "logo")
	if err == nil {
		t.Error("expected error for oversized logo file")
	}
}

func TestBrandingService_SaveImage_Favicon_Oversized(t *testing.T) {
	svc := NewBrandingService()

	// Create content larger than 100KB
	oversized := make([]byte, FaviconMaxSize+1)
	for i := range oversized {
		oversized[i] = 0x00
	}
	fh := createTestFileHeader("favicon.ico", "image/x-icon", oversized)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "favicon")
	if err == nil {
		t.Error("expected error for oversized favicon file")
	}
}

func TestBrandingService_SaveImage_Logo_InvalidMIME(t *testing.T) {
	svc := NewBrandingService()

	fh := createTestFileHeader("logo.gif", "image/gif", []byte("GIF89a"))
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "logo")
	if err == nil {
		t.Error("expected error for invalid logo MIME type (image/gif)")
	}
}

func TestBrandingService_SaveImage_Favicon_InvalidMIME(t *testing.T) {
	svc := NewBrandingService()

	fh := createTestFileHeader("favicon.gif", "image/gif", []byte("GIF89a"))
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "favicon")
	if err == nil {
		t.Error("expected error for invalid favicon MIME type (image/gif)")
	}
}

func TestBrandingService_SaveImage_EmptyFile(t *testing.T) {
	svc := NewBrandingService()

	fh := createTestFileHeader("empty.png", "image/png", []byte{})
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	_, err := svc.SaveImage(fh, "logo")
	if err == nil {
		t.Error("expected error for empty file")
	}
}

func TestBrandingService_SaveImage_SVG_Logo(t *testing.T) {
	BrandingDirConst := "./static/branding"
	os.MkdirAll(BrandingDirConst, 0755)
	defer os.RemoveAll(BrandingDirConst)

	svc := NewBrandingService()

	svgContent := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100"></svg>`)
	fh := createTestFileHeader("logo.svg", "image/svg+xml", svgContent)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	result, err := svc.SaveImage(fh, "logo")
	if err != nil {
		t.Fatalf("expected no error for SVG logo, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	// Cleanup
	fullPath := "." + result.URL
	os.Remove(fullPath)
	os.RemoveAll(BrandingDirConst)
}

func TestBrandingService_SaveImage_Favicon_VND_MIME(t *testing.T) {
	BrandingDirConst := "./static/branding"
	os.MkdirAll(BrandingDirConst, 0755)
	defer os.RemoveAll(BrandingDirConst)

	svc := NewBrandingService()

	icoContent := []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}
	fh := createTestFileHeader("favicon.ico", "image/vnd.microsoft.icon", icoContent)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	result, err := svc.SaveImage(fh, "favicon")
	if err != nil {
		t.Fatalf("expected no error for vnd.microsoft.icon, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	// Cleanup
	fullPath := "." + result.URL
	os.Remove(fullPath)
	os.RemoveAll(BrandingDirConst)
}

func TestBrandingService_SaveImage_Logo_JPEG(t *testing.T) {
	BrandingDirConst := "./static/branding"
	os.MkdirAll(BrandingDirConst, 0755)
	defer os.RemoveAll(BrandingDirConst)

	svc := NewBrandingService()

	// Minimal JPEG header
	jpegContent := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 0x4A, 0x46, 0x49, 0x46, 0x00, 0x01}
	fh := createTestFileHeader("logo.jpg", "image/jpeg", jpegContent)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	result, err := svc.SaveImage(fh, "logo")
	if err != nil {
		t.Fatalf("expected no error for JPEG logo, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}

	// Cleanup
	fullPath := "." + result.URL
	os.Remove(fullPath)
	os.RemoveAll(BrandingDirConst)
}

func TestMimeToExt(t *testing.T) {
	tests := []struct {
		mime     string
		expected string
	}{
		{"image/png", ".png"},
		{"image/jpeg", ".jpg"},
		{"image/svg+xml", ".svg"},
		{"image/x-icon", ".ico"},
		{"image/vnd.microsoft.icon", ".ico"},
		{"unknown/type", ".bin"},
	}

	for _, tt := range tests {
		t.Run(tt.mime, func(t *testing.T) {
			result := mimeToExt(tt.mime)
			if result != tt.expected {
				t.Errorf("mimeToExt(%q) = %q, want %q", tt.mime, result, tt.expected)
			}
		})
	}
}

func TestRandHex(t *testing.T) {
	// Test length
	result := randHex(8)
	if len(result) != 8 {
		t.Errorf("randHex(8) length = %d, want 8", len(result))
	}

	// Test uniqueness (10 calls should all be different)
	seen := make(map[string]bool)
	for i := 0; i < 10; i++ {
		r := randHex(8)
		if seen[r] {
			t.Errorf("randHex returned duplicate value: %s", r)
		}
		seen[r] = true
	}
}

func TestBrandingService_SaveImage_NoExtension(t *testing.T) {
	BrandingDirConst := "./static/branding"
	os.MkdirAll(BrandingDirConst, 0755)
	defer os.RemoveAll(BrandingDirConst)

	svc := NewBrandingService()

	// File with no extension
	pngContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	fh := createTestFileHeader("logo", "image/png", pngContent)
	if fh == nil {
		t.Fatal("failed to create test file header")
	}

	result, err := svc.SaveImage(fh, "logo")
	if err != nil {
		t.Fatalf("expected no error for file without extension, got: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	// Should have .png extension from MIME type
	if filepath.Ext(result.URL) != ".png" {
		t.Errorf("expected .png extension, got: %s", filepath.Ext(result.URL))
	}

	// Cleanup
	fullPath := "." + result.URL
	os.Remove(fullPath)
	os.RemoveAll(BrandingDirConst)
}
