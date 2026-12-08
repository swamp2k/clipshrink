# HANDOVER.md — ClipShrink (Working Title)

## 1. Problem & Goal
Gaming PCs (primarily used by kids) accumulate massive amounts of raw gameplay recordings from **Medal, NVIDIA ShadowPlay, AMD ReLive, and OBS**. The users have no knowledge of codecs, bitrates, or storage management. Most clips are bloated H.264; a few are poorly compressed HEVC.

**Goal:** Build a cross-platform (**Windows & Linux**) standalone video compression app that converts gameplay clips to **H.265 / HEVC** while keeping resolution, frame rate, and all audio/subtitle tracks intact.

### Core Principles
1. **Zero Friction:** No technical questions, no bitrate/CRF inputs, no dependency-install popups, and no scary error dumps.
2. **Standalone:** All dependencies (`ffmpeg` / `ffprobe`) are either bundled or silently downloaded on first run with a simple status line (*"Preparing video engine..."*).
3. **Clean & Unobtrusive:** Dark, modern, color-coded UI with a quiet **system tray icon**. No nagging popups.
4. **Stealth Admin (`pcwatch`):** Fully controllable and loggable via `pcwatch` (existing Go agent on Windows/Linux), with **zero** `pcwatch` branding, settings, or indicators exposed in the desktop UI.

---

## 2. System Architecture

Build this as **one headless core engine** and **two consumers**—do **not** build a separate background daemon or HTTP server for `pcwatch`.

```text
+-----------------------+          +---------------------------+
|   Desktop GUI App     |          |  pcwatch Go Agent         |
|  (Tauri or Wails)     |          |  (Existing Windows/Linux) |
|  - Tray icon          |          |  - Online watch & resume  |
|  - Drag & drop table  |          |  - Fullscreen / GPU gate  |
|  - Preview modal      |          |  - Reports stats to API   |
+-----------+-----------+          +-------------+-------------+
            |                                    |
            | spawns & reads NDJSON              | spawns & reads NDJSON
            v                                    v
+--------------------------------------------------------------+
|                  clipshrink-cli (Core Engine)                |
|  - HW Encoder Auto-Probe (NVENC / QSV / AMF / VAAPI / CPU)   |
|  - Snippet-based Size Estimator                              |
|  - Atomic HEVC Transcoder + Stream/Timestamp Preservation    |
|  - COPYRIGHT Tagging + Local Skip-Cache + Temp File Sweeper  |
+--------------------------------------------------------------+
```

* **Recommended Stack:** Go or Rust for `clipshrink-cli`, wrapped in **Wails** (Go) or **Tauri** (Rust) for the lightweight cross-platform desktop GUI + system tray.
* **No Silent Guessing:** Do not add unrequested features, settings menus, or codec selectors.

---

## 3. Core Engine Specification (`clipshrink-cli`)

### 3.1 Hardware Acceleration Auto-Detection

On startup (or first probe), test available encoders using a **1-second synthetic test encode** to confirm the driver actually works before enabling HW acceleration. Priority order:

1. **NVIDIA NVENC** (`hevc_nvenc`)
2. **Intel Quick Sync** (`hevc_qsv`)
3. **AMD AMF** (`hevc_amf` on Windows) / **VAAPI** (`hevc_vaapi` on Linux)
4. **Software Fallback** (`libx265`)

Expose the active backend cleanly in status output (GUI shows only `HW Acceleration: Active` or `Software Mode`—no encoder jargon).

### 3.2 Stream & Metadata Preservation ("Same Everything, New Codec")

Every transcode must preserve:

* **Video:** Same resolution, same frame rate / VFR timestamps (`-fps_mode passthrough`), same color space where supported.
* **Audio & Subtitles:** Map all streams (`-map 0:v:0 -map 0:a? -map 0:s?`) and copy audio untouched (`-c:a copy`) so multi-track OBS/Medal recordings (game + mic + Discord) are never lost.
* **File Timestamps:** Preserve original file `mtime` after encoding so chronological clip libraries stay in order.
* **No Renaming:** Output files must keep their exact original filenames.
* If **Overwrite** is enabled: atomically replace the original file.
* If **Overwrite** is disabled (default in manual GUI): save the output inside a `Compressed/` subfolder next to the original file using the exact same filename.

