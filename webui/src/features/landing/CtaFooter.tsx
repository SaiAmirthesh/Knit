import Link from "next/link";

export function CtaFooter() {
  return (
    <>
      <section className="knit-crosshair grid border-b border-[var(--line)] md:grid-cols-12">
        <div className="flex flex-col justify-center px-6 py-16 sm:px-12 md:col-span-7">
          <p className="knit-eyebrow">[ Ready to share ]</p>
          <h2 className="mt-4 text-3xl font-medium uppercase leading-tight tracking-tight text-white sm:text-4xl">
            Send your next file
            <br />
            in under a minute.
          </h2>
          <p className="mt-3 max-w-md text-sm leading-relaxed text-[#9da49d]">
            Open the connect room, generate your one-time code, and share directly—no logins, no
            cloud drives, no waiting.
          </p>
          <div className="mt-8 flex flex-wrap gap-3">
            <Link
              href="/connect"
              className="bg-white px-6 py-3 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670]"
            >
              Open Connect Room ↗
            </Link>
            <a
              href="#how"
              className="border border-[#353b35] px-6 py-3 text-xs font-semibold uppercase tracking-wider text-white transition hover:border-[#23f670] hover:text-[#23f670]"
            >
              Review Steps
            </a>
          </div>
        </div>

        <div
          className="knit-radar-bg hidden min-h-[220px] border-l border-[var(--line)] md:col-span-5 md:block"
          aria-hidden="true"
        />
      </section>

      <footer className="px-6 pt-12 pb-6 sm:px-12">
        <div className="grid gap-8 text-xs text-[#9da49d] sm:grid-cols-3">
          <div>
            <p className="font-semibold uppercase tracking-wider text-white">
              Two devices. One private link.
            </p>
            <p className="mt-2 leading-relaxed">
              Direct sharing for files, images, and quick text—built to stay lightweight and easy
              to understand.
            </p>
          </div>
          <div className="space-y-2">
            <p className="font-mono text-[10px] uppercase tracking-wider text-[#6f776f]">
              Navigate
            </p>
            <div className="flex flex-col gap-1.5">
              <a href="#features" className="hover:text-[#23f670]">
                Features
              </a>
              <a href="#how" className="hover:text-[#23f670]">
                How it works
              </a>
              <a href="#about" className="hover:text-[#23f670]">
                About
              </a>
              <a href="#faq" className="hover:text-[#23f670]">
                FAQ
              </a>
            </div>
          </div>
          <div className="space-y-2">
            <p className="font-mono text-[10px] uppercase tracking-wider text-[#6f776f]">
              Downloads
            </p>
            <p className="font-mono text-xs text-[#c6ccc6]">~/Downloads/Knit</p>
            <p className="text-[11px] text-[#6f776f]">
              Start local helper: <code className="text-[#23f670]">go run ./cmd/Knit web</code>
            </p>
          </div>
        </div>

        <div className="mt-10 overflow-hidden border-t border-[var(--line)] pt-6 text-center">
          <div className="knit-watermark">Knit</div>
          <p className="mt-4 font-mono text-[10px] uppercase tracking-wider text-[#6f776f]">
            Knit v0.1 &nbsp;·&nbsp; Local-first, direct device sharing
          </p>
        </div>
      </footer>
    </>
  );
}
