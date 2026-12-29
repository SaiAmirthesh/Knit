import Link from "next/link";
import { Brand } from "@/shared/Brand";
import {
  CtaFooter,
  FaqSection,
  Features,
  Hero,
  HowToUse,
} from "@/features/landing";

export default function HomePage() {
  return (
    <>
      <header className="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--line)] px-6 py-5 sm:px-12">
        <Brand />
        <nav className="hidden items-center gap-8 text-xs uppercase tracking-wider text-[#9da49d] md:flex">
          <a href="#features" className="transition hover:text-[#23f670]">
            Features
          </a>
          <a href="#how" className="transition hover:text-[#23f670]">
            How it works
          </a>
          <a href="#faq" className="transition hover:text-[#23f670]">
            FAQ
          </a>
        </nav>
        <Link
          href="/connect"
          className="bg-white px-5 py-2.5 text-xs font-semibold uppercase tracking-wider text-black transition hover:bg-[#23f670]"
        >
          Start Sharing ↗
        </Link>
      </header>

      <Hero />
      <Features />
      <HowToUse />
      <FaqSection />
      <CtaFooter />
    </>
  );
}
