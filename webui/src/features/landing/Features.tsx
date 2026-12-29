const FEATURES = [
  {
    code: "01",
    title: "Just two devices",
    text: "Every session locks once the second device joins. Nobody else can enter.",
  },
  {
    code: "02",
    title: "One-time code",
    text: "Connect with a short temporary code or a quick QR scan. No accounts needed.",
  },
  {
    code: "03",
    title: "Two-way turns",
    text: "Hand over sending anytime without reconnecting or starting a new room.",
  },
];

export function Features() {
  return (
    <section id="features" className="border-b border-[var(--line)] px-6 py-20 sm:px-12 sm:py-28">
      <div className="max-w-xl">
        <p className="knit-eyebrow">[ Why Knit ]</p>
        <h2 className="mt-4 text-3xl font-medium uppercase tracking-tight text-white sm:text-4xl">
          Simple, private sharing.
        </h2>
      </div>

      <div className="mt-14 grid gap-10 sm:grid-cols-3 sm:gap-8">
        {FEATURES.map((f) => (
          <article key={f.code} className="border-t border-[#262b26] pt-6">
            <span className="font-mono text-[11px] text-[#23f670]">[ {f.code} ]</span>
            <h3 className="mt-4 text-xl font-medium uppercase tracking-tight text-white">
              {f.title}
            </h3>
            <p className="mt-3 text-sm leading-relaxed text-[#9da49d]">{f.text}</p>
          </article>
        ))}
      </div>
    </section>
  );
}
