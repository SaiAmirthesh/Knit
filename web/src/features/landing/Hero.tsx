import Link from "next/link";
import { Mark } from "@/shared/Brand";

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
        className="knit-radar-bg relative grid min-h-[340px] place-items-center overflow-hidden border-t border-[var(--line)] p-6 md:border-t-0 md:border-l"
        aria-hidden="true"
      >
        <svg viewBox="-250 -230 500 460" className="w-full max-w-[430px]">
          <defs>
            <linearGradient id="knit-beam" x2="0" y2="1">
              <stop stopColor="white" stopOpacity="0.62" />
              <stop offset="1" stopColor="white" stopOpacity="0" />
            </linearGradient>
          </defs>
          <g fill="none" stroke="#edffce" strokeOpacity="0.45" strokeWidth="0.9">
            <path d="M-228 0H228M0-222V222" />
            <circle r="76" />
            <circle r="132" />
            <circle r="188" />
            <circle r="142" strokeDasharray="9 7" />
            {Array.from({ length: 120 }, (_, i) => (
              <path
                key={i}
                transform={`rotate(${i * 3})`}
                d={i % 5 ? "M0 193v4" : "M0 193v10"}
              />
            ))}
            <path d="M0 0L133 -133A188 188 0 0 1 188 0" fill="url(#knit-beam)" stroke="none" />
            <path d="M0 0L133 -133" />
          </g>
          {[
            [0, 50],
            [0, -50],
            [50, 0],
            [-50, 0],
          ].map(([x, y]) => (
            <rect
              key={`${x},${y}`}
              x={x - 3}
              y={y - 3}
              width="6"
              height="6"
              fill="white"
              stroke="#113a19"
            />
          ))}
          {(
            [
              [-118, -82, "FILES"],
              [106, -64, "PHOTOS"],
              [-58, 120, "TEXT"],
            ] as const
          ).map(([x, y, label]) => (
            <g key={label} transform={`translate(${x} ${y})`}>
              <rect width="6" height="6" fill="#23f670" />
              <rect x="-32" y="-32" width="70" height="22" fill="#071d10aa" stroke="#ffffff66" />
              <text
                x="3"
                y="-17"
                textAnchor="middle"
                fill="white"
                fontSize="11"
                fontFamily="monospace"
              >
                {label}
              </text>
            </g>
          ))}
        </svg>

        <div className="absolute grid h-[76px] w-[76px] place-items-center bg-[#081409] shadow-[0_0_40px_rgba(148,255,116,0.45)] knit-grid-bg">
          <div className="grid h-12 w-12 place-items-center bg-gradient-to-br from-[#edffae] to-[#23f670] p-2 text-black shadow-[0_0_18px_#a5ff74]">
            <Mark className="h-full w-full" />
          </div>
        </div>
      </div>
    </section>
  );
}
