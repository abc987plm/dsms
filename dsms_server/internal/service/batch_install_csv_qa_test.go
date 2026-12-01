package service

// 本文件为 QA（严过关）独立验证用探索性测试，不修改任何产品代码与既有测试断言。
// 目的：
//  1. 证明实现者新增的回归测试“真的证明了修复有效”，而非“测试写错但恰好通过”
//  2. 探测实现者未覆盖的编码边界：UTF-16、二进制误传、GBK 与 UTF-8 字节冲突反例
//  3. 核实 XLSX 路径未被 decodeCSVBytes 误伤
//  4. 核实端口默认值来源，判断实现者对端到端测试的修正是否成立

import (
	"bytes"
	"encoding/binary"
	"encoding/csv"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"

	appConfig "dsms-server/internal/config"
)

// TestQA_ProveFixIsMeaningful 证明回归测试确实命中了修复点，而不是“恰好通过”。
//
// 逻辑：若 GBK 编码的表头字节本身是合法 UTF-8，那么 decodeCSVBytes 会在步骤 2
// 直接原样返回，根本走不到步骤 3 的 GB18030 转码，测试就失去了证明力。
// 因此必须同时证明：
//
//	a) 模板表头的 GBK 字节不是合法 UTF-8（确实落到步骤 3）
//	b) 不转码时 normalizeHeader 无法还原「主机名」（复现修复前的失败模式）
//	c) 转码后 normalizeHeader 能还原「主机名」（修复确实生效）
func TestQA_ProveFixIsMeaningful(t *testing.T) {
	gbkHeader, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte("主机名"))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}

	// a) 必须是非法 UTF-8，否则走的不是修复分支
	if utf8.Valid(gbkHeader) {
		t.Fatalf("前提不成立：模板表头的 GBK 字节竟是合法 UTF-8 (% x)，"+
			"则回归测试未真正覆盖步骤 3 的 GB18030 转码", gbkHeader)
	}

	// b) 复现修复前失败模式：原始 GBK 字节经 normalizeHeader 后无法匹配任何别名
	normalized := normalizeHeader(string(gbkHeader))
	if normalized == "主机名" {
		t.Fatalf("前提不成立：未转码即能还原表头，说明该用例无法证明修复有效")
	}

	// c) 修复后：经 decodeCSVBytes 转码可还原
	decoded := decodeCSVBytes(gbkHeader)
	if got := normalizeHeader(string(decoded)); got != "主机名" {
		t.Fatalf("转码后表头还原失败: got %q, want %q", got, "主机名")
	}

	// 补充：未转码的 GBK 完整表头走 buildColumnMap 必须报错（即用户看到的原始 Bug）
	gbkFull, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(testHeaderCN))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}
	// 手工按逗号切分模拟“未转码就直接解析”的旧行为
	rawFields := bytes.Split(gbkFull, []byte(","))
	rawHeader := make([]string, 0, len(rawFields))
	for _, f := range rawFields {
		rawHeader = append(rawHeader, string(f))
	}
	if _, err := buildColumnMap(rawHeader); err == nil {
		t.Fatalf("前提不成立：未转码的 GBK 表头竟能通过校验，说明无法复现原 Bug")
	} else {
		t.Logf("已复现修复前失败信息: %v", err)
	}
}

// TestQA_BOMFallthrough 验证步骤 1 的 fallthrough：BOM 存在但内容非 UTF-8 时，
// 必须正确落到步骤 3 的 GB18030 分支（service.go:833-839）。
// 这是实现者点名的自查项，独立验证之。
func TestQA_BOMFallthrough(t *testing.T) {
	content := testHeaderCN + "\nweb-01,linux,10.0.0.1,22,root,P@ss,\n"
	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(content))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}
	withBOM := append(append([]byte{}, utf8BOMBytes...), gbk...)

	got := decodeCSVBytes(withBOM)

	// 结果中不得残留 BOM
	if bytes.HasPrefix(got, utf8BOMBytes) {
		t.Error("BOM 未被剥离")
	}
	// 必须已转码为合法 UTF-8 且能还原中文表头
	if !utf8.Valid(got) {
		t.Errorf("fallthrough 后结果仍非合法 UTF-8: % x", got)
	}
	if !bytes.Contains(got, []byte("主机名")) {
		t.Errorf("fallthrough 未走 GB18030 转码，表头未还原: %q", string(got))
	}
}

