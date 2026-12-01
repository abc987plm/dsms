package service

import (
	"bytes"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	appConfig "dsms-server/internal/config"
)

// 与后端模板常量一致的表头（实际生效来源：batch_install_controller.go batchInstallTemplateCSV）
const testHeaderCN = "主机名,操作系统,IP地址,远程端口,远程用户,用户密码,sudo密码"

// toGBK 将 UTF-8 字符串编码为 GB18030 字节，模拟中文 Windows Excel 保存 CSV 的产物
func toGBK(t *testing.T, s string) []byte {
	t.Helper()
	out, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(s))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}
	return out
}

// TestParseCSVRows_EncodingCompat 验证三种编码输入都能正确识别中文表头。
// 回归背景：Excel 保存的 CSV 为 GBK(ANSI) 编码，曾导致 5 个中文表头全部匹配失败。
func TestParseCSVRows_EncodingCompat(t *testing.T) {
	row := "web-01,linux,10.0.0.1,22,root,Passw0rd,"
	content := testHeaderCN + "\n" + row + "\n"

	cases := []struct {
		name string
		data func(t *testing.T) []byte
	}{
		{
			name: "UTF-8 with BOM",
			data: func(t *testing.T) []byte {
				return append(append([]byte{}, utf8BOM...), []byte(content)...)
			},
		},
		{
			name: "UTF-8 无 BOM",
			data: func(t *testing.T) []byte { return []byte(content) },
		},
		{
			// 核心回归场景：中文 Windows Excel 保存 CSV 的默认编码
			name: "GBK 无 BOM（Excel 默认）",
			data: func(t *testing.T) []byte { return toGBK(t, content) },
		},
		{
			// 极少数编辑器先写 BOM 再按 ANSI 保存
			name: "GBK + UTF-8 BOM",
			data: func(t *testing.T) []byte {
				return append(append([]byte{}, utf8BOM...), toGBK(t, content)...)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			records := parseCSVRows(tc.data(t))
			if len(records) < 2 {
				t.Fatalf("解析结果行数不足: got %d, want >= 2", len(records))
			}

			colMap, err := buildColumnMap(records[0])
			if err != nil {
				t.Fatalf("表头识别失败: %v", err)
			}

			// 5 个必需列必须全部命中
			for _, col := range []string{"hostname", "os_type", "ip", "username", "password"} {
				if _, ok := colMap[col]; !ok {
					t.Errorf("必需列 %q 未识别", col)
				}
			}
			// 可选列也应命中
			for _, col := range []string{"port", "sudo_password"} {
				if _, ok := colMap[col]; !ok {
					t.Errorf("可选列 %q 未识别", col)
				}
			}

			// 首个表头必须被还原为「主机名」，而非乱码
			if got := records[0][colMap["hostname"]]; got != "主机名" {
				t.Errorf("表头解码错误: got %q, want %q", got, "主机名")
			}
			// 数据行内容必须完整保真（中文/英文混合）
			dataRow := records[1]
			if len(dataRow) < 6 {
				t.Fatalf("数据行列数不足: got %d", len(dataRow))
			}
			if dataRow[0] != "web-01" || dataRow[1] != "linux" || dataRow[2] != "10.0.0.1" {
				t.Errorf("数据行解析错误: %v", dataRow)
			}
		})
	}
}

