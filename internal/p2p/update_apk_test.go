package p2p

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"musicnet/internal/cache"
	"musicnet/internal/discovery"
	"yaocore/node/identity"
)

func TestAndroidAPKVersion(t *testing.T) {
	cases := map[string]string{
		"MusicNet-Android-v0.1.97.apk":                     "0.1.97",
		"musicnet-android-v0.1.96.apk":                     "0.1.96",
		"MusicNet-Android-v1.2.3-beta.apk":                 "",
		"app-debug.apk":                                    "",
		"other-app.apk":                                    "",
		"MusicNet-Desktop-v0.1.93-windows-amd64-Setup.exe": "",
	}
	for name, want := range cases {
		if got := androidAPKVersion(name); got != want {
			t.Errorf("androidAPKVersion(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSharedAndroidSourceDoesNotScanDataDir(t *testing.T) {
	dataDir := t.TempDir()
	updatesDir := filepath.Join(dataDir, "updates")
	publish := filepath.Join(updatesDir, "publish")
	if err := os.MkdirAll(publish, 0o755); err != nil {
		t.Fatal(err)
	}
	oldAPK := filepath.Join(publish, "MusicNet-Android-v0.1.96.apk")
	if err := os.WriteFile(oldAPK, []byte("old-apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(updatesDir, "MusicNet-Android-v0.1.97.apk"), []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSICNET_UPDATE_ANDROID", "")
	s := &Service{cfg: Config{DataDir: dataDir}}
	if gotPath, gotVer := s.sharedAndroidSource(nil); gotPath != "" || gotVer != "" {
		t.Fatalf("should not scan data dir, got (%q, %q)", gotPath, gotVer)
	}

	// 已登记的共享状态可以沿用（不依赖目录扫描）。
	shared := filepath.Join(updatesDir, "shared-old.apk")
	if err := os.WriteFile(shared, []byte("old-shared"), 0o600); err != nil {
		t.Fatal(err)
	}
	prev := &UpdateArtifact{Version: "0.1.95", FileName: "shared-old.apk", Path: shared}
	if gotPath, gotVer := s.sharedAndroidSource(prev); gotPath != shared || gotVer != "0.1.95" {
		t.Fatalf("sharedAndroidSource(prev) = (%q, %q), want (%q, %q)", gotPath, gotVer, shared, "0.1.95")
	}

	// 显式指定的更新版本优先于旧共享状态。
	explicit := filepath.Join(t.TempDir(), "MusicNet-Android-v0.1.98.apk")
	if err := os.WriteFile(explicit, []byte("new-apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSICNET_UPDATE_ANDROID", explicit)
	if gotPath, gotVer := s.sharedAndroidSource(prev); gotPath != explicit || gotVer != "0.1.98" {
		t.Fatalf("sharedAndroidSource(env) = (%q, %q), want (%q, %q)", gotPath, gotVer, explicit, "0.1.98")
	}
}

func TestRemoveOldSharedAndroidOnlyTouchesRegisteredFile(t *testing.T) {
	dataDir := t.TempDir()
	updatesDir := filepath.Join(dataDir, "updates")
	publish := filepath.Join(updatesDir, "publish")
	for _, d := range []string{updatesDir, publish} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	keep := filepath.Join(updatesDir, "musicnet-android-0.1.97.apk")
	oldShared := filepath.Join(updatesDir, "musicnet-android-0.1.96.apk")
	oldPublish := filepath.Join(publish, "MusicNet-Android-v0.1.95.apk")
	for _, f := range []string{keep, oldShared, oldPublish} {
		if err := os.WriteFile(f, []byte("apk"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{cfg: Config{DataDir: dataDir}}
	s.removeOldSharedAndroid(&UpdateArtifact{Version: "0.1.96", Path: oldShared}, keep)
	s.removeOldSharedAndroid(&UpdateArtifact{Version: "0.1.95", Path: oldPublish}, keep)
	if _, err := os.Stat(oldShared); !os.IsNotExist(err) {
		t.Fatalf("old shared APK should be removed: %v", err)
	}
	for _, f := range []string{keep, oldPublish} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("file should be kept: %s (%v)", f, err)
		}
	}
}

func TestCleanupUpdateDownloadsKeepsLatestOfEachPlatform(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "musicnet-0.1.95-Setup.exe")
	oldExe := filepath.Join(dir, "musicnet-0.1.94-Setup.exe")
	newAPK := filepath.Join(dir, "musicnet-android-0.1.98.apk")
	oldAPK := filepath.Join(dir, "musicnet-android-0.1.97.apk")
	tmp := filepath.Join(dir, "musicnet-0.1.95-Setup.exe.part")
	meta := tmp + ".meta"
	for _, f := range []string{exe, oldExe, newAPK, oldAPK, tmp, meta} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	_ = os.Chtimes(oldAPK, now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(newAPK, now, now)

	cleanupUpdateDownloads(dir, "musicnet-0.1.95-Setup.exe", "windows", filepath.Base(tmp), filepath.Base(meta))
	for _, f := range []string{exe, newAPK, tmp, meta} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("file should be kept: %s (%v)", f, err)
		}
	}
	for _, f := range []string{oldExe, oldAPK} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("older package should be removed: %s", f)
		}
	}

	// 下载完成时清理临时文件，当前桌面包和最新 APK 仍各保留一份。
	cleanupUpdateDownloads(dir, "musicnet-0.1.95-Setup.exe", "windows")
	for _, f := range []string{exe, newAPK} {
		if _, err := os.Stat(f); err != nil {
			t.Fatalf("completed package should be kept: %s (%v)", f, err)
		}
	}
	for _, f := range []string{tmp, meta} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatalf("temp file should be removed: %s", f)
		}
	}
}

