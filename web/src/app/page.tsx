import Link from "next/link";
import { Brand } from "@/shared/Brand";
import {
  AboutSection,
  CtaFooter,
  FaqSection,
  Features,
  Hero,
  HowToUse,
  StatsStrip,
} from "@/features/landing";

export default function HomePage() {
  return (
    <>
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] px-6 py-4 sm:px-10">
        <Brand />
        <nav className="hidden items-center gap-6 text-xs uppercase tracking-wider text-[#b4bab4] md:flex">
          <a href="#features" className="transition hover:text-[#23f670]">
            Features
          </a>
          <a href="#how" className="transition hover:text-[#23f670]">
            How it works
          </a>
          <a href="#about" className="transition hover:text-[#23f670]">
            About
          </a>
          <a href="#faq" className="transition hover:text-[#23f670]">
            FAQ
          </a>
        </nav>
        <Link
          href="/connect"
          className="bg-white px-4 py-2 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670]"
        >
          Start Sharing ↗
        </Link>
      </header>

      <Hero />
      <StatsStrip />
      <Features />
      <HowToUse />
      <AboutSection />
      <FaqSection />
      <CtaFooter />
    </>
  );
}
