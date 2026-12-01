// Package remote 提供远程执行能力（SSH / WinRM），供批量安装客户端使用
package remote

import (
	"fmt"
	"net"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// RunSSHCommand 通过 SSH 在远程主机执行单条命令，返回合并的 stdout+stderr
//
// 参数：
//   - host: 目标主机 IP
//   - port: SSH 端口
//   - user/password: 密码认证凭据
//   - command: 待执行命令
//   - timeout: 整体超时（连接 + 执行）
func RunSSHCommand(host string, port int, user, password, command string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}

	config := &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{
			ssh.Password(password),
			ssh.KeyboardInteractive(func(user, instruction string, questions []string, echos []bool) ([]string, error) {
				// 部分系统（如开启 ChallengeResponseAuthentication）走键盘交互认证，直接回填密码
				answers := make([]string, len(questions))
				for i := range questions {
					answers[i] = password
				}
				return answers, nil
			}),
		},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // 内网批量安装场景不做主机指纹校验；安全边界与稳定环境改造建议详见 deployments/SECURITY-NOTES.md
		Timeout:         15 * time.Second,            // TCP + 握手超时
	}

	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	client, err := ssh.Dial("tcp", addr, config)
	if err != nil {
		// 认证被拒属凭据/服务端策略问题，与网络不通分开提示，便于用户自助排查
		if strings.Contains(err.Error(), "unable to authenticate") {
			return "", fmt.Errorf("SSH 连接失败 %s: 密码认证被拒绝——请确认该行「用户密码」是否正确、该用户是否允许密码登录（若目标机 sshd 仅允许密钥认证，请先在目标机开启 PasswordAuthentication）: %w", addr, err)
		}
		return "", fmt.Errorf("SSH 连接失败 %s: %w", addr, err)
	}
	defer client.Close()

	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()

	// 合并 stdout + stderr
	var output strings.Builder
	session.Stdout = &output
	session.Stderr = &output

	// 执行超时控制
	done := make(chan error, 1)
	go func() {
		done <- session.Run(command)
	}()

	select {
	case err := <-done:
		if err != nil {
			// 附加远程输出，便于排查（输出不含明文密码）
			out := output.String()
			if out != "" {
				return out, fmt.Errorf("远程执行失败: %w", err)
			}
			return "", fmt.Errorf("远程执行失败: %w", err)
		}
		return output.String(), nil
	case <-time.After(timeout):
		_ = session.Signal(ssh.SIGKILL)
		return output.String(), fmt.Errorf("远程执行超时（%s）", timeout)
	}
}
