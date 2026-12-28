package hls

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServer_ServesM3U8WithCorrectHeaders(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "stream.m3u8"), []byte("#EXTM3U\n"), 0644)

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/stream.m3u8", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/vnd.apple.mpegurl" {
		t.Errorf("expected m3u8 content type, got %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("expected no-cache for m3u8, got %q", cc)
	}
	if cors := w.Header().Get("Access-Control-Allow-Origin"); cors != "*" {
		t.Errorf("expected CORS *, got %q", cors)
	}
}

func TestServer_ServesTSWithCorrectHeaders(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "segment_0.ts"), []byte("fake-ts-data"), 0644)

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/segment_0.ts", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "video/mp2t" {
		t.Errorf("expected video/mp2t, got %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "max-age=3600" {
		t.Errorf("expected max-age=3600 for .ts, got %q", cc)
	}
	if cors := w.Header().Get("Access-Control-Allow-Origin"); cors != "*" {
		t.Errorf("expected CORS *, got %q", cors)
	}
}

func TestServer_Returns404ForMissingFile(t *testing.T) {
	dir := t.TempDir()

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/nonexistent.m3u8", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", w.Code)
	}
}

func TestServer_BlocksPathTraversal(t *testing.T) {
	dir := t.TempDir()

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/../../../etc/passwd", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code == http.StatusOK {
		t.Fatal("path traversal should not return 200")
	}
}

func TestServer_CORSPreflight(t *testing.T) {
	dir := t.TempDir()

	srv := NewServer(dir)
	req := httptest.NewRequest("OPTIONS", "/stream.m3u8", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Fatalf("expected 204 for OPTIONS, got %d", w.Code)
	}
	if cors := w.Header().Get("Access-Control-Allow-Origin"); cors != "*" {
		t.Errorf("expected CORS *, got %q", cors)
	}
}

func TestServer_OnlyServesAllowedExtensions(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secrets"), 0644)

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/secret.txt", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("should reject non-HLS files, got %d", w.Code)
	}
}

func TestServer_ViewerCount(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "stream.m3u8"), []byte("#EXTM3U\n"), 0644)
	srv := NewServer(dir)

	if srv.ViewerCount() != 0 {
		t.Fatalf("initial viewer count should be 0, got %d", srv.ViewerCount())
	}

	req := httptest.NewRequest("GET", "/stream.m3u8", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	if srv.ViewerCount() != 1 {
		t.Fatalf("viewer count should be 1 after playlist request, got %d", srv.ViewerCount())
	}
}

func TestServer_ServesM4SWithCorrectHeaders(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "segment_0.m4s"), []byte("fake-fmp4-data"), 0644)

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/segment_0.m4s", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("expected video/mp4, got %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "max-age=3600" {
		t.Errorf("expected max-age=3600, got %q", cc)
	}
}

func TestServer_ServesInitMP4(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "init.mp4"), []byte("fake-init"), 0644)

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/init.mp4", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("expected video/mp4, got %q", ct)
	}
}

