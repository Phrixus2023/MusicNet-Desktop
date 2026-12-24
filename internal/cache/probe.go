package cache

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/dhowden/tag"
)

// probeAudio 尽量从音频文件读取标签（标题/歌手/专辑）并估算时长（秒）。
// 标签缺失时退回文件名解析（“歌手 - 歌名”）；任何解析失败都返回可用的空字段而不阻塞扫描。
func probeAudio(path, ext string, size int64) (title, artist, album string, duration int) {
	if f, err := os.Open(path); err == nil {
		if md, terr := tag.ReadFrom(f); terr == nil && md != nil {
			title = cleanTag(md.Title())
			artist = cleanTag(md.Artist())
			album = cleanTag(md.Album())
		}
		_ = f.Close()
	}
	fbTitle, fbArtist := parseAudioFileName(path)
	if title == "" {
		title = fbTitle
	}
	if artist == "" {
		artist = fbArtist
	}
	switch strings.ToLower(ext) {
	case "mp3":
		duration = mp3Duration(path, size)
	case "flac":
		duration = flacDuration(path)
	case "m4a", "m4b", "mp4":
		duration = mp4Duration(path, size)
	case "ogg", "opus":
		duration = oggDuration(path, size)
	case "wav":
		duration = wavDuration(path)
	}
	if duration < 0 || duration > 24*3600 {
		duration = 0
	}
	return title, artist, album, duration
}

