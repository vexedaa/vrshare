# VRShare streaming architecture and preflight

## Run on the host PC

Use PowerShell from the repository root on Windows x64 with Go 1.25 and a full FFmpeg build. The test defaults to two viewers, 1920×1080, 60 FPS and 8,000 kbps video. These are test settings. No saved settings are read or modified. Use the same encoder, dimensions, frame rate and bitrate you intend to stream.

To build a reusable test executable, run `go build -o dist/streamtest.exe ./cmd/streamtest` and replace `go run ./cmd/streamtest` below with `.\dist\streamtest.exe`. The executable still needs FFmpeg.

```powershell
go test -count=1 ./...
go run ./cmd/streamtest -duration 30s -viewers 2 > baseline.json
$LASTEXITCODE
go run ./cmd/streamtest -desktop -monitor 0 -duration 1m -viewers 2 > desktop.json
go run ./cmd/streamtest -desktop -resolution native -duration 1m -viewers 2 > native.json
go run ./cmd/streamtest -viewers 2 -bitrate 4000 -delay 50ms -viewer-mbps 6 -duration 1m > standard.json
go run ./cmd/streamtest -viewers 2 -bitrate 4000 -delay 50ms -viewer-mbps 6 -duration 1m -low-latency > shorter.json
go run ./cmd/streamtest -viewers 3 -bitrate 4000 -delay 50ms -viewer-mbps 6 -duration 2h -low-latency -max-sync-ms 50 > soak.json
```

- **Synthetic** uses moving test video and stereo PCM. Every two seconds the upper-left square goes black for 200 ms and a 100 ms tone starts. Both follow the same wall clock before encoding. Each decoder detects the leading edge of both signals in the actual H.264/AAC stream. No desktop capture, speaker playback or microphone is needed.
- **Desktop** uses actual display capture and WASAPI system audio with the application's VRChat exclusion. Other local processes can access the ephemeral loopback URL while it runs. Keep sensitive material off the display and audio outputs. Use representative motion and audio. This mode tests timestamps, cadence, scaling and system load. There is no reference flash or pulse, so zero pairs means **content sync unmeasured**. A silent track can still have valid timestamps.
- **Load** adds independent software decoders on this machine. Each one fetches its own playlists and segments. `-delay` adds a fixed delay per request. `-viewer-mbps` caps each viewer independently, with concurrent downloads sharing that viewer's budget. Zero disables the cap. This model excludes packet loss, shared uplink competition and tunnel limits. Loopback viewers share an IP, so VRShare's unique-IP counter cannot count them individually.
- **Repeatability** is best with an explicit binary and encoder, for example `-ffmpeg .\bundle\ffmpeg\ffmpeg.exe -encoder nvenc`. Otherwise discovery uses VRShare's search order and GPU probe. Explicit encoder failure stops the test. CPU fallback and retries would obscure results. Use `-encoder cpu -fps 30 -resolution 1280x720 -bitrate 4000` for a software comparison.

JSON goes to stdout and progress to stderr. A nonzero exit means a setup error, cancellation or failed check. For automation, run the short CPU integration test with two delayed viewers. It is opt-in because it starts real FFmpeg processes.

```powershell
$env:VRSHARE_LOOPBACK = '1'
try { go test -count=1 ./cmd/streamtest -v }
finally { Remove-Item Env:VRSHARE_LOOPBACK }

# Overload control. Expect a nonzero exit from a viewer unable to keep up.
go run ./cmd/streamtest -bitrate 4000 -viewer-mbps 2 -duration 20s -low-latency

# Negative control. Expect a nonzero exit and an A/V error.
go run ./cmd/streamtest -duration 12s -viewers 1 -offset-ms 180
```

## Read the report

| Metric | Interpretation |
| --- | --- |
| Host, EncoderUsage | Latest FFmpeg counters, including startup. Check duplicates and drops even when nominal FPS looks perfect. HLS often reports no encoder bitrate. |
| ServedMbps, MeanViewerMbps | HTTP payload throughput in total and averaged per viewer, including playlists and audio. Allow upload headroom for bitrate peaks and network overhead. |
| PeakSegments, PeakGoHeapMiB | Once-per-second samples of retained segments and Go heap. Compare short and long runs. Heap includes the test instrumentation. |
| CPUCores, First/Last/PeakWorkingMiB | Per-process CPU time divided by elapsed time between samples, and Windows working set. One core is 1.0. Peak is the OS high-water mark. These exclude dedicated VRAM and aren't measurements of GPU utilization. |
| MaxPublishGapMS, PeakSegmentMbit | Longest observed interval between playlist advances (200 ms polling) and largest segment response payload in megabits. |
| DeliveryRatio | Decoded media span divided by requested duration, including startup. It should approach 1 over longer runs. The headset controls playback speed. |
| StartupMS, MaxWaitMS | Host time to first playlist, viewer time to first decoded frame, and longest wall-clock pause between batches of decoded video or at the end. HLS commonly arrives in one-second batches. |
| Size, FPS, MediaSeconds | Decoded dimensions, decoded frames per second of media and span of video timestamps. A duplicate can still count as a decoded frame. Resolution alone cannot establish sharpness. |
| MaxVideoGapMS, MaxAudioGapMS, Regressions | Largest intervals between consecutive timestamps and count of non-increasing timestamps. A normal AAC frame here spans about 21.33 ms. |
| AudioStartMinusVideoMS, AudioEndMinusVideoMS | Differences between track boundaries. These depend on packetization and where the run stopped. Use the markers for content sync. |
| Pairs, FirstSyncMS, LastSyncMS, MaxSyncMS | Matched marker count, first and last signed audio-minus-video delay, and worst absolute delay. Positive means audio lagged. Compare first and last for drift. Video detection is quantized to displayed frames. |

