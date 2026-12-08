(() => {
  const app = () => window.go && window.go.gui && window.go.gui.App;
  const rt = () => window.runtime;

  const state = {
    files: [],
    running: false,
    preset: "balanced",
    overwrite: false,
    engineReady: false,
    sortKey: null,
    sortDir: "asc",
    selected: new Set(),
    lastSelectedIndex: -1,
    ctxTargetPath: null,
  };

  const els = {
    tbody: document.getElementById("file-tbody"),
    tableScroll: document.querySelector(".table-scroll"),
    emptyState: document.getElementById("empty-state"),
    emptyFeedback: document.getElementById("empty-feedback"),
    btnScanClips: document.getElementById("btn-scan-clips"),
    chkOverwrite: document.getElementById("chk-overwrite"),
    btnAddFile: document.getElementById("btn-add-file"),
    btnAddFolder: document.getElementById("btn-add-folder"),
    btnRemove: document.getElementById("btn-remove"),
    btnClear: document.getElementById("btn-clear"),
    btnEstimate: document.getElementById("btn-estimate"),
    btnRun: document.getElementById("btn-run"),
    btnStop: document.getElementById("btn-stop"),
    titlebar: document.getElementById("titlebar"),
    btnWinMin: document.getElementById("btn-win-min"),
    btnWinMax: document.getElementById("btn-win-max"),
    btnWinClose: document.getElementById("btn-win-close"),
    presetPills: document.getElementById("preset-pills"),
    statusDot: document.getElementById("status-dot"),
    engineStatus: document.getElementById("engine-status"),
    spaceSavedBadge: document.getElementById("space-saved-badge"),
    dropOverlay: document.getElementById("drop-overlay"),
    previewModal: document.getElementById("preview-modal"),
    previewTitle: document.getElementById("preview-title"),
    previewSub: document.getElementById("preview-sub"),
    previewLoading: document.getElementById("preview-loading"),
    previewStage: document.getElementById("preview-stage"),
    btnClosePreview: document.getElementById("btn-close-preview"),
    btnPreviewPlay: document.getElementById("btn-preview-play"),
    vidBefore: document.getElementById("vid-before"),
    vidAfter: document.getElementById("vid-after"),
    vidBeforeWrap: document.getElementById("vid-before-wrap"),
    compareDivider: document.getElementById("compare-divider"),
    videoCompare: document.getElementById("video-compare"),
    contextMenu: document.getElementById("context-menu"),
    mediaInfoModal: document.getElementById("mediainfo-modal"),
    miTitle: document.getElementById("mi-title"),
    miSub: document.getElementById("mi-sub"),
    miBody: document.getElementById("mi-body"),
    btnCloseMediaInfo: document.getElementById("btn-close-mediainfo"),
    confirmClearModal: document.getElementById("confirm-clear-modal"),
    confirmClearText: document.getElementById("confirm-clear-text"),
    btnCloseClear: document.getElementById("btn-close-clear"),
    btnCancelClear: document.getElementById("btn-cancel-clear"),
    btnConfirmClear: document.getElementById("btn-confirm-clear"),
  };

  function formatBytes(b) {
    if (!b || b <= 0) return "0 MB";
    const gb = 1024 * 1024 * 1024;
    const mb = 1024 * 1024;
    if (b >= gb) return (b / gb).toFixed(2) + " GB";
    if (b >= mb) return Math.round(b / mb) + " MB";
    return Math.round(b / 1024) + " KB";
  }

  function statusIconHTML(f) {
    switch (f.status) {
      case "running":
        return `<span class="status-icon status-icon-running" title="Compressing..."><svg width="16" height="16" viewBox="0 0 16 16" fill="none"><circle cx="8" cy="8" r="6" stroke="currentColor" stroke-width="2" stroke-opacity="0.25"/><path d="M14 8a6 6 0 0 0-6-6" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg></span>`;
      case "estimated":
        return `<span class="status-icon status-icon-estimated" title="Estimated"><svg width="16" height="16" viewBox="0 0 16 16" fill="none"><circle cx="8" cy="8" r="6.5" stroke="currentColor" stroke-width="1.5"/><path d="M8 5v6m0 0-2.5-2.5M8 11l2.5-2.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg></span>`;
      case "completed":
        return `<span class="status-icon status-icon-completed" title="Completed"><svg width="16" height="16" viewBox="0 0 16 16" fill="none"><circle cx="8" cy="8" r="6.5" fill="currentColor" fill-opacity="0.15" stroke="currentColor" stroke-width="1.5"/><path d="M5.2 8.2 7 10l3.8-4" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"/></svg></span>`;
      case "skipped": {
        const tip = f.skipReason === "already_in_compressed"
          ? "Original untouched — compressed copy already exists in Compressed/"
          : f.skipReason === "already_optimal"
            ? "Already optimal — skipped"
            : "Already processed — skipped";
        return `<span class="status-icon status-icon-skipped" title="${tip}"><svg width="16" height="16" viewBox="0 0 16 16" fill="none"><circle cx="8" cy="8" r="6.5" fill="currentColor" fill-opacity="0.15" stroke="currentColor" stroke-width="1.5"/><path d="M6 5.5v5l4-2.5-4-2.5z" fill="currentColor"/><line x1="11" y1="5.5" x2="11" y2="10.5" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg></span>`;
      }
      case "error":
        return `<span class="status-icon status-icon-error" title="${f.error || "Error"}"><svg width="16" height="16" viewBox="0 0 16 16" fill="none"><circle cx="8" cy="8" r="6.5" fill="currentColor" fill-opacity="0.15" stroke="currentColor" stroke-width="1.5"/><line x1="8" y1="4.8" x2="8" y2="8.6" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/><circle cx="8" cy="11" r="0.9" fill="currentColor"/></svg></span>`;
      default:
        return `<span class="status-icon status-icon-queued" title="Queued"><svg width="14" height="14" viewBox="0 0 14 14" fill="none"><circle cx="7" cy="7" r="4.5" stroke="currentColor" stroke-width="1.5"/></svg></span>`;
    }
  }

  function getSortedFiles() {
    if (!state.sortKey) return state.files;
    const dir = state.sortDir === "desc" ? -1 : 1;
    const statusOrder = { running: 0, queued: 1, estimated: 2, completed: 3, skipped: 4, error: 5 };
    return [...state.files].sort((a, b) => {
      let cmp = 0;
      switch (state.sortKey) {
        case "name":
          cmp = (a.name || "").localeCompare(b.name || "", undefined, { sensitivity: "base" });
          break;
        case "size":
          cmp = (a.sizeBytes || 0) - (b.sizeBytes || 0);
          break;
        case "codec":
          cmp = (a.codec || "").localeCompare(b.codec || "", undefined, { sensitivity: "base" });
          break;
        case "est": {
          const va = a.status === "completed" ? (a.newSizeBytes || 0) : a.status === "estimated" ? (a.estimatedNewBytes || 0) : Number.MAX_SAFE_INTEGER;
          const vb = b.status === "completed" ? (b.newSizeBytes || 0) : b.status === "estimated" ? (b.estimatedNewBytes || 0) : Number.MAX_SAFE_INTEGER;
          cmp = va - vb;
          break;
        }
        case "status":
          cmp = (statusOrder[a.status] ?? 9) - (statusOrder[b.status] ?? 9);
          break;
      }
      return cmp * dir;
    });
  }

  function updateSortHeaders() {
    document.querySelectorAll("th.sortable").forEach((th) => {
      const arrow = th.querySelector(".sort-arrow");
      if (!arrow) return;
      if (th.dataset.sort === state.sortKey) {
        arrow.textContent = state.sortDir === "asc" ? "▲" : "▼";
      } else {
        arrow.textContent = "";
      }
    });
  }

  function pruneSelection() {
    const valid = new Set(state.files.map((f) => f.path));
    for (const p of state.selected) {
      if (!valid.has(p)) state.selected.delete(p);
    }
  }

  function renderTable() {
    pruneSelection();
    updateSortHeaders();
    els.tbody.innerHTML = "";
    if (state.files.length === 0) {
      els.emptyState.classList.remove("hidden");
    } else {
      els.emptyState.classList.add("hidden");
    }

    const displayFiles = getSortedFiles();
    displayFiles.forEach((f, rowIdx) => {
      const tr = document.createElement("tr");
      tr.dataset.path = f.path;
      if (state.selected.has(f.path)) {
        tr.classList.add("selected");
      }

      tr.addEventListener("click", (e) => {
        if (e.target.closest("button")) return;
        hideContextMenu();
        if (e.shiftKey && state.lastSelectedIndex >= 0 && state.lastSelectedIndex < displayFiles.length) {
          if (!e.ctrlKey && !e.metaKey) state.selected.clear();
          const start = Math.min(state.lastSelectedIndex, rowIdx);
          const end = Math.max(state.lastSelectedIndex, rowIdx);
          for (let i = start; i <= end; i++) {
            state.selected.add(displayFiles[i].path);
          }
        } else if (e.ctrlKey || e.metaKey) {
          if (state.selected.has(f.path)) {
            state.selected.delete(f.path);
          } else {
            state.selected.add(f.path);
          }
          state.lastSelectedIndex = rowIdx;
        } else {
          state.selected.clear();
          state.selected.add(f.path);
          state.lastSelectedIndex = rowIdx;
        }
        renderTable();
      });

      tr.addEventListener("contextmenu", (e) => {
        e.preventDefault();
        if (!state.selected.has(f.path)) {
          state.selected.clear();
          state.selected.add(f.path);
          state.lastSelectedIndex = rowIdx;
          renderTable();
        }
        showContextMenu(e.clientX, e.clientY, f.path);
      });

      const tdFile = document.createElement("td");
      const nameDiv = document.createElement("div");
      nameDiv.className = "file-name";
      nameDiv.title = f.path;
      nameDiv.textContent = f.name;
      tdFile.appendChild(nameDiv);

      const tdSize = document.createElement("td");
      tdSize.textContent = f.sizeText || formatBytes(f.sizeBytes);

      const tdCodec = document.createElement("td");
      const pill = document.createElement("span");
      pill.className = "codec-pill";
      pill.textContent = f.codec || "—";
      tdCodec.appendChild(pill);

      const tdEst = document.createElement("td");

      if (f.status === "running") {
        const pWrap = document.createElement("div");
        pWrap.className = "progress-wrap";
        const barBg = document.createElement("div");
        barBg.className = "progress-bar-bg";
        const barFill = document.createElement("div");
        barFill.className = "progress-bar-fill";
        barFill.style.width = Math.min(100, Math.max(0, f.progressPercent || 0)).toFixed(1) + "%";
        barBg.appendChild(barFill);

        const lbl = document.createElement("div");
        lbl.className = "progress-label";
        lbl.textContent = `${Math.round(f.progressPercent || 0)}%` + (f.speed ? ` • ${f.speed}` : "");
        pWrap.appendChild(barBg);
        pWrap.appendChild(lbl);
        tdEst.appendChild(pWrap);
      } else if (f.status === "estimated") {
        const sp = document.createElement("span");
        sp.className = "status-estimated";
        sp.textContent = `~${formatBytes(f.estimatedNewBytes)}`;
        tdEst.appendChild(sp);
      } else if (f.status === "completed") {
        const sp = document.createElement("span");
        sp.className = "status-completed";
        sp.textContent = `${formatBytes(f.newSizeBytes)} ✓`;
        tdEst.appendChild(sp);
      } else if (f.status === "skipped") {
        const sp = document.createElement("span");
        sp.className = "status-skipped";
        if (f.skipReason === "already_in_compressed") {
          sp.textContent = "In Compressed";
          sp.title = `Original untouched — compressed copy exists in Compressed/ (${formatBytes(f.newSizeBytes)}). Enable 'Overwrite existing files' to replace the original.`;
        } else if (f.skipReason === "already_optimal") {
          sp.textContent = "Optimal";
        } else {
          sp.textContent = "Processed";
        }
        tdEst.appendChild(sp);
      } else if (f.status === "error") {
        const sp = document.createElement("span");
        sp.className = "status-error";
        sp.textContent = f.error || "Error";
        tdEst.appendChild(sp);
      } else {
        const sp = document.createElement("span");
        sp.className = "status-queued";
        sp.textContent = "—";
        tdEst.appendChild(sp);
      }

      const tdStatus = document.createElement("td");
      tdStatus.className = "col-status";
      const statusCell = document.createElement("div");
      statusCell.className = "status-cell";
      if (f.canPreview) {
        const eye = document.createElement("button");
        eye.type = "button";
        eye.className = "eye-btn";
        eye.title = "Compare before & after";
        eye.textContent = "👁";
        eye.addEventListener("click", () => openPreview(f.path));
        statusCell.appendChild(eye);
      }
      statusCell.insertAdjacentHTML("beforeend", statusIconHTML(f));
      tdStatus.appendChild(statusCell);

      tr.appendChild(tdFile);
      tr.appendChild(tdSize);
      tr.appendChild(tdCodec);
      tr.appendChild(tdEst);
      tr.appendChild(tdStatus);
      els.tbody.appendChild(tr);
    });

    updateButtons();
  }

  function updateButtons() {
    const hasQueued = state.files.some((f) => f.status === "queued" || f.status === "estimated");
    els.btnRemove.disabled = state.running || state.selected.size === 0;
    els.btnClear.disabled = state.running || state.files.length === 0;
    els.btnAddFile.disabled = state.running;
    els.btnAddFolder.disabled = state.running;
    els.btnScanClips.disabled = state.running;
    els.btnEstimate.disabled = state.running || !state.engineReady || !hasQueued;
    els.btnRun.disabled = state.running || !state.engineReady || !hasQueued;
    els.btnStop.disabled = !state.running;
    els.chkOverwrite.disabled = state.running;
  }

  function applyEngineStatus(eng) {
    state.engineReady = !!eng.ready;
    els.engineStatus.textContent = eng.statusLabel || "Preparing video engine...";
    els.statusDot.classList.remove("ready", "error");
    if (eng.ready) {
      els.statusDot.classList.add("ready");
    } else if (eng.error) {
      els.statusDot.classList.add("error");
    }
    updateButtons();
  }

  function applyStats(stats) {
    if (stats && stats.badgeText) {
      els.spaceSavedBadge.textContent = stats.badgeText;
    }
  }

  function handleCliEvent(ev) {
    const idx = ev.path ? state.files.findIndex((f) => f.path === ev.path) : -1;
    switch (ev.type) {
      case "estimate_result":
        if (idx >= 0) {
          state.files[idx].status = "estimated";
          state.files[idx].estimatedNewBytes = ev.estimated_new_bytes;
          state.files[idx].estimatedSavePct = ev.estimated_save_pct;
          renderTable();
        }
        break;
      case "estimate_complete":
      case "run_complete":
      case "cancelled":
        state.running = false;
        renderTable();
        break;
      case "file_start":
        if (idx >= 0) {
          state.files[idx].status = "running";
          state.files[idx].progressPercent = 0;
          state.files[idx].speed = "";
          renderTable();
        }
        break;
      case "file_progress":
        if (idx >= 0) {
          state.files[idx].status = "running";
          state.files[idx].progressPercent = ev.percent || 0;
          state.files[idx].speed = ev.speed || "";
          renderTable();
        }
        break;
      case "file_complete":
        if (idx >= 0) {
          state.files[idx].status = "completed";
          state.files[idx].outputPath = ev.output_path;
          state.files[idx].newSizeBytes = ev.new_size_bytes;
          state.files[idx].bytesSaved = ev.bytes_saved;
          state.files[idx].savingsPercent = ev.savings_percent;
          state.files[idx].progressPercent = 100;
          state.files[idx].canPreview = !!(ev.output_path && ev.output_path !== ev.path);
          renderTable();
        }
        break;
      case "file_skipped":
        if (idx >= 0) {
          state.files[idx].status = "skipped";
          state.files[idx].skipReason = ev.skip_reason;
          renderTable();
        }
        break;
      case "file_error":
        if (idx >= 0) {
          state.files[idx].status = "error";
          state.files[idx].error = ev.error;
          renderTable();
        }
        break;
    }
  }

  // Preview Modal
  async function openPreview(filePath) {
    els.previewModal.classList.remove("hidden");
    els.previewLoading.classList.remove("hidden");
    els.previewStage.classList.add("hidden");
    els.previewTitle.textContent = "Spot the difference?";
    els.previewSub.textContent = "3-second mid-clip comparison";

    try {
      const res = await app().GeneratePreview(filePath);
      els.previewTitle.textContent = `${res.originalSizeText} vs. ${res.newSizeText} — spot the difference?`;
      els.previewSub.textContent = `${res.savingsPercent.toFixed(1)}% smaller`;
      els.vidBefore.src = res.beforeUrl;
      els.vidAfter.src = res.afterUrl;
      els.previewLoading.classList.add("hidden");
      els.previewStage.classList.remove("hidden");
      setSplit(50);
      els.vidBefore.currentTime = 0;
      els.vidAfter.currentTime = 0;
      els.vidBefore.play().catch(() => {});
      els.vidAfter.play().catch(() => {});
      els.btnPreviewPlay.textContent = "Pause";
    } catch (err) {
      els.previewLoading.classList.add("hidden");
      els.previewSub.textContent = String(err);
    }
  }

  function closePreview() {
    els.previewModal.classList.add("hidden");
    els.vidBefore.pause();
    els.vidAfter.pause();
    els.vidBefore.removeAttribute("src");
    els.vidAfter.removeAttribute("src");
  }

  function setSplit(pct) {
    const clamped = Math.min(100, Math.max(0, pct));
    els.vidBeforeWrap.style.clipPath = `inset(0 ${100 - clamped}% 0 0)`;
    els.compareDivider.style.left = `${clamped}%`;
  }

  let draggingSplit = false;
  els.videoCompare.addEventListener("pointerdown", (e) => {
    draggingSplit = true;
    const rect = els.videoCompare.getBoundingClientRect();
    setSplit(((e.clientX - rect.left) / rect.width) * 100);
  });
  window.addEventListener("pointermove", (e) => {
    if (!draggingSplit) return;
    const rect = els.videoCompare.getBoundingClientRect();
    setSplit(((e.clientX - rect.left) / rect.width) * 100);
  });
  window.addEventListener("pointerup", () => {
    draggingSplit = false;
  });

  els.btnClosePreview.addEventListener("click", closePreview);
  els.btnPreviewPlay.addEventListener("click", () => {
    if (els.vidBefore.paused) {
      els.vidBefore.play().catch(() => {});
      els.vidAfter.play().catch(() => {});
      els.btnPreviewPlay.textContent = "Pause";
    } else {
      els.vidBefore.pause();
      els.vidAfter.pause();
      els.btnPreviewPlay.textContent = "Play";
    }
  });
  window.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      hideContextMenu();
      if (!els.previewModal.classList.contains("hidden")) closePreview();
      if (!els.mediaInfoModal.classList.contains("hidden")) closeMediaInfo();
      if (!els.confirmClearModal.classList.contains("hidden")) closeClearConfirm();
      return;
    }
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "a") {
      if (state.files.length > 0 && els.previewModal.classList.contains("hidden") && els.mediaInfoModal.classList.contains("hidden") && els.confirmClearModal.classList.contains("hidden")) {
        e.preventDefault();
        state.selected = new Set(state.files.map((f) => f.path));
        renderTable();
      }
      return;
    }
    if (e.key === "Delete" && !state.running && state.selected.size > 0) {
      if (els.previewModal.classList.contains("hidden") && els.mediaInfoModal.classList.contains("hidden") && els.confirmClearModal.classList.contains("hidden")) {
        removeSelectedFiles();
      }
    }
  });

  // Sortable headers
  document.querySelectorAll("th.sortable").forEach((th) => {
    th.addEventListener("click", () => {
      const key = th.dataset.sort;
      if (state.sortKey === key) {
        state.sortDir = state.sortDir === "asc" ? "desc" : "asc";
      } else {
        state.sortKey = key;
        state.sortDir = key === "size" ? "desc" : "asc";
      }
      renderTable();
    });
  });

  // Context Menu
  function showContextMenu(x, y, targetPath) {
    state.ctxTargetPath = targetPath;
    const rmBtn = els.contextMenu.querySelector('[data-action="remove"]');
    if (rmBtn) {
      rmBtn.disabled = state.running;
      rmBtn.textContent = state.selected.size > 1 ? `Remove (${state.selected.size})` : "Remove";
    }
    els.contextMenu.classList.remove("hidden");
    const rect = els.contextMenu.getBoundingClientRect();
    const left = Math.min(x, window.innerWidth - rect.width - 8);
    const top = Math.min(y, window.innerHeight - rect.height - 8);
    els.contextMenu.style.left = Math.max(8, left) + "px";
    els.contextMenu.style.top = Math.max(8, top) + "px";
  }

  function hideContextMenu() {
    els.contextMenu.classList.add("hidden");
    state.ctxTargetPath = null;
  }

  window.addEventListener("click", (e) => {
    if (!e.target.closest("#context-menu")) hideContextMenu();
  });
  window.addEventListener("resize", hideContextMenu);
  if (els.tableScroll) els.tableScroll.addEventListener("scroll", hideContextMenu);

  els.contextMenu.addEventListener("click", async (e) => {
    const btn = e.target.closest(".ctx-item");
    if (!btn || btn.disabled) return;
    const action = btn.dataset.action;
    const targetPath = state.ctxTargetPath;
    hideContextMenu();
    if (!targetPath || !app()) return;

    switch (action) {
      case "play":
        app().PlayFile(targetPath);
        break;
      case "mediainfo":
        openMediaInfo(targetPath);
        break;
      case "reveal":
        app().OpenFileLocation(targetPath);
        break;
      case "copy": {
        const paths = state.selected.size > 1 ? [...state.selected].join("\n") : targetPath;
        try {
          await app().CopyText(paths);
        } catch {
          navigator.clipboard?.writeText(paths).catch(() => {});
        }
        break;
      }
      case "remove":
        removeSelectedFiles();
        break;
    }
  });

  // Media Info Modal
  async function openMediaInfo(filePath) {
    els.mediaInfoModal.classList.remove("hidden");
    els.miTitle.textContent = "Media Info";
    els.miSub.textContent = "Inspecting file...";
    els.miBody.innerHTML = `<div class="preview-loading"><div class="spinner"></div><span>Reading metadata...</span></div>`;

    try {
      const info = await app().GetMediaInfo(filePath);
      els.miTitle.textContent = info.fileName;
      els.miSub.textContent = `${info.videoCodec} • ${info.resolution} • ${info.fps}`;

      const audioHTML = (info.audioTracks && info.audioTracks.length > 0)
        ? info.audioTracks.map((t) => `<div class="track-pill">${t}</div>`).join("")
        : `<div class="track-pill">No audio tracks</div>`;
      const subHTML = (info.subtitleTracks && info.subtitleTracks.length > 0)
        ? info.subtitleTracks.map((s) => `<div class="track-pill">${s}</div>`).join("")
        : "";

      els.miBody.innerHTML = `
        <div class="mi-path">${info.fullPath}</div>
        <div class="info-grid">
          <div class="info-item"><div class="info-label">Size</div><div class="info-val">${info.sizeText}</div></div>
          <div class="info-item"><div class="info-label">Duration</div><div class="info-val">${info.durationText}</div></div>
          <div class="info-item"><div class="info-label">Video</div><div class="info-val">${info.videoCodec} (${info.resolution}, ${info.fps})</div></div>
          <div class="info-item"><div class="info-label">Bitrate (Total / Video)</div><div class="info-val">${info.totalBitrateText} / ${info.videoBitrateText}</div></div>
          <div class="info-item"><div class="info-label">Pixel Format</div><div class="info-val">${info.pixFmt}</div></div>
          <div class="info-item"><div class="info-label">Color</div><div class="info-val">${info.colorSpace} (${info.colorRange})</div></div>
        </div>
        <div>
          <div class="info-label" style="margin-bottom:6px;">Audio Tracks</div>
          <div class="track-list">${audioHTML}</div>
        </div>
        ${subHTML ? `<div><div class="info-label" style="margin-bottom:6px;">Subtitle Tracks</div><div class="track-list">${subHTML}</div></div>` : ""}
        ${info.clipShrinkTag ? `<div class="track-pill" style="color:var(--green);">Tag: ${info.clipShrinkTag}</div>` : ""}
      `;
    } catch (err) {
      els.miSub.textContent = "Failed to inspect file";
      els.miBody.innerHTML = `<div class="status-error">${String(err)}</div>`;
    }
  }

  function closeMediaInfo() {
    els.mediaInfoModal.classList.add("hidden");
  }
  els.btnCloseMediaInfo.addEventListener("click", closeMediaInfo);
  els.mediaInfoModal.addEventListener("click", (e) => {
    if (e.target === els.mediaInfoModal) closeMediaInfo();
  });

  // Remove & Clear Confirmation
  async function removeSelectedFiles() {
    if (state.running || state.selected.size === 0 || !app()) return;
    const paths = [...state.selected];
    state.selected.clear();
    await app().RemoveFiles(paths);
  }

  function openClearConfirm() {
    if (state.running || state.files.length === 0) return;
    els.confirmClearText.textContent = `Remove all ${state.files.length} file${state.files.length === 1 ? "" : "s"} from the list?`;
    els.confirmClearModal.classList.remove("hidden");
  }

  function closeClearConfirm() {
    els.confirmClearModal.classList.add("hidden");
  }

  els.btnCloseClear.addEventListener("click", closeClearConfirm);
  els.btnCancelClear.addEventListener("click", closeClearConfirm);
  els.confirmClearModal.addEventListener("click", (e) => {
    if (e.target === els.confirmClearModal) closeClearConfirm();
  });
  els.btnConfirmClear.addEventListener("click", async () => {
    closeClearConfirm();
    state.selected.clear();
    if (app()) await app().ClearFiles();
  });

  // Drag visual feedback
  let dragDepth = 0;
  window.addEventListener("dragenter", (e) => {
    e.preventDefault();
    dragDepth++;
    els.dropOverlay.classList.remove("hidden");
  });
  window.addEventListener("dragleave", (e) => {
    e.preventDefault();
    dragDepth = Math.max(0, dragDepth - 1);
    if (dragDepth === 0) els.dropOverlay.classList.add("hidden");
  });
  window.addEventListener("dragover", (e) => e.preventDefault());
  window.addEventListener("drop", (e) => {
    e.preventDefault();
    dragDepth = 0;
    els.dropOverlay.classList.add("hidden");
  });

  // Window titlebar controls
  els.btnWinMin.addEventListener("click", () => rt() && rt().WindowMinimise());
  els.btnWinMax.addEventListener("click", () => rt() && rt().WindowToggleMaximise());
  els.titlebar.addEventListener("dblclick", (e) => {
    if (!e.target.closest(".titlebar-controls") && rt()) {
      rt().WindowToggleMaximise();
    }
  });
  els.btnWinClose.addEventListener("click", () => app() && app().HideToTray());

  // Controls
  els.btnAddFile.addEventListener("click", () => app().PickFiles());
  els.btnAddFolder.addEventListener("click", () => app().PickFolder());
  els.btnScanClips.addEventListener("click", async () => {
    if (!app()) return;
    els.btnScanClips.disabled = true;
    els.btnScanClips.textContent = "Scanning...";
    if (els.emptyFeedback) els.emptyFeedback.textContent = "";
    try {
      const res = await app().ScanDefaultGameClips();
      if (res && res.addedCount === 0 && els.emptyFeedback) {
        if (res.dirsChecked && res.dirsChecked.length > 0) {
          els.emptyFeedback.textContent = "No clips found in: " + res.dirsChecked.join(", ");
        } else {
          els.emptyFeedback.textContent = "No default game clip folders found — drag & drop or click + Add Folder";
        }
      }
    } finally {
      els.btnScanClips.disabled = false;
      els.btnScanClips.textContent = "Scan my game clips";
    }
  });
  els.btnRemove.addEventListener("click", removeSelectedFiles);
  els.btnClear.addEventListener("click", openClearConfirm);
  els.chkOverwrite.addEventListener("change", async () => {
    state.overwrite = els.chkOverwrite.checked;
    if (app()) {
      state.files = (await app().SetOverwrite(state.overwrite)) || state.files;
      renderTable();
    }
  });

  els.presetPills.addEventListener("click", (e) => {
    const btn = e.target.closest(".pill");
    if (!btn || state.running) return;
    state.preset = btn.dataset.preset;
    els.presetPills.querySelectorAll(".pill").forEach((p) => p.classList.toggle("active", p === btn));
  });

  els.btnEstimate.addEventListener("click", async () => {
    state.running = true;
    updateButtons();
    try {
      await app().Estimate(state.preset, state.overwrite);
    } catch {
      state.running = false;
      updateButtons();
    }
  });

  els.btnRun.addEventListener("click", async () => {
    state.running = true;
    updateButtons();
    try {
      await app().Run(state.preset, state.overwrite);
    } catch {
      state.running = false;
      updateButtons();
    }
  });

  els.btnStop.addEventListener("click", () => app().Stop());

  // Init
  async function init() {
    if (rt()) {
      if (typeof rt().OnFileDrop === "function") {
        rt().OnFileDrop((x, y, paths) => {
          if (paths && paths.length > 0 && app()) {
            app().AddPaths(paths);
          }
        }, false);
      }
      rt().EventsOn("engine:status", applyEngineStatus);
      rt().EventsOn("stats:updated", applyStats);
      rt().EventsOn("files:updated", (files) => {
        state.files = files || [];
        renderTable();
      });
      rt().EventsOn("cli:event", handleCliEvent);
      rt().EventsOn("run:stopped", (files) => {
        state.running = false;
        if (files) state.files = files;
        renderTable();
      });
    }

    if (app()) {
      const initState = await app().GetInitialState();
      state.files = initState.files || [];
      state.running = !!initState.running;
      state.preset = initState.preset || "balanced";
      state.overwrite = !!initState.overwrite;
      els.chkOverwrite.checked = state.overwrite;
      els.presetPills.querySelectorAll(".pill").forEach((p) => p.classList.toggle("active", p.dataset.preset === state.preset));
      applyEngineStatus(initState.engine || {});
      applyStats(initState.stats || {});
      renderTable();
    }
  }

  window.addEventListener("DOMContentLoaded", init);
})();