// TestParseImportFile_MixedEncodingFallback 验证混编码文件的回退能力。
// 场景：主体为合法 UTF-8，但用户从 GBK 来源粘贴了一条中文备注，混入少量非法字节。
// 整文件按 GB18030 转码会把中文表头二次编码成乱码，此时应回退原始字节解析，
// 保住表头识别能力（仅坏字节所在单元格乱码，与转码前既有行为一致）。
func TestParseImportFile_MixedEncodingFallback(t *testing.T) {
	// 构造主体 UTF-8 + 混入 GBK 字节（「备注内容」的 GBK 编码）的文件
	header := testHeaderCN + ",备注"
	row1 := "web-server-01,linux,10.0.0.1,22,root,YourPassword123,,正常备注"
	// 该行的备注列混入 GBK 字节，使整个文件不再是合法 UTF-8
	gbkNote := toGBK(t, "来源主机")
	row2 := "app-server-02,linux,10.0.0.2,,admin,YourPassword123,," + string(gbkNote)

	content := header + "\n" + row1 + "\n" + row2 + "\n"
	raw := []byte(content)
	if utf8.Valid(raw) {
		t.Fatal("测试构造失败：该文件应为非合法 UTF-8，否则无法验证回退路径")
	}

	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")
	preview, err := svc.ParseImportFile("mixed.csv", raw)
	if err != nil {
		t.Fatalf("混编码文件应能回退解析，实际失败: %v", err)
	}
	if preview.Total != 2 {
		t.Errorf("解析行数错误: got %d, want 2", preview.Total)
	}
	// 关键：表头必须被正确识别（证明回退生效，而非被二次转码成乱码）
	if got := preview.Rows[0].Hostname; got != "web-server-01" {
		t.Errorf("回退后主机名解析错误: got %q, want %q", got, "web-server-01")
	}
	if got := preview.Rows[0].OSType; got != "linux" {
		t.Errorf("回退后操作系统解析错误: got %q, want %q", got, "linux")
	}
}

// TestParseImportFile_GBKNotAffectedByFallback 回归：纯 GBK 文件必须一次命中转码路径，
// 不能因为新增回退逻辑而产生行为变化或额外开销
func TestParseImportFile_GBKNotAffectedByFallback(t *testing.T) {
	content := testHeaderCN + "\nwin-server-01,windows,10.2.1.30,5985,administrator,P@ssw0rd,\n"
	gbkData := toGBK(t, content)

	records := parseCSVWithFallback(gbkData)
	if len(records) < 2 {
		t.Fatalf("纯 GBK 文件解析失败")
	}
	// 表头必须还原为中文，证明走的是转码路径而非回退路径
	if got := records[0][0]; got != "主机名" {
		t.Errorf("纯 GBK 文件应走转码路径，表头 got %q, want %q", got, "主机名")
	}
	// 数据行中文内容亦应正确
	if got := records[1][0]; got != "win-server-01" {
		t.Errorf("数据行解析错误: got %q", got)
	}
}

// TestBuildColumnMap_AllRequiredMissingHint 验证全部必需列缺失时给出可操作的排查指引
func TestBuildColumnMap_AllRequiredMissingHint(t *testing.T) {
	_, err := buildColumnMap([]string{"序号", "备注", "负责人"})
	if err == nil {
		t.Fatal("期望报错，实际返回 nil")
	}
	msg := err.Error()
	// 必须是引导性提示，而不是抛出英文字段名列表
	if bytes.Contains([]byte(msg), []byte("缺少必需列")) {
		t.Errorf("全缺场景应给出排查指引，实际为: %s", msg)
	}
	for _, kw := range []string{"无法识别", "CSV UTF-8", "第一行"} {
		if !bytes.Contains([]byte(msg), []byte(kw)) {
			t.Errorf("错误提示应包含关键信息 %q，实际为: %s", kw, msg)
		}
	}
}

// TestBuildColumnMap_PartialMissing 验证部分列缺失时仍使用精确的缺列提示
func TestBuildColumnMap_PartialMissing(t *testing.T) {
	_, err := buildColumnMap([]string{"主机名", "操作系统", "IP地址"})
	if err == nil {
		t.Fatal("期望报错，实际返回 nil")
	}
	msg := err.Error()
	if !bytes.Contains([]byte(msg), []byte("缺少必需列")) {
		t.Errorf("部分缺失应给出缺列清单，实际为: %s", msg)
	}
	// 应精确指出缺失的 username、password
	for _, kw := range []string{"username", "password"} {
		if !bytes.Contains([]byte(msg), []byte(kw)) {
			t.Errorf("缺列清单应包含 %q，实际为: %s", kw, msg)
		}
	}
}

// TestParseCSVRows_PureASCII 验证纯 ASCII（英文表头）不受影响
func TestParseCSVRows_PureASCII(t *testing.T) {
	content := "hostname,os_type,ip,port,username,password\nweb-01,linux,10.0.0.1,22,root,P@ss\n"
	records := parseCSVRows([]byte(content))
	if len(records) < 2 {
		t.Fatalf("解析失败")
	}
	colMap, err := buildColumnMap(records[0])
	if err != nil {
		t.Fatalf("英文表头识别失败: %v", err)
	}
	if colMap["hostname"] != 0 || colMap["os_type"] != 1 {
		t.Errorf("英文表头列下标错误: %v", colMap)
	}
}

