"use client";

import { useState } from "react";
import { Activity } from "@/features/activity";
import { Pairing } from "@/features/pairing";
import { BRIDGE_URL, bridgeApi, useSession } from "@/features/session";
import { Workspace } from "@/features/workspace";
import { Brand } from "@/shared/Brand";

export default function ConnectPage() {
  const session = useSession();
  const { snap, busy, runAction, bridgeOnline, error, notice, setNotice, setError } = session;
  const [activityOpen, setActivityOpen] = useState(false);

  const idle = snap.status === "disconnected";
  const connected = snap.status === "connected";

  return (
    <>
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] px-6 py-4 sm:px-10">
        <Brand />
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="inline-flex items-center gap-2 border border-[#353b35] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#d9ded9]">
            <span
              className={`h-1.5 w-1.5 ${
                connected
                  ? "bg-[#23f670]"
                  : snap.status === "listening"
                    ? "animate-pulse bg-amber-400"
                    : "bg-[#6f776f]"
              }`}
            />
            {idle
              ? "Disconnected"
              : snap.status === "listening"
                ? "Waiting for peer"
                : snap.peer_name || "Connected"}
          </span>

          {snap.role && (
            <span className="border border-[#23f670]/45 bg-[#23f670]/10 px-3 py-1.5 font-mono text-[11px] font-semibold uppercase tracking-wider text-[#23f670]">
              {snap.role}
            </span>
          )}

          <button
            type="button"
            onClick={() => setActivityOpen((v) => !v)}
            className="border border-[#353b35] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-[#b4bab4] transition hover:border-[#23f670] hover:text-[#23f670]"
          >
            Log ({snap.logs.length})
          </button>

          {!idle && (
            <button
              type="button"
              disabled={busy}
              onClick={() => runAction(() => bridgeApi.disconnect())}
              className="border border-[#353b35] px-3 py-1.5 font-mono text-[11px] uppercase tracking-wider text-white transition hover:border-rose-400/60 hover:bg-rose-500/15 hover:text-rose-200 disabled:opacity-40"
            >
              Disconnect
            </button>
          )}
        </div>
      </header>

      <h1 className="sr-only">Connect to another device with Knit</h1>

      <div className="knit-grid-bg flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] px-6 py-3 font-mono text-[11px] uppercase tracking-wider text-[#c9d0c9]">
        <span>
          <span
            className={`mr-2 inline-block h-1.5 w-1.5 ${
              bridgeOnline ? "bg-[#23f670]" : bridgeOnline === false ? "bg-rose-400" : "bg-[#6f776f]"
            }`}
          />
          {bridgeOnline === null
            ? "Checking local Knit helper..."
            : bridgeOnline
              ? "Local Knit helper online"
              : "Local Knit helper offline"}
          <span className="ml-2 text-[#6f776f]">({BRIDGE_URL})</span>
        </span>
        {bridgeOnline === false && (
          <span className="normal-case text-[#d4ff98]">
            Run in terminal:{" "}
            <code className="border border-[#23f670]/40 bg-black/50 px-2 py-0.5 text-[#23f670]">
              cd core &amp;&amp; go run ./cmd/Knit web
            </code>
          </span>
        )}
      </div>

      {error && (
        <div
          role="alert"
          className="flex items-center justify-between gap-4 border-b border-rose-500/40 bg-rose-500/10 px-6 py-3 text-sm text-rose-200"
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
          className="flex items-center justify-between gap-4 border-b border-[#23f670]/35 bg-[#23f670]/10 px-6 py-3 text-sm text-[#d4ff98]"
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

      <footer className="flex flex-wrap items-center justify-between gap-2 px-6 py-4 font-mono text-[11px] uppercase tracking-wider text-[#9da49d]">
        <span>
          Downloads save directly to <code className="text-[#23f670]">{snap.dest_dir}</code>
        </span>
        <span>2 devices max · No cloud server</span>
      </footer>
    </>
  );
}
