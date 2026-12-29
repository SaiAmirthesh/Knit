"use client";

import { useEffect, useRef, useState } from "react";
import { extractRoomCode, type RTCSession } from "../rtc";

export function Pairing({
  snap,
  busy,
  serverOnline,
  autoAccept,
  setAutoAccept,
  createRoom,
  joinRoom,
  disconnect,
  setError,
}: RTCSession) {
  const [mode, setMode] = useState<"start" | "join">("start");
  const [hostName, setHostName] = useState("");
  const [joinName, setJoinName] = useState("");
  const [codeInput, setCodeInput] = useState("");
  const [copied, setCopied] = useState("");
  const autoJoinedRef = useRef(false);

  // Auto-join when opened from a QR code / shared link (/connect#<code>).
  useEffect(() => {
    if (autoJoinedRef.current || snap.status !== "disconnected") return;
    if (typeof window === "undefined" || window.location.hash.length <= 1) return;
    const hashCode = extractRoomCode(window.location.hash);
    if (hashCode.length === 7) {
      autoJoinedRef.current = true;
      joinRoom(hashCode, "Phone");
      if (window.history.replaceState) {
        window.history.replaceState(null, "", window.location.pathname);
      }
    }
  }, [joinRoom, snap.status]);

  const handleHost = (e: React.FormEvent) => {
    e.preventDefault();
    createRoom(hostName);
  };

  const handleJoin = (e: React.FormEvent) => {
    e.preventDefault();
    if (!codeInput.trim()) {
      setError("Enter the code from the other device.");
      return;
    }
    joinRoom(codeInput, joinName);
  };

  const copyValue = async (val: string, key: string) => {
    if (!val) return;
    try {
      await navigator.clipboard.writeText(val);
      setCopied(key);
      setTimeout(() => setCopied(""), 1800);
    } catch {
      setError("Could not copy automatically — select the text and copy manually.");
    }
  };

  if (snap.status === "listening") {
    return (
      <section className="knit-glow-card border-b border-[var(--line)] px-6 py-14 sm:px-10 sm:py-20">
        <div className="mx-auto max-w-xl">
          <div className="flex flex-wrap items-start justify-between gap-4">
            <div>
              <p className="knit-eyebrow">[ Waiting for peer ]</p>
              <h2 className="mt-3 text-2xl font-medium uppercase tracking-tight text-white sm:text-3xl">
                Share this code
              </h2>
            </div>
            <button
              type="button"
              disabled={busy}
              onClick={disconnect}
              className="border border-[#353b35] px-4 py-2 text-xs font-medium uppercase tracking-wide text-[#c7ccc7] transition hover:border-rose-400/60 hover:text-rose-200 disabled:opacity-50"
            >
              Cancel
            </button>
          </div>

          <div className="mt-8 border border-[#23f670]/45 bg-black/60 px-6 py-6 text-center font-mono text-3xl font-semibold tracking-[0.22em] text-[#23f670] select-all sm:text-4xl">
            {snap.room_code}
          </div>

          <div className="mt-4 grid grid-cols-2 gap-3">
            <button
              type="button"
              onClick={() => copyValue(snap.room_code || "", "code")}
              className="bg-white px-5 py-3 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670]"
            >
              {copied === "code" ? "Copied ✓" : "Copy Code"}
            </button>
            {snap.join_url && (
              <button
                type="button"
                onClick={() => copyValue(snap.join_url || "", "link")}
                className="border border-[#353b35] px-5 py-3 text-xs font-semibold uppercase tracking-wider text-white transition hover:border-[#23f670] hover:text-[#23f670]"
              >
                {copied === "link" ? "Copied ✓" : "Copy Link"}
              </button>
            )}
          </div>

          {snap.qr_url && (
            <div className="mt-8 flex flex-col items-center gap-4 border border-[var(--line)] bg-black/40 p-6 text-center">
              <div className="bg-white p-2.5">
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  src={snap.qr_url}
                  alt="QR code to join this session"
                  className="h-44 w-44"
                />
              </div>
              <p className="text-sm text-[#a8afa8]">
                Or scan with your phone camera to connect instantly.
              </p>
            </div>
          )}
        </div>
      </section>
    );
  }

  return (
    <section className="border-b border-[var(--line)] px-6 py-16 sm:px-10 sm:py-24">
      <div className="mx-auto max-w-md">
        {/* Slider toggle */}
        <div
          role="tablist"
          aria-label="Session mode"
          className="relative grid grid-cols-2 border border-[#2f342f] bg-[#0c0e0c] p-1"
        >
          <div
            aria-hidden="true"
            className={`absolute top-1 bottom-1 left-1 w-[calc(50%-4px)] bg-[#23f670] transition-transform duration-200 ease-out ${
              mode === "join" ? "translate-x-full" : "translate-x-0"
            }`}
          />
          <button
            type="button"
            role="tab"
            aria-selected={mode === "start"}
            onClick={() => {
              setMode("start");
              setError("");
            }}
            className={`relative z-10 py-2.5 text-xs font-semibold uppercase tracking-wider transition-colors ${
              mode === "start" ? "text-[#041407]" : "text-[#9da49d] hover:text-white"
            }`}
          >
            Start Session
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={mode === "join"}
            onClick={() => {
              setMode("join");
              setError("");
            }}
            className={`relative z-10 py-2.5 text-xs font-semibold uppercase tracking-wider transition-colors ${
              mode === "join" ? "text-[#041407]" : "text-[#9da49d] hover:text-white"
            }`}
          >
            Join Session
          </button>
        </div>

        {/* Conditionally rendered single form */}
        <div className="mt-6 border border-[var(--line)] bg-[#0c0e0c] p-7 sm:p-9">
          {mode === "start" ? (
            <form onSubmit={handleHost} className="space-y-6">
              <div>
                <h2 className="text-2xl font-medium uppercase tracking-tight text-white">
                  Start a session
                </h2>
                <p className="mt-2 text-sm leading-relaxed text-[#9da49d]">
                  Create a private code to pair with one other device.
                </p>
              </div>

              <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
                Device name (optional)
                <input
                  value={hostName}
                  onChange={(e) => setHostName(e.target.value)}
                  placeholder="My Laptop"
                  className="mt-2 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-3 text-sm normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
              </label>

              <label className="inline-flex cursor-pointer items-center gap-2.5 text-xs text-[#c7ccc7]">
                <input
                  type="checkbox"
                  checked={autoAccept}
                  onChange={(e) => setAutoAccept(e.target.checked)}
                  className="accent-[#23f670]"
                />
                <span>Auto-accept incoming files</span>
              </label>

              <button
                type="submit"
                disabled={busy || serverOnline === false}
                className="w-full bg-white px-5 py-3.5 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670] disabled:opacity-40"
              >
                {busy ? "Creating..." : "Create Code ↗"}
              </button>
            </form>
          ) : (
            <form onSubmit={handleJoin} className="space-y-6">
              <div>
                <h2 className="text-2xl font-medium uppercase tracking-tight text-white">
                  Join a session
                </h2>
                <p className="mt-2 text-sm leading-relaxed text-[#9da49d]">
                  Enter the code or link shared from the other device.
                </p>
              </div>

              <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
                Code or link
                <input
                  value={codeInput}
                  onChange={(e) => setCodeInput(e.target.value)}
                  placeholder="aB3!x9Q"
                  autoComplete="off"
                  autoCapitalize="off"
                  spellCheck={false}
                  className="mt-2 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-3 font-mono text-sm normal-case tracking-wider text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
              </label>

              <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
                Device name (optional)
                <input
                  value={joinName}
                  onChange={(e) => setJoinName(e.target.value)}
                  placeholder="My Phone"
                  className="mt-2 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-3 text-sm normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
              </label>

              <label className="inline-flex cursor-pointer items-center gap-2.5 text-xs text-[#c7ccc7]">
                <input
                  type="checkbox"
                  checked={autoAccept}
                  onChange={(e) => setAutoAccept(e.target.checked)}
                  className="accent-[#23f670]"
                />
                <span>Auto-accept incoming files</span>
              </label>

              <button
                type="submit"
                disabled={busy || serverOnline === false}
                className="w-full bg-[#23f670] px-5 py-3.5 text-xs font-semibold uppercase tracking-wider text-[#041407] transition hover:bg-white disabled:opacity-40"
              >
                {busy ? "Connecting..." : "Join Session ↗"}
              </button>
            </form>
          )}
        </div>
      </div>
    </section>
  );
}
