package hls

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const playerHTML = `<!DOCTYPE html>
<html>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>VRShare</title>
<style>
*{margin:0;padding:0;box-sizing:border-box}
body{background:#111;display:flex;align-items:center;justify-content:center;height:100vh}
video{max-width:100%;max-height:100vh}
</style>
</head>
<body>
<video id="v" controls autoplay muted></video>
<script src="https://cdn.jsdelivr.net/npm/hls.js@latest"></script>
<script>
var video=document.getElementById("v");
if(Hls.isSupported()){
  var hls=new Hls({liveSyncDurationCount:1,liveMaxLatencyDurationCount:2,lowLatencyMode:true,maxLiveSyncPlaybackRate:1,backBufferLength:0});
  hls.loadSource("/stream.m3u8");
  hls.attachMedia(video);
  hls.on(Hls.Events.MANIFEST_PARSED,function(){video.play()});
}else if(video.canPlayType("application/vnd.apple.mpegurl")){
  video.src="/stream.m3u8";
}
</script>
</body>
</html>`

// maxMP4Viewers caps concurrent /stream.mp4 viewers. Each one is a separate
// FFmpeg process, and anyone who can see the stream URL (in VRChat, everyone
// in the instance) can connect, so without a cap a hostile viewer could open
// connections until the streamer's PC runs out of resources.
const maxMP4Viewers = 20

// Server serves HLS segments, tracks active downloads, and provides
// a fragmented MP4 endpoint for players that don't support HLS.
type Server struct {
	dir          string
	port         int
	ffmpegPath   string
	blockTimeout time.Duration
	active       map[string]int // segment name -> active reader count
	activeMu     sync.Mutex
	viewers      map[string]time.Time // IP -> last seen time
	viewersMu    sync.Mutex
	mp4Slots     chan struct{} // one token per connected MP4 viewer
}

func NewServer(dir string) *Server {
	return &Server{
		dir:          dir,
		blockTimeout: 5 * time.Second,
		active:       make(map[string]int),
		viewers:      make(map[string]time.Time),
		mp4Slots:     make(chan struct{}, maxMP4Viewers),
	}
}

// SetMP4Support configures the server to offer /stream.mp4 by remuxing
// HLS segments via FFmpeg. Must be called before serving requests.
func (s *Server) SetMP4Support(ffmpegPath string, port int) {
	s.ffmpegPath = ffmpegPath
	s.port = port
}

// IsSegmentActive returns true if any viewer is currently downloading the segment.
func (s *Server) IsSegmentActive(name string) bool {
	s.activeMu.Lock()
	defer s.activeMu.Unlock()
	return s.active[name] > 0
}

func (s *Server) trackStart(name string) {
	s.activeMu.Lock()
	s.active[name]++
	s.activeMu.Unlock()
}

func (s *Server) trackEnd(name string) {
	s.activeMu.Lock()
	s.active[name]--
	if s.active[name] <= 0 {
		delete(s.active, name)
	}
	s.activeMu.Unlock()
}

// ViewerCount returns the number of unique viewers seen in the last 5 seconds.
func (s *Server) ViewerCount() int {
	s.viewersMu.Lock()
	defer s.viewersMu.Unlock()
	cutoff := time.Now().Add(-5 * time.Second)
	count := 0
	for ip, lastSeen := range s.viewers {
		if lastSeen.After(cutoff) {
			count++
		} else {
			delete(s.viewers, ip)
		}
	}
	return count
}

func (s *Server) trackViewer(r *http.Request) {
	ip := r.RemoteAddr
	// Strip port
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host
	}
	s.viewersMu.Lock()
	s.viewers[ip] = time.Now()
	s.viewersMu.Unlock()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// CORS headers on all responses
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Range")

	if r.Method == "OPTIONS" {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Serve test player page at root
	if r.URL.Path == "/" || r.URL.Path == "/index.html" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(playerHTML))
		return
	}

	// Serve fragmented MP4 stream for players that don't support HLS
	if r.URL.Path == "/stream.mp4" {
		s.serveMP4(w, r)
		return
	}

	// Clean and validate path
	name := strings.TrimPrefix(r.URL.Path, "/")
	if !filepath.IsLocal(name) || filepath.Base(name) != name {
		http.NotFound(w, r)
		return
	}

	// Only serve HLS-related files
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".m3u8" && ext != ".ts" && ext != ".m4s" && ext != ".mp4" {
		http.NotFound(w, r)
		return
	}

	fullPath := filepath.Join(s.dir, name)
	if ext == ".m3u8" {
		msn, _ := strconv.Atoi(r.URL.Query().Get("_HLS_msn"))
		data, err := s.playlist(r.Context(), fullPath, msn)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-cache")
		s.trackViewer(r)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
		return
	}

	s.trackStart(name)
	defer s.trackEnd(name)
	f, err := openMedia(fullPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()

	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}

	// Set content type and cache headers BEFORE calling ServeContent so they
	// are not overwritten by Go's content-sniffing logic.
	w.Header().Set("Cache-Control", "max-age=3600")
	if ext == ".ts" {
		w.Header().Set("Content-Type", "video/mp2t")
	} else {
		w.Header().Set("Content-Type", "video/mp4")
	}

	http.ServeContent(w, r, "", time.Time{}, f)
}

