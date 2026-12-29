import Link from "next/link";

export function Hero() {
  return (
    <section className="grid border-b border-[var(--line)] md:grid-cols-2">
      <div className="flex flex-col justify-center px-6 py-20 sm:px-12 sm:py-28 lg:py-32">
        <p className="knit-eyebrow">[ Private sharing ]</p>
        <h1 className="mt-6 text-4xl font-medium uppercase leading-[1.06] tracking-tight text-white sm:text-5xl lg:text-[56px]">
          Share directly.
          <br />
          Skip the cloud.
        </h1>
        <p className="mt-6 max-w-md text-base leading-relaxed text-[#a8afa8]">
          Send files, photos, and notes between two devices in seconds — right from your browser.
        </p>
        <div className="mt-10 flex flex-wrap gap-3">
          <Link
            href="/connect"
            className="bg-white px-7 py-3.5 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670]"
          >
            Start Sharing ↗
          </Link>
          <a
            href="#how"
            className="border border-[#3b423b] px-7 py-3.5 text-xs font-semibold uppercase tracking-wider text-white transition hover:border-[#23f670] hover:text-[#23f670]"
          >
            How It Works
          </a>
        </div>
      </div>

      <div
        className="relative min-h-[360px] overflow-hidden border-t border-[var(--line)] bg-[#070807] md:border-t-0 md:border-l"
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
