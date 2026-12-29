"use client";

import { formatTime } from "@/shared/format";
import type { RTCSession } from "../rtc";

interface ActivityProps extends RTCSession {
  open: boolean;
  onToggle: (open: boolean) => void;
}

export function Activity({ snap, open, onToggle }: ActivityProps) {
  return (
    <details
      id="activity"
      open={open}
      onToggle={(e) => onToggle((e.currentTarget as HTMLDetailsElement).open)}
      className="border-b border-[var(--line)]"
    >
      <summary className="flex items-center justify-between px-6 py-4 font-mono text-[11px] uppercase tracking-wider text-[#9da49d] transition hover:text-[#23f670]">
        <span>Activity log ({snap.logs.length})</span>
        <span>{open ? "Hide −" : "Show +"}</span>
      </summary>
      <div className="border-t border-[var(--line)] bg-black/50 px-6 py-4">
        <ul className="max-h-48 space-y-1.5 overflow-y-auto font-mono text-[11px]">
          {snap.logs.length === 0 ? (
            <li className="text-[#6f776f]">No events yet.</li>
          ) : (
            snap.logs.map((entry, idx) => (
              <li
                key={`${entry.timestamp}-${idx}`}
                className={
                  entry.level === "error"
                    ? "text-rose-300"
                    : entry.level === "warn"
                      ? "text-amber-200"
                      : "text-[#c7ccc7]"
                }
              >
                <span className="text-[#6f776f]">[{formatTime(entry.timestamp)}]</span>{" "}
                {entry.message}
              </li>
            ))
          )}
        </ul>
      </div>
    </details>
  );
}
