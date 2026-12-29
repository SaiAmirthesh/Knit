"use client";

import { useState } from "react";
import { bridgeApi, type Session } from "../session";

export function RoleBar({ snap, busy, runAction }: Session) {
  const [roleReason, setRoleReason] = useState("");
  const isSender = snap.role === "SENDER";
  const hasActiveOrPending = Boolean(snap.active_transfer || snap.pending_offer);

  if (snap.phone_connected) {
    return (
      <section className="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] bg-[#0c0e0c] px-6 py-4">
        <div className="text-sm text-[#c7ccc7]">
          <span className="knit-eyebrow mr-3">[ Phone connected (LAN) ]</span>
          <span>Both your laptop and phone can send files, photos, and text anytime.</span>
        </div>
      </section>
    );
  }

  return (
    <>
      <section className="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] bg-[#0c0e0c] px-6 py-4">
        <div className="text-sm text-[#c7ccc7]">
          <span className="knit-eyebrow mr-3">
            [ {isSender ? "Your turn to send" : "Listening for files"} ]
          </span>
          {isSender ? (
            <span>You can send files, images, and text right now.</span>
          ) : (
            <span>Accept incoming files or ask the other person to hand over sending.</span>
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
            onClick={() => runAction(() => bridgeApi.handoffRole(), "Sent hand-off to the other device.")}
            disabled={busy || hasActiveOrPending || snap.role_state !== "IDLE"}
            className="border border-[#353b35] px-4 py-2 text-xs font-medium uppercase tracking-wide text-white transition hover:border-[#23f670] hover:text-[#23f670] disabled:opacity-40"
          >
            Let Them Send ⇄
          </button>
        ) : (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              runAction(async () => {
                await bridgeApi.requestRole(roleReason.trim());
                setRoleReason("");
              }, "Asked the other person for your turn to send.");
            }}
            className="flex flex-wrap items-center gap-2"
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

      {snap.pending_role_request && (
        <section className="flex flex-wrap items-center justify-between gap-4 border-b border-[#23f670]/40 bg-[#23f670]/10 px-6 py-4">
          <div className="text-sm text-white">
            <strong className="text-[#23f670]">{snap.pending_role_request.peer_name}</strong> would
            like a turn to send
            {snap.pending_role_request.reason
              ? ` — “${snap.pending_role_request.reason}”`
              : "."}
          </div>
          <div className="flex gap-2">
            <button
              type="button"
              onClick={() => runAction(() => bridgeApi.acceptRole())}
              disabled={busy}
              className="bg-[#23f670] px-4 py-1.5 text-xs font-semibold uppercase tracking-wide text-[#041407] transition hover:bg-white"
            >
              Allow
            </button>
            <button
              type="button"
              onClick={() => runAction(() => bridgeApi.denyRole("not finished yet"))}
              disabled={busy}
              className="border border-[#353b35] bg-black/40 px-4 py-1.5 text-xs font-medium uppercase tracking-wide text-white transition hover:border-white/50"
            >
              Not Now
            </button>
          </div>
        </section>
      )}
    </>
  );
}
