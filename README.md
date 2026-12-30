# VRShare

VRShare streams your screen and system audio to VRChat. Paste the link into an in-world video player that supports HLS. Only the person sharing needs VRShare.

**[Download for Windows x64](https://github.com/vexedaa/vrshare/releases/latest/download/VRShare-Setup.exe)** · [Portable ZIP](https://github.com/vexedaa/vrshare/releases/latest/download/vrshare-windows-x64.zip) · [Release notes](https://github.com/vexedaa/vrshare/releases/latest) · **[Support VRShare on Ko-fi](https://ko-fi.com/vexedaa)**

## Start a stream

1. Run the installer on Windows 10 or 11 and open VRShare. For the portable version, extract the ZIP and open `vrshare.exe`.
2. Choose **Download FFmpeg** if prompted. Review the display and audio settings, then select **Finish setup**.
3. Open **Settings → Network** and [choose a destination](#who-can-watch). Save your changes.
4. On **Stream**, select the display you want to share and click **Start stream**.
5. For viewers outside your network, wait for **Public link**. Click **Copy link** and paste the URL ending in `/stream.m3u8` into the video player.

Click **Stop stream** when you’re done. By default, closing the window keeps the stream running in the system tray. To change this, go to **Settings → App**.

## Who can watch?

Choose **Local network** to share with people on the same network. For friends elsewhere, use a public tunnel. **Anyone with the public link can watch.**

| Destination | Setup |
| --- | --- |
| Cloudflare | Install [cloudflared](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/) and leave **Connection protocol** on **Automatic**. No account required. Copy the new link each time you connect. |
| Tailscale | Install [Tailscale](https://tailscale.com/download/windows) and click **Sign in**. If prompted after starting the stream, click **Approve Funnel**, then **Retry tunnel**. An administrator may need to [enable Funnel and HTTPS](https://tailscale.com/docs/features/tailscale-funnel). |

Stop streaming before switching Tailscale accounts. Switching or signing out affects every app on the PC that uses Tailscale.

## Picture and sound

**Settings → Video** lets you choose a resolution, frame rate and bitrate. Leave the encoder on **Auto** to try NVENC, Quick Sync or AMF before falling back to the CPU. For less delay, try **Shorter stream segments** (about 0.6 seconds instead of one second at 10 fps or higher). Switch back if viewers see more buffering.

**Settings → Audio** defaults to system sound with VRChat excluded to prevent echo. If everyone hears audio late, increase **Sync offset** from zero. If it’s early, use a negative value.

You can switch displays with the numbered buttons while live. Changing displays or applying a preset can briefly interrupt playback.

## Redact Window

Select **Redact Window** on the dashboard or open **Settings → Privacy**. Choose apps from the list or type an executable name such as `Discord.exe` and select **Add**. Click **Save settings**. To remove an app, select **×** next to its name and save again.

VRShare blacks out the windows of every matching executable in the outgoing video. The selection survives app restarts and preset changes. Your own desktop and audio settings stay unchanged.

**Set up redaction before sharing sensitive content.** Changing the list during a stream restarts capture. Viewers may still see previously buffered video.

- Each mask covers the entire window rectangle, including anything in front of it. Minimize a covered background window to reveal the foreground. Selecting a desktop host such as `explorer.exe` can cover the whole screen.
- During a drag or resize, the mask briefly covers the path of the window. Opening, closing, minimizing or restoring a selected window can briefly black out the stream. VRShare also blanks frames when it cannot reliably track windows.
- Check the stream before sharing. Tracking is best effort. Notifications, previews and copies shown by other processes can still appear. Masking uses more CPU and can reduce frame rate. The pointer may be absent.

## Troubleshooting

### I can see the stream, but my friends can’t

If you see **Local only**, select Cloudflare or Tailscale under **Settings → Network** and save. If the tunnel failed, click **Retry tunnel** on the Stream page. Once **Public link** appears, copy the current URL. **Check link** tests whether your PC can reach the public playlist. Ask a friend to try it from their network too.

### The picture freezes

Watch **Segment age**. If it keeps climbing, the host has stopped publishing video. After six seconds, VRShare tries to restart capture on the same link.

If segment age stays low, compare local and remote playback. **Host pace** measures encoding speed. Even at 1.00×, FFmpeg can repeat frames. **Repeats** counts those duplicates over the last ten seconds.

### How do I share logs?

In **Logs**, select the affected session and choose **Copy diagnostics** or **Export logs**. Include the approximate time of the problem, who saw it and whether audio kept playing. These reports filter out URLs, account names and file paths. Raw logs can contain private information.

## Command line

Running `vrshare.exe` without arguments opens the desktop app. **Starting with v1.1.1, scripts must pass `--headless` to start streaming.** Streaming options without that flag return an error.

```powershell
# List all options without starting capture
.\vrshare.exe --help

# Share the second display on the local network without audio
.\vrshare.exe --headless --monitor 1 --audio=false

# CLI sessions have their own selections. Repeat --redact for each app.
.\vrshare.exe --headless --redact Discord.exe --redact Signal.exe

# Share 1080p60 with system audio through Cloudflare
.\vrshare.exe --headless --resolution 1920x1080 --fps 60 --bitrate 8000 --tunnel cloudflare
```

The CLI prints the stream URL and copies it to the clipboard. Press **Ctrl+C** to stop.

## Files and dependencies

The desktop app requires the WebView2 Runtime. VRShare stores settings, presets and logs in `%USERPROFILE%\.vrshare`.

For offline setup, put `ffmpeg.exe` in an `ffmpeg` folder beside `vrshare.exe`. VRShare checks there first, then `%USERPROFILE%\.vrshare\ffmpeg`, then the system `PATH`. Use a build with `ddagrab` for GPU capture.

## Build and test

Use Go 1.25+, Node.js 22.12+ and npm on Windows x64. Run these commands in PowerShell from the repository root.

```powershell
# Build vrshare.exe and run the Go tests
.\build.ps1
go test ./...

# Test the desktop UI with simulated devices
cd frontend
npm ci
npx playwright install chromium
npm run check
npm test
cd ..

# Test a host and two viewers on this PC using synthetic video and audio
go run ./cmd/streamtest -duration 30s -viewers 2
```

The playback test requires FFmpeg. See the [stream testing guide](docs/stream-testing.md) for desktop capture, bandwidth limits, long sessions and A/V sync measurements.

To test redaction on an interactive desktop, leave a non-maximized app stationary on the primary display. The following tests move a small test window, check real desktop pixels and encode a short desktop sample with synthetic audio in a temporary directory. They run without a server or tunnel.

```powershell
$env:VRSHARE_TEST_REDACT_FFMPEG = (Get-Command ffmpeg.exe).Source
go test -count=1 -v ./internal/redact
Remove-Item Env:VRSHARE_TEST_REDACT_FFMPEG
```

[MIT license](LICENSE) · [Support VRShare on Ko-fi](https://ko-fi.com/vexedaa)
