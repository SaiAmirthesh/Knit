import Link from "next/link";

export function Brand() {
  return (
    <Link
      href="/"
      className="inline-flex items-center gap-2.5 text-2xl font-semibold tracking-tight text-white transition hover:text-[#23f670]"
      aria-label="Knit home"
    >
      <Mark />
      <span>Knit</span>
    </Link>
  );
}

export function Mark({ className = "w-7 h-7" }: { className?: string }) {
  return (
    <svg viewBox="0 0 30 30" className={className} aria-hidden="true">
      <path
        fill="currentColor"
        d="M0 0h9v9H0zM0 21h9v9H0zM21 0h9v9h-9zM21 21h9v9h-9z"
      />
      <path
        fill="#23f670"
        d="M0 10.5h19.5v9H0zM21 0h9v9h-9zM21 21h9v9h-9z"
      />
    </svg>
  );
}
