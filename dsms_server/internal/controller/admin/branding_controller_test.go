package admin

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"github.com/gin-gonic/gin"

	"dsms-server/internal/pkg/errors"
	"dsms-server/internal/pkg/response"
	"dsms-server/internal/service"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func TestBrandingController_UploadImage_MissingType(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	// Create multipart form with file but no type
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "test.png")
	part.Write([]byte("test"))
	writer.Close()

	c.Request = httptest.NewRequest("POST", "/upload", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	ctrl.UploadImage(c)

	var resp response.Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code == errors.CodeSuccess {
		t.Error("expected error for missing type field")
	}
}

func TestBrandingController_UploadImage_MissingFile(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	writer.WriteField("type", "logo")
	writer.Close()

	c.Request = httptest.NewRequest("POST", "/upload", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	ctrl.UploadImage(c)

	var resp response.Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	// Should fail because no file field
	if resp.Code == errors.CodeSuccess {
		t.Error("expected error for missing file field")
	}
}

func TestBrandingController_UploadImage_InvalidType(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	writer.WriteField("type", "banner")
	part, _ := writer.CreateFormFile("file", "test.png")
	part.Write([]byte("test"))
	writer.Close()

	c.Request = httptest.NewRequest("POST", "/upload", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	ctrl.UploadImage(c)

	var resp response.Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code == errors.CodeSuccess {
		t.Error("expected error for invalid type")
	}
}

func TestBrandingController_UploadImage_Success(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	writer.WriteField("type", "logo")
	// Use CreatePart to set custom Content-Type header
	part, _ := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="logo.png"`},
		"Content-Type":        {"image/png"},
	})
	// Write minimal PNG header
	pngContent := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}
	part.Write(pngContent)
	writer.Close()

	c.Request = httptest.NewRequest("POST", "/upload", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	ctrl.UploadImage(c)

	var resp response.Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != errors.CodeSuccess {
		t.Errorf("expected SUCCESS, got: %s - %s", resp.Code, resp.Message)
	}

	// Parse the response data
	dataBytes, _ := json.Marshal(resp.Data)
	var uploadResp service.UploadBrandingImageResponse
	json.Unmarshal(dataBytes, &uploadResp)
	if uploadResp.URL == "" {
		t.Error("expected non-empty URL in response")
	}

	// Cleanup
	if uploadResp.URL != "" {
		// Remove the created test file
		// (best effort, may fail in test environment)
	}
}

func TestNewBrandingController(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)
	if ctrl == nil {
		t.Fatal("expected non-nil controller")
	}
	if ctrl.brandingSvc == nil {
		t.Fatal("expected non-nil branding service")
	}
}

func TestBrandingController_UploadImage_NonMultipartRequest(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	c.Request = httptest.NewRequest("POST", "/upload", bytes.NewReader([]byte(`{"type":"logo"}`)))
	c.Request.Header.Set("Content-Type", "application/json")

	ctrl.UploadImage(c)

	var resp response.Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code == errors.CodeSuccess {
		t.Error("expected error for non-multipart request")
	}
}

func TestBrandingController_UploadImage_Favicon_Success(t *testing.T) {
	svc := service.NewBrandingService()
	ctrl := NewBrandingController(svc)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	writer.WriteField("type", "favicon")
	part, _ := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="favicon.ico"`},
		"Content-Type":        {"image/x-icon"},
	})
	icoContent := []byte{0x00, 0x00, 0x01, 0x00, 0x01, 0x00}
	part.Write(icoContent)
	writer.Close()

	c.Request = httptest.NewRequest("POST", "/upload", body)
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())

	ctrl.UploadImage(c)

	var resp response.Response
	json.Unmarshal(w.Body.Bytes(), &resp)
	if resp.Code != errors.CodeSuccess {
		t.Errorf("expected SUCCESS, got: %s - %s", resp.Code, resp.Message)
	}
}
