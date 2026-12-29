"use client";

import { useCallback, useEffect, useState } from "react";
import { getBridgeBaseUrl } from "./api";
import type { Snapshot } from "./types";

const EMPTY_SNAPSHOT: Snapshot = {
  status: "disconnected",
  mode: "",
  dest_dir: "Downloads/Knit",
  alt_invites: [],
  messages: [],
  completed_files: [],
  logs: [],
};

function normalizeSnapshot(raw: Partial<Snapshot> | null | undefined): Snapshot {
  return {
    ...EMPTY_SNAPSHOT,
    ...raw,
    alt_invites: Array.isArray(raw?.alt_invites) ? raw.alt_invites : [],
    messages: Array.isArray(raw?.messages) ? raw.messages : [],
    completed_files: Array.isArray(raw?.completed_files) ? raw.completed_files : [],
    logs: Array.isArray(raw?.logs) ? raw.logs : [],
  };
}

export function useSession() {
  const [snap, setSnap] = useState<Snapshot>(EMPTY_SNAPSHOT);
  const [bridgeOnline, setBridgeOnline] = useState<boolean | null>(null);
  const [error, setError] = useState<string>("");
  const [notice, setNotice] = useState<string>("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let stream: EventSource | null = null;
    let retry: number | undefined;
    let disposed = false;

    function connect() {
      if (disposed) return;
      const source = new EventSource(`${getBridgeBaseUrl()}/api/events`);
      stream = source;

      source.addEventListener("snapshot", (event) => {
        if (disposed || source !== stream || source.readyState === EventSource.CLOSED) return;
        try {
          const parsed = JSON.parse((event as MessageEvent<string>).data) as Partial<Snapshot>;
          setSnap(normalizeSnapshot(parsed));
          setBridgeOnline(true);
        } catch {
          setError("Received unreadable status data from Knit on your device.");
        }
      });

      source.onerror = () => {
        if (disposed || source !== stream) return;
        setBridgeOnline(false);
        if (source.readyState === EventSource.CLOSED) {
          retry = window.setTimeout(connect, 3000);
        }
      };
    }

    connect();
    return () => {
      disposed = true;
      window.clearTimeout(retry);
      if (stream) {
        stream.onerror = null;
        stream.close();
      }
    };
  }, []);

  const runAction = useCallback(async (fn: () => Promise<unknown>, successMsg?: string) => {
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await fn();
      if (successMsg) setNotice(successMsg);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Something went wrong.");
    } finally {
      setBusy(false);
    }
  }, []);

  const update = useCallback((s: Snapshot) => setSnap(normalizeSnapshot(s)), []);

  return { snap, bridgeOnline, busy, error, notice, setError, setNotice, runAction, update };
}

export type Session = ReturnType<typeof useSession>;