// TestQA_UTF16Input 探测 UTF-16 输入（Windows 记事本“Unicode”保存，字节以 FF FE 开头）。
// 关注点：是否 panic、是否给出可理解的错误。
func TestQA_UTF16Input(t *testing.T) {
	content := testHeaderCN + "\nweb-01,linux,10.0.0.1,22,root,P@ss,\n"

	build := func(order binary.ByteOrder, bom []byte) []byte {
		units := utf16.Encode([]rune(content))
		buf := append([]byte{}, bom...)
		for _, u := range units {
			var b [2]byte
			order.PutUint16(b[:], u)
			buf = append(buf, b[:]...)
		}
		return buf
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"UTF-16LE with BOM", build(binary.LittleEndian, []byte{0xFF, 0xFE})},
		{"UTF-16BE with BOM", build(binary.BigEndian, []byte{0xFE, 0xFF})},
		{"UTF-16LE 无 BOM", build(binary.LittleEndian, nil)},
	}

	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 首要目标：不 panic
			got := decodeCSVBytes(tc.data)
			t.Logf("decodeCSVBytes 输出(前 64 字节): % x", got[:min(len(got), 64)])

			// 次要目标：最终给用户的错误是否可理解
			_, err := svc.ParseImportFile("hosts.csv", tc.data)
			if err == nil {
				t.Errorf("UTF-16 输入竟解析成功，可能产生了静默乱码数据")
				return
			}
			t.Logf("最终错误信息: %v", err)
			if !bytes.Contains([]byte(err.Error()), []byte("无法识别")) &&
				!bytes.Contains([]byte(err.Error()), []byte("缺少必需列")) {
				t.Errorf("UTF-16 输入产生了无法理解的错误: %v", err)
			}
		})
	}
}

// TestQA_BinaryInput 探测用户误传二进制文件（.exe/.zip/随机字节）时的行为。
// 关注点：panic、巨量内存分配、错误信息可读性。
func TestQA_BinaryInput(t *testing.T) {
	// 真实 xlsx 二进制（zip magic），用于验证走 XLSX 分支
	xlsxBuf, err := buildMinimalXLSX()
	if err != nil {
		t.Fatalf("构造 xlsx 失败: %v", err)
	}

	cases := []struct {
		name string
		data []byte
	}{
		{"exe (MZ magic)", append([]byte{0x4D, 0x5A, 0x90, 0x00}, pseudoRandomBytes(4096)...)},
		{"随机二进制", pseudoRandomBytes(8192)},
		{"zip/xlsx magic", xlsxBuf},
		{"全 0xFF", bytes.Repeat([]byte{0xFF}, 2048)},
	}

	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// 首要目标：不 panic
			got := decodeCSVBytes(tc.data)
			t.Logf("输入 %d 字节 → 输出 %d 字节 (膨胀 %.2fx)",
				len(tc.data), len(got), float64(len(got))/float64(max(len(tc.data), 1)))

			// 转码不得产生失控膨胀
			if len(got) > len(tc.data)*3+16 {
				t.Errorf("转码输出异常膨胀: 输入 %d → 输出 %d", len(tc.data), len(got))
			}

			_, err := svc.ParseImportFile("hosts.csv", tc.data)
			t.Logf("最终错误信息: %v", err)
		})
	}
}

