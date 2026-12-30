package logrotate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriterRotatesAndKeepsBackups(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "musicnet.log")
	w, err := New(path, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	// 写入 5 行，每行 40 字节，应产生 2 次轮转（当前文件 + 2 份历史）。
	for i := 0; i < 5; i++ {
		if _, err := w.Write([]byte(strings.Repeat(string(rune('a'+i)), 40) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	cur, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cur) == 0 || len(cur) > 100 {
		t.Fatalf("当前日志大小异常: %d", len(cur))
	}
	for i := 1; i <= 2; i++ {
		backup := path + "." + string(rune('0'+i))
		info, err := os.Stat(backup)
		if err != nil {
			t.Fatalf("缺少历史日志 %s: %v", backup, err)
		}
		if info.Size() > 100 {
			t.Fatalf("历史日志 %s 超过上限: %d", backup, info.Size())
		}
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("不应保留超过上限的历史日志")
	}
}

func TestWriterRotatesOversizedExistingOnStart(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "musicnet.log")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 120)), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := New(path, 100, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("启动时应轮转旧日志，当前大小 %v err=%v", info, err)
	}
	if info, err := os.Stat(path + ".1"); err != nil || info.Size() != 120 {
		t.Fatalf("历史日志未保留完整: %v %v", info, err)
	}
}
