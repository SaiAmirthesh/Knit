import Link from "next/link";

export function Hero() {
  return (
    <section className="knit-crosshair grid border-b border-[var(--line)] md:grid-cols-2">
      <div className="flex flex-col justify-center px-6 py-14 sm:px-12 sm:py-20">
        <p className="knit-eyebrow">[ 01 / Direct device sharing ]</p>
        <h1 className="mt-6 text-4xl font-medium uppercase leading-[1.06] tracking-tight text-white sm:text-5xl lg:text-[56px]">
          Send files directly.
          <br />
          Skip the cloud.
        </h1>
        <p className="mt-5 max-w-md text-sm leading-relaxed text-[#a8afa8] sm:text-base">
          Knit links exactly two devices so you can share large files, photos, and quick notes
          straight from one device to the other—private, fast, and with no account required.
        </p>
        <div className="mt-9 flex flex-wrap gap-3">
          <Link
            href="/connect"
            className="bg-white px-6 py-3.5 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670]"
          >
            Start Sharing ↗
          </Link>
          <a
            href="#how"
            className="border border-[#454b45] px-6 py-3.5 text-xs font-semibold uppercase tracking-wider text-white transition hover:border-[#23f670] hover:text-[#23f670]"
          >
            How It Works ↓
          </a>
        </div>
        <p className="mt-6 font-mono text-[11px] uppercase tracking-wider text-[#6f776f]">
          No sign-up &nbsp;·&nbsp; No upload limits &nbsp;·&nbsp; Just a one-time code
        </p>
      </div>

      <div
        className="relative min-h-[340px] overflow-hidden border-t border-[var(--line)] bg-[#070807] md:border-t-0 md:border-l"
        aria-hidden="true"
      >
        <video
          src="/0_Earth_Global_1280x720.mp4"
          autoPlay
          loop
          muted
          playsInline
          preload="auto"
          className="absolute inset-0 h-full w-full object-cover"
        />
      </div>
    </section>
  );
}
