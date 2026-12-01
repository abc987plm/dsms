package remote

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"time"

	"github.com/masterzen/winrm"
)

// RunWinRMCommand 通过 WinRM 在远程 Windows 主机执行 PowerShell 脚本
//
// 使用 HTTP 明文 5985 端口（政务内网 + 自签证书环境）
// TODO: 后续可支持 HTTPS 5986（需服务端配置自签证书时开启）
// 安全边界与部署配套措施详见 deployments/SECURITY-NOTES.md
//
// 参数：
//   - host: 目标主机 IP
//   - port: WinRM 端口（默认 5985）
//   - user/password: 认证凭据
//   - psScript: PowerShell 脚本内容
//   - timeout: 整体超时（连接 + 执行）
func RunWinRMCommand(host string, port int, user, password, psScript string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}

	endpoint := winrm.NewEndpoint(host, port, false, true, nil, nil, nil, timeout)
	client, err := winrm.NewClient(endpoint, user, password)
	if err != nil {
		return "", fmt.Errorf("WinRM 客户端创建失败: %w", err)
	}

	// PowerShell -EncodedCommand 需要 UTF-16LE 的 base64 编码
	// （与 masterzen/winrm 内部 RunPS 实现一致）
	encoded := base64.StdEncoding.EncodeToString(encodeUTF16LE(psScript))
	cmd := fmt.Sprintf("powershell -NoProfile -NonInteractive -EncodedCommand %s", encoded)

	var stdout, stderr bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	exitCode, err := client.RunWithContextWithInput(ctx, cmd, &stdout, &stderr, bytes.NewReader(nil))
	if err != nil {
		return mergeOutput(stdout.String(), stderr.String()),
			fmt.Errorf("WinRM 执行失败 %s: %w", net.JoinHostPort(host, fmt.Sprintf("%d", port)), err)
	}

	output := mergeOutput(stdout.String(), stderr.String())
	if exitCode != 0 {
		return output, fmt.Errorf("PowerShell 退出码 %d", exitCode)
	}
	return output, nil
}

// mergeOutput 合并 stdout/stderr（WinRM 下 stderr 常含非致命告警，合并便于排查）
func mergeOutput(stdout, stderr string) string {
	if stderr == "" {
		return stdout
	}
	if stdout == "" {
		return stderr
	}
	return stdout + "\n" + stderr
}

// encodeUTF16LE 字符串转 UTF-16LE 字节（PowerShell -EncodedCommand 要求）
func encodeUTF16LE(s string) []byte {
	runes := []rune(s)
	buf := make([]byte, len(runes)*2)
	for i, r := range runes {
		buf[i*2] = byte(r)
		buf[i*2+1] = byte(r >> 8)
	}
	return buf
}
