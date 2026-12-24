package model

import "testing"

func TestNormText(t *testing.T) {
	cases := map[string]string{
		" 梯田 - 周杰伦 ":  "梯田周杰伦",
		"Ｈｅｌｌｏ　Ｗｏｒｌｄ": "helloworld",
		"晴天（Live）":    "晴天live",
		"叶惠美":         "叶惠美",
	}
	for in, want := range cases {
		if got := NormText(in); got != want {
			t.Errorf("NormText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSameRecording(t *testing.T) {
	// 同曲不同源：专辑一致 → tier 2
	if g := SameRecording("梯田", "周杰伦", "叶惠美", 222, "梯田", "周杰伦", "叶惠美", 221); g != 2 {
		t.Errorf("same album = %d, want 2", g)
	}
	// 歌名大小写/全角/空格差异 + 多歌手写法
	if g := SameRecording("Tian Tian", "周杰伦/费玉清", "", 200, "ｔｉａｎ　ｔｉａｎ", "费玉清 feat. 周杰伦", "合集", 202); g != 1 {
		t.Errorf("multi artist = %d, want 1", g)
	}
	// 歌手不同（同名翻唱）→ 不匹配
	if g := SameRecording("梯田", "周杰伦", "叶惠美", 222, "梯田", "王珏", "", 222); g != 0 {
		t.Errorf("different artist = %d, want 0", g)
	}
	// 时长差超过容差 → 不匹配
	if g := SameRecording("梯田", "周杰伦", "叶惠美", 222, "梯田", "周杰伦", "叶惠美", 222+RecordingDurationTolerance+1); g != 0 {
		t.Errorf("duration too far = %d, want 0", g)
	}
	// 现场版括号保留 → 不匹配录音室版
	if g := SameRecording("晴天", "周杰伦", "叶惠美", 269, "晴天 (Live)", "周杰伦", "", 269); g != 0 {
		t.Errorf("live version = %d, want 0", g)
	}
	// 时长缺失 → 不匹配（保守）
	if g := SameRecording("晴天", "周杰伦", "叶惠美", 0, "晴天", "周杰伦", "叶惠美", 269); g != 0 {
		t.Errorf("missing duration = %d, want 0", g)
	}
	// 歌手为空 → 不匹配
	if g := SameRecording("晴天", "", "", 269, "晴天", "周杰伦", "叶惠美", 269); g != 0 {
		t.Errorf("empty artist = %d, want 0", g)
	}
}

func TestSameArtistDuration(t *testing.T) {
	// 歌名被罗马音化，但歌手完全一致且时长相同 → 宽松匹配
	if !SameArtistDuration("Lのテーマ", "タニウチヒデキ", 184, "L no Theme", "タニウチヒデキ", 184) {
		t.Error("romanized title with same artist/duration should match")
	}
	// 时长差 1 秒内允许
	if !SameArtistDuration("Lのテーマ", "タニウチヒデキ", 184, "L no Theme", "タニウチヒデキ", 185) {
		t.Error("duration diff 1s should match")
	}
	// 时长差 2 秒 → 不匹配
	if SameArtistDuration("Lのテーマ", "タニウチヒデキ", 184, "L no Theme", "タニウチヒデキ", 186) {
		t.Error("duration diff 2s should not match")
	}
	// 歌手不同 → 不匹配
	if SameArtistDuration("Lのテーマ", "タニウチヒデキ", 184, "L no Theme", "其他人", 184) {
		t.Error("different artist should not match")
	}
	// 歌手包含关系不算完全相同 → 不匹配
	if SameArtistDuration("晴天", "周杰伦", 269, "晴天", "周杰伦翻唱团", 269) {
		t.Error("partial artist overlap should not match")
	}
}

func TestSameTitleDuration(t *testing.T) {
	if !SameTitleDuration("Low of Solipsism", 144, "Low of Solipsism", 144) {
		t.Error("same title and duration should match")
	}
	if SameTitleDuration("Low of Solipsism", 144, "Low of Solipsism", 146) {
		t.Error("duration diff 2s should not match")
	}
	if SameTitleDuration("Low of Solipsism", 144, "Low of Solipsism II", 144) {
		t.Error("different title should not match")
	}
}