func TestServer_BlockingPlaylist_ImmediateReturn(t *testing.T) {
	dir := t.TempDir()
	// Playlist already has msn=0 with 1 segment
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXTINF:0.5,\nsegment_0.m4s\n"
	os.WriteFile(filepath.Join(dir, "stream.m3u8"), []byte(playlist), 0644)

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/stream.m3u8?_HLS_msn=0", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestServer_BlockingPlaylist_TimeoutReturns200(t *testing.T) {
	dir := t.TempDir()
	// Playlist has msn=0 but client wants msn=99
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXTINF:0.5,\nsegment_0.m4s\n"
	os.WriteFile(filepath.Join(dir, "stream.m3u8"), []byte(playlist), 0644)

	srv := NewServer(dir)
	srv.blockTimeout = 200 * time.Millisecond
	req := httptest.NewRequest("GET", "/stream.m3u8?_HLS_msn=99", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	// Should still return 200 with whatever playlist is current
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestServer_BlockingPlaylist_WaitsForUpdate(t *testing.T) {
	dir := t.TempDir()
	// Playlist has msn=0
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXTINF:0.5,\nsegment_0.m4s\n"
	os.WriteFile(filepath.Join(dir, "stream.m3u8"), []byte(playlist), 0644)

	srv := NewServer(dir)
	srv.blockTimeout = 2 * time.Second

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest("GET", "/stream.m3u8?_HLS_msn=1", nil)
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, req)
		done <- w
	}()

	// Simulate FFmpeg writing an updated playlist after 100ms
	time.Sleep(100 * time.Millisecond)
	updated := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXTINF:0.5,\nsegment_0.m4s\n" +
		"#EXTINF:0.5,\nsegment_1.m4s\n"
	path := filepath.Join(dir, "stream.m3u8")
	if err := os.WriteFile(path+".tmp", []byte(updated), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}

	select {
	case w := <-done:
		if w.Code != http.StatusOK || w.Body.String() != updated {
			t.Fatalf("expected updated playlist, got %d %s", w.Code, w.Body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("blocking playlist timed out")
	}
}

// FFmpeg publishes playlists by replacing the file. A reader holding the
// old file open can prevent that on Windows or serve stale bytes on Unix.
func TestPlaylistCanBeReplacedDuringResponse(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stream.m3u8")
	if err := os.WriteFile(path, []byte("#EXTM3U\nold.ts\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".tmp", []byte("#EXTM3U\nnew.ts\n"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(dir)
	w := &onWrite{ResponseRecorder: httptest.NewRecorder(), check: func() {
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Errorf("blocked playlist publication: %v", err)
		}
	}}
	srv.ServeHTTP(w, httptest.NewRequest("GET", "/stream.m3u8", nil))
	if !strings.Contains(w.Body.String(), "old.ts") {
		t.Fatal("response was not a consistent snapshot")
	}
}

type onWrite struct {
	*httptest.ResponseRecorder
	check func()
}

func (w *onWrite) WriteHeader(status int) {
	w.check()
	w.ResponseRecorder.WriteHeader(status)
}

func TestActiveDownloadUsesJanitorName(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "segment_0.ts"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(dir)
	w := &onWrite{ResponseRecorder: httptest.NewRecorder(), check: func() {
		if !srv.IsSegmentActive("segment_0.ts") {
			t.Error("janitor cannot see download")
		}
	}}
	srv.ServeHTTP(w, httptest.NewRequest("GET", "/segment_0.ts", nil))
	if w.Code != 200 || srv.IsSegmentActive("segment_0.ts") {
		t.Fatal("request failed or leaked active segment")
	}
}

func TestBlockingPlaylistStopsOnDisconnect(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "stream.m3u8"), []byte("#EXTM3U\nold.ts\n"), 0600); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(dir)
	srv.blockTimeout = time.Second
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	srv.ServeHTTP(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/stream.m3u8?_HLS_msn=2", nil))
	if time.Since(start) > 500*time.Millisecond {
		t.Error("continued polling for a disconnected client")
	}
}

func TestServer_ServesPlayerPage(t *testing.T) {
	dir := t.TempDir()

	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if ct != "text/html; charset=utf-8" {
		t.Errorf("expected text/html content type, got %q", ct)
	}
	body := w.Body.String()
	if !strings.Contains(body, "hls.js") {
		t.Error("player page should reference hls.js")
	}
	if !strings.Contains(body, "stream.m3u8") {
		t.Error("player page should reference stream.m3u8")
	}
}

func TestServer_PlayerPage_LLHLSConfig(t *testing.T) {
	dir := t.TempDir()
	srv := NewServer(dir)
	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)

	body := w.Body.String()
	if !strings.Contains(body, "maxLiveSyncPlaybackRate") {
		t.Error("player should configure maxLiveSyncPlaybackRate for catchup")
	}
	if !strings.Contains(body, "backBufferLength") {
		t.Error("player should configure backBufferLength")
	}
	if !strings.Contains(body, "liveMaxLatencyDurationCount") {
		t.Error("player should configure liveMaxLatencyDurationCount")
	}
}

// /stream.mp4 spawns one FFmpeg process per request, and anyone who can see
// the stream URL can request it — in VRChat that's everyone in the instance.
// It must turn viewers away once 20 are connected, before spawning anything,
// so a hostile viewer can't exhaust the streamer's PC with connections.
func TestServer_MP4ViewerLimit(t *testing.T) {
	srv := NewServer(t.TempDir())
	// A missing binary makes any spawn attempt fail with 500, which tells it
	// apart from the limit's 503 (returned before spawning).
	srv.SetMP4Support(filepath.Join(t.TempDir(), "no-such-ffmpeg.exe"), 8080)

	if got := cap(srv.mp4Slots); got != 20 {
		t.Fatalf("MP4 viewer limit = %d, want 20", got)
	}
	for i := 0; i < cap(srv.mp4Slots); i++ {
		srv.mp4Slots <- struct{}{} // 20 viewers connected
	}

	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/stream.mp4", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("21st MP4 viewer got %d, want 503 before any FFmpeg spawn", rec.Code)
	}

	<-srv.mp4Slots // one viewer leaves
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/stream.mp4", nil))
	if rec.Code == http.StatusServiceUnavailable {
		t.Fatal("a freed MP4 slot couldn't be reused")
	}
	if got, want := len(srv.mp4Slots), cap(srv.mp4Slots)-1; got != want {
		t.Errorf("%d slots in use after the request ended, want %d — slot leaked", got, want)
	}
}
