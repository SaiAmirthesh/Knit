const STATS = [
  { value: "2", label: "Devices max per session" },
  { value: "0", label: "Cloud servers storing files" },
  { value: "100%", label: "Private end-to-end link" },
  { value: "AUTO", label: "Resume if connection drops" },
];

export function StatsStrip() {
  return (
    <section className="knit-crosshair grid border-b border-[var(--line)] md:grid-cols-12">
      <div className="border-b border-[var(--line)] px-6 py-10 sm:px-12 md:col-span-5 md:border-r md:border-b-0">
        <p className="knit-eyebrow">[ Built for simplicity ]</p>
        <h2 className="mt-4 text-3xl font-medium uppercase leading-tight tracking-tight text-white">
          Private by design,
          <br />
          simple by default.
        </h2>
        <p className="mt-3 max-w-sm text-sm leading-relaxed text-[#9da49d]">
          Nothing is uploaded to a third-party bucket or held in a feed. Your files travel straight
          from one screen to the other and land cleanly in your Downloads folder.
        </p>
      </div>

      <div className="grid grid-cols-2 md:col-span-7 sm:grid-cols-4">
        {STATS.map((stat, idx) => (
          <div
            key={stat.label}
            className={`flex flex-col justify-end px-6 py-10 border-b border-[var(--line)] sm:border-b-0 ${
              idx !== STATS.length - 1 ? "border-r border-[var(--line)]" : ""
            } ${
              idx === 2
                ? "bg-gradient-to-b from-[#23f670]/35 via-[#115e24]/30 to-transparent"
                : ""
            }`}
          >
            <div className="text-3xl font-medium tracking-tight text-white sm:text-4xl">
              {stat.value}
            </div>
            <p className="mt-2 font-mono text-[10px] uppercase tracking-wider text-[#9da49d]">
              {stat.label}
            </p>
          </div>
        ))}
      </div>
    </section>
  );
}