// TestQA_XLSXNotAffected 验证 XLSX 路径未被 decodeCSVBytes 误伤：
// 真实 xlsx 内容必须被 isXLSX 嗅探命中，从而走 parseXLSXRows 而非 parseCSVRows。
func TestQA_XLSXNotAffected(t *testing.T) {
	xlsxBuf, err := buildMinimalXLSX()
	if err != nil {
		t.Fatalf("构造 xlsx 失败: %v", err)
	}
	if !isXLSX(xlsxBuf) {
		t.Fatalf("真实 xlsx 未被嗅探识别（zip magic 失配）")
	}

	// 反向验证：GBK 编码的 CSV 绝不能被误判为 xlsx
	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(testHeaderCN))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}
	if isXLSX(gbk) {
		t.Errorf("GBK CSV 被误判为 xlsx")
	}

	// 端到端：真实 xlsx（含中文表头）应能正确解析，且不经过 decodeCSVBytes
	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")
	preview, err := svc.ParseImportFile("hosts.xlsx", xlsxBuf)
	if err != nil {
		t.Fatalf("真实 xlsx 解析失败: %v", err)
	}
	if preview.Total != 1 {
		t.Errorf("xlsx 行数错误: got %d, want 1", preview.Total)
	}
	if preview.Rows[0].Hostname != "web-server-01" {
		t.Errorf("xlsx 内容解析错误: %+v", preview.Rows[0])
	}
}

// TestQA_PortDefaultSource 核实端口默认值的真实来源，判断实现者把
// TestParseImportFile_EndToEnd_GBK 改为显式赋值的做法是否成立。
//
// 结论依据：若生产构造函数 NewBatchInstallService（内部调用 cfg.WithDefaults()）
// 能自动得到 22/5985，则“零值 cfg 需显式赋值”属于测试构造问题，非产品 Bug。
func TestQA_PortDefaultSource(t *testing.T) {
	// 生产路径：container.go:108 只走 NewBatchInstallService
	svcProd := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")
	if svcProd.cfg.SSHPortDefault != 22 || svcProd.cfg.WinRMPortDefault != 5985 {
		t.Errorf("WithDefaults 兜底失效: ssh=%d winrm=%d, want 22/5985",
			svcProd.cfg.SSHPortDefault, svcProd.cfg.WinRMPortDefault)
	}

	// 同一 GBK 文件，用生产构造函数（不显式赋端口）也必须端到端通过
	content := testHeaderCN + "\n" +
		"app-server-02,linux,10.0.0.2,,admin,YourPassword123,\n" +
		"win-server-03,windows,10.0.0.3,,administrator,YourPassword123,\n"
	gbk, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(content))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}
	preview, err := svcProd.ParseImportFile("hosts.csv", gbk)
	if err != nil {
		t.Fatalf("生产构造路径下 GBK 端到端失败: %v", err)
	}
	if len(preview.Rows) != 2 {
		t.Fatalf("行数错误: got %d, want 2", len(preview.Rows))
	}
	if preview.Rows[0].Port != 22 {
		t.Errorf("Linux 默认端口: got %d, want 22", preview.Rows[0].Port)
	}
	if preview.Rows[1].Port != 5985 {
		t.Errorf("Windows 默认端口: got %d, want 5985", preview.Rows[1].Port)
	}
	if !preview.Rows[0].Valid || !preview.Rows[1].Valid {
		t.Errorf("两行均应有效: %+v / %+v", preview.Rows[0], preview.Rows[1])
	}
}

