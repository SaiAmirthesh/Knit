import Link from "next/link";

export function CtaFooter() {
  return (
    <>
      <section className="border-b border-[var(--line)] px-6 py-24 text-center sm:px-12 sm:py-32">
        <p className="knit-eyebrow">[ Ready ]</p>
        <h2 className="mx-auto mt-5 max-w-lg text-3xl font-medium uppercase leading-tight tracking-tight text-white sm:text-4xl">
          Share your next file in seconds.
        </h2>
        <div className="mt-9">
          <Link
            href="/connect"
            className="inline-block bg-[#23f670] px-8 py-4 text-xs font-semibold uppercase tracking-wider text-[#041407] transition hover:bg-white"
          >
            Open Knit ↗
          </Link>
        </div>
      </section>

      <footer className="px-6 py-12 text-center sm:px-12">
        <div className="knit-watermark">Knit</div>
        <p className="mt-6 font-mono text-[11px] uppercase tracking-wider text-[#6f776f]">
          Private, direct sharing between two devices
        </p>
      </footer>
    </>
  );
}
