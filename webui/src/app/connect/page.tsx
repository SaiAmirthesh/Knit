"use client";

import { useState } from "react";
import { Activity } from "@/features/activity";
import { Pairing } from "@/features/pairing";
import { useWebRTCSession } from "@/features/rtc";
import { Workspace } from "@/features/workspace";
import { Brand } from "@/shared/Brand";

export default function ConnectPage() {
  const session = useWebRTCSession();
  const { snap, busy, serverOnline, error, notice, disconnect, setNotice, setError } = session;
  const [activityOpen, setActivityOpen] = useState(false);

  const idle = snap.status === "disconnected";
  const connected = snap.status === "connected";

  const transportLabel =
    snap.transport_mode === "p2p"
      ? "Direct"
      : snap.transport_mode === "relay"
        ? "Encrypted"
        : snap.transport_mode === "connecting"
          ? "Connecting..."
          : "";

  return (
    <>
      <header className="knit-header flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] px-6 py-5 sm:px-10">
        <Brand />
        <div className="knit-header-pills flex flex-wrap items-center gap-2.5">
          <span
            className="inline-flex items-center gap-2 border border-[#2c322c] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#c9d0c9]"
            title="Service status"
          >
            <span
              className={`h-1.5 w-1.5 ${
                serverOnline
                  ? "bg-[#23f670]"
                  : serverOnline === false
                    ? "bg-rose-400"
                    : "animate-pulse bg-amber-400"
              }`}
            />
            {serverOnline === null ? "Checking" : serverOnline ? "Online" : "Offline"}
          </span>

          {!idle && (
            <span className="inline-flex items-center gap-2 border border-[#353b35] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#d9ded9]">
              <span
                className={`h-1.5 w-1.5 ${
                  connected ? "bg-[#23f670]" : "animate-pulse bg-amber-400"
                }`}
              />
              {connected ? snap.peer_name || "Connected" : "Waiting"}
            </span>
          )}

          {connected && transportLabel && (
            <span className="border border-[#23f670]/40 bg-[#23f670]/10 px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#23f670]">
              {transportLabel}
            </span>
          )}

          {snap.role && (
            <span className="border border-[#353b35] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#d9ded9]">
              {snap.role}
            </span>
          )}

          <button
            type="button"
            onClick={() => setActivityOpen((v) => !v)}
            className="border border-[#2c322c] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#9da49d] transition hover:border-[#23f670] hover:text-[#23f670]"
          >
            Log ({snap.logs.length})
          </button>

          {!idle && (
            <button
              type="button"
              disabled={busy}
              onClick={disconnect}
              className="border border-[#353b35] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-white transition hover:border-rose-400/60 hover:bg-rose-500/15 hover:text-rose-200 disabled:opacity-40"
            >
              Disconnect
            </button>
          )}
        </div>
      </header>

      <h1 className="sr-only">Connect to another device with Knit</h1>

      {error && (
        <div
          role="alert"
          className="flex items-center justify-between gap-4 border-b border-rose-500/40 bg-rose-500/10 px-6 py-3.5 text-sm text-rose-200 sm:px-10"
        >
          <span>{error}</span>
          <button
            type="button"
            onClick={() => setError("")}
            className="font-mono text-[11px] uppercase tracking-wider text-rose-300 hover:text-white"
          >
            Dismiss
          </button>
        </div>
      )}

      {notice && !error && (
        <div
          role="status"
          className="flex items-center justify-between gap-4 border-b border-[#23f670]/35 bg-[#23f670]/10 px-6 py-3.5 text-sm text-[#d4ff98] sm:px-10"
        >
          <span>{notice}</span>
          <button
            type="button"
            onClick={() => setNotice("")}
            className="font-mono text-[11px] uppercase tracking-wider text-[#23f670] hover:text-white"
          >
            Dismiss
          </button>
        </div>
      )}

      {connected ? <Workspace {...session} /> : <Pairing {...session} />}

      <Activity {...session} open={activityOpen} onToggle={setActivityOpen} />
    </>
  );
}
