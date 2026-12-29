"use client";

import { useEffect, useRef, useState } from "react";
import { formatBytes, formatTime } from "@/shared/format";
import type { RTCSession } from "../rtc";

export function MessagePanel({
  snap,
  busy,
  runAction,
  sendText,
  setError,
  acceptTransfer,
  rejectTransfer,
  acceptRole,
  denyRole,
}: RTCSession) {
  const [textDraft, setTextDraft] = useState("");
  const [sending, setSending] = useState(false);
  const endRef = useRef<HTMLDivElement | null>(null);
  const ready = snap.transport_mode === "p2p" || snap.transport_mode === "relay";

  const incomingOffer =
    snap.pending_offer && snap.pending_offer.direction === "in" ? snap.pending_offer : null;
  const roleRequest = snap.pending_role_request || null;
  const hasItems = snap.messages.length > 0 || Boolean(incomingOffer) || Boolean(roleRequest);

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [snap.messages.length, incomingOffer?.transfer_id, roleRequest]);

  const handleSendText = async (e: React.FormEvent) => {
    e.preventDefault();
    const body = textDraft.trim();
    if (!body || !ready || sending) return;
    setError("");
    setSending(true);
    try {
      await sendText(body);
      setTextDraft("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not send message.");
    } finally {
      setSending(false);
    }
  };

  return (
    <div className="knit-chat-panel flex flex-col border border-[var(--line)] bg-[#0c0e0c]">
      <div className="flex items-center justify-between border-b border-[var(--line)] px-4 py-3 sm:px-5 sm:py-3.5">
        <span className="knit-eyebrow">[ Chat ]</span>
        <span className="font-mono text-[11px] text-[#6f776f]">
          {snap.messages.length} {snap.messages.length === 1 ? "message" : "messages"}
        </span>
      </div>

      <div className="flex-1 space-y-3 overflow-y-auto p-4 sm:p-5">
        {!hasItems ? (
          <div className="flex h-full items-center justify-center">
            <p className="max-w-xs text-center text-xs leading-relaxed text-[#6f776f]">
              Chat anytime — both devices can send notes and links even while a file is
              transferring. File &amp; turn requests also appear right here.
            </p>
          </div>
        ) : (
          <>
            {snap.messages.map((m) => (
              <div
                key={m.id}
                className={`flex ${m.direction === "out" ? "justify-end" : "justify-start"}`}
              >
                <div
                  className={`knit-chat-bubble max-w-[82%] border px-4 py-2.5 text-sm ${
                    m.direction === "out"
                      ? "border-[#23f670]/40 bg-[#23f670]/12 text-white"
                      : "border-[var(--line)] bg-[#141714] text-neutral-100"
                  }`}
                >
                  <p className="whitespace-pre-wrap break-words">{m.body}</p>
                  <div className="mt-1.5 flex items-center justify-end gap-2 font-mono text-[10px] text-[#9da49d]">
                    <span>{formatTime(m.timestamp)}</span>
                    {m.direction === "out" && (
                      <span className={m.acked ? "text-[#23f670]" : ""}>
                        {m.acked ? "✓ Received" : "Sending..."}
                      </span>
                    )}
                  </div>
                </div>
              </div>
            ))}

            {/* Inline incoming file accept/decline prompt in chat */}
            {incomingOffer && (
              <div className="flex justify-start">
                <div className="knit-chat-bubble knit-glow-card w-full max-w-[360px] border border-[#23f670]/55 p-4">
                  <div className="flex items-center justify-between gap-2">
                    <span className="knit-eyebrow">[ Incoming {incomingOffer.kind} ]</span>
                    <span className="font-mono text-[10px] uppercase text-[#9da49d]">
                      {formatBytes(incomingOffer.total_size)}
                    </span>
                  </div>
                  <p className="mt-2 truncate text-sm font-medium text-white">
                    {incomingOffer.file_name}
                  </p>
                  <p className="mt-1 text-xs text-[#9da49d]">
                    Accept to download this file to your device?
                  </p>
                  <div className="mt-3.5 flex gap-2">
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => runAction(() => acceptTransfer())}
                      className="flex-1 bg-[#23f670] px-3 py-2 text-xs font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white disabled:opacity-40"
                    >
                      Accept
                    </button>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => runAction(() => rejectTransfer("user_declined"))}
                      className="flex-1 border border-[#353b35] bg-black/40 px-3 py-2 text-xs font-medium uppercase tracking-wide text-neutral-200 transition hover:border-white/50 disabled:opacity-40"
                    >
                      Decline
                    </button>
                  </div>
                </div>
              </div>
            )}

            {/* Inline sender-role change request in chat */}
            {roleRequest && (
              <div className="flex justify-start">
                <div className="knit-chat-bubble knit-glow-card w-full max-w-[360px] border border-[#23f670]/55 p-4">
                  <span className="knit-eyebrow">[ Turn Request ]</span>
                  <p className="mt-2 text-sm text-white">
                    <strong className="text-[#23f670]">{roleRequest.peer_name}</strong> wants a
                    turn to send files
                    {roleRequest.reason ? ` — “${roleRequest.reason}”` : "."}
                  </p>
                  <div className="mt-3.5 flex gap-2">
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => runAction(() => acceptRole())}
                      className="flex-1 bg-[#23f670] px-3 py-2 text-xs font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white disabled:opacity-40"
                    >
                      Allow
                    </button>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => runAction(() => denyRole("not finished yet"))}
                      className="flex-1 border border-[#353b35] bg-black/40 px-3 py-2 text-xs font-medium uppercase tracking-wide text-neutral-200 transition hover:border-white/50 disabled:opacity-40"
                    >
                      Not Now
                    </button>
                  </div>
                </div>
              </div>
            )}
          </>
        )}
        <div ref={endRef} />
      </div>

      <form onSubmit={handleSendText} className="border-t border-[var(--line)] p-3 sm:p-3.5">
        <div className="flex gap-2">
          <input
            value={textDraft}
            onChange={(e) => setTextDraft(e.target.value)}
            disabled={!ready || sending}
            placeholder={ready ? "Type a note or paste a link..." : "Connecting..."}
            className="min-w-0 flex-1 border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 text-sm text-white outline-none placeholder:text-[#5b625b] focus:border-[#23f670] disabled:opacity-50"
          />
          <button
            type="submit"
            disabled={!ready || sending || !textDraft.trim()}
            className="shrink-0 bg-[#23f670] px-4 py-2.5 text-xs font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white disabled:opacity-40 sm:px-5"
          >
            Send
          </button>
        </div>
      </form>
    </div>
  );
}
