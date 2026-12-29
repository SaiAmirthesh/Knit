"use client";

import { useEffect, useRef, useState } from "react";
import { extractRoomCode, type RTCSession } from "../rtc";

export function Pairing({
  snap,
  busy,
  autoAccept,
  setAutoAccept,
  createRoom,
  joinRoom,
  disconnect,
  setError,
}: RTCSession) {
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
      setError("Enter the 7-character code from the other device first.");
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
      <section className="knit-crosshair knit-glow-card border-b border-[var(--line)] p-6 sm:p-10">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <p className="knit-eyebrow">[ Waiting for peer ]</p>
            <h2 className="mt-3 text-2xl font-medium uppercase tracking-tight text-white sm:text-3xl">
              Share this 7-char code
            </h2>
            <p className="mt-2 max-w-xl text-sm text-[#9da49d]">
              Open this website on your phone or second device, enter the code below (or scan the
              QR code with your camera). Max 2 devices per room, 5 wrong tries lock out guessing.
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              onClick={() => copyValue(snap.room_code || "", "code")}
              className="bg-white px-5 py-2.5 text-xs font-semibold uppercase tracking-wide text-black transition hover:bg-[#23f670]"
            >
              {copied === "code" ? "Copied ✓" : "Copy Code"}
            </button>
            {snap.join_url && (
              <button
                type="button"
                onClick={() => copyValue(snap.join_url || "", "link")}
                className="border border-[#353b35] px-4 py-2.5 text-xs font-medium uppercase tracking-wide text-white transition hover:border-[#23f670] hover:text-[#23f670]"
              >
                {copied === "link" ? "Copied ✓" : "Copy Link"}
              </button>
            )}
            <button
              type="button"
              disabled={busy}
              onClick={disconnect}
              className="border border-[#353b35] px-4 py-2.5 text-xs font-medium uppercase tracking-wide text-neutral-300 transition hover:border-rose-400/60 hover:text-rose-200 disabled:opacity-50"
            >
              Cancel
            </button>
          </div>
        </div>

        <div className="mt-6 border border-[#23f670]/45 bg-black/60 px-6 py-5 text-center font-mono text-3xl font-semibold tracking-[0.22em] text-[#23f670] select-all sm:text-4xl">
          {snap.room_code}
        </div>

        {snap.qr_url && (
          <div className="mt-6 flex flex-col gap-5 border border-[#23f670]/35 bg-black/50 p-5 sm:flex-row sm:items-center">
            <div className="shrink-0 self-start bg-white p-2">
              {/* eslint-disable-next-line @next/next/no-img-element */}
              <img
                src={snap.qr_url}
                alt="QR code to join this Knit room from your phone"
                className="h-40 w-40"
              />
            </div>
            <div className="min-w-0 space-y-2">
              <p className="knit-eyebrow">[ Scan with any phone camera ]</p>
              <p className="text-sm leading-relaxed text-[#d9ded9]">
                Works on iPhone, Android, Mac, Windows, and Linux — over Wi-Fi, hotspot, or
                different networks. Zero app install needed.
              </p>
              <p className="break-all font-mono text-xs text-[#9da49d] select-all">
                {snap.join_url}
              </p>
            </div>
          </div>
        )}

        <div className="mt-4 flex flex-wrap gap-6 font-mono text-[11px] uppercase tracking-wider text-[#9da49d]">
          <span>
            <span className="mr-1.5 inline-block h-1.5 w-1.5 animate-pulse bg-[#23f670]" />
            Room open · Waiting for second device
          </span>
          <span>WebRTC P2P + E2E relay fallback</span>
          <span>Limit: 2 devices max</span>
        </div>
      </section>
    );
  }

  return (
    <div className="grid border-b border-[var(--line)] md:grid-cols-2">
      {/* Start a session */}
      <form
        id="host"
        onSubmit={handleHost}
        className="knit-crosshair flex flex-col justify-between border-b border-[var(--line)] p-6 sm:p-10 md:border-r md:border-b-0"
      >
        <div>
          <p className="knit-eyebrow">[ 01 / Send first ]</p>
          <h2 className="mt-3 text-2xl font-medium uppercase tracking-tight text-white">
            Start a session
          </h2>
          <p className="mt-2 text-sm leading-relaxed text-[#9da49d]">
            Creates a private room for just you and one other browser. Share the 7-character code
            or QR code to connect directly — no downloads required.
          </p>

          <div className="mt-6 space-y-4">
            <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
              Your device name (optional)
              <input
                value={hostName}
                onChange={(e) => setHostName(e.target.value)}
                placeholder="My Laptop"
                className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 text-sm normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
              />
            </label>

            <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-[#c7ccc7]">
              <input
                type="checkbox"
                checked={autoAccept}
                onChange={(e) => setAutoAccept(e.target.checked)}
                className="accent-[#23f670]"
              />
              <span>Auto-accept incoming files</span>
            </label>
          </div>
        </div>

        <button
          type="submit"
          disabled={busy}
          className="mt-8 w-full bg-white px-5 py-3 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670] disabled:opacity-40"
        >
          {busy ? "Creating..." : "Create 7-Char Code ↗"}
        </button>
      </form>

      {/* Join a session */}
      <form
        id="join"
        onSubmit={handleJoin}
        className="knit-crosshair flex flex-col justify-between p-6 sm:p-10"
      >
        <div>
          <p className="knit-eyebrow">[ 02 / Receive first ]</p>
          <h2 className="mt-3 text-2xl font-medium uppercase tracking-tight text-white">
            Join a session
          </h2>
          <p className="mt-2 text-sm leading-relaxed text-[#9da49d]">
            Enter the 7-character code (or paste the full share link) from the other device to
            connect directly in your browser.
          </p>

          <div className="mt-6 space-y-4">
            <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
              Your device name (optional)
              <input
                value={joinName}
                onChange={(e) => setJoinName(e.target.value)}
                placeholder="My Phone"
                className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 text-sm normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
              />
            </label>

            <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
              7-character code or link
              <input
                value={codeInput}
                onChange={(e) => setCodeInput(e.target.value)}
                placeholder="aB3!x9Q"
                autoComplete="off"
                autoCapitalize="off"
                spellCheck={false}
                className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-sm normal-case tracking-wider text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
              />
            </label>

            <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-[#c7ccc7]">
              <input
                type="checkbox"
                checked={autoAccept}
                onChange={(e) => setAutoAccept(e.target.checked)}
                className="accent-[#23f670]"
              />
              <span>Auto-accept incoming files</span>
            </label>
          </div>
        </div>

        <button
          type="submit"
          disabled={busy}
          className="mt-8 w-full border border-[#23f670] bg-[#23f670] px-5 py-3 text-xs font-semibold uppercase tracking-wider text-[#041407] transition hover:bg-white hover:border-white disabled:opacity-40"
        >
          {busy ? "Connecting..." : "Join Session ↗"}
        </button>
      </form>
    </div>
  );
}
