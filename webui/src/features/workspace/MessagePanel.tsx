"use client";

import { useEffect, useRef, useState } from "react";
import { formatTime } from "@/shared/format";
import type { RTCSession } from "../rtc";

export function MessagePanel({ snap, sendText, setError }: RTCSession) {
  const [textDraft, setTextDraft] = useState("");
  const [sending, setSending] = useState(false);
  const endRef = useRef<HTMLDivElement | null>(null);
  const ready = snap.transport_mode === "p2p" || snap.transport_mode === "relay";

  useEffect(() => {
    endRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [snap.messages.length]);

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
    <div className="flex h-[540px] flex-col border border-[var(--line)] bg-[#0c0e0c]">
      <div className="flex items-center justify-between border-b border-[var(--line)] px-5 py-3.5">
        <span className="knit-eyebrow">[ Quick Text ]</span>
        <span className="font-mono text-[11px] text-[#6f776f]">
          {snap.messages.length} {snap.messages.length === 1 ? "message" : "messages"}
        </span>
      </div>

      <div className="flex-1 space-y-3 overflow-y-auto p-5">
        {snap.messages.length === 0 ? (
          <div className="flex h-full items-center justify-center">
            <p className="max-w-xs text-center text-xs leading-relaxed text-[#6f776f]">
              Send links, notes, or snippets right alongside your files. Messages arrive instantly
              even while a big file is transferring.
            </p>
          </div>
        ) : (
          snap.messages.map((m) => (
            <div
              key={m.id}
              className={`flex ${m.direction === "out" ? "justify-end" : "justify-start"}`}
            >
              <div
                className={`max-w-[82%] border px-4 py-2.5 text-sm ${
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
          ))
        )}
        <div ref={endRef} />
      </div>

      <form onSubmit={handleSendText} className="border-t border-[var(--line)] p-3.5">
        <div className="flex gap-2">
          <input
            value={textDraft}
            onChange={(e) => setTextDraft(e.target.value)}
            disabled={!ready || sending}
            placeholder={
              ready ? "Type a note or paste a link..." : "Connecting..."
            }
            className="flex-1 border border-[#2f342f] bg-[#101210] px-3.5 py-2.5 text-sm text-white outline-none placeholder:text-[#5b625b] focus:border-[#23f670] disabled:opacity-50"
          />
          <button
            type="submit"
            disabled={!ready || sending || !textDraft.trim()}
            className="bg-[#23f670] px-5 py-2.5 text-xs font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white disabled:opacity-40"
          >
            Send
          </button>
        </div>
      </form>
    </div>
  );
}
