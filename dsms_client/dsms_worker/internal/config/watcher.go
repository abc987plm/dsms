package config

import (
	"os"
	"time"

	"github.com/fsnotify/fsnotify"
)

// Watch 监听配置文件变更并热更新（本地文件通道，去抖 1s）
// 返回一个 channel：文件变更后发出新配置快照。返回的 stop 用于停止监听。
func (c *Config) Watch() (<-chan *Config, func(), error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, nil, err
	}

	dir := fileDir(c.path)
	if err := watcher.Add(dir); err != nil {
		watcher.Close()
		return nil, nil, err
	}

	out := make(chan *Config, 4)
	stop := make(chan struct{})
	var debounce *time.Timer

	go func() {
		defer watcher.Close()
		defer close(out)
		for {
			select {
			case <-stop:
				return
			case ev, ok := <-watcher.Events:
				if !ok {
					return
				}
				// 仅关注目标文件本身（含 rename 到临时文件再 rename 的原子替换）
				if fileBase(ev.Name) != fileBase(c.path) {
					continue
				}
				if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Chmod) == 0 {
					continue
				}
				if debounce == nil {
					debounce = time.AfterFunc(1*time.Second, func() {
						select {
						case out <- c.Snapshot():
						default:
						}
					})
				} else {
					debounce.Reset(1 * time.Second)
				}
			case err, ok := <-watcher.Errors:
				if !ok {
					return
				}
				_ = err
			}
		}
	}()

	return out, func() { close(stop) }, nil
}

func fileDir(p string) string {
	idx := len(p)
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			idx = i
			break
		}
	}
	d := p[:idx]
	if d == "" {
		d = "."
	}
	if _, err := os.Stat(d); err != nil {
		d = "."
	}
	return d
}

func fileBase(p string) string {
	base := p
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			base = p[i+1:]
			break
		}
	}
	return base
}