func TestValidUpdateArtifactAndManifestWithAndroid(t *testing.T) {
	art := &UpdateArtifact{
		Version: "0.1.97", FileName: "musicnet-android-0.1.97.apk", Size: 7, Hash: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Parts: []UpdatePart{{Hash: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789", Size: 7}},
	}
	if err := validUpdateArtifact(art); err != nil {
		t.Fatalf("valid artifact: %v", err)
	}
	bad := *art
	bad.Size = 8
	if err := validUpdateArtifact(&bad); err == nil {
		t.Fatal("expected size mismatch error")
	}
	mf := &UpdateManifest{
		Version: "0.1.94", Node: "peer", FileName: "musicnet-0.1.94-Setup.exe", Size: 10,
		Hash:    "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Parts:   []UpdatePart{{Hash: "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789", Size: 10}},
		Android: art,
	}
	if err := validUpdateManifest("peer", mf); err != nil {
		t.Fatalf("valid manifest with android: %v", err)
	}
}

func newUpdateTestService(t *testing.T, name, ver string) *Service {
	t.Helper()
	id, err := identity.Generate()
	if err != nil {
		t.Fatalf("identity: %v", err)
	}
	store, err := cache.Open(t.TempDir(), id.NodeIDHex())
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	svc, err := New(Config{
		Dir: t.TempDir(), DataDir: t.TempDir(), Store: store,
		Name: name, DisableMDNS: true, Version: ver,
	}, id)
	if err != nil {
		t.Fatalf("p2p.New: %v", err)
	}
	t.Cleanup(svc.Stop)
	return svc
}

func TestUpdateShareIncludesLatestAndroidEndToEnd(t *testing.T) {
	srcDir := t.TempDir()
	setup := filepath.Join(srcDir, "MusicNet-Desktop-v9.9.9-windows-amd64-Setup.exe")
	apk := filepath.Join(srcDir, "MusicNet-Android-v0.1.97.apk")
	apkData := []byte("fake-android-apk-binary-data")
	if err := os.WriteFile(setup, []byte("fake-setup-binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(apk, apkData, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSICNET_UPDATE_INSTALLER", setup)
	t.Setenv("MUSICNET_UPDATE_ANDROID", apk)
	waitShared := func(svc *Service) UpdateStatus {
		deadline := time.Now().Add(8 * time.Second)
		var st UpdateStatus
		for time.Now().Before(deadline) {
			st = svc.UpdateStatus()
			if st.Local != nil && !st.Publishing {
				return st
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("auto share not finished: local=%+v publishing=%v err=%s", st.Local, st.Publishing, st.PublishError)
		return st
	}

	svcA := newUpdateTestService(t, "NodeA", "9.9.9")
	stA := waitShared(svcA)
	if stA.Local == nil || stA.Local.Android == nil || stA.Local.Android.Version != "0.1.97" {
		t.Fatalf("local shared android missing: %+v", stA.Local)
	}

	// 节点 B 启动时没有显式安卓包，只共享桌面版；下载到安卓版后应自动加入本机共享。
	os.Unsetenv("MUSICNET_UPDATE_ANDROID")
	svcB := newUpdateTestService(t, "NodeB", "9.9.9")
	stB := waitShared(svcB)
	if stB.Local == nil || stB.Local.Android != nil {
		t.Fatalf("NodeB should not share android before download: %+v", stB.Local)
	}

	srv := discovery.NewServer(discovery.Options{TTL: time.Minute})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	svcA.discoveryCycle(ctx, ts.URL)
	svcB.discoveryCycle(ctx, ts.URL)
	svcA.discoveryCycle(ctx, ts.URL)
	waitPeerID := func(svc *Service, want string) {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			for _, p := range svc.Peers() {
				if p.ID == want {
					return
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("peer %s not discovered; peers=%+v", want, svc.Peers())
	}
	waitPeerID(svcB, svcA.NodeID())
	// 桌面节点同时按新协议发布独立安卓平台清单，供 Android 节点/新客户端通过 :android 指针直接读取。
	amf, err := svcB.fetchAndroidPlatformManifest(svcA.NodeID(), true)
	if err != nil {
		t.Fatalf("fetch platform android manifest: %v", err)
	}
	if amf.Platform != "android" || amf.Version != "0.1.97" || amf.FileName != "musicnet-android-0.1.97.apk" {
		t.Fatalf("platform android manifest = %+v", amf)
	}

	av, err := svcB.CheckUpdate()
	if err != nil {
		t.Fatalf("check update: %v", err)
	}
	if av != nil {
		t.Fatalf("desktop is current, available = %+v, want nil", av)
	}
	st := svcB.UpdateStatus()
	rawStatus, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("marshal update status: %v", err)
	}
	if strings.Contains(string(rawStatus), "android_available") || strings.Contains(string(rawStatus), "安卓版") {
		t.Fatalf("desktop update status json should not expose android: %s", rawStatus)
	}
	// 安卓共享包由后台静默同步：发现节点时即触发，不影响桌面版检查结果，也不需要用户确认。
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		st = svcB.UpdateStatus()
		if st.AndroidAvailable != nil && st.AndroidAvailable.Version == "0.1.97" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.AndroidAvailable == nil || st.AndroidAvailable.Version != "0.1.97" {
		t.Fatalf("android available missing: %+v", st.AndroidAvailable)
	}
	sum := sha256.Sum256(apkData)
	if st.AndroidAvailable.Hash != hex.EncodeToString(sum[:]) || st.AndroidAvailable.Size != int64(len(apkData)) {
		t.Fatalf("android artifact mismatch: %+v", st.AndroidAvailable)
	}
	// 后台同步发现更新安卓版后应自动下载，无需用户确认或显式点击下载。
	deadline = time.Now().Add(20 * time.Second)
	var task *UpdateTask
	for time.Now().Before(deadline) {
		st = svcB.UpdateStatus()
		task = st.Task
		if task != nil && (task.State == "ready" || task.State == "error") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if task == nil || task.State != "ready" || task.Kind != "android" {
		t.Fatalf("android download task = %+v", task)
	}
	got, err := os.ReadFile(task.Path)
	if err != nil {
		t.Fatalf("read downloaded apk: %v", err)
	}
	if string(got) != string(apkData) {
		t.Fatalf("downloaded apk content mismatch: %q", got)
	}
	if !strings.HasSuffix(task.Path, ".apk") {
		t.Fatalf("android task path = %q, want .apk", task.Path)
	}
	if err := svcB.PrepareInstallUpdate(); err == nil {
		t.Fatal("android package must not be installable as desktop update")
	}
	// 下载完成并把安卓版加入本机共享；不扫描目录，只登记这份已下载的包。
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		st = svcB.UpdateStatus()
		if st.Local != nil && st.Local.Android != nil && st.Local.Android.Version == "0.1.97" && !st.Publishing {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if st.Local == nil || st.Local.Android == nil || st.Local.Android.Version != "0.1.97" {
		t.Fatalf("downloaded android should join local share: %+v", st.Local)
	}
	if !strings.EqualFold(st.Local.Android.Hash, st.AndroidAvailable.Hash) {
		t.Fatalf("shared android hash mismatch: local=%+v available=%+v", st.Local.Android, st.AndroidAvailable)
	}
	sharedPath := filepath.Join(svcB.cfg.DataDir, "updates", st.Local.Android.FileName)
	sharedData, err := os.ReadFile(sharedPath)
	if err != nil {
		t.Fatalf("read shared apk: %v", err)
	}
	if string(sharedData) != string(apkData) {
		t.Fatalf("shared apk content mismatch: %q", sharedData)
	}
	// 已共享同版本同哈希后，再次后台同步不应重复下载安卓包。
	downloadsBefore := len(st.Downloads)
	svcB.syncSharedAndroidPackage()
	time.Sleep(200 * time.Millisecond)
	st = svcB.UpdateStatus()
	if len(st.Downloads) != downloadsBefore {
		t.Fatalf("unexpected duplicate android auto download: before=%d after=%d", downloadsBefore, len(st.Downloads))
	}
	if st.Task != nil && (st.Task.State == "preparing" || st.Task.State == "downloading" || st.Task.State == "verifying") {
		t.Fatalf("unexpected android task restarted: %+v", st.Task)
	}
}

// TestAndroidPlatformOnlySharedPackageDownload 验证 Android 节点只发布独立 :android 平台清单时，
// 桌面端能后台发现、下载并校验 APK；复现旧版“清单发现到了但下载说版本不符”的问题。
func TestAndroidPlatformOnlySharedPackageDownload(t *testing.T) {
	srcDir := t.TempDir()
	setup := filepath.Join(srcDir, "MusicNet-Desktop-v9.9.9-windows-amd64-Setup.exe")
	if err := os.WriteFile(setup, []byte("fake-setup-binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUSICNET_UPDATE_INSTALLER", setup)
	t.Setenv("MUSICNET_UPDATE_ANDROID", "")
	waitShared := func(svc *Service) UpdateStatus {
		deadline := time.Now().Add(8 * time.Second)
		var st UpdateStatus
		for time.Now().Before(deadline) {
			st = svc.UpdateStatus()
			if st.Local != nil && !st.Publishing {
				return st
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("auto share not finished: %+v", st)
		return st
	}
	phone := newUpdateTestService(t, "PhoneNode", "9.9.9")
	st := waitShared(phone)
	if st.Local == nil || st.Local.Android != nil {
		t.Fatalf("phone desktop share should not carry nested android: %+v", st.Local)
	}
	apkData := []byte("platform-only-android-apk-binary")
	apkSum := sha256.Sum256(apkData)
	apkHash := hex.EncodeToString(apkSum[:])
	owner := phone.identity.NodeIDHex()
	phone.publishMu.Lock()
	defer phone.publishMu.Unlock()
	pub := &bridgePublisher{s: phone}
	if err := phone.publishBlob(pub, owner, apkHash, "musicnet-android-0.1.99.apk", apkData, manifestTTL, nil); err != nil {
		t.Fatalf("publish apk part: %v", err)
	}
	am := UpdateManifest{
		Version: "0.1.99", Platform: "android", Node: owner,
		FileName: "musicnet-android-0.1.99.apk", Size: int64(len(apkData)), Hash: apkHash,
		PublishedAt: time.Now().UnixMilli(), Parts: []UpdatePart{{Hash: apkHash, Size: int64(len(apkData))}},
	}
	adata, err := json.Marshal(am)
	if err != nil {
		t.Fatal(err)
	}
	asum := sha256.Sum256(adata)
	amHash := hex.EncodeToString(asum[:])
	if err := phone.publishBlob(pub, owner, amHash, "update.json", adata, manifestTTL, nil); err != nil {
		t.Fatalf("publish platform android manifest: %v", err)
	}
	aptr, _ := json.Marshal(catalogPointer{Node: owner, Hash: amHash, Size: int64(len(adata)), UpdatedAt: am.PublishedAt})
	if _, err := pub.Publish(updateKeyFor(owner, "android"), aptr, manifestTTL); err != nil {
		t.Fatalf("publish platform android pointer: %v", err)
	}

	desktop := newUpdateTestService(t, "DesktopNode", "9.9.9")
	waitShared(desktop)
	if _, err := desktop.AddPeerCard(phone.Status().Card); err != nil {
		t.Fatalf("add phone peer: %v", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	var dst UpdateStatus
	for time.Now().Before(deadline) {
		dst = desktop.UpdateStatus()
		if dst.AndroidAvailable != nil && dst.AndroidAvailable.Version == "0.1.99" && dst.Task != nil && (dst.Task.State == "ready" || dst.Task.State == "error") {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if dst.AndroidAvailable == nil || dst.AndroidAvailable.Version != "0.1.99" || dst.AndroidAvailable.Hash != apkHash {
		t.Fatalf("platform android not discovered: %+v", dst.AndroidAvailable)
	}
	if dst.Task == nil || dst.Task.Kind != "android" || dst.Task.State != "ready" {
		t.Fatalf("platform android download task = %+v", dst.Task)
	}
	got, err := os.ReadFile(dst.Task.Path)
	if err != nil {
		t.Fatalf("read downloaded platform apk: %v", err)
	}
	if string(got) != string(apkData) {
		t.Fatalf("downloaded platform apk mismatch: %q", got)
	}
}
