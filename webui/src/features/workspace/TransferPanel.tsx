"use client";

import { useRef, useState } from "react";
import { formatBytes, formatSpeed } from "@/shared/format";
import type { RTCSession } from "../rtc";

export function TransferPanel({
  snap,
  busy,
  runAction,
  sendFile,
  acceptTransfer,
  rejectTransfer,
  pauseTransfer,
  abortTransfer,
}: RTCSession) {
  const [dragOver, setDragOver] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const isSender = snap.role === "SENDER";
  const hasActiveOrPending = Boolean(snap.active_transfer || snap.pending_offer);
  const progressPct =
    snap.active_transfer && snap.active_transfer.total_chunks > 0
      ? Math.min(
          100,
          (snap.active_transfer.chunks_done / snap.active_transfer.total_chunks) * 100
        )
      : snap.active_transfer
        ? 100
        : 0;

  const handleFileChosen = (file: File | undefined) => {
    if (!file) return;
    runAction(async () => {
      await sendFile(file);
    }, `Sent offer for “${file.name}”. Waiting for the other device to accept.`);
  };

  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault();
    setDragOver(false);
    if (!isSender || hasActiveOrPending) return;
    handleFileChosen(e.dataTransfer.files?.[0]);
  };

  return (
    <div className="space-y-4">
      {/* Incoming transfer offer */}
      {snap.pending_offer && snap.pending_offer.direction === "in" && (
        <div className="knit-glow-card border border-[#23f670]/50 p-5">
          <div className="flex items-center justify-between gap-2">
            <span className="knit-eyebrow">[ Incoming item ]</span>
            <span className="border border-white/15 px-2 py-0.5 font-mono text-[10px] uppercase text-neutral-200">
              {snap.pending_offer.kind}
            </span>
          </div>
          <p className="mt-3 truncate text-base font-medium text-white">
            {snap.pending_offer.file_name}
          </p>
          <p className="mt-1 text-xs text-[#9da49d]">
            {formatBytes(snap.pending_offer.total_size)} · {snap.pending_offer.total_chunks} parts
          </p>
          <div className="mt-4 flex gap-2">
            <button
              type="button"
              onClick={() => runAction(() => acceptTransfer())}
              disabled={busy}
              className="flex-1 bg-[#23f670] px-3 py-2 text-xs font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white"
            >
              Accept
            </button>
            <button
              type="button"
              onClick={() => runAction(() => rejectTransfer("user_declined"))}
              disabled={busy}
              className="flex-1 border border-[#353b35] bg-black/40 px-3 py-2 text-xs font-medium uppercase tracking-wide text-neutral-200 transition hover:border-white/50"
            >
              Decline
            </button>
          </div>
        </div>
      )}

      {/* Outgoing waiting for approval */}
      {snap.pending_offer && snap.pending_offer.direction === "out" && (
        <div className="border border-[#353b35] bg-[#101210] p-5">
          <p className="knit-eyebrow">[ Waiting for approval ]</p>
          <p className="mt-2 truncate text-sm font-medium text-white">
            {snap.pending_offer.file_name}
          </p>
          <p className="mt-1 text-xs text-[#9da49d]">
            {formatBytes(snap.pending_offer.total_size)} · {snap.pending_offer.total_chunks} parts
          </p>
          <button
            type="button"
            onClick={() => runAction(() => abortTransfer())}
            disabled={busy}
            className="mt-4 border border-rose-400/40 bg-rose-500/10 px-3.5 py-1.5 text-xs font-medium uppercase tracking-wide text-rose-200 transition hover:bg-rose-500/20"
          >
            Cancel
          </button>
        </div>
      )}

      {/* Active progress */}
      {snap.active_transfer && (
        <div className="knit-glow-card border border-[#23f670]/45 p-5">
          <div className="flex items-center justify-between gap-2">
            <span className="knit-eyebrow">
              [ {snap.active_transfer.direction === "out" ? "Sending now" : "Receiving now"} ]
            </span>
            <span className="font-mono text-xs text-[#d4ff98]">
              {formatSpeed(snap.active_transfer.bytes_per_sec)}
            </span>
          </div>
          <p className="mt-2 truncate text-sm font-medium text-white">
            {snap.active_transfer.file_name}
          </p>
          <div className="mt-4 h-2 w-full overflow-hidden bg-black/60">
            <div
              className="h-full bg-gradient-to-r from-[#12a846] via-[#23f670] to-[#d4ff98] transition-all duration-150"
              style={{ width: `${progressPct}%` }}
            />
          </div>
          <div className="mt-2 flex items-center justify-between font-mono text-[11px] text-[#9da49d]">
            <span>
              {snap.active_transfer.chunks_done}/{snap.active_transfer.total_chunks} parts
            </span>
            <span>{progressPct.toFixed(1)}%</span>
          </div>
          <div className="mt-4 flex gap-2">
            <button
              type="button"
              onClick={() => runAction(() => pauseTransfer())}
              disabled={busy}
              className="flex-1 border border-[#353b35] bg-black/40 px-3 py-2 text-xs font-medium uppercase tracking-wide text-neutral-100 transition hover:border-[#23f670] hover:text-[#23f670]"
            >
              Pause
            </button>
            <button
              type="button"
              onClick={() => runAction(() => abortTransfer())}
              disabled={busy}
              className="flex-1 border border-rose-400/40 bg-rose-500/10 px-3 py-2 text-xs font-medium uppercase tracking-wide text-rose-200 transition hover:bg-rose-500/20"
            >
              Cancel
            </button>
          </div>
        </div>
      )}

      {/* Dropzone */}
      <div
        onDragOver={(e) => {
          e.preventDefault();
          if (isSender && !hasActiveOrPending) setDragOver(true);
        }}
        onDragLeave={() => setDragOver(false)}
        onDrop={handleDrop}
        className={`border border-dashed p-7 text-center transition ${
          !isSender || hasActiveOrPending
            ? "border-[#232723] bg-[#0b0d0b] opacity-60"
            : dragOver
              ? "border-[#23f670] bg-[#23f670]/10"
              : "border-[#353b35] bg-[#0c0e0c] hover:border-[#23f670]/70"
        }`}
      >
        <input
          ref={fileInputRef}
          type="file"
          className="hidden"
          onChange={(e) => {
            handleFileChosen(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
        <p className="knit-eyebrow">[ Files &amp; Images ]</p>
        <p className="mt-2 text-sm font-medium text-white">
          {isSender ? "Drop a file or photo here" : "Switch to sender to share a file"}
        </p>
        <p className="mt-1 text-xs text-[#9da49d]">
          Sent directly browser-to-browser with E2E encryption.
        </p>
        <button
          type="button"
          disabled={!isSender || hasActiveOrPending || busy}
          onClick={() => fileInputRef.current?.click()}
          className="mt-5 bg-white px-5 py-2 text-xs font-semibold uppercase tracking-wide text-black transition hover:bg-[#23f670] disabled:opacity-40"
        >
          Choose File
        </button>
      </div>

      {/* Recent transfers */}
      <div className="border border-[var(--line)] bg-[#0c0e0c] p-5">
        <p className="knit-eyebrow">[ Recent ({snap.completed_files.length}) ]</p>
        {snap.completed_files.length === 0 ? (
          <p className="mt-3 text-xs text-[#6f776f]">
            Finished files and image previews will appear here.
          </p>
        ) : (
          <ul className="mt-3 space-y-3">
            {snap.completed_files.map((item) => (
              <li
                key={`${item.transfer_id}-${item.timestamp}`}
                className="border border-[var(--line)] bg-black/40 p-3"
              >
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span className="truncate font-medium text-white">{item.file_name}</span>
                  <span className="shrink-0 font-mono text-[11px] text-[#9da49d]">
                    {item.direction === "out" ? "Sent" : "Received"} · {formatBytes(item.total_size)}
                  </span>
                </div>
                {item.preview_url && (
                  // eslint-disable-next-line @next/next/no-img-element
                  <img
                    src={item.preview_url}
                    alt={item.file_name}
                    className="mt-2.5 max-h-44 w-full border border-[var(--line)] object-cover"
                  />
                )}
                {item.download_url && (
                  <a
                    href={item.download_url}
                    download={item.file_name}
                    className="mt-2.5 inline-flex items-center bg-[#23f670] px-3.5 py-1.5 text-[11px] font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white"
                  >
                    Save / Download
                  </a>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
