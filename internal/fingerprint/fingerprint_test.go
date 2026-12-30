package fingerprint

import (
	"encoding/binary"
	"math"
	"testing"
)

func synthPCM(pattern []float64, amp float64) []byte {
	const sr = 8000
	total := len(pattern) * 2000
	buf := make([]byte, total*2)
	for i := 0; i < total; i++ {
		frame := i / 2000
		a := amp * pattern[frame]
		v := int16(a * math.Sin(2*math.Pi*220*float64(i)/sr) * 32767)
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(v))
	}
	return buf
}

func TestFromPCMAndSimilar(t *testing.T) {
	pattern := make([]float64, 70)
	for i := range pattern {
		pattern[i] = 0.25 + 0.75*math.Abs(math.Sin(float64(i)*0.37))
	}
	other := make([]float64, 70)
	for i := range other {
		other[i] = 0.25 + 0.75*math.Abs(math.Cos(float64(i)*1.13))
	}
	a := FromPCM(synthPCM(pattern, 1.0))
	b := FromPCM(synthPCM(pattern, 0.6)) // 不同音量、同一包络应识别为同一录音
	c := FromPCM(synthPCM(other, 1.0))
	if a == "" || b == "" || c == "" {
		t.Fatalf("fingerprints should not be empty: %q %q %q", a, b, c)
	}
	if !Similar(a, b) {
		t.Fatalf("same pattern with different amplitude should be similar: %s vs %s", a, b)
	}
	if Similar(a, c) {
		t.Fatalf("different patterns should not be similar: %s vs %s", a, c)
	}
	if FromPCM(make([]byte, 100)) != "" {
		t.Fatal("too-short PCM should yield empty fingerprint")
	}
}
