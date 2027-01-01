<p align="center">
  <img src="build/appicon.png" width="128" height="128" alt="UnBox logo" />
</p>

<h1 align="center">UnBox</h1>

<p align="center">
  A cross-platform, <b>TVBox-compatible</b> desktop player — live TV + VOD, ready to use from a single installer.
</p>

<p align="center">
  <a href="https://github.com/teaGod-s/UnBox/releases"><img src="https://img.shields.io/badge/Download-Releases-2ea44f" alt="Download" /></a>
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go" />
  <img src="https://img.shields.io/badge/Wails-v3.0.0-red" alt="Wails" />
  <img src="https://img.shields.io/badge/Platform-Windows%20%7C%20macOS%20%7C%20Linux-blue" alt="Platform" />
  <img src="https://img.shields.io/badge/License-MIT-green" alt="License" />
</p>

<p align="center">
  <a href="README.md">中文</a> | <b>English</b>
</p>

UnBox is a desktop player for TV box / IPTV users. It supports TVBox single-line
sources, FongMi multi-line sources (CMS JSON, drpy services, FongMi js0 spiders)
and M3U / TXT live sources. No services to deploy, no Go / Node toolchain to
install — just download the package for your platform and run it.

## ✨ Features

- **Live TV + VOD**: one UI for both IPTV live channels and video on demand, with categories / groups / search.
- **Local media library**: add local folders and scan videos recursively, with poster / title display, automatic first-frame capture when no poster is available, resume playback, and a unified playback entry.
- **Smart playback routing**: H.264 plays in the built-in web player (hls.js / mpegts.js / native `<video>`); HEVC / RTMP / local containers such as MKV automatically switch to external mpv; MP4 / M4V / WebM prefer the built-in web player.
- **Native window playback**: the web player supports custom controls, rotation, fullscreen, and picture-in-picture. macOS WKWebView now supports system fullscreen and picture-in-picture.
- **Resume playback**: watch progress and history are recorded automatically; continue watching from the home page with one click.
- **Playback settings**: optional auto next-episode, auto source failover and next-episode preload. Auto failover kicks in on playback errors, 30 seconds of continuous buffering, or when a line fails during preparation (e.g. it points to a platform page like bilibili / Tencent Video / iQIYI), trying other lines in detail-page order, matching only same-named episodes, at most once per line; preloading only prepares resources and never affects current playback. All three are off by default.
- **Site-wide search**: searches all imported sources concurrently (thread count adjustable: 1/4/8/16), results refresh in real time with their source site and concurrency shown, and can be cancelled at any time; each site is capped at 12 seconds, and sites that hit the timeout are skipped for 10 minutes (persisted across restarts); search result cache TTL is selectable among 30 minutes / 4 / 12 / 24 hours.
- **Multi-line / multi-site**: FongMi multi-line sources support line switching and remember the last used site.
- **Embedded JS spiders**: a pure-Go goja engine runs FongMi js0, drpy2 (`var rule`) and ES Module spiders (`.js` sites) directly, with built-in cheerio / crypto-js — no Node.js required.
- **Source management**: VOD and live sources are imported independently, with history kept for one-click switching, deletion and recall.
- **In-detail playback**: pick episodes and play right on the detail page, with multi-source tabs, collapsible category / detail panels and an adaptive player.
- **HTML synopsis rendering**: video synopses are sanitized through a DOMPurify allowlist before rendering.
- **Log viewer + update check**: built-in log dialog (copyable); logs are also written to `unbox/unbox.log` in the config directory so the previous run survives a restart; update checks follow the Releases page redirect (no GitHub API quota consumed) and show a readable message when rate-limited.

## 📡 Supported sources

UnBox supports two kinds of VOD sources, imported the same way (paste the address on the Settings page):

| Type                         | Structure                                        | Supported sites                                                                                                                          |
|------------------------------|--------------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------|
| **TVBox single-line source** | Top-level `sites` array                          | type=1 CMS JSON, type=3 spiders (`http` drpy services / `.js` FongMi js0 / drpy2 / ESM), `csp_XBPQ` / `csp_XYQHiker` (rule-based JARs) |
| **FongMi multi-line source** | Three layers: `storeHouse` → `urls[]` → config   | Switch lines on the VOD page; each line is internally identical to a single-line source                                                  |

> `csp_` JAR sites are integrated via a "Go rule engine": `csp_XBPQ` (M6.1) and
> `csp_XYQHiker` (M6.2) are supported; the remaining `csp_` long tail and xpath
> (type=0) are not. `.js` spiders support FongMi js0, drpy2 (loading site rules
> via `ext`) and ES Modules (import/export, `assets://`, `__jsEvalReturn`), with
> `fyfilter` / `filter_url` and the filter UI all wired up; scripts that depend
> on `setInterval` and the upstream license-undeclared `模板.js` remain gaps —
> see "Known limitations". For netdisk sources, AList / WebDAV are planned first
> (M8.1 / M8.2) but are not implemented yet; cloud-share parsing and Wogg / Wobg
> are not planned for now. See "Known limitations" for details.