// Return the actual snapshot that satisfied the wait. Never hold a file
// handle across a polling interval or a potentially slow response.
func (s *Server) playlist(ctx context.Context, path string, msn int) ([]byte, error) {
	deadline := time.Now().Add(s.blockTimeout)
	for {
		f, err := openMedia(path)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil || msn <= 0 || playlistContainsMSN(data, msn) || !time.Now().Before(deadline) {
			return data, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// LatestSegment returns the last complete media entry, even when a previous
// capture left a playlist behind. A rewritten but unchanged playlist is stale.
func LatestSegment(dir string) string {
	f, err := openMedia(filepath.Join(dir, "stream.m3u8"))
	if err != nil {
		return ""
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	last := ""
	for line := range strings.Lines(string(data)) {
		if name := strings.TrimSpace(line); strings.HasSuffix(name, ".ts") {
			last = name
		}
	}
	return last
}

// playlistContainsMSN returns true if the playlist file references enough
// segments to cover the target media sequence number. It counts segment
// entries (lines ending in .m4s or .ts) from the EXT-X-MEDIA-SEQUENCE base.
func playlistContainsMSN(data []byte, targetMSN int) bool {
	baseMSN := 0
	segCount := 0
	for raw := range strings.Lines(string(data)) {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "#EXT-X-MEDIA-SEQUENCE:") {
			baseMSN, _ = strconv.Atoi(strings.TrimPrefix(line, "#EXT-X-MEDIA-SEQUENCE:"))
		}
		if strings.HasSuffix(line, ".m4s") || strings.HasSuffix(line, ".ts") {
			segCount++
		}
	}
	// The highest MSN present is baseMSN + segCount - 1
	return segCount > 0 && baseMSN+segCount-1 >= targetMSN
}

// serveMP4 spawns an FFmpeg process that reads the local HLS playlist and
// remuxes it into a fragmented MP4 stream, piped to the HTTP response.
// No re-encoding — just copies packets. Killed when the viewer disconnects.
func (s *Server) serveMP4(w http.ResponseWriter, r *http.Request) {
	if s.ffmpegPath == "" || s.port == 0 {
		http.Error(w, "MP4 streaming not configured", http.StatusServiceUnavailable)
		return
	}

	// Claim a viewer slot before spawning anything. Rejections aren't logged:
	// a flood of requests shouldn't become a flood of log lines.
	select {
	case s.mp4Slots <- struct{}{}:
		defer func() { <-s.mp4Slots }()
	default:
		http.Error(w, "too many MP4 viewers", http.StatusServiceUnavailable)
		return
	}

	hlsURL := fmt.Sprintf("http://localhost:%d/stream.m3u8", s.port)

	cmd := exec.CommandContext(r.Context(), s.ffmpegPath,
		"-hide_banner", "-loglevel", "error",
		"-fflags", "nobuffer",
		"-live_start_index", "-1",
		"-i", hlsURL,
		"-c", "copy",
		"-bsf:a", "aac_adtstoasc",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-reset_timestamps", "1",
		"-f", "mp4",
		"pipe:1",
	)
	cmd.Stderr = os.Stderr

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "failed to create pipe", http.StatusInternalServerError)
		return
	}

	if err := cmd.Start(); err != nil {
		http.Error(w, "failed to start remuxer", http.StatusInternalServerError)
		return
	}

	log.Printf("MP4 viewer connected from %s", r.RemoteAddr)

	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Transfer-Encoding", "chunked")

	// Stream FFmpeg's stdout to the HTTP response.
	// When the viewer disconnects, r.Context() is cancelled,
	// which kills the FFmpeg process via CommandContext.
	buf := make([]byte, 32*1024)
	for {
		n, readErr := stdout.Read(buf)
		if n > 0 {
			if _, writeErr := w.Write(buf[:n]); writeErr != nil {
				break
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
		if readErr != nil {
			break
		}
	}

	cmd.Wait()
	log.Printf("MP4 viewer disconnected from %s", r.RemoteAddr)
}
