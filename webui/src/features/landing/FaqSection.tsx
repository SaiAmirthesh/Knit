"use client";

import { useState } from "react";

const FAQS = [
  {
    q: "Are my files stored anywhere?",
    a: "No. Knit never stores copies of your files, photos, or messages on a server.",
  },
  {
    q: "Where do received files go?",
    a: "Each received file shows a Save / Download button right on screen, and photos show an instant preview first.",
  },
  {
    q: "Do I need to install an app?",
    a: "No. Just open Knit in your browser on any phone or laptop and connect with a one-time code or QR scan.",
  },
  {
    q: "Can a third person join our session?",
    a: "No. Once two devices are paired, the room locks automatically. Too many wrong guesses lock it out too.",
  },
  {
    q: "Can the receiver send files back?",
    a: "Yes. Click Let Them Send to hand over your turn, or Ask to Send while receiving — no reconnecting needed.",
  },
  {
    q: "Does it work on mobile and desktop?",
    a: "Yes. Knit works between any two modern browsers on iPhone, Android, Mac, Windows, and Linux.",
  },
];

export function FaqSection() {
  const [openIdx, setOpenIdx] = useState(0);

  return (
    <section id="faq" className="knit-crosshair grid border-b border-[var(--line)] md:grid-cols-12">
      <div className="border-b border-[var(--line)] px-6 py-12 sm:px-12 md:col-span-4 md:border-r md:border-b-0">
        <p className="knit-eyebrow">[ FAQ ]</p>
        <h2 className="mt-4 text-3xl font-medium uppercase leading-tight tracking-tight text-white">
          Questions,
          <br />
          answered.
        </h2>
        <p className="mt-3 text-sm leading-relaxed text-[#9da49d]">
          Straight answers about how Knit handles your privacy, files, and everyday sharing.
        </p>
      </div>

      <div className="md:col-span-8">
        {FAQS.map((item, idx) => {
          const open = idx === openIdx;
          return (
            <div key={item.q} className="border-b border-[var(--line)] last:border-b-0">
              <button
                type="button"
                onClick={() => setOpenIdx(open ? -1 : idx)}
                className={`flex w-full items-center justify-between gap-4 px-6 py-5 text-left transition sm:px-8 ${
                  open
                    ? "bg-gradient-to-r from-[#23f670] via-[#1ea84f] to-[#0e2d17] text-[#031207]"
                    : "text-white hover:bg-white/[0.03]"
                }`}
              >
                <span className="text-sm font-semibold uppercase tracking-wide">{item.q}</span>
                <span className="shrink-0 font-mono text-sm">{open ? "−" : "+"}</span>
              </button>
              {open && (
                <div className="border-t border-[#23f670]/30 bg-[#0d140f] px-6 py-5 text-sm leading-relaxed text-[#c9d1ca] sm:px-8">
                  {item.a}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
