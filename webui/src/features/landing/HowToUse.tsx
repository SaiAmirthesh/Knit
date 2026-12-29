const STEPS = [
  {
    id: "01",
    title: "Start a session",
    detail: "Open Knit on your first device and create a private code.",
  },
  {
    id: "02",
    title: "Scan or enter",
    detail: "Enter the code or scan the QR on the second device.",
  },
  {
    id: "03",
    title: "Share anything",
    detail: "Send photos, files, and quick notes directly between both screens.",
  },
];

export function HowToUse() {
  return (
    <section id="how" className="border-b border-[var(--line)] px-6 py-20 sm:px-12 sm:py-28">
      <div className="max-w-xl">
        <p className="knit-eyebrow">[ How it works ]</p>
        <h2 className="mt-4 text-3xl font-medium uppercase tracking-tight text-white sm:text-4xl">
          Three steps. Zero setup.
        </h2>
      </div>

      <div className="mt-14 grid gap-8 md:grid-cols-3">
        {STEPS.map((step) => (
          <div key={step.id} className="border border-[var(--line)] bg-[#0c0e0c] p-8">
            <span className="font-mono text-xs text-[#23f670]">{step.id}</span>
            <h3 className="mt-5 text-lg font-medium uppercase tracking-tight text-white">
              {step.title}
            </h3>
            <p className="mt-3 text-sm leading-relaxed text-[#9da49d]">{step.detail}</p>
          </div>
        ))}
      </div>
    </section>
  );
}