func cleanTag(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == 0 || r == '\uFEFF' {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// parseAudioFileName 从文件名猜 (歌名, 歌手)：优先按常见的“歌手 - 歌名”拆分，其次去掉前导曲目号。
func parseAudioFileName(path string) (title, artist string) {
	base := strings.TrimSpace(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if base == "" {
		return "", ""
	}
	if i := strings.Index(base, " - "); i > 0 {
		left := trimTrackNo(strings.TrimSpace(base[:i]))
		right := trimTrackNo(strings.TrimSpace(base[i+3:]))
		if right != "" && !isAllDigits(left) {
			return right, left
		}
		if right != "" {
			return right, ""
		}
	}
	return trimTrackNo(base), ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func trimTrackNo(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i > 0 && i < len(s) {
		rest := strings.TrimLeft(s[i:], " ._-、")
		if len(rest) >= 1 && len(s)-len(rest) <= 4 && rest != s[i:] {
			return strings.TrimSpace(rest)
		}
	}
	return s
}

// ---------- MP3 ----------

type mp3Header struct {
	version         int // 1 = MPEG1, 2 = MPEG2, 25 = MPEG2.5
	layer           int // 1..3
	bitrate         int // kbps
	sampleRate      int
	channels        int
	samplesPerFrame int
	frameLen        int
	sideInfo        int
}

var mp3BitrateV1L1 = []int{32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448}
var mp3BitrateV1L2 = []int{32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
var mp3BitrateV2L1 = []int{32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256}
var mp3BitrateV2L2 = []int{8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}

func parseMP3Header(b []byte) (mp3Header, bool) {
	var h mp3Header
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return h, false
	}
	verBits := (b[1] >> 3) & 3
	layerBits := (b[1] >> 1) & 3
	if verBits == 1 || layerBits == 0 {
		return h, false
	}
	switch verBits {
	case 3:
		h.version = 1
	case 2:
		h.version = 2
	case 0:
		h.version = 25
	}
	h.layer = 4 - int(layerBits)
	brIdx := int(b[2] >> 4)
	srIdx := int((b[2] >> 2) & 3)
	if brIdx == 0 || brIdx == 15 || srIdx == 3 {
		return h, false
	}
	switch h.version {
	case 1:
		if h.layer == 1 {
			h.bitrate = mp3BitrateV1L1[brIdx-1]
		} else {
			h.bitrate = mp3BitrateV1L2[brIdx-1]
		}
	case 2:
		if h.layer == 1 {
			h.bitrate = mp3BitrateV2L1[brIdx-1]
		} else {
			h.bitrate = mp3BitrateV2L2[brIdx-1]
		}
	case 25:
		if h.layer == 1 {
			h.bitrate = mp3BitrateV2L1[brIdx-1]
		} else {
			h.bitrate = mp3BitrateV2L2[brIdx-1]
		}
	}
	srBase := []int{44100, 48000, 32000}
	if h.version == 2 {
		srBase = []int{22050, 24000, 16000}
	} else if h.version == 25 {
		srBase = []int{11025, 12000, 8000}
	}
	h.sampleRate = srBase[srIdx]
	padding := int((b[2] >> 1) & 1)
	switch h.layer {
	case 1:
		h.samplesPerFrame = 384
		h.frameLen = (12*h.bitrate*1000/h.sampleRate + padding) * 4
	case 2:
		h.samplesPerFrame = 1152
		h.frameLen = 144*h.bitrate*1000/h.sampleRate + padding
	case 3:
		if h.version == 1 {
			h.samplesPerFrame = 1152
			h.frameLen = 144*h.bitrate*1000/h.sampleRate + padding
		} else {
			h.samplesPerFrame = 576
			h.frameLen = 72*h.bitrate*1000/h.sampleRate + padding
		}
	}
	if b[3]>>6 == 3 {
		h.channels = 1
	} else {
		h.channels = 2
	}
	if h.layer == 3 {
		if h.version == 1 {
			if h.channels == 1 {
				h.sideInfo = 17
			} else {
				h.sideInfo = 32
			}
		} else {
			if h.channels == 1 {
				h.sideInfo = 9
			} else {
				h.sideInfo = 17
			}
		}
	}
	if h.frameLen < 24 {
		return h, false
	}
	return h, true
}

func mp3Duration(path string, size int64) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	var start int64
	head := make([]byte, 10)
	if n, _ := io.ReadFull(f, head); n == 10 && string(head[:3]) == "ID3" {
		sz := int64(head[6]&0x7f)<<21 | int64(head[7]&0x7f)<<14 | int64(head[8]&0x7f)<<7 | int64(head[9]&0x7f)
		start = 10 + sz
		if head[5]&0x10 != 0 {
			start += 10
		}
	}
	if start < 0 || start >= size {
		start = 0
	}
	const probeLen = 256 << 10
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return 0
	}
	buf := make([]byte, probeLen)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	for i := 0; i+4 <= len(buf); i++ {
		if buf[i] != 0xFF || buf[i+1]&0xE0 != 0xE0 {
			continue
		}
		h, ok := parseMP3Header(buf[i : i+4])
		if !ok {
			continue
		}
		// 用下一帧同步字验证，减少把杂数据误判成帧头的概率。
		next := i + h.frameLen
		if next+2 <= len(buf) {
			if buf[next] != 0xFF || buf[next+1]&0xE0 != 0xE0 {
				continue
			}
		}
		if h.layer == 3 {
			frameEnd := i + h.frameLen
			if frameEnd > len(buf) {
				frameEnd = len(buf)
			}
			tags := buf[i:frameEnd]
			off := 4 + h.sideInfo
			if off+12 <= len(tags) && (string(tags[off:off+4]) == "Xing" || string(tags[off:off+4]) == "Info") {
				flags := binary.BigEndian.Uint32(tags[off+4 : off+8])
				if flags&1 != 0 {
					frames := binary.BigEndian.Uint32(tags[off+8 : off+12])
					if frames > 0 {
						return int(math.Round(float64(frames) * float64(h.samplesPerFrame) / float64(h.sampleRate)))
					}
				}
			}
			if 36+18 <= len(tags) && string(tags[36:40]) == "VBRI" {
				frames := binary.BigEndian.Uint32(tags[36+14 : 36+18])
				if frames > 0 {
					return int(math.Round(float64(frames) * float64(h.samplesPerFrame) / float64(h.sampleRate)))
				}
			}
		}
		audioBytes := size - start
		if audioBytes <= 0 || h.bitrate <= 0 {
			return 0
		}
		return int(math.Round(float64(audioBytes*8) / float64(h.bitrate*1000)))
	}
	return 0
}

// ---------- FLAC ----------

func flacDuration(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	pos := bytes.Index(buf, []byte("fLaC"))
	if pos < 0 {
		return 0
	}
	p := pos + 4
	for p+4 <= len(buf) {
		b0 := buf[p]
		typ := b0 & 0x7f
		last := b0&0x80 != 0
		length := int(buf[p+1])<<16 | int(buf[p+2])<<8 | int(buf[p+3])
		body := p + 4
		if body+length > len(buf) {
			return 0
		}
		if typ == 0 && length >= 18 {
			v := binary.BigEndian.Uint64(buf[body+10 : body+18])
			sampleRate := int64(v >> 44)
			totalSamples := int64(v & ((1 << 36) - 1))
			if sampleRate > 0 && totalSamples > 0 {
				return int(math.Round(float64(totalSamples) / float64(sampleRate)))
			}
			return 0
		}
		if last {
			break
		}
		p = body + length
	}
	return 0
}

// ---------- M4A / MP4 ----------

func mp4Duration(path string, size int64) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	const chunk = 2 << 20
	buf := make([]byte, chunk)
	check := func(b []byte) int {
		idx := bytes.Index(b, []byte("mvhd"))
		if idx < 0 || idx+4+32 > len(b) {
			return 0
		}
		p := idx + 4
		ver := b[p]
		var timescale uint32
		var duration uint64
		if ver == 1 {
			timescale = binary.BigEndian.Uint32(b[p+20 : p+24])
			duration = binary.BigEndian.Uint64(b[p+24 : p+32])
		} else {
			timescale = binary.BigEndian.Uint32(b[p+12 : p+16])
			duration = uint64(binary.BigEndian.Uint32(b[p+16 : p+20]))
		}
		if timescale == 0 || duration == 0 {
			return 0
		}
		return int(math.Round(float64(duration) / float64(timescale)))
	}
	n1 := int64(chunk)
	if size < n1 {
		n1 = size
	}
	r1, _ := f.ReadAt(buf[:n1], 0)
	if d := check(buf[:r1]); d > 0 {
		return d
	}
	if size > int64(chunk) {
		n2 := int64(chunk)
		r2, _ := f.ReadAt(buf[:n2], size-n2)
		if d := check(buf[:r2]); d > 0 {
			return d
		}
	}
	return 0
}

// ---------- OGG / Opus ----------

func oggDuration(path string, size int64) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(f, head)
	head = head[:n]
	pos := bytes.Index(head, []byte("OggS"))
	if pos < 0 || pos+27 > len(head) {
		return 0
	}
	segCount := int(head[pos+26])
	payload := pos + 27 + segCount
	if payload >= len(head) {
		return 0
	}
	var sampleRate int
	if bytes.HasPrefix(head[payload:], []byte("\x01vorbis")) && payload+16 <= len(head) {
		sampleRate = int(binary.LittleEndian.Uint32(head[payload+12 : payload+16]))
	} else if bytes.HasPrefix(head[payload:], []byte("OpusHead")) {
		sampleRate = 48000 // Opus granule 固定按 48kHz 计数
	}
	if sampleRate <= 0 {
		return 0
	}
	tailLen := int64(64 << 10)
	if tailLen > size {
		tailLen = size
	}
	tail := make([]byte, tailLen)
	tn, _ := f.ReadAt(tail, size-tailLen)
	tail = tail[:tn]
	for i := len(tail) - 27; i >= 0; i-- {
		if tail[i] != 'O' || tail[i+1] != 'g' || tail[i+2] != 'g' || tail[i+3] != 'S' {
			continue
		}
		granule := int64(binary.LittleEndian.Uint64(tail[i+6 : i+14]))
		if granule > 0 {
			return int(math.Round(float64(granule) / float64(sampleRate)))
		}
	}
	return 0
}

// ---------- WAV ----------

func wavDuration(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	buf := make([]byte, 256<<10)
	n, _ := io.ReadFull(f, buf)
	buf = buf[:n]
	if len(buf) < 12 || string(buf[:4]) != "RIFF" || string(buf[8:12]) != "WAVE" {
		return 0
	}
	var byteRate, dataSize uint32
	for p := 12; p+8 <= len(buf); {
		id := string(buf[p : p+4])
		sz := binary.LittleEndian.Uint32(buf[p+4 : p+8])
		body := p + 8
		if id == "fmt " && body+12 <= len(buf) {
			byteRate = binary.LittleEndian.Uint32(buf[body+8 : body+12])
		} else if id == "data" {
			dataSize = sz
		}
		next := int64(body) + int64(sz)
		if sz == 0xffffffff || next <= int64(p) || next > int64(len(buf)) {
			break
		}
		p = int(next)
	}
	if byteRate > 0 && dataSize > 0 && dataSize != 0xffffffff {
		return int(math.Round(float64(dataSize) / float64(byteRate)))
	}
	return 0
}
