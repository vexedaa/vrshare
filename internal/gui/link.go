package gui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// CheckShareLink checks only the running server's own published address.
// Do not follow redirects to a sign-in page or claim every viewer can connect.
func (a *App) CheckShareLink() error {
	state := a.srv.State()
	if state.Status != "streaming" || state.TunnelError != "" {
		return errors.New("no public stream is active")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, state.StreamURL, nil)
	if err != nil || req.URL.Scheme != "https" {
		return errors.New("no public link available")
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return errors.New("public link unreachable from this PC. Check the tunnel and retry")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("playlist returned HTTP %d. Wait a moment and retry", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil || !bytes.HasPrefix(data, []byte("#EXTM3U")) || !bytes.Contains(data, []byte("#EXTINF:")) {
		return errors.New("no playable playlist yet. Wait a moment and retry")
	}
	return nil
}
