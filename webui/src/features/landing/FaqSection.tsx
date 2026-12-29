"use client";

import { useState } from "react";

const FAQS = [
  {
    q: "Are my files saved anywhere?",
    a: "No. Knit connects your two devices directly and never keeps copies of your files or messages.",
  },
  {
    q: "Do I need an account or app?",
    a: "No. Just open Knit in your browser on any phone or computer and pair with a one-time code.",
  },
  {
    q: "Can a third person join?",
    a: "No. Sessions lock automatically once two devices are paired.",
  },
  {
    q: "Can both devices send files?",
    a: "Yes. Switch who is sending anytime with a single click.",
  },
];

export function FaqSection() {
  const [openIdx, setOpenIdx] = useState(0);

  return (
    <section id="faq" className="grid border-b border-[var(--line)] px-6 py-20 sm:px-12 sm:py-28 md:grid-cols-12 md:gap-12">
      <div className="mb-10 md:col-span-4 md:mb-0">
        <p className="knit-eyebrow">[ FAQ ]</p>
        <h2 className="mt-4 text-3xl font-medium uppercase leading-tight tracking-tight text-white">
          Questions,
          <br />
          answered.
        </h2>
      </div>

      <div className="border-t border-[var(--line)] md:col-span-8">
        {FAQS.map((item, idx) => {
          const open = idx === openIdx;
          return (
            <div key={item.q} className="border-b border-[var(--line)]">
              <button
                type="button"
                onClick={() => setOpenIdx(open ? -1 : idx)}
                className="flex w-full items-center justify-between gap-4 py-6 text-left text-white transition hover:text-[#23f670]"
              >
                <span className="text-sm font-medium uppercase tracking-wide">{item.q}</span>
                <span className="shrink-0 font-mono text-sm text-[#23f670]">{open ? "−" : "+"}</span>
              </button>
              {open && (
                <p className="pb-6 text-sm leading-relaxed text-[#a8afa8]">{item.a}</p>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