### 3.3 Compression Presets

Expose exactly three user-facing presets (calibrated per hardware backend):

* **`Low`** — Light compression, near-lossless visual quality.
* **`Balanced`** *(Default)* — Sweet spot for 1080p/1440p 60fps gameplay clips.
* **`High`** — Aggressive space savings for large libraries.

### 3.4 Estimator (`Estimate`)

* `Est. New Size` starts empty (`—`) when files are added.
* When `Estimate` is triggered:
1. Run `ffprobe` to inspect duration, bitrate, resolution, fps, and codec.
2. Encode a short **2-second mid-clip sample** (e.g., at 50% duration) using the active HW encoder and selected preset to measure actual compression ratio on that specific footage.
3. Extrapolate estimated final size and savings percentage.

* **Bloated HEVC Handling:** Do **not** blindly skip files just because `codec == hevc`. Only skip if the file carries the processed tag, is in the skip-cache, or the estimator predicts negligible savings.

### 3.5 Safety Rail & Crash-Proof Atomic Writes

* **Never overwrite in place.** Always encode to `.<original_filename>.clipshrink.tmp` in the target directory.
* **Post-encode verification:** Run `ffprobe` on the `.tmp` file to verify valid container, matching stream count, and duration within tolerance (±1s).
* **Size Guardrail:** If the new file is **not at least 10% smaller** than the original, delete `.tmp`, keep the original untouched, and record the file in the local skip-cache as `optimal`.
* **Atomic Swap:** Only after passing verification and size check, move `.tmp` into place (replacing original if `--overwrite` is set) and restore original `mtime`.
* **Crash / Power-Off Recovery:** On every startup (GUI or CLI), sweep target directories and delete any orphaned `*.clipshrink.tmp` files. Combined with tagging, this gives completely stateless, crash-proof resume if a PC is powered off mid-encode.

### 3.6 Tagging & Idempotency (No Renaming)

* **Processed Files:** Write a standardized `COPYRIGHT` container metadata tag during the `ffmpeg` encode:
* Format: `clipshrink:v1:<preset>` (e.g., `clipshrink:v1:balanced`)
* Supported natively in both MP4 (`©cpy`) and MKV (`COPYRIGHT`), surviving Windows, Linux, SMB, and Unraid.

* **Skipped / Optimal Files:** Do not remux a multi-GB file just to add a tag. Store `(partial_file_hash, file_size, mtime, status)` in a lightweight local JSON/SQLite cache in the app data directory so both GUI and `pcwatch` skip already-checked optimal files instantly.

### 3.7 Priority & Resource Control

* CLI flag `--low-priority`:
* **Windows:** `IDLE_PRIORITY_CLASS` + Background I/O mode (`PROCESS_MODE_BACKGROUND_BEGIN`).
* **Linux:** `nice -n 19` + `ionice -c 3` (idle I/O class).

### 3.8 CLI Interface Contract (for GUI & `pcwatch`)

All commands support `--json` for newline-delimited JSON (NDJSON) progress and result streaming on `stdout`:

* `clipshrink-cli probe --json` → Returns detected HW encoder and readiness.
* `clipshrink-cli scan <paths...> --json` → Lists eligible clips (excluding tagged/cached files), current size, and codec.
* `clipshrink-cli estimate <paths...> --preset <low|balanced|high> --json` → Streams per-file estimated new size.
* `clipshrink-cli run <paths...> --preset <low|balanced|high> [--overwrite] [--low-priority] [--max-files N] --json` → Processes queue, streaming per-file progress `%`, actual new size, bytes saved, and final summary.
* **Cancellation (`SIGINT` / `SIGTERM`):** Immediately terminates active `ffmpeg` process, deletes `.clipshrink.tmp`, leaves original intact, and exits cleanly.

---

## 4. Desktop UI & UX Specification

### 4.1 Layout

