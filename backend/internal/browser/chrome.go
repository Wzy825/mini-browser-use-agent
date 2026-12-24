// chrome.go · L1-3：起一台本机 Chromium/Edge，把 CDP 地址交出去。
// 最小启动器：不建会话、不做状态机、不做幂等关闭（那些是 L2）。
package browser

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type ChromeOptions struct {
	Binary      string // 空 = 自动找（CHROME_PATH → Chrome → Edge）
	UserDataDir string // 空 = 每次新建临时目录
	Headful     bool   // true 仅排障：有头模式定不住 1440×900
	StartURL    string // 空 = about:blank
	ExtraArgs   []string
	Timeout     time.Duration // 等 DevToolsActivePort 的上限，默认 15s
}

type Chrome struct {
	cmd    *exec.Cmd
	Dir    string
	Port   string
	WSPath string // /devtools/browser/<uuid>
	exited chan struct{}
}

// WSURL 拼出 CDP 地址：纸条第一行是端口，第二行是路径。
func (c *Chrome) WSURL() string {
	return fmt.Sprintf("ws://127.0.0.1:%s%s", c.Port, c.WSPath)
}

func LaunchChrome(ctx context.Context, opts ChromeOptions) (*Chrome, error) {
	bin := opts.Binary
	if bin == "" {
		var err error
		if bin, err = findChromeBinary(); err != nil {
			return nil, err
		}
	}

	dir := opts.UserDataDir
	if dir == "" {
		base := os.Getenv("MBA_TMP_DIR")
		if base == "" {
			base = os.TempDir()
		}
		d, err := os.MkdirTemp(base, "mba-chrome-")
		if err != nil {
			// %TEMP% 写不进去（Windows 上权限偶发被拒）：退到工作目录下的 _tmp
			if wd, e2 := os.Getwd(); e2 == nil {
				fallback := filepath.Join(wd, "_tmp")
				_ = os.MkdirAll(fallback, 0o755)
				d, err = os.MkdirTemp(fallback, "mba-chrome-")
			}
			if err != nil {
				return nil, fmt.Errorf("建临时 profile 目录失败: %w", err)
			}
		}
		dir = d
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}

	// 上一次会话可能留下 DevToolsActivePort（旧端口已关闭），不删会连到旧端口
	_ = os.Remove(filepath.Join(dir, "DevToolsActivePort"))

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	args := []string{
		"--remote-debugging-port=0", // 让浏览器自己挑端口，我们读纸条
		"--user-data-dir=" + dir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-gpu",
		"--allow-pre-commit-input", // Q6：导航后立刻点的输入不丢
	}
	if os.Getenv("MBA_CHROME_NO_SANDBOX") == "1" {
		args = append(args, "--no-sandbox")
	}
	if !opts.Headful {
		args = append(args, "--headless=new") // 旧版 --headless 的 screencast 帧率极低
	}
	args = append(args, opts.ExtraArgs...)

	cmd := exec.Command(bin, args...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动浏览器失败: %w", err)
	}

	port, wsPath, err := waitDevToolsActivePort(filepath.Join(dir, "DevToolsActivePort"), timeout)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return nil, err
	}

	ch := &Chrome{cmd: cmd, Dir: dir, Port: port, WSPath: wsPath, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(ch.exited)
	}()
	return ch, nil
}

// WaitExit 等进程自己退出（Browser.close 之后）；超时返回 false。
func (c *Chrome) WaitExit(d time.Duration) bool {
	if c == nil || c.exited == nil {
		return true
	}
	select {
	case <-c.exited:
		return true
	case <-time.After(d):
		return false
	}
}

// Close 关进程：已退出直接返回；否则先 kill 再等退出。
func (c *Chrome) Close() error {
	if c == nil || c.cmd == nil || c.cmd.Process == nil {
		return nil
	}
	if c.exited != nil {
		select {
		case <-c.exited:
			return nil
		default:
		}
	}
	_ = c.cmd.Process.Kill()
	if c.exited != nil {
		<-c.exited
	} else {
		_, _ = c.cmd.Process.Wait()
	}
	return nil
}

// findChromeBinary 依次看 CHROME_PATH、本机常规安装位置（Edge 同样支持 CDP）。
func findChromeBinary() (string, error) {
	if p := os.Getenv("CHROME_PATH"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	for _, p := range []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		"/usr/bin/google-chrome",
		"/usr/bin/chromium",
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("没找到 Chrome/Edge,请用 CHROME_PATH 指定可执行文件")
}

// waitDevToolsActivePort 轮询那张"纸条"。文件长这样（两行）：
//
//	52341
//	/devtools/browser/5a0810c6-97e8-4831-bbb0-a90edcfe577b
//
// 坑：浏览器是"先创建文件、后写内容"，可能读到 0 字节或只有第一行。
// 必须等两行都齐，否则拼出的 ws 地址缺路径，连上去立刻 404。
func waitDevToolsActivePort(path string, timeout time.Duration) (port, wsPath string, err error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if b, e := os.ReadFile(path); e == nil { // 整读：这文件只有两行
			var lines []string
			for _, s := range strings.Split(string(b), "\n") {
				if s = strings.TrimSpace(s); s != "" {
					lines = append(lines, s)
				}
			}
			if len(lines) >= 2 {
				return lines[0], lines[1], nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", "", fmt.Errorf("等 DevToolsActivePort 超时（%s):浏览器没起来,或 profile 目录里有旧文件", timeout)
}

// IsPortOpen 供排障：确认 CDP 端口真的在听。
func IsPortOpen(port string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, timeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}
