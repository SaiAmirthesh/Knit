const FEATURES = [
  {
    code: "01",
    title: "Just two devices",
    text: "Every room locks itself after the second device joins. Nobody else can peek in or hijack the link.",
    tag: "Private Room",
  },
  {
    code: "02",
    title: "One-time invite code",
    text: "Share a single temporary code to connect. It expires automatically and locks out wrong guesses.",
    tag: "No Accounts",
  },
  {
    code: "03",
    title: "Big files, no panic",
    text: "Videos, archives, and photos transfer in steady pieces so you can see live progress and never overwhelm memory.",
    tag: "Any Size",
  },
  {
    code: "04",
    title: "Pause & pick up later",
    text: "If Wi-Fi blinks out halfway through, reconnect and continue right where you stopped—no starting over at 0%.",
    tag: "Smart Resume",
  },
  {
    code: "05",
    title: "Trade who sends",
    text: "One person sends at a time so things stay tidy. Hand over the sender turn or ask for a turn with one click.",
    tag: "Two-Way",
  },
  {
    code: "06",
    title: "Clean Downloads folder",
    text: "Every accepted item lands directly in Downloads/Knit once verified. Cancelled transfers clean up after themselves.",
    tag: "Zero Clutter",
  },
];

export function Features() {
  return (
    <section id="features" className="knit-crosshair border-b border-[var(--line)]">
      <div className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--line)] px-6 py-12 sm:px-12">
        <div>
          <p className="knit-eyebrow">[ Features ]</p>
          <h2 className="mt-3 text-3xl font-medium uppercase tracking-tight text-white sm:text-4xl">
            Everything you need to share.
            <br />
            Nothing you don&apos;t.
          </h2>
        </div>
        <p className="max-w-sm text-sm text-[#9da49d]">
          Quick text notes, full-resolution photos, and giant project files all live in one calm,
          focused space.
        </p>
      </div>

      <div className="grid sm:grid-cols-2 lg:grid-cols-3">
        {FEATURES.map((f, idx) => (
          <article
            key={f.code}
            className={`group flex flex-col justify-between border-b border-[var(--line)] p-7 transition hover:bg-[#0d120e] ${
              idx % 2 === 0 ? "sm:border-r" : "sm:border-r-0"
            } ${idx % 3 !== 2 ? "lg:border-r" : "lg:border-r-0"}`}
          >
            <div>
              <div className="flex items-center justify-between">
                <span className="font-mono text-[11px] text-[#23f670]">[ {f.code} ]</span>
                <span className="border border-[#2b312b] px-2 py-0.5 font-mono text-[10px] uppercase tracking-wider text-[#9da49d]">
                  {f.tag}
                </span>
              </div>
              <h3 className="mt-6 text-xl font-medium uppercase tracking-tight text-white transition group-hover:text-[#23f670]">
                {f.title}
              </h3>
              <p className="mt-2.5 text-sm leading-relaxed text-[#9da49d]">{f.text}</p>
            </div>
            <div className="mt-8 h-px w-full bg-[#1f241f] transition group-hover:bg-[#23f670]/50" />
          </article>
        ))}
      </div>
    </section>
  );
}
