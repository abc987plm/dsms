package service

import (
	"strings"
	"testing"
)

// TestBuildLinuxInstallCommand 回归：安装命令构造的各用户/密码组合。
// 背景：
//  1. 未填 sudo 密码的行（SudoPasswordEnc 为空）曾被无条件 AESDecrypt 导致「sudo 密码解密失败」整台失败
//  2. `curl | bash` 管道中 curl 下载失败时 bash 收到空输入仍退出 0，导致安装失败被误判为成功
//     —— 必须带 set -o pipefail
func TestBuildLinuxInstallCommand(t *testing.T) {
	const serverURL = "https://127.0.0.1:8080"
	const curlPart = "curl -k -fsSL " + serverURL + "/service/download/install.sh | bash"

	cases := []struct {
		name            string
		remoteUser      string
		password        string
		sudoPassword    string
		wantContains    []string
		wantNotContains []string
	}{
		{
			name:            "root 用户直接执行，无 sudo",
			remoteUser:      "root",
			password:        "RootPass123",
			sudoPassword:    "",
			wantContains:    []string{"bash -c", "set -o pipefail", curlPart},
			wantNotContains: []string{"sudo", "RootPass123"}, // root 免 sudo，命令中不应出现密码
		},
		{
			name:            "非 root + 独立 sudo 密码",
			remoteUser:      "myadmin.fs",
			password:        "UserPass123",
			sudoPassword:    "SudoPass456",
			wantContains:    []string{"sudo -S", "SudoPass456", "set -o pipefail", curlPart},
			wantNotContains: []string{"UserPass123"}, // 应使用 sudo 密码而非回退
		},
		{
			name:         "非 root + sudo 密码为空 → 回退用户密码",
			remoteUser:   "admin",
			password:     "UserPass123",
			sudoPassword: "",
			wantContains: []string{"sudo -S", "UserPass123", "set -o pipefail"},
		},
		{
			name:         "sudo 密码含单引号 → 转义",
			remoteUser:   "ops",
			password:     "p1",
			sudoPassword: "it's@123",
			wantContains: []string{`'it'\''s@123'`},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildLinuxInstallCommand(serverURL, tc.remoteUser, tc.password, tc.sudoPassword)
			for _, want := range tc.wantContains {
				if !strings.Contains(got, want) {
					t.Errorf("命令应包含 %q，实际: %s", want, got)
				}
			}
			for _, notWant := range tc.wantNotContains {
				if strings.Contains(got, notWant) {
					t.Errorf("命令不应包含 %q，实际: %s", notWant, got)
				}
			}
		})
	}

	// 精确格式断言
	const url2 = "https://127.0.0.1:8080"
	if got, want := buildLinuxInstallCommand(url2, "root", "pw", ""), `bash -c "set -o pipefail; curl -k -fsSL `+url2+`/service/download/install.sh | bash"`; got != want {
		t.Errorf("root cmd = %q, want %q", got, want)
	}
	if got, want := buildLinuxInstallCommand(url2, "ubuntu", "pw'12", ""), `echo 'pw'\''12' | sudo -S -p '' bash -c "set -o pipefail; curl -k -fsSL `+url2+`/service/download/install.sh | bash"`; got != want {
		t.Errorf("sudo fallback cmd = %q, want %q", got, want)
	}
	if got, want := buildLinuxInstallCommand(url2, "ubuntu", "pw", "spw"), `echo 'spw' | sudo -S -p '' bash -c "set -o pipefail; curl -k -fsSL `+url2+`/service/download/install.sh | bash"`; got != want {
		t.Errorf("sudo cmd = %q, want %q", got, want)
	}
}