The default checks are engineering budgets, not perceptual guarantees. Each viewer must decode both tracks, maintain the chosen size and at least 97% of target FPS, and cover the run within 2.5 seconds. Audio duration may be up to 500 ms shorter than video. A backward or repeated timestamp, a decoder pause above 3 seconds, an audio gap over 100 ms or a video gap over the greater of 100 ms and three frame periods fails. Synthetic runs require at least two marker pairs and allow one missing complete two-second period. Absolute marker error must stay within `-max-sync-ms` (default 60). Synthetic offsets are limited to ±500 ms to avoid matching the wrong cycle.

The host fails on HTTP errors, missing progress, over 40 retained segments, audio queue overflow after publication, or more than 3% duplicates or 3% dropped frames since the initial stats sample. Startup queue evictions are reported separately. For a failing machine, compare native versus scaled desktop tests, then try a lower FPS or a different encoder. For soft text or motion artifacts, compare higher bitrates at the same resolution and inspect the stream visually. Changing manual audio correction for a single remote viewer changes the stream for everyone.

## Interpreting freezes

- If **Segment age** rises continuously, the host has stopped publishing. The manager allows 15 seconds to start, then six seconds between advances. It cancels only the affected encoder and joins its monitor before retrying. It keeps the selected desktop, audio pipe, timeline and tunnel. The test harness disables retries to expose failures.
- **Repeats** counts encoder-reported duplication over ten seconds. Identical pictures arriving from the desktop can pass undetected. A static screen alone never triggers a restart.
- If only remote viewers stall, compare several bandwidth limits. For actual delay, show a running clock on the source and compare it with each player's displayed clock. The browser preview no longer accelerates playback to catch up. VRChat uses its own player.

## Local validation on an RTX 5080

| Run | Observations |
| --- | --- |
| Desktop, NVENC, 1080p60 at 8 Mbps, 2 viewers, 60 seconds | Both decoded 60 FPS. The encoder reported 74 duplicates and 2 drops out of 3,649 frames including startup. The queue discarded 29 chunks before publication and none during playback. The longest decoded audio interval was 21.33 ms. |
| Synthetic, same output, 3 viewers, 50 ms/request, 120 seconds | All 360 segment requests succeeded. Each viewer decoded 7,197 frames and matched 59 pairs. Audio led by 47.8 ms at the first marker and 13.4 ms at the last. Worst absolute skew was 47.8 ms. Aggregate HTTP payload averaged 25.1 Mbps. |

Both runs peaked at nine retained segments with no timestamp regressions. These are short local samples under varying background load. The synthetic run overlapped a build and other tests. Recheck on the intended machine with a long soak and a remote player before drawing conclusions about multi-hour stability or physical A/V output.

## Architecture findings

1. **Capture and encode.** The CLI and GUI share the Go server and FFmpeg manager. Native ddagrab can feed D3D11 frames directly to a hardware encoder. For explicit resolutions VRShare tests D3D11 scaling with synthetic BGRA frames and the requested hardware encoder. On failure it uses software scaling before chroma subsampling. A live GPU scaling failure retries on the same encoder with software resizing. At 60 FPS or above ddagrab gets two extra acquisition opportunities per second. Output rate stays at the requested FPS. The video rate controller requests 125% of the target as its maximum with a half-second buffer. Actual peaks depend on the encoder and payload overhead. On fast displays some excess input frames may be dropped to maintain this cadence.
2. **Timing.** WASAPI feeds 48 kHz stereo PCM through a nonblocking writer. It reuses buffers and keeps up to four waiting chunks (typically 40 ms). Under pressure it favors recent audio and can lose sound during a stall. The OS pipe and an in-flight write add buffering. After 150 ms without input the pipe writer supplies silence until the next packet arrives. Both inputs use wall-clock arrival time, with a session base shared across capture restarts. The 85.3 ms correction assumes 4,096-sample reads. Resampling starts on the first packet to prevent timestamp jumps at the first soft correction. Errors below 20 ms are tolerated, small corrections are rate limited to 0.5%, and errors above 50 ms trigger trim or silence insertion.
3. **Delivery.** One encode feeds all HLS clients. The default lists six one-second MPEG-TS segments and retains three more. At 10 fps and above, `-low-latency` shortens the GOP to about 0.6 seconds and lists ten segments with five more retained. Player buffering can still dominate delay. This is full-segment HLS. Windows readers allow concurrent replacement, blocking reloads return the fresh snapshot, and session-specific segment names prevent old cached bytes crossing sessions. Progress uses FFmpeg's default cadence with warning-level logs, avoiding per-segment log writes and repeated GUI log refreshes. The MP4 compatibility endpoint starts a remux process per viewer and has a different cost profile.
4. **Scope.** The test runs the real command builder, manager, audio queue, HLS handler and janitor on ephemeral loopback ports in a temporary directory. It bypasses GUI, tunnel, normal server startup cleanup and retry logic. The FFmpeg decoders consume media as it arrives and discard output. They don't render, model VRChat player buffers, synchronize different viewers' playheads, or reproduce WAN, tunnel and headset behavior. Finish with an in-game check on a remote connection. Use a visible clap or equivalent synchronized source to confirm actual display and speaker timing.