// TestQA_GBKBytePairsValidUTF8 量化“GBK 字节恰好构成合法 UTF-8”的残留误判风险。
// 步骤 2 用 utf8.Valid 判断，若某 GBK 文件整体恰好是合法 UTF-8，会被按 UTF-8 使用。
// 纯 ASCII 一定安全；本测试扫描全部 GBK 双字节组合，统计潜在冲突面。
func TestQA_GBKBytePairsValidUTF8(t *testing.T) {
	// 1) 纯 ASCII 必须在两种编码下字节一致且为合法 UTF-8
	ascii := []byte("hostname,os_type,ip,port,username,password\nweb-01,linux,10.0.0.1,22,root,P@ss\n")
	if !utf8.Valid(ascii) {
		t.Fatal("纯 ASCII 应为合法 UTF-8")
	}
	if got := decodeCSVBytes(ascii); !bytes.Equal(got, ascii) {
		t.Error("纯 ASCII 经 decodeCSVBytes 后不应发生变化")
	}

	// 2) 扫描 GBK 双字节空间（lead 0x81-0xFE, trail 0x40-0xFE 排除 0x7F）
	total, conflict := 0, 0
	var samples [][2]byte
	for lead := 0x81; lead <= 0xFE; lead++ {
		for trail := 0x40; trail <= 0xFE; trail++ {
			if trail == 0x7F {
				continue
			}
			total++
			pair := [2]byte{byte(lead), byte(trail)}
			if utf8.Valid(pair[:]) {
				conflict++
				if len(samples) < 8 {
					samples = append(samples, pair)
				}
			}
		}
	}
	t.Logf("GBK 双字节组合总数=%d，其中恰好构成合法 UTF-8 的=%d（占比 %.4f%%）",
		total, conflict, float64(conflict)/float64(total)*100)
	for _, s := range samples {
		t.Logf("  冲突样本: % x", s[:])
	}
	// 说明：单个字符冲突不代表整个文件会被误判——utf8.Valid 要求全文件合法，
	// 任一字节失配即回落 GB18030 分支。此处仅量化残留风险，不作断言。
}

// TestQA_LargeFileMemoryBound 验证大文件转码的内存膨胀边界。
// 上传已在 controller 层限制 10MB（batch_install_controller.go:16,28-30），
// 此处验证 10MB 上限下的最坏膨胀。
func TestQA_LargeFileMemoryBound(t *testing.T) {
	const size = 10 << 20 // 10MB，等于 parseFileMaxBytes 上限
	unit := "主机名,操作系统,IP地址,远程端口,远程用户,用户密码,sudo密码\n" +
		"web-server-01,linux,10.0.0.1,22,root,YourPassword123,\n"
	gbkUnit, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(unit))
	if err != nil {
		t.Fatalf("GB18030 编码失败: %v", err)
	}
	var buf bytes.Buffer
	for buf.Len() < size {
		buf.Write(gbkUnit)
	}
	input := buf.Bytes()

	got := decodeCSVBytes(input)
	ratio := float64(len(got)) / float64(len(input))
	t.Logf("GBK→UTF-8 转码: %d → %d 字节 (膨胀 %.3fx)", len(input), len(got), ratio)

	// GB18030 双字节 → UTF-8 三字节，理论上限 1.5x；留余量断言 2x
	if ratio > 2.0 {
		t.Errorf("转码膨胀超出预期: %.3fx", ratio)
	}
}

// TestQA_SemicolonDelimiter 探测分号分隔的 CSV（部分区域设置下 Excel 以 ; 作为列表分隔符）。
// 关注点：错误提示是否能让用户自主定位问题（当前提示未提分隔符）。
func TestQA_SemicolonDelimiter(t *testing.T) {
	content := "主机名;操作系统;IP地址;远程端口;远程用户;用户密码;sudo密码\n" +
		"web-server-01;linux;10.0.0.1;22;root;YourPassword123;\n"
	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")

	_, err := svc.ParseImportFile("hosts.csv", []byte(content))
	if err == nil {
		t.Fatal("分号分隔的 CSV 不应解析成功")
	}
	msg := err.Error()
	t.Logf("分号分隔场景错误信息: %v", msg)
	if !bytes.Contains([]byte(msg), []byte("无法识别")) {
		t.Errorf("分号场景未落到表头识别提示: %v", msg)
	}
	// 记录：提示中未包含“分隔符”相关指引，用户可能无法自主定位（Low 级体验建议，非阻断）
	if !bytes.Contains([]byte(msg), []byte("分隔")) {
		t.Logf("[体验建议] 提示未提及分隔符，用户遇到 ; 分隔文件较难自助定位")
	}
}

