package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"github.com/vexedaa/vrshare/internal/config"
	"github.com/vexedaa/vrshare/internal/server"
)

// A nil configuration with no error opens the desktop. Only an explicit
// headless request with valid options can reach server startup.
func parseLaunch(args []string, output io.Writer) (*config.Config, error) {
	if len(args) == 0 {
		return nil, nil
	}
	flags := flag.NewFlagSet("vrshare", flag.ContinueOnError)
	flags.SetOutput(output)
	flags.Usage = func() {
		fmt.Fprintln(output, "Usage: vrshare.exe [--headless [options]]")
		fmt.Fprintln(output, "Run without arguments to open the desktop app.")
		flags.PrintDefaults()
	}
	headless := flags.Bool("headless", false, "Start streaming immediately without opening the desktop app")
	cfg := config.Default()
	flags.IntVar(&cfg.Port, "port", cfg.Port, "HTTP server port")
	flags.StringVar(&cfg.Tunnel, "tunnel", cfg.Tunnel, "Tunnel provider: cloudflare, tailscale (empty = disabled)")
	flags.IntVar(&cfg.Monitor, "monitor", cfg.Monitor, "Monitor index to capture (0 = primary)")
	flags.Func("redact", "Black out windows by executable name (repeat for multiple apps)", func(name string) error {
		cfg.RedactProcesses = append(cfg.RedactProcesses, strings.TrimSpace(name))
		return nil
	})
	flags.IntVar(&cfg.FPS, "fps", cfg.FPS, "Capture framerate")
	flags.StringVar(&cfg.Resolution, "resolution", cfg.Resolution, "Output resolution (WxH, empty for native)")
	flags.IntVar(&cfg.Bitrate, "bitrate", cfg.Bitrate, "Video bitrate in kbps")
	encoder := flags.String("encoder", string(cfg.Encoder), "Encoder: auto, nvenc, qsv, amf, cpu")
	flags.BoolVar(&cfg.Audio, "audio", cfg.Audio, "Enable system audio capture (excludes VRChat)")
	flags.StringVar(&cfg.AudioDevice, "audio-device", cfg.AudioDevice, "Capture only this output device (name or endpoint ID); empty = all system audio except VRChat")
	if err := flags.Parse(args); err != nil {
		return nil, err
	}
	if flags.NArg() != 0 {
		return nil, fmt.Errorf("unexpected positional arguments")
	}
	if !*headless {
		return nil, fmt.Errorf("streaming options require --headless. Run without arguments to open the desktop app")
	}
	cfg.Encoder = config.EncoderType(*encoder)
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func main() {
	if len(os.Args) > 1 {
		attachParentConsole()
	}
	cfg, err := parseLaunch(os.Args[1:], os.Stderr)
	if err == flag.ErrHelp {
		return
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if cfg == nil {
		launchGUI()
		return
	}

	// Setup context with signal handling
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	go func() {
		<-sigCh
		signal.Stop(sigCh)
		log.Println("Shutting down...")
		cancel()
	}()

	// Start server
	srv := server.New(*cfg)
	if err := srv.Start(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Display stream info
	state := srv.State()
	fmt.Println()
	fmt.Println("=== VRShare ===")
	fmt.Printf("  Stream: %s\n", state.StreamURL)
	if err := copyToClipboard(state.StreamURL); err == nil {
		fmt.Println("  URL copied to clipboard!")
	}
	fmt.Println()
	fmt.Println("Press Ctrl+C to stop.")
	fmt.Println()

	// Wait for interrupt
	<-ctx.Done()
	srv.Stop()

	log.Println("Goodbye!")
}

// copyToClipboard copies text to the system clipboard using clip.exe on Windows.
func copyToClipboard(text string) error {
	cmd := exec.Command("clip")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