## 🖥️ Installation

Grab the package for your platform from [Releases](https://github.com/teaGod-s/UnBox/releases):

| Platform | Package                                                        | Notes                                                                                                                                       |
|----------|----------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------|
| Windows  | `.exe` (NSIS installer or portable) · **amd64 / arm64**        | The installer embeds mpv, so HEVC / RTMP work out of the box; **the portable build is a single file without mpv** — fetch it separately for such content (directly from within the app) |
| macOS    | `.zip` (contains `.app`, **universal arm64 + amd64**)          | Unzip and drag into Applications; HEVC requires `brew install mpv`. UnBox automatically detects Homebrew / MacPorts / `mpv.app` locations |
| Linux    | `.deb` (Ubuntu / Debian) or `.AppImage` · **amd64 / arm64**    | `.deb` installs with a double click and pulls in mpv automatically; the AppImage runs after `chmod +x`, but playing HEVC / MKV / RTMP etc. needs `sudo apt install mpv` |

> ⚠️ **First run on Windows**: the packages are not code-signed yet, so the first
> time you double-click an `.exe` (installer or portable), SmartScreen shows
> "Windows protected your PC / unknown publisher". Click "**More info**" →
> "**Run anyway**". The prompt may reappear on the first run of each new
> version — same handling. It will disappear once the app gets a code-signing
> certificate; it is not a virus detection.

> 💡 **About mpv**: mpv is used for HEVC / RTMP and local containers such as MKV,
> AVI, RMVB, TS, and as the fallback for grabbing first-frame posters of videos
> the WebView cannot decode. **The Windows portable build is a single `.exe`
> without mpv** — for that content, click "Download and install mpv" in the
> in-app "mpv plugin not installed" prompt, or use the NSIS installer instead
> (it embeds an unmodified portable mpv). The Linux `.deb` declares the distro
> `mpv` dependency; on macOS and with the Linux `.AppImage` you still install
> mpv yourself. On macOS UnBox automatically checks common install locations and
> shows a non-blocking install prompt after playback fails because mpv is needed.
> MP4 / M4V / WebM use the built-in web playback and first-frame capture. mpv
> sources: https://mpv.io/ .

## 🖥️ System requirements

| Platform | Architecture                  | Minimum version                                               | Runtime dependencies                                                                                                                  |
|----------|-------------------------------|---------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------|
| Windows  | amd64 / arm64                 | Windows 10 1809+                                              | WebView2 (bootstrapped by the installer); NSIS installer embeds mpv                                                                    |
| macOS    | amd64 + arm64 (universal)     | macOS 12 Monterey+                                            | Built-in WKWebView; HEVC requires `brew install mpv`. UnBox automatically detects Homebrew / MacPorts / `mpv.app` |
| Linux    | amd64 / arm64                 | Ubuntu 24.04+ / Debian 13+ (GTK4 ≥ 4.14 + WebKitGTK 6.0 required) | `libgtk-4-1`, `libwebkitgtk-6.0-4`, `gstreamer1.0-libav`, `gstreamer1.0-plugins-bad`, `mpv` (declared automatically by the `.deb`) |

> The WebView2 Runtime ships arm64 builds for Windows 10 1809+, so both Windows
> architectures share the same minimum version.

> No Go / Node toolchain is needed at runtime — the frontend assets are compiled
> into the binary. The Linux `.deb` declares the GTK / WebKit / GStreamer
> dependencies; with the `.AppImage`, install them manually as described below.

> The Linux `.AppImage` does not install system dependencies automatically. If you
> hit WebKit's `WebVTT encoder` error or MP4 fails to play, run:
>
> ```bash
> sudo apt update
> sudo apt install gstreamer1.0-libav gstreamer1.0-plugins-bad
> ```
>
> Restart UnBox afterwards; MKV, HEVC, RTMP etc. still require `mpv`.

> 🐧 **Linux sandbox (userns)**: WebKitGTK sandboxes web processes with bubblewrap,
> which needs **unprivileged user namespaces**. Ubuntu 24.04+ restricts this via
> AppArmor by default. If the first run fails with
> `bwrap: setting up uid map: Permission denied`, run:
>
> ```bash
> sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0   # takes effect immediately
> echo 'kernel.apparmor_restrict_unprivileged_userns=0' | sudo tee /etc/sysctl.d/99-unbox.conf  # persist
> ```
>
> On older kernels (e.g. Ubuntu 22.04) use `kernel.unprivileged_userns_clone=1`
> instead. The app probes for this capability at startup and prints these
> instructions instead of crashing.

## 🚀 Usage

1. Open the **Settings** page and paste in a **VOD source** (TVBox single-line / FongMi multi-line JSON URL) or a **live source** (M3U / TXT / subscription URL).
2. On the **VOD** page, pick a line and a site, browse categories or search across all sites, then open a detail page and pick an episode to play.
3. On the **Live** page, pick a group and a channel, click to play.
4. On the **Library** page, add local folders and click "Rescan" to browse and play local videos; when no poster matches, formats the browser can decode (MP4 / WebM …) get an automatic first-frame capture, other formats fall back to mpv when available.
5. The **Home** page shows your watch history — click any entry to resume.

## 🔧 Build from source

```bash
# Toolchain (managed by mise, see mise.toml): Go 1.27, Node 22, Wails v3.0.0
mise install

# Dev mode (hot reload)
mise run dev

# Native build for the host platform
wails3 build            # current platform
mise run build:linux    # or build:win / build:mac
```

Release packaging runs on [GitHub Actions](.github/workflows/release.yml): pushing
a `v*` tag builds five targets — Linux amd64/arm64, Windows amd64/arm64, macOS
universal — and creates a Release with the artifacts attached.

## 🧱 Tech stack

- **Backend**: Go 1.27 + [Wails v3](https://v3.wails.io) (WebView2 / WKWebView / WebKitGTK)
- **Frontend**: Vue 3 + TypeScript + Vite, hls.js / mpegts.js
- **Storage**: SQLite (`modernc.org/sqlite`, pure Go, no CGO)

## 🗺️ Roadmap

- [x] Full hands-on testing and polish on Windows / Linux / macOS
- [x] M6.1 `csp_XBPQ` rule engine (category / list / detail / search / play)
- [x] M6.2 `csp_XYQHiker` rule engine (JSoup chains / simple XPath / JSONC tolerance / firstPage pagination)
- [ ] M6.3 `csp_` long tail, expanded case by case
- [ ] M6.4 optional remote spider bridge (only if there is a clear need)
- [x] M7.1 fix drpy2 site source selection (load `ext` rule scripts)
- [x] M7.2 ES Module loader (import/export, assets://, `__jsEvalReturn`)
- [x] M7.3 own `cat.js` shim (no bundled GPL resources) + `gbk.js` shim + `fyfilter` expansion
- [ ] M7.4 drpy2 / ESM real-site acceptance (the first-round report's `fyfilter`,
  `console`, masking, and the detail & playback chains of the tested sites are all
  fixed; still missing the `setInterval` shim and the upstream license-undeclared
  `模板.js` — see `docs/2026-10-17-m7-acceptance.md` and "Recent updates" in HANDOFF)
- [ ] M8.1 native AList provider (multi-drive, public/private, search)
- [ ] M8.2 native WebDAV provider (PROPFIND + Basic Auth)
- [ ] M8.3 optional Samba
- [ ] M8.4 optional cloud-share parsing (Quark/UC/Ali/115; as needed)

## ⚠️ Known limitations

- `csp_` JAR sites in FongMi multi-line sources: a JAR is Android DEX and cannot be
  executed by Go directly; however, the `ext` of `csp_XBPQ` and `csp_XYQHiker` is
  plaintext rule JSON and has been integrated via the Go rule engine (M6.1 / M6.2) —
  no JAR is downloaded or executed. The remaining `csp_` long tail and xpath
  (type=0) are not supported.
- `.js` spiders: FongMi js0, drpy2 (`var rule`, the provider loads `ext`) and ES
  Modules are supported; `cat.js` / `gbk.js` use our own shims (no bundled GPL
  resources), and drpy2's `fyfilter` / `filter_url` plus the filter UI are wired
  up. Remaining limits: scripts that depend on `setInterval` still fail (a
  synchronous `setTimeout` and a no-op `clearTimeout` are injected); the upstream
  license-undeclared `模板.js` is not distributed. See
  `docs/2026-10-17-m7-acceptance.md` for the real-site acceptance details.
- Lines that point to platform playback pages (bilibili / Tencent Video / iQIYI /
  Youku / Mango TV / Sohu / LeTV) require platform membership or a parsing service;
  the app states the reason and automatically tries the next line instead of
  failing silently.
- Netdisk sources: native AList / WebDAV providers are still planned (M8.1 / M8.2)
  and are not available yet. `QuarkShare` / `UCShare` / `AliShare` / `P115Share` /
  `PikPakShare` / `ThunderShare` depend on your own netdisk tokens and cloud APIs
  and are not supported; `Wogg` / `Wobg` depend on WebView / anti-scraping and are
  not advisable on desktop. System-level mounting is the current workaround.
- Linux WebKitGTK has no MSE, so HLS / FLV / TS automatically switch to mpv.

## 💝 Donate

UnBox is a free, open-source passion project maintained by one person. If you find
it useful and would like to support its development and maintenance, you can buy
the author a coffee ☕ via [Afdian](https://afdian.com/a/teaGod) (a Chinese
creator-support platform).

The in-app "Donation leaderboard" lists Afdian supporters (Settings → About →
Donation leaderboard).

You can also donate through the WeChat sponsor QR code.

<p align="center">
  <img src="build/wechat_sponsor_qrcode.jpg" width="512" height="512" alt="WeChat sponsor QR code" />
</p>

Every bit of support is deeply appreciated. And of course, not donating is
completely fine — the app will stay free and open source; using it and reporting
issues is already the best support. Thanks to everyone who uses UnBox. 🙏

## 📄 License

[MIT](LICENSE)
