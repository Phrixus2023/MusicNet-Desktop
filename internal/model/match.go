package model

import (
	"strings"
	"unicode"
)

// RecordingDurationTolerance 是跨平台判定「同一录音」允许的时长误差（秒）。
// 同一录音在不同平台的转码/前后静音裁剪通常只差 1~3 秒。
const RecordingDurationTolerance = 5

// NormText 归一化用于跨平台比较的文本：全角转半角、转小写、去掉空白与标点符号。
func NormText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		r = unicode.ToLower(r)
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// artistTokens 把歌手串（如 "周杰伦/费玉清"、"A、B"）拆成归一化后的歌手集合。
func artistTokens(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '/', ',', '，', '、', '&', '＆', ';', '；', '|', '+', '·':
			return true
		}
		return false
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if n := NormText(p); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// artistOverlap 判断两组歌手是否有交集（或一方包含另一方，兼容 "周杰伦 feat. 费玉清" 这类写法）。
func artistOverlap(a, b string) bool {
	ta, tb := artistTokens(a), artistTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	for _, x := range ta {
		for _, y := range tb {
			if x == y {
				return true
			}
			if len([]rune(x)) >= 2 && len([]rune(y)) >= 2 && (strings.Contains(x, y) || strings.Contains(y, x)) {
				return true
			}
		}
	}
	return false
}

// SameRecording 判断两组曲目元数据是否指向同一录音（跨音源同曲）。
// 返回 0 表示不匹配；1 表示基本匹配；2 表示专辑也一致（更可信）。
// 条件：归一化歌名完全相同、至少一位歌手一致、双方都有秒级时长且差值不超过 RecordingDurationTolerance 秒。
// 歌名里的括号内容（如 "(Live)"、"(伴奏)"）不会被剥离，避免把现场版/伴奏误配成录音室版。
func SameRecording(titleA, artistA, albumA string, durA int, titleB, artistB, albumB string, durB int) int {
	na, nb := NormText(titleA), NormText(titleB)
	if na == "" || nb == "" || na != nb {
		return 0
	}
	if !artistOverlap(artistA, artistB) {
		return 0
	}
	if durA <= 0 || durB <= 0 {
		return 0
	}
	d := durA - durB
	if d < 0 {
		d = -d
	}
	if d > RecordingDurationTolerance {
		return 0
	}
	tier := 1
	aa, ab := NormText(albumA), NormText(albumB)
	if aa != "" && ab != "" && len([]rune(aa)) >= 2 && len([]rune(ab)) >= 2 &&
		(aa == ab || strings.Contains(aa, ab) || strings.Contains(ab, aa)) {
		tier = 2
	}
	return tier
}

// artistExactOverlap 判断两组歌手是否存在归一化后完全相同的歌手（不做包含匹配）。
func artistExactOverlap(a, b string) bool {
	ta, tb := artistTokens(a), artistTokens(b)
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	for _, x := range ta {
		for _, y := range tb {
			if x == y {
				return true
			}
		}
	}
	return false
}

// SameArtistDuration 是 SameRecording 的宽松补充：用于跨平台歌名被翻译/罗马音化的场景
// （例如 JOOX 上的 "L no Theme" 对应酷狗的 "Lのテーマ"）。
// 要求双方歌手有归一化后完全相同的项，且时长差不超过 1 秒。
func SameArtistDuration(titleA, artistA string, durA int, titleB, artistB string, durB int) bool {
	if strings.TrimSpace(titleA) == "" || strings.TrimSpace(titleB) == "" {
		return false
	}
	if !artistExactOverlap(artistA, artistB) {
		return false
	}
	if durA <= 0 || durB <= 0 {
		return false
	}
	d := durA - durB
	if d < 0 {
		d = -d
	}
	return d <= 1
}

// SameTitleDuration 判断两边是否为同名且时长几乎相同（差 ≤1 秒）的曲目，不比较歌手。
// 仅用于「同一张专辑内」的跨源匹配：同一张原声带里歌手名常因简繁转换（平野義久/平野义久）
// 或署名方式不同而不一致，此时歌名 + 时长 + 同一专辑已足以确认是同一首。
func SameTitleDuration(titleA string, durA int, titleB string, durB int) bool {
	na, nb := NormText(titleA), NormText(titleB)
	if na == "" || nb == "" || na != nb {
		return false
	}
	if durA <= 0 || durB <= 0 {
		return false
	}
	d := durA - durB
	if d < 0 {
		d = -d
	}
	return d <= 1
}
