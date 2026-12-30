// Package logrotate 提供按文件大小轮转的简单日志写入器。
// 轮转时保留最近 backups 份历史日志（musicnet.log.1 ~ .N），避免日志无限增长占满磁盘。
package logrotate

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const (
	// DefaultMaxBytes 单个日志文件默认上限（16MB）。
	DefaultMaxBytes = 16 << 20
	// DefaultBackups 默认保留的历史日志份数。
	DefaultBackups = 3
)

// Writer 是按大小轮转的 io.WriteCloser。
type Writer struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	backups  int
	file     *os.File
	size     int64
}

// New 打开或创建日志文件；若已有文件达到上限，启动时先轮转一次。
func New(path string, maxBytes int64, backups int) (*Writer, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if backups < 0 {
		backups = DefaultBackups
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	w := &Writer{path: path, maxBytes: maxBytes, backups: backups}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() >= maxBytes {
		if err := w.rotateLocked(); err != nil {
			return nil, err
		}
	}
	if w.file == nil {
		if err := w.openLocked(); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func (w *Writer) openLocked() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	if info, err := f.Stat(); err == nil {
		w.size = info.Size()
	}
	w.file = f
	return nil
}

// Write 实现 io.Writer。
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		if err := w.openLocked(); err != nil {
			return 0, err
		}
	}
	if w.size > 0 && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *Writer) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	// 从最老的历史文件开始往前挪；Windows 下 rename 不能覆盖已存在的目标文件，所以先删除目标。
	for i := w.backups; i >= 1; i-- {
		dst := w.backupPath(i)
		if i == w.backups {
			_ = os.Remove(dst)
		} else {
			next := w.backupPath(i + 1)
			_ = os.Remove(next)
			if err := os.Rename(dst, next); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("轮转日志 %s: %w", dst, err)
			}
		}
	}
	if w.backups > 0 {
		_ = os.Remove(w.backupPath(1))
		if err := os.Rename(w.path, w.backupPath(1)); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("轮转日志 %s: %w", w.path, err)
		}
	} else {
		_ = os.Remove(w.path)
	}
	w.size = 0
	return w.openLocked()
}

func (w *Writer) backupPath(i int) string {
	return fmt.Sprintf("%s.%d", w.path, i)
}

// Close 关闭当前日志文件。
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}
