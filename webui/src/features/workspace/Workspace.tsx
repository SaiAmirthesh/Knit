"use client";

import type { RTCSession } from "../rtc";
import { MessagePanel } from "./MessagePanel";
import { RoleBar } from "./RoleBar";
import { TransferPanel } from "./TransferPanel";

export function Workspace(session: RTCSession) {
  return (
    <div className="border-b border-[var(--line)]">
      <RoleBar {...session} />
      <div className="knit-workspace-grid grid gap-5 p-6 lg:grid-cols-5">
        <div className="knit-transfer-col lg:col-span-2">
          <TransferPanel {...session} />
        </div>
        <div className="knit-chat-col lg:col-span-3">
          <MessagePanel {...session} />
        </div>
      </div>
    </div>
  );
}