* **Window:** Clean dark slate minimalist design, single window, no menu bars or hidden settings tabs.
* **System Tray:** App lives quietly in the system tray when closed/minimized. Tray menu has only: **Open ClipShrink** and **Quit**.
* **Left Panel (~70% width):**
* **File Table** with columns: `File`, `Current Size`, `Codec`, `Est. New Size`.
* Supports full-window **Drag & Drop** for files and folders.
* **Empty State:** When the list is empty, display a subtle one-click button inside the table area: **"Scan my game clips"** (auto-checks standard default paths for Medal, ShadowPlay, ReLive, and OBS).
* **Row Color Indicators:**
* Gray (`—`): Queued, not estimated yet.
* Cyan (`~460 MB`): Estimated.
* Green (`215 MB ✓` + subtle **Eye icon**): Completed.
* Amber: Skipped (already processed / already optimal).
* Red: Error (short human-readable reason, never raw `ffmpeg` logs).

* **Before/After Preview:** Clicking the **Eye icon** on any completed row opens a lightweight 3-second looping split-screen comparison (*"1.42 GB vs. 460 MB — spot the difference?"*) to build user trust before they enable overwrite.
* **Below Table:** Checkbox `Overwrite existing files` (unchecked by default) with helper text: *"Save directly over original files (recommended for saving space)"*.

* **Right Sidebar (~30% width):**
* Top group: `+ Add File`, `+ Add Folder`, subtle *"Drag and drop files here"* hint.
* Middle group: `Clear`, `Estimate` (blue), `Run` (green), `Stop` (muted red — **no Pause button**).
* **Button State Rules:** `Stop` is disabled unless a run is active. Clicking `Stop` aborts the current file, deletes its `.tmp` file, and leaves the file queued in the list.
* Bottom group: `Compression` segmented pill selector: `Low` | **`Balanced`** | `High`.

* **Footer Bar:**
* Left: Engine status (`Ready — Hardware Acceleration Enabled` or active progress).
* Right: Emerald-accented dopamine badge showing human-relatable space savings, e.g.: `Space saved: 42 GB (that's a whole AAA game)` (scales dynamically: USB stick → Indie game → AAA game → Whole new SSD).

---

## 5. `pcwatch` Integration Plan (Separate Phase, Engine-Ready Now)

Because kids' PCs are powered off at night and often shut down mid-session, `pcwatch` acts as the **daytime pit crew**:

1. **Online Watch & Resume:** When `pcwatch` detects a managed PC is online, it checks configured clip directories and invokes `clipshrink-cli run --preset balanced --overwrite --low-priority --max-files 1 --json`.
2. **Game-Gate (Critical):** Low CPU/I/O priority alone does **not** prevent NVENC/GPU frame-time spikes during gaming or instant-replay recording. Before launching each file, `pcwatch` must check:
* No fullscreen game process is in the foreground, **and**
* GPU 3D utilization is below ~35%.
* If a game launches mid-run, `pcwatch` sends `SIGTERM` to `clipshrink-cli` (clean abort + `.tmp` cleanup) and waits until the PC is idle again.

3. **Telemetry:** `pcwatch` parses the NDJSON stream and logs clips processed, total GB saved, and errors to the `pcwatch` dashboard.
4. **Zero UI Leakage:** The desktop GUI never mentions `pcwatch`. If background runs saved space, the GUI's lifetime "Space saved" counter simply reflects it naturally the next time the user opens the app.

---

## 6. Build Order (Recommended Milestones)

1. **Milestone 1 (Core CLI):** HW auto-probe, `ffprobe` scanner, snippet estimator, HEVC transcoder with `-map 0` + `COPYRIGHT` tag + atomic `.tmp` swap + NDJSON output. Test on a real folder of mixed Medal/OBS/ShadowPlay clips.
2. **Milestone 2 (Desktop GUI + Tray):** Build the exact UI layout from the mockup, wire drag-and-drop, Run/Stop, "Scan my game clips", space-saved badge, before/after preview modal, and system tray.
3. **Milestone 3 (Packaging):** Bundle or silent-fetch `ffmpeg`/`ffprobe` for Windows (`.exe` / portable `.zip`) and Linux (AppImage / binary).
4. **Milestone 4 (`pcwatch` Hook):** Add the game-gated runner and NDJSON status reporting into `swamp2k/pcwatch`.
