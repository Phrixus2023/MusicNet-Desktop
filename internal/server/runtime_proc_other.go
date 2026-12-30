//go:build !windows

package server

import (
	"os"
	"strconv"
	"strings"
)

func processMemoryBytes() (rss int64, commit int64) {
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return 0, 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return 0, 0
	}
	size, _ := strconv.ParseInt(fields[0], 10, 64)
	resident, _ := strconv.ParseInt(fields[1], 10, 64)
	page := int64(os.Getpagesize())
	return resident * page, size * page
}

func processCPUSeconds() float64 {
	raw, err := os.ReadFile("/proc/self/stat")
	if err != nil {
		return 0
	}
	// 进程名可能包含空格，从最后一个 ')' 之后开始取字段。
	s := string(raw)
	i := strings.LastIndex(s, ")")
	if i < 0 || i+2 >= len(s) {
		return 0
	}
	fields := strings.Fields(s[i+2:])
	// 第 14/15 个字段是 utime/stime，对应切分后下标 11/12。
	if len(fields) < 13 {
		return 0
	}
	utime, _ := strconv.ParseFloat(fields[11], 64)
	stime, _ := strconv.ParseFloat(fields[12], 64)
	return (utime + stime) / 100
}
