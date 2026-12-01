package service

import (
	"testing"

	appConfig "dsms-server/internal/config"
)

// TestParseImportFileCSV 解析 CSV 导入（中文表头 + 默认端口 + 错误行）
func TestParseImportFileCSV(t *testing.T) {
	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")

	csvData := "主机名,操作系统,IP地址,远程端口,远程用户,用户密码,sudo密码\n" +
		"web-01,Linux,192.168.1.10,,root,pass123,\n" +
		"win-01,Windows,192.168.1.11,5986,admin,pass456,spass789\n" +
		"bad-01,macos,999.999.1.1,99999,,,\n"

	preview, err := svc.ParseImportFile("servers.csv", []byte(csvData))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if preview.Total != 3 || preview.ValidCount != 2 {
		t.Fatalf("total=%d valid=%d, want 3/2", preview.Total, preview.ValidCount)
	}

	// 第 1 行：Linux 默认端口 22
	r1 := preview.Rows[0]
	if r1.Port != 22 || !r1.Valid || r1.HasSudoPassword {
		t.Fatalf("row1 unexpected: %+v", r1)
	}
	if r1.HasPassword != true {
		t.Fatalf("row1 has_password should be true")
	}

	// 第 2 行：Windows 指定端口
	r2 := preview.Rows[1]
	if r2.Port != 5986 || !r2.Valid || !r2.HasSudoPassword {
		t.Fatalf("row2 unexpected: %+v", r2)
	}

	// 第 3 行：多错误 + 密码不回传
	r3 := preview.Rows[2]
	if r3.Valid || len(r3.Errors) < 3 {
		t.Fatalf("row3 should be invalid with errors: %+v", r3)
	}

	// 英文表头
	csvEn := "hostname,os_type,ip,port,username,password,sudo_password\n" +
		"srv-1,linux,10.0.0.1,22,ubuntu,pw,\n"
	p2, err := svc.ParseImportFile("x.xlsx", []byte(csvEn)) // 扩展名 xlsx 内容 CSV → 按 CSV 兜底
	if err != nil {
		t.Fatalf("parse en header failed: %v", err)
	}
	if p2.ValidCount != 1 || p2.Rows[0].Port != 22 {
		t.Fatalf("en header parse unexpected: %+v", p2.Rows[0])
	}
}

// TestParseImportFileErrors 错误输入
func TestParseImportFileErrors(t *testing.T) {
	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")

	if _, err := svc.ParseImportFile("a.csv", []byte("")); err == nil {
		t.Fatal("empty file should fail")
	}
	if _, err := svc.ParseImportFile("a.csv", []byte("主机名,操作系统\n")); err == nil {
		t.Fatal("missing columns should fail")
	}
	if _, err := svc.ParseImportFile("a.csv", []byte("主机名,操作系统,IP地址,远程用户,用户密码\n")); err == nil {
		t.Fatal("header-only should fail")
	}
}

// TestBuildLinuxInstallCommand 见 batch_install_command_test.go（表驱动版，含密码不外泄断言）
