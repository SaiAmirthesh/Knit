"use client";

import { useState } from "react";
import { bridgeApi, type Session } from "../session";

export function Pairing({ snap, busy, bridgeOnline, update, setError, runAction }: Session) {
  const [hostName, setHostName] = useState("");
  const [hostPort, setHostPort] = useState("9443");
  const [advHost, setAdvHost] = useState("");
  const [ttl, setTtl] = useState("10m");

  const [joinName, setJoinName] = useState("");
  const [inviteCode, setInviteCode] = useState("");
  const [manualMode, setManualMode] = useState(false);
  const [manualAddr, setManualAddr] = useState("");
  const [manualToken, setManualToken] = useState("");
  const [manualFP, setManualFP] = useState("");
  const [copied, setCopied] = useState(false);

  const handleHost = (e: React.FormEvent) => {
    e.preventDefault();
    runAction(async () => {
      const s = await bridgeApi.startHost({
        bind: "0.0.0.0",
        port: Number(hostPort) || 9443,
        advertise_host: advHost.trim(),
        name: hostName.trim(),
        ttl: ttl.trim() || "10m",
      });
      update(s);
    }, "Session ready — share the one-time code with the other device.");
  };

  const handleJoin = (e: React.FormEvent) => {
    e.preventDefault();
    if (!manualMode && !inviteCode.trim()) {
      setError("Paste the invite code from the other device first.");
      return;
    }
    if (manualMode && (!manualAddr.trim() || !manualToken.trim() || !manualFP.trim())) {
      setError("Fill in address, password code, and security fingerprint.");
      return;
    }
    runAction(async () => {
      const s = await bridgeApi.join(
        manualMode
          ? {
              addr: manualAddr.trim(),
              token: manualToken.trim(),
              fp: manualFP.trim(),
              name: joinName.trim(),
            }
          : { code: inviteCode.trim(), name: joinName.trim() }
      );
      update(s);
    }, "Connected privately to the other device.");
  };

  const handleCopyInvite = async () => {
    if (!snap.invite_code) return;
    try {
      await navigator.clipboard.writeText(snap.invite_code);
      setCopied(true);
      setTimeout(() => setCopied(false), 1800);
    } catch {
      setError("Could not copy automatically — select the code and press Ctrl+C / Cmd+C.");
    }
  };

  if (snap.status === "listening") {
    return (
      <section className="knit-crosshair knit-glow-card border-b border-[var(--line)] p-6 sm:p-10">
        <div className="flex flex-wrap items-start justify-between gap-4">
          <div>
            <p className="knit-eyebrow">[ Waiting for peer ]</p>
            <h2 className="mt-3 text-2xl font-medium uppercase tracking-tight text-white sm:text-3xl">
              Share this one-time code
            </h2>
            <p className="mt-2 max-w-xl text-sm text-[#9da49d]">
              Open Knit on the second device, choose <strong className="text-white">Join a session</strong>,
              and paste this code. Only one other device can connect, and 5 wrong tries lock the session.
            </p>
          </div>
          <div className="flex gap-2">
            <button
              type="button"
              onClick={handleCopyInvite}
              className="bg-white px-5 py-2.5 text-xs font-semibold uppercase tracking-wide text-black transition hover:bg-[#23f670]"
            >
              {copied ? "Copied ✓" : "Copy Code"}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => runAction(() => bridgeApi.disconnect())}
              className="border border-[#353b35] px-4 py-2.5 text-xs font-medium uppercase tracking-wide text-neutral-300 transition hover:border-rose-400/60 hover:text-rose-200 disabled:opacity-50"
            >
              Cancel
            </button>
          </div>
        </div>

        <div className="mt-6 border border-[#23f670]/35 bg-black/60 p-4 font-mono text-xs leading-relaxed text-[#d4ff98] break-all select-all">
          {snap.invite_code}
        </div>

        <div className="mt-4 flex flex-wrap gap-6 font-mono text-[11px] uppercase tracking-wider text-[#9da49d]">
          <span>
            <span className="mr-1.5 inline-block h-1.5 w-1.5 animate-pulse bg-[#23f670]" />
            Listening on {snap.host_addr}
          </span>
          <span>Limit: 2 devices max</span>
          <span>Downloads → {snap.dest_dir}</span>
        </div>
      </section>
    );
  }

  return (
    <div className="grid border-b border-[var(--line)] md:grid-cols-2">
      {/* Host Card */}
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
            Creates a private room for just you and one other person. You begin as the sender and
            can hand off sending anytime.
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

            <div className="grid grid-cols-2 gap-3">
              <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
                Port
                <input
                  value={hostPort}
                  onChange={(e) => setHostPort(e.target.value)}
                  placeholder="9443"
                  className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-sm normal-case text-white outline-none transition focus:border-[#23f670]"
                />
              </label>
              <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
                Code expires in
                <input
                  value={ttl}
                  onChange={(e) => setTtl(e.target.value)}
                  placeholder="10m"
                  className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-sm normal-case text-white outline-none transition focus:border-[#23f670]"
                />
              </label>
            </div>

            <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
              Address to share (optional — auto-detected)
              <input
                value={advHost}
                onChange={(e) => setAdvHost(e.target.value)}
                placeholder="Leave blank, or 127.0.0.1 to test locally"
                className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-xs normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
              />
            </label>
          </div>
        </div>

        <button
          type="submit"
          disabled={busy || !bridgeOnline}
          className="mt-8 w-full bg-white px-5 py-3 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670] disabled:opacity-40"
        >
          {busy ? "Starting..." : "Create Invite Code ↗"}
        </button>
      </form>

      {/* Join Card */}
      <form
        id="join"
        onSubmit={handleJoin}
        className="knit-crosshair flex flex-col justify-between p-6 sm:p-10"
      >
        <div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="knit-eyebrow">[ 02 / Receive first ]</p>
            <button
              type="button"
              onClick={() => setManualMode((v) => !v)}
              className="font-mono text-[11px] uppercase tracking-wide text-[#9da49d] underline decoration-[#353b35] underline-offset-4 transition hover:text-[#23f670]"
            >
              {manualMode ? "Paste invite code" : "Enter separately"}
            </button>
          </div>
          <h2 className="mt-3 text-2xl font-medium uppercase tracking-tight text-white">
            Join a session
          </h2>
          <p className="mt-2 text-sm leading-relaxed text-[#9da49d]">
            Paste the one-time code the sender shared with you. You begin as the receiver and can
            ask to send back anytime.
          </p>

          <div className="mt-6 space-y-4">
            <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
              Your device name (optional)
              <input
                value={joinName}
                onChange={(e) => setJoinName(e.target.value)}
                placeholder="My Desktop"
                className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 text-sm normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
              />
            </label>

            {!manualMode ? (
              <label className="block text-xs uppercase tracking-wide text-[#9da49d]">
                Invite code
                <textarea
                  rows={4}
                  value={inviteCode}
                  onChange={(e) => setInviteCode(e.target.value)}
                  placeholder="knit://192.168.1.42:9443#..."
                  className="mt-1.5 w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-xs normal-case text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
              </label>
            ) : (
              <div className="space-y-3">
                <input
                  aria-label="Address"
                  value={manualAddr}
                  onChange={(e) => setManualAddr(e.target.value)}
                  placeholder="Address (example: 192.168.1.42:9443)"
                  className="w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-xs text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
                <input
                  aria-label="Password token"
                  value={manualToken}
                  onChange={(e) => setManualToken(e.target.value)}
                  placeholder="One-time password code"
                  className="w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-xs text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
                <input
                  aria-label="Security fingerprint"
                  value={manualFP}
                  onChange={(e) => setManualFP(e.target.value)}
                  placeholder="Security fingerprint"
                  className="w-full border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 font-mono text-xs text-white outline-none transition placeholder:text-[#5b625b] focus:border-[#23f670]"
                />
              </div>
            )}
          </div>
        </div>

        <button
          type="submit"
          disabled={busy || !bridgeOnline}
          className="mt-8 w-full border border-[#23f670] bg-[#23f670] px-5 py-3 text-xs font-semibold uppercase tracking-wider text-[#041407] transition hover:bg-white hover:border-white disabled:opacity-40"
        >
          {busy ? "Connecting..." : "Join Session ↗"}
        </button>
      </form>
    </div>
  );
}
