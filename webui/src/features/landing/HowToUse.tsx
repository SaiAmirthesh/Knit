"use client";

import { useState } from "react";

const STEPS = [
  {
    id: "01",
    label: "Start a session",
    title: "Open Knit on both devices",
    detail:
      "Open the Connect page in any browser on your phone or laptop and click Start a session on the device sending first. You instantly get a private 7-character code and QR code.",
    hint: "No downloads, no installs, no accounts needed.",
    previewTitle: "Room Created · Waiting for Peer",
    previewBody: "One-time code generated · Expires in 10 minutes · 2 devices max",
  },
  {
    id: "02",
    label: "Share the code",
    title: "Paste it on the second device",
    detail:
      "Send that invite code to the other person via chat, email, or simply across the room. Once they click Join Session, both screens lock together privately.",
    hint: "5 wrong code attempts automatically lock the room.",
    previewTitle: "Paired Privately",
    previewBody: "Device 1: Sender  ⇄  Device 2: Receiver",
  },
  {
    id: "03",
    label: "Send anything",
    title: "Drop files, photos, or notes",
    detail:
      "Drag a file onto the dropzone or send a quick message. The receiver gets a clear prompt before anything is saved, and finished items go straight to Downloads/Knit.",
    hint: "Images even show a quick inline preview once saved.",
    previewTitle: "Transferring · 64% Complete",
    previewBody: "Saving safely to Downloads/Knit · Verified before finalizing",
  },
  {
    id: "04",
    label: "Swap anytime",
    title: "Take turns without reconnecting",
    detail:
      "Want the other person to send something back? Click Let Them Send—or click Ask to Send when you're receiving. The session stays open the whole time.",
    hint: "Pause keeps progress for later. Cancel cleans up temporary files.",
    previewTitle: "Turn Handed Over",
    previewBody: "Device 1: Receiver  ⇄  Device 2: Sender (same live session)",
  },
];

export function HowToUse() {
  const [active, setActive] = useState(0);
  const current = STEPS[active];

  return (
    <section id="how" className="knit-crosshair border-b border-[var(--line)]">
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--line)] px-6 py-12 sm:px-12">
        <div>
          <p className="knit-eyebrow">[ How to use Knit ]</p>
          <h2 className="mt-3 text-3xl font-medium uppercase tracking-tight text-white sm:text-4xl">
            From invite code
            <br />
            to saved file.
          </h2>
        </div>
        <p className="max-w-sm text-sm text-[#9da49d]">
          No setup wizards, no cloud drives, no folders to configure. Four simple steps from start
          to finish.
        </p>
      </div>

      <div className="grid md:grid-cols-12">
        <div className="border-b border-[var(--line)] md:col-span-5 md:border-r md:border-b-0">
          {STEPS.map((step, idx) => {
            const selected = idx === active;
            return (
              <button
                key={step.id}
                type="button"
                onClick={() => setActive(idx)}
                className={`flex w-full items-center justify-between border-b border-[var(--line)] px-6 py-5 text-left transition last:border-b-0 sm:px-8 ${
                  selected
                    ? "bg-[#23f670]/12 text-white shadow-[inset_3px_0_0_#23f670]"
                    : "text-[#8e958e] hover:bg-white/[0.03] hover:text-white"
                }`}
              >
                <span className="flex items-center gap-4">
                  <span className="font-mono text-xs text-[#23f670]">{step.id}</span>
                  <span className="text-sm font-medium uppercase tracking-wide">{step.label}</span>
                </span>
                <span className="font-mono text-xs">{selected ? "→" : "+"}</span>
              </button>
            );
          })}
        </div>

        <div className="knit-glow-card flex flex-col justify-between p-8 sm:p-12 md:col-span-7">
          <div>
            <p className="knit-eyebrow">[ Step {current.id} / 04 ]</p>
            <h3 className="mt-4 text-2xl font-medium uppercase tracking-tight text-white sm:text-3xl">
              {current.title}
            </h3>
            <p className="mt-3 max-w-lg text-sm leading-relaxed text-[#b2b8b2]">
              {current.detail}
            </p>
          </div>

          <div className="mt-8 border border-[#23f670]/35 bg-black/55 p-5">
            <div className="flex items-center justify-between gap-2">
              <span className="font-mono text-[11px] uppercase tracking-wider text-[#23f670]">
                {current.previewTitle}
              </span>
              <span className="h-2 w-2 rounded-full bg-[#23f670]" />
            </div>
            <p className="mt-2 text-sm text-white">{current.previewBody}</p>
            <p className="mt-3 border-t border-white/10 pt-3 font-mono text-[11px] text-[#9da49d]">
              {current.hint}
            </p>
          </div>
        </div>
      </div>
    </section>
  );
}