// TestQA_MostlyUTF8WithStrayByte 探测“主体是合法 UTF-8，但混入了少量非法字节”的文件。
// 这是修复前后行为差异最大的边界：
//   - 修复前：原样按 UTF-8 解析，中文表头可识别，仅坏字节所在单元格乱码 → 整体成功
//   - 修复后：utf8.Valid 为 false → 整文件按 GB18030 转码 → 中文表头被二次转码成乱码 → 整体失败
//
// 目的：量化该回归是否真实存在，供主理人判断是否接受。
func TestQA_MostlyUTF8WithStrayByte(t *testing.T) {
	// 合法 UTF-8 内容，仅数据行混入一个 GBK 字节（模拟用户粘贴了 ANSI 来源的中文备注）
	bad := []byte{0xD6, 0xF7} // GBK 的「主」
	content := []byte(testHeaderCN + "\n" +
		"web-server-01,linux,10.0.0.1,22,root,YourPassword123,\n")
	content = append(content, []byte("备注机,linux,10.0.0.2,22,admin,YourPassword123,")...)
	content = append(content, bad...)
	content = append(content, '\n')

	if utf8.Valid(content) {
		t.Fatal("构造前提失败：本用例需要混入非法字节")
	}

	svc := NewBatchInstallService(nil, nil, appConfig.InstallConfig{}, "test-secret")

	// 修复前语义：直接按 UTF-8 解析（模拟旧行为的等效结果）
	rawRecords := parseCSVRowsOriginSemantics(content)
	_, rawErr := buildColumnMap(rawRecords[0])
	t.Logf("旧行为（原样 UTF-8 解析）表头校验结果: %v", rawErr)

	// 修复后语义：走 decodeCSVBytes
	preview, err := svc.ParseImportFile("hosts.csv", content)
	t.Logf("新行为（decodeCSVBytes 后）整体结果: %v", err)
	if err == nil {
		t.Logf("新行为解析成功，行数=%d 有效=%d", preview.Total, preview.ValidCount)
		for _, r := range preview.Rows {
			t.Logf("  行 %d: hostname=%q valid=%v errors=%v", r.LineNo, r.Hostname, r.Valid, r.Errors)
		}
	}

	// 结论记录：若旧行为成功而新行为失败，即为该边界下的行为变化
	if rawErr == nil && err != nil {
		t.Logf("[行为变化] 混入少量非法字节的 UTF-8 文件：旧行为可解析（坏字节仅影响单个单元格），" +
			"新行为整文件按 GB18030 转码导致表头识别失败。属修复引入的边界行为变化，需主理人裁定。")
	}
}

// parseCSVRowsOriginSemantics 复现修复前的解析语义：不做任何编码归一化，直接按 UTF-8 解析
func parseCSVRowsOriginSemantics(data []byte) [][]string {
	r := csv.NewReader(bytes.NewReader(data))
	r.LazyQuotes = true
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	records, err := r.ReadAll()
	if err != nil {
		return nil
	}
	return records
}

// ========== 辅助函数 ==========

// buildMinimalXLSX 构造一个含中文表头与一行数据的最小 xlsx，用于验证 XLSX 分支
func buildMinimalXLSX() ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := f.GetSheetName(0)
	rows := [][]string{
		{"主机名", "操作系统", "IP地址", "远程端口", "远程用户", "用户密码", "sudo密码"},
		{"web-server-01", "linux", "10.0.0.1", "22", "root", "YourPassword123", ""},
	}
	for i, row := range rows {
		cell, err := excelize.CoordinatesToCellName(1, i+1)
		if err != nil {
			return nil, err
		}
		if err := f.SetSheetRow(sheet, cell, &row); err != nil {
			return nil, err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// pseudoRandomBytes 生成确定性伪随机字节（避免引入 math/rand 的随机性导致测试不稳定）
func pseudoRandomBytes(n int) []byte {
	out := make([]byte, n)
	var state uint32 = 0x12345678
	for i := range out {
		state = state*1664525 + 1013904223
		out[i] = byte(state >> 16)
	}
	return out
}
