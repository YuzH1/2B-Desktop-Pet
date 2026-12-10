# 2B Desktop Pet

Standalone Windows 10/11 desktop companion. The small-hop 2B sprite atlas and 16 standalone-only gaze in-betweens are embedded at build time. No runtime dependency on ChatGPT, external asset paths, registry settings, or a server. The application reads the current cursor coordinate using `GetCursorPos` and uses a per-pixel-alpha layered window for the desktop overlay. It selects from 32 clockwise poses with angular hysteresis and renders exactly one source pose per refresh; the redraw target is a 16 ms interval. Stationary gaze animates breathing and occasional head tilts by locally sampling one BGRA sprite; the feet stay planted. Movement detection ignores small pointer jitter and gently reduces idle motion when tracking resumes. The default local-attention mode uses separate enter and leave radii; the context menu also supports always following or no following. Single click adds blush and a small procedural heart to one sprite, double click triggers hop and landing sparkles, and a steady dwell over the hair plays the existing wave cycle once. Two deliberate left/right sweeps over the hair within one visit trigger a shy nod; a stationary hover can still wave. The context menu summons or dismisses an animated transparent-PNG Pod 042, which leaves automatically after about five seconds. There are no sounds or unsolicited pop-ups. A session-local named Win32 mutex rejects subsequent launches of the current version and newer compatible copies. This release also detects a legacy standalone window if it is already open.

## Build and verify

### v1.9.5: dance poses and notes

