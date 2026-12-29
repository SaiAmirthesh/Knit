"use client";

import { useState } from "react";
import type { RTCSession } from "../rtc";

export function RoleBar({
  snap,
  busy,
  runAction,
  handoffRole,
  requestRole,
}: RTCSession) {
  const [roleReason, setRoleReason] = useState("");
  const isSender = snap.role === "SENDER";
  const hasActiveOrPending = Boolean(snap.active_transfer || snap.pending_offer);

  return (
    <section className="knit-rolebar flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] bg-[#0c0e0c] px-6 py-4">
      <div className="text-sm text-[#c7ccc7]">
        <span className="knit-eyebrow mr-3">
          [ {isSender ? "Your turn to send" : "Listening for files"} ]
        </span>
        {isSender ? (
          <span>Chat anytime. You have the turn to send files.</span>
        ) : (
          <span>Chat anytime. Ask to send when you want to share a file.</span>
        )}
        {snap.role_state && snap.role_state !== "IDLE" && (
          <span className="ml-2 border border-[#23f670]/40 bg-[#23f670]/10 px-2 py-0.5 font-mono text-[10px] uppercase text-[#23f670]">
            {snap.role_state.replace("_", " ")}
          </span>
        )}
      </div>

      {isSender ? (
        <button
          type="button"
          onClick={() => runAction(() => handoffRole(), "Sent hand-off to the other device.")}
          disabled={busy || hasActiveOrPending || snap.role_state !== "IDLE"}
          className="knit-rolebar-actions border border-[#353b35] px-4 py-2 text-xs font-medium uppercase tracking-wide text-white transition hover:border-[#23f670] hover:text-[#23f670] disabled:opacity-40"
        >
          Let Them Send ⇄
        </button>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            runAction(async () => {
              await requestRole(roleReason.trim());
              setRoleReason("");
            }, "Asked the other person for your turn to send.");
          }}
          className="knit-rolebar-actions flex flex-wrap items-center gap-2"
        >
          <input
            value={roleReason}
            onChange={(e) => setRoleReason(e.target.value)}
            placeholder="Short note (optional)"
            className="w-44 border border-[#2f342f] bg-[#101210] px-3 py-1.5 text-xs text-white outline-none placeholder:text-[#5b625b] focus:border-[#23f670]"
          />
          <button
            type="submit"
            disabled={busy || hasActiveOrPending || snap.role_state !== "IDLE"}
            className="border border-[#23f670]/50 bg-[#23f670]/10 px-4 py-1.5 text-xs font-medium uppercase tracking-wide text-[#23f670] transition hover:bg-[#23f670] hover:text-black disabled:opacity-40"
          >
            Ask to Send ⇄
          </button>
        </form>
      )}
    </section>
  );
}
