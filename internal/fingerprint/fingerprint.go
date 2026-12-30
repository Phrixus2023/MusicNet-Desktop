// Package fingerprint 提供轻量级音频能量指纹：通过外部 ffmpeg 解码前 24 秒为 8kHz 单声道 PCM，
// 按 0.25 秒一帧计算 64 帧能量包络并做归一化量化。
//
// 同一录音在不同码率/编码/平台之间解码后的能量包络高度相关，可用于跨音源同曲识别；
// 未安装 ffmpeg 时返回错误，由调用方静默跳过（不影响播放与缓存）。
package fingerprint

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	frames       = 64
	sampleRate   = 8000
	frameSamples = 2000 // 0.25s
	prefix       = "e1"
)

// Available 返回当前机器是否能找到 ffmpeg。
func Available() bool {
	_, err := exec.LookPath("ffmpeg")
	return err == nil
}

// ComputeBytes 把音频字节写入临时文件后调用 ffmpeg 计算指纹（避免依赖容器可管道解码）。
func ComputeBytes(data []byte, ext string) (string, error) {
	if len(data) == 0 {
		return "", errors.New("音频数据为空")
	}
	ext = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ext)), ".")
	if ext == "" {
		ext = "mp3"
	}
	tmp, err := os.CreateTemp("", "musicnet-fp-*."+ext)
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	return ComputeFile(name)
}

// ComputeFile 调用 ffmpeg 解码音频并生成指纹字符串。
func ComputeFile(path string) (string, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", errors.New("未找到 ffmpeg，跳过音频指纹")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-v", "error", "-nostdin", "-i", path,
		"-t", "24", "-ac", "1", "-ar", fmt.Sprintf("%d", sampleRate), "-f", "s16le", "pipe:1")
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", errors.New("ffmpeg 提取音频指纹超时")
		}
		return "", fmt.Errorf("ffmpeg 提取音频失败: %v", err)
	}
	return FromPCM(out.Bytes()), nil
}

// FromPCM 从 16-bit 小端单声道 8kHz PCM 计算指纹；样本不足时返回空字符串。
func FromPCM(pcm []byte) string {
	n := len(pcm) / 2
	if n < frameSamples*6 {
		return ""
	}
	samples := make([]float64, n)
	for i := 0; i < n; i++ {
		v := int16(binary.LittleEndian.Uint16(pcm[i*2:]))
		samples[i] = float64(v) / 32768
	}
	nf := n / frameSamples
	energy := make([]float64, nf)
	maxE := 0.0
	for i := 0; i < nf; i++ {
		sum := 0.0
		base := i * frameSamples
		for j := 0; j < frameSamples; j++ {
			s := samples[base+j]
			sum += s * s
		}
		rms := math.Sqrt(sum / float64(frameSamples))
		energy[i] = rms
		if rms > maxE {
			maxE = rms
		}
	}
	if maxE < 1e-5 {
		return ""
	}
	// 跳过前奏静音：从能量达到峰值 12% 的第一帧开始取 64 帧。
	start := 0
	for i, e := range energy {
		if e >= maxE*0.12 {
			start = i
			break
		}
	}
	vec := make([]float64, frames)
	for i := 0; i < frames; i++ {
		idx := start + i
		if idx >= len(energy) {
			idx = len(energy) - 1
		}
		vec[i] = math.Log(energy[idx] + 1e-6)
	}
	mean := 0.0
	for _, v := range vec {
		mean += v
	}
	mean /= float64(frames)
	std := 0.0
	for _, v := range vec {
		d := v - mean
		std += d * d
	}
	std = math.Sqrt(std / float64(frames))
	if std < 1e-6 {
		return ""
	}
	raw := make([]byte, frames)
	for i, v := range vec {
		z := math.Round((v - mean) / std * 32)
		if z > 127 {
			z = 127
		}
		if z < -127 {
			z = -127
		}
		raw[i] = byte(int8(z))
	}
	return prefix + hex.EncodeToString(raw)
}

func decode(s string) ([]float64, bool) {
	if !strings.HasPrefix(s, prefix) {
		return nil, false
	}
	raw, err := hex.DecodeString(s[len(prefix):])
	if err != nil || len(raw) != frames {
		return nil, false
	}
	v := make([]float64, frames)
	for i, b := range raw {
		v[i] = float64(int8(b))
	}
	return v, true
}

// Similar 判断两个指纹是否指向同一录音（允许 ±2 帧对齐偏移，归一化包络相关系数 ≥ 0.90）。
func Similar(a, b string) bool {
	va, ok1 := decode(a)
	vb, ok2 := decode(b)
	if !ok1 || !ok2 {
		return false
	}
	best := -1.0
	for shift := -2; shift <= 2; shift++ {
		var sumA, sumB, sumAB, sumAA, sumBB float64
		n := 0
		for i := 0; i < frames; i++ {
			j := i + shift
			if j < 0 || j >= frames {
				continue
			}
			x, y := va[i], vb[j]
			sumA += x
			sumB += y
			sumAB += x * y
			sumAA += x * x
			sumBB += y * y
			n++
		}
		if n < frames-8 {
			continue
		}
		num := float64(n)*sumAB - sumA*sumB
		den := math.Sqrt((float64(n)*sumAA - sumA*sumA) * (float64(n)*sumBB - sumB*sumB))
		if den <= 1e-9 {
			continue
		}
		if c := num / den; c > best {
			best = c
		}
	}
	return best >= 0.90
}

// TempExtOf 返回规范化的小写后缀（无点）。
func TempExtOf(path string) string {
	return strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
}