On Windows x64/ARM64, choose **音乐律动** to opt into this session. The worker uses
[WASAPI loopback](https://learn.microsoft.com/en-us/windows/win32/coreaudio/loopback-recording)
on the default multimedia output, not the microphone. It consumes borrowed
PCM packets without retaining, recording, or sending them. It reads no audio
unless enabled and pauses in fullscreen. It polls for a changed default
endpoint once per second; audio routed to another endpoint, exclusive streams,
or content not exposed to loopback are not supported. The preview follows
drum/bass onsets, not song metadata or predicted beats.

Run `go test ./...` for PCM format, quiet input, steady tones, isolated effects,
beat timing, single-frame rendering, and platform-specific state tests. On an
isolated Windows test machine with an active shared-mode default output, set
`TWO_B_ISOLATED_WINDOWS_AUDIO=1` and run `go test -v -run TestNativeMusicLoopback`.
This opt-in test plays a synthetic WAV through Windows and checks the actual
loopback stream. It is not a substitute for listening and watching on the target
machine, including after switching outputs.

Version 1.9.4 adds explicit Pod candy delivery, a silent session-only 25-minute focus timer, and same-monitor fullscreen hiding. `TestNativeDesktopExtras` exercises menu commands, actual overlay visibility, timing while hidden, and a one-shot Pod pulse on an isolated Windows display. `TestNativeFullscreenClassification` exercises the independent full-monitor classification.

In nearby and no-follow modes, 12 seconds of known cursor distance starts a quiet nap. The wake radius is smaller than the distance that starts the timer, and direct interactions still have priority. The renderer holds one premultiplied sprite, lowers only its upper body, and preserves stationary feet and the existing complete-surface overwrite. Always Follow opts out. Automated tests cover the timing, approach, interrupted distance, stationary breathing, interaction priorities and transparent redraw at all three sizes.

Install Go 1.22 or later. The program uses only its standard library.

In PowerShell, from the source folder:

```powershell
go test -buildvcs=false ./...
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -buildvcs=false -trimpath -ldflags "-s -w -H=windowsgui" -o 2B-Desktop-Pet-x64.exe .
$env:GOARCH = "arm64"
go build -buildvcs=false -trimpath -ldflags "-s -w -H=windowsgui" -o 2B-Desktop-Pet-ARM64.exe .
```

The automated geometry tests cover all 32 gaze directions, the north wrap at slow and fast pointer speeds, the near-cursor dead zone, single-pose rendering, smaller pixel jumps on each side of every in-between at all three sizes, and full overwrite of stale pixels during the hop. Additional tests cover breathing during a fixed gaze, fast resumption of tracking, slow pointer movement, and per-pixel tests that the breathing motion uses one pose and leaves the feet unchanged. Interaction tests cover enter/leave hysteresis, tap versus drag or cancelled capture, one wave per dwell, and the lifetime and pixel footprint of reaction marks. Additional tests cover the head-pat gesture versus jitter/hover/tap, and Pod movement, footprint and full removal. The Windows tests also exercise the mutex from a second process, then verify that restart is possible. Windows has an optional integration test for an isolated test display. It directly moves that display's cursor and therefore is skipped by default; set TWO_B_ISOLATED_WINDOWS_SMOKE=1 only in a dedicated test session.

Manual validation: launch the matching executable; verify that approaching and leaving the nearby zone turns gaze on and off, move the cursor over the hair for one second to wave, click for blush, double-click for a hop and landing sparkle, then drag the companion and check that no heart appears. Move the pointer left-right-left across the hair to test the nod. Try summoning and immediately dismissing Pod from the right-click menu, and verify it also leaves automatically. Use that menu to change gaze mode, resize or exit. There is no installer or background service.

## Music dance art

`assets/2b-dance.png` is six new ImageGen raster poses: ready, left step, right
step, gather, takeoff and landing. The original artwork is unchanged for
every other action. To extract the working atlas from the original generated
transparent sheet (if you have it), run
`python tools/prepare_dance.py art/2B-dance-generated.png assets/2b-dance.png`
(Pillow, NumPy, SciPy; not required to build). The extractor preserves the
native alpha edge and aligns the sole; the renderer never superimposes
different character poses. Eighth-note symbols (single and beamed) are
separate, antialiased marks. The animated notes are not baked into any sprite.

## Regenerating the 32-direction art

Run `python tools/render_gaze32.py` with Pillow, NumPy and SciPy installed. It uses one key sprite per new pose, deforms the head to intermediate landmarks and leaves the feet fixed. Original art and the ChatGPT sprite sheet are unchanged. When regenerating for QA, use `--proof path/to/review` to inspect each old pose, its new in-between and the next old pose together. These Python dependencies are not required to build or run the Windows app.

The original fan-art Pod 042 raster is embedded from `assets/pod042.png`. Its shape was referenced to the [official NieR:Automata character art](https://www.jp.square-enix.com/nierautomata/character/), with material and lighting matched to the desktop companion. The controls and visit duration are unchanged. The app uses a 32-frame raster atlas `assets/pod042-motion.png`, with the lower joints animated and original housing preserved. Recreate the atlas with `python tools/render_pod_motion.py` (requires Pillow, NumPy and SciPy; those are not needed to build or run). The Pod advances even without mouse input; there is no SVG or frame crossfade.


## GitHub release channel

Build with `-ldflags "-s -w -H=windowsgui -X main.appVersion=v1.9.5 -X main.releaseRepo=YuzH1/2B-Desktop-Pet"`. Use the same version in the release tag. Upload both raw GUI executables as release assets with the exact names `2B-Desktop-Pet-x64.exe` and `2B-Desktop-Pet-ARM64.exe`. The ZIP is optional for manual install and is not consumed by the updater. Use a regular public, stable release, not a draft or prerelease. The updater requires a SHA-256 and size for the matching architecture. Since v1.9.1 it first reads the static feed described below; the old GitHub Release API is used only when the feed asset returns 404, for legacy release channels. Keep the source archive separate; never add it to a binary-only public repository.

The updater is manual, anonymous HTTPS, and shows the exact GitHub location before it downloads an executable. The old portable EXE remains untouched; each confirmed version gets its own per-user directory. The app verifies the digest and PE architecture. It does not disable or bypass Windows protection. Tests use a deterministic mock GitHub transport; a real connected release and a Windows desktop are needed to verify the complete live path.


## Windows update QA

The settings file uses the current Windows user's application-data directory, not the EXE folder, so verified upgrades preserve preferences. The v1.8.0 release did not save settings; v1.9.0 cannot import preferences that did not exist.

The `Windows desktop and update checks` workflow runs the native Win32 tests and downloads the published v1.9.2 and v1.9.4 x64 builds using pinned SHA-256 hashes. It uses the actual Windows launcher and a staged, verified candidate to check old-EXE fallback, restart into the new GUI, saved location/size, and preventing duplicate instances. The static feed and candidate download are simulated without any GitHub REST request; the live GitHub release assets are checked separately after publishing. The native music check submits controlled beat events through the actual layered rendering path and tests a real Windows playback device only when one is present (separately reported). The CI does not install a driver. Neither test changes a user's desktop, uses an admin account, nor unblocks the EXE. The v1.9.3 handshake test also verifies that the current pet remains visible when a candidate exits before readiness or its selection cannot be committed. The approved replacement must draw a visible window from the launched PID before the old window shuts down. The first update from v1.9.2 or earlier still uses that version's original updater.


### Required static update file

After building the two release EXEs, generate the small feed with Python 3:
```bash
python tools/make_update_feed.py --tag v1.9.5 --assets build --out release/2B-Update.json
```
Upload `2B-Update.json` alongside the two exact EXEs **to the same release before publishing it as Latest**. The client fetches `/releases/latest/download/2B-Update.json` and derives the executable URL from the fixed repository, validated tag, and selected architecture. The feed does not accept external URLs, credentials, or prerelease tags. File size, SHA-256 and Windows architecture checks remain required; the hashes protect integrity relative to the trusted GitHub release, not independent publisher signing. Legacy clients v1.8 and v1.9 still require the REST API until switched to the new app.
