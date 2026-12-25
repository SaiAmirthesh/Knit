"use client";

import { useState } from "react";

const FAQS = [
  {
    q: "Do my files get uploaded to a server?",
    a: "No. Knit connects your two devices directly. There is no cloud server holding a copy of your files, photos, or text messages.",
  },
  {
    q: "Where are received files saved?",
    a: "Accepted files always go straight into your Downloads/Knit folder. If a file with the same name is already there, Knit renames the new copy safely instead of overwriting it.",
  },
  {
    q: "What happens if my connection drops halfway through?",
    a: "Knit remembers the parts that already arrived. Reconnect and send the same file again—it picks up right where it left off instead of starting over from zero.",
  },
  {
    q: "Can a third person join our session?",
    a: "No. Once a second device connects using the one-time invite code, anyone else trying to join is immediately blocked. Five wrong code attempts lock the room automatically.",
  },
  {
    q: "Can the receiver send files back?",
    a: "Yes. Knit uses clear turn-taking: click Let Them Send to hand over your turn, or click Ask to Send while receiving. You never need to reconnect.",
  },
  {
    q: "Do we have to use the web page?",
    a: "No. The exact same Knit app works right inside your terminal too, and you can even pair a browser session with a terminal session.",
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