// TestDecodeCSVBytes_InvalidBytesFallback 验证非法字节不会 panic，回退原始内容
func TestDecodeCSVBytes_InvalidBytesFallback(t *testing.T) {
	raw := []byte{0xff, 0xfe, 0xfd, 0x80, 0x81}
	got := decodeCSVBytes(raw)
	if got == nil {
		t.Fatal("decodeCSVBytes 不应返回 nil")
	}
}

// TestParseImportFile_EndToEnd_GBK 端到端回归：模拟用户「下载模板→Excel 填写→保存(GBK)→上传」全链路。
// 这是本 Bug 的真实触发路径，必须整条链路打通，而非仅验证内部函数。
func TestParseImportFile_EndToEnd_GBK(t *testing.T) {
	// 三行数据：Linux 全字段 / Linux 端口留空走默认 / Windows
	content := testHeaderCN + "\n" +
		"web-server-01,linux,10.0.0.1,22,root,YourPassword123,\n" +
		"app-server-02,linux,10.0.0.2,,admin,YourPassword123,YourSudoPass456\n" +
		"win-server-03,windows,10.0.0.3,5985,administrator,YourPassword123,\n"

	// 使用生产构造函数，与既有测试（batch_install_service_test.go:11,61）风格一致：
	// NewBatchInstallService 内部会调用 cfg.WithDefaults() 注入默认端口 22/5985
	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")
	preview, err := svc.ParseImportFile("hosts.csv", toGBK(t, content))
	if err != nil {
		t.Fatalf("GBK 文件端到端解析失败: %v", err)
	}

	if preview.Total != 3 {
		t.Errorf("解析行数错误: got %d, want 3", preview.Total)
	}
	if preview.ValidCount != 3 {
		t.Errorf("有效行数错误: got %d, want 3（三行均应为有效行）", preview.ValidCount)
	}

	// 逐行校验解析结果保真
	want := []struct {
		hostname string
		osType   string
		ip       string
		port     int
		user     string
	}{
		{"web-server-01", "linux", "10.0.0.1", 22, "root"},
		{"app-server-02", "linux", "10.0.0.2", 22, "admin"}, // 端口留空 → 默认 22
		{"win-server-03", "windows", "10.0.0.3", 5985, "administrator"},
	}
	for i, w := range want {
		if i >= len(preview.Rows) {
			t.Fatalf("第 %d 行缺失，实际只有 %d 行", i+1, len(preview.Rows))
		}
		got := preview.Rows[i]
		if !got.Valid {
			t.Errorf("第 %d 行应为有效行，实际无效: %v", i+1, got.Errors)
		}
		if got.Hostname != w.hostname {
			t.Errorf("第 %d 行主机名: got %q, want %q", i+1, got.Hostname, w.hostname)
		}
		if got.OSType != w.osType {
			t.Errorf("第 %d 行操作系统: got %q, want %q", i+1, got.OSType, w.osType)
		}
		if got.IP != w.ip {
			t.Errorf("第 %d 行 IP: got %q, want %q", i+1, got.IP, w.ip)
		}
		if got.Port != w.port {
			t.Errorf("第 %d 行端口: got %d, want %d", i+1, got.Port, w.port)
		}
		if got.RemoteUser != w.user {
			t.Errorf("第 %d 行用户: got %q, want %q", i+1, got.RemoteUser, w.user)
		}
	}

	// 密码必须只回传 has_* 标志，绝不回发明文（安全红线）
	for i, row := range preview.Rows {
		if !row.HasPassword {
			t.Errorf("第 %d 行 has_password 应为 true", i+1)
		}
	}
	// 第 2 行有 sudo 密码，第 1/3 行没有
	if preview.Rows[1].HasSudoPassword != true {
		t.Error("第 2 行 has_sudo_password 应为 true")
	}
	if preview.Rows[0].HasSudoPassword != false {
		t.Error("第 1 行 has_sudo_password 应为 false")
	}
}
