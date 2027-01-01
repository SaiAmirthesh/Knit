"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  deriveSharedKey,
  decryptBytes,
  decryptJSON,
  encryptBytes,
  encryptJSON,
  generateKeyPair,
  type E2EKeyPair,
} from "./crypto";
import { buildQrImageUrl, DEFAULT_ICE_SERVERS, getSignalEndpoints } from "./signal";
import type { CompletedFileView, Snapshot, TransportMode } from "./types";

const CHUNK_SIZE = 64 * 1024; // 64 KiB — reliable across Safari, Chrome, iOS & Android SCTP
const MAX_LOGS = 60;
const MAX_MESSAGES = 150;
const P2P_TIMEOUT_MS = 10000;

const EMPTY_SNAPSHOT: Snapshot = {
  status: "disconnected",
  mode: "",
  transport_mode: "",
  relay_available: true,
  role_state: "IDLE",
  messages: [],
  completed_files: [],
  logs: [],
};

interface CtrlPacket {
  t:
    | "text"
    | "text_ack"
    | "role_handoff"
    | "role_ack"
    | "role_request"
    | "role_deny"
    | "file_offer"
    | "file_accept"
    | "file_reject"
    | "file_done"
    | "file_abort";
  id?: string;
  body?: string;
  reason?: string;
  file_name?: string;
  kind?: string;
  mime_type?: string;
  total_size?: number;
  total_chunks?: number;
  rollback?: boolean;
}

interface OutTransfer {
  id: string;
  file: File;
  kind: string;
  totalChunks: number;
  cancelled: boolean;
  startTime: number;
  bytesSent: number;
  lastEmit: number;
}

interface InTransfer {
  id: string;
  fileName: string;
  kind: string;
  mimeType: string;
  totalSize: number;
  totalChunks: number;
  chunks: Array<ArrayBuffer | null>;
  received: number;
  startTime: number;
  bytesRecv: number;
  lastEmit: number;
}

function makeId(): string {
  if (typeof crypto !== "undefined" && typeof crypto.randomUUID === "function") {
    return crypto.randomUUID();
  }
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function detectKind(file: File): string {
  if (file.type.startsWith("image/")) return "image";
  if (/\.(png|jpe?g|gif|webp|bmp|svg|heic)$/i.test(file.name)) return "image";
  return "file";
}

function packChunk(index: number, data: ArrayBuffer): ArrayBuffer {
  const out = new Uint8Array(4 + data.byteLength);
  const dv = new DataView(out.buffer);
  dv.setUint32(0, index, false);
  out.set(new Uint8Array(data), 4);
  return out.buffer;
}

function unpackChunk(buf: ArrayBuffer): { index: number; data: ArrayBuffer } {
  const dv = new DataView(buf);
  const index = dv.getUint32(0, false);
  return { index, data: buf.slice(4) };
}

export function extractRoomCode(input: string): string {
  const trimmed = input.trim();
  const hashIdx = trimmed.indexOf("#");
  if (hashIdx >= 0) {
    const raw = trimmed.slice(hashIdx + 1);
    try {
      return decodeURIComponent(raw).trim();
    } catch {
      return raw.trim();
    }
  }
  return trimmed;
}

export function useWebRTCSession() {
  const [snap, setSnap] = useState<Snapshot>(EMPTY_SNAPSHOT);
  const [serverOnline, setServerOnline] = useState<boolean | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [autoAccept, setAutoAccept] = useState(false);

  const wsRef = useRef<WebSocket | null>(null);
  const pcRef = useRef<RTCPeerConnection | null>(null);
  const dcRef = useRef<RTCDataChannel | null>(null);
  const keyPairRef = useRef<E2EKeyPair | null>(null);
  const sharedKeyRef = useRef<CryptoKey | null>(null);
  const transportRef = useRef<TransportMode>("");
  const relayAllowedRef = useRef<boolean>(true);
  const roomCodeRef = useRef<string>("");
  const roleRef = useRef<"SENDER" | "RECEIVER" | "">("");
  const peerNameRef = useRef<string>("");
  const localNameRef = useRef<string>("");
  const autoAcceptRef = useRef<boolean>(false);
  const p2pTimerRef = useRef<number | undefined>(undefined);
  const outXferRef = useRef<OutTransfer | null>(null);
  const inXferRef = useRef<InTransfer | null>(null);
  const pendingIceRef = useRef<RTCIceCandidateInit[]>([]);
  const pendingSignalsRef = useRef<Record<string, unknown>[]>([]);
  const pendingPeerPubRef = useRef<JsonWebKey | null>(null);
  const iceRestartedRef = useRef<boolean>(false);
  const blobUrlsRef = useRef<string[]>([]);
  const handleCtrlRef = useRef<(pkt: CtrlPacket) => void>(() => {});
  const handleBinaryRef = useRef<(buf: ArrayBuffer) => void>(() => {});

  useEffect(() => {
    autoAcceptRef.current = autoAccept;
  }, [autoAccept]);

  const appendLog = useCallback((level: "info" | "warn" | "error", message: string) => {
    setSnap((prev) => ({
      ...prev,
      logs: [...prev.logs, { level, message, timestamp: new Date().toISOString() }].slice(-MAX_LOGS),
    }));
  }, []);

  const setTransport = useCallback((mode: TransportMode) => {
    transportRef.current = mode;
    setSnap((prev) => ({ ...prev, transport_mode: mode }));
  }, []);

  const cleanupPeer = useCallback(() => {
    window.clearTimeout(p2pTimerRef.current);
    p2pTimerRef.current = undefined;
    if (outXferRef.current) {
      outXferRef.current.cancelled = true;
      outXferRef.current = null;
    }
    inXferRef.current = null;
    pendingIceRef.current = [];
    pendingSignalsRef.current = [];
    pendingPeerPubRef.current = null;
    iceRestartedRef.current = false;
    sharedKeyRef.current = null;
    keyPairRef.current = null;
    if (dcRef.current) {
      try {
        dcRef.current.onopen = null;
        dcRef.current.onmessage = null;
        dcRef.current.onclose = null;
        dcRef.current.close();
      } catch {
        // ignore
      }
      dcRef.current = null;
    }
    if (pcRef.current) {
      try {
        pcRef.current.onicecandidate = null;
        pcRef.current.oniceconnectionstatechange = null;
        pcRef.current.onconnectionstatechange = null;
        pcRef.current.ondatachannel = null;
        pcRef.current.close();
      } catch {
        // ignore
      }
      pcRef.current = null;
    }
    transportRef.current = "";
    roleRef.current = "";
    peerNameRef.current = "";
  }, []);

  const disconnect = useCallback(() => {
    if (wsRef.current) {
      try {
        if (wsRef.current.readyState === WebSocket.OPEN) {
          wsRef.current.send(JSON.stringify({ type: "leave" }));
        }
        wsRef.current.onclose = null;
        wsRef.current.close();
      } catch {
        // ignore
      }
      wsRef.current = null;
    }
    cleanupPeer();
    roomCodeRef.current = "";
    setSnap((prev) => ({
      ...EMPTY_SNAPSHOT,
      completed_files: prev.completed_files,
      logs: prev.logs,
    }));
  }, [cleanupPeer]);

  // Check reachability via WebSocket directly (matches the real session transport
  // and avoids privacy blockers like Brave Shields blocking cross-origin /health).
  useEffect(() => {
    const { wsUrl } = getSignalEndpoints();
    let disposed = false;
    let timer: number | undefined;
    let probe: WebSocket | null = null;

    function schedule(delayMs: number) {
      if (disposed) return;
      timer = window.setTimeout(check, delayMs);
    }

    function check() {
      if (disposed) return;
      if (
        wsRef.current &&
        (wsRef.current.readyState === WebSocket.OPEN ||
          wsRef.current.readyState === WebSocket.CONNECTING)
      ) {
        if (wsRef.current.readyState === WebSocket.OPEN) setServerOnline(true);
        schedule(30000);
        return;
      }

      let settled = false;
      const ws = new WebSocket(wsUrl);
      probe = ws;
      const timeout = window.setTimeout(() => {
        if (settled) return;
        settled = true;
        try {
          ws.close();
        } catch {
          // ignore
        }
        if (!disposed) setServerOnline(false);
        schedule(6000);
      }, 25000);

      ws.onopen = () => {
        if (settled) return;
        settled = true;
        window.clearTimeout(timeout);
        if (!disposed) setServerOnline(true);
        try {
          ws.close();
        } catch {
          // ignore
        }
        schedule(60000);
      };

      ws.onerror = () => {
        if (settled) return;
        settled = true;
        window.clearTimeout(timeout);
        if (!disposed) setServerOnline(false);
        schedule(6000);
      };
    }

    check();
    return () => {
      disposed = true;
      window.clearTimeout(timer);
      if (probe) {
        probe.onopen = null;
        probe.onerror = null;
        try {
          probe.close();
        } catch {
          // ignore
        }
      }
    };
  }, []);

  // Cleanup on unmount.
  useEffect(() => {
    const urls = blobUrlsRef.current;
    return () => {
      if (wsRef.current) {
        wsRef.current.onclose = null;
        wsRef.current.close();
      }
      cleanupPeer();
      for (const u of urls) URL.revokeObjectURL(u);
    };
  }, [cleanupPeer]);

  const sendSignal = useCallback((payload: unknown) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: "signal", payload }));
    }
  }, []);

  const sendCtrl = useCallback(async (pkt: CtrlPacket) => {
    const dc = dcRef.current;
    if (transportRef.current === "p2p" && dc && dc.readyState === "open") {
      dc.send(JSON.stringify(pkt));
      return;
    }
    const ws = wsRef.current;
    const key = sharedKeyRef.current;
    if (transportRef.current === "relay" && ws && ws.readyState === WebSocket.OPEN && key) {
      const box = await encryptJSON(key, pkt);
      ws.send(JSON.stringify({ type: "relay_meta", payload: { box } }));
      return;
    }
    throw new Error("Connection is still establishing — try again in a moment.");
  }, []);

  const sendChunkBinary = useCallback(async (index: number, raw: ArrayBuffer) => {
    const packed = packChunk(index, raw);
    const dc = dcRef.current;
    if (transportRef.current === "p2p" && dc && dc.readyState === "open") {
      if (dc.bufferedAmount > 1024 * 1024) {
        await new Promise<void>((resolve) => {
          dc.bufferedAmountLowThreshold = 256 * 1024;
          const onLow = () => {
            dc.removeEventListener("bufferedamountlow", onLow);
            resolve();
          };
          dc.addEventListener("bufferedamountlow", onLow);
          window.setTimeout(() => {
            dc.removeEventListener("bufferedamountlow", onLow);
            resolve();
          }, 500);
        });
      }
      dc.send(packed);
      return;
    }
    const ws = wsRef.current;
    const key = sharedKeyRef.current;
    if (transportRef.current === "relay" && ws && ws.readyState === WebSocket.OPEN && key) {
      const enc = await encryptBytes(key, packed);
      if (ws.bufferedAmount > 2 * 1024 * 1024) {
        await new Promise((r) => window.setTimeout(r, 30));
      }
      ws.send(enc);
      return;
    }
    throw new Error("Connection lost during transfer.");
  }, []);

  const streamOutgoingFile = useCallback(
    async (out: OutTransfer) => {
      try {
        for (let idx = 0; idx < out.totalChunks; idx++) {
          if (out.cancelled || outXferRef.current !== out) return;
          const start = idx * CHUNK_SIZE;
          const slice = out.file.slice(start, start + CHUNK_SIZE);
          const buf = await slice.arrayBuffer();
          await sendChunkBinary(idx, buf);
          out.bytesSent += buf.byteLength;
          const now = performance.now();
          if (idx === out.totalChunks - 1 || now - out.lastEmit > 120) {
            out.lastEmit = now;
            const elapsed = Math.max((now - out.startTime) / 1000, 0.05);
            setSnap((prev) => ({
              ...prev,
              pending_offer: undefined,
              active_transfer: {
                transfer_id: out.id,
                direction: "out",
                file_name: out.file.name,
                kind: out.kind,
                total_size: out.file.size,
                total_chunks: out.totalChunks,
                chunks_done: idx + 1,
                bytes_per_sec: out.bytesSent / elapsed,
              },
            }));
          }
        }
        await sendCtrl({ t: "file_done", id: out.id });
        const item: CompletedFileView = {
          transfer_id: out.id,
          direction: "out",
          file_name: out.file.name,
          kind: out.kind,
          total_size: out.file.size,
          timestamp: new Date().toISOString(),
        };
        outXferRef.current = null;
        setSnap((prev) => ({
          ...prev,
          pending_offer: undefined,
          active_transfer: undefined,
          completed_files: [item, ...prev.completed_files].slice(0, 50),
        }));
        appendLog("info", `Sent "${out.file.name}"`);
      } catch (err) {
        outXferRef.current = null;
        setSnap((prev) => ({ ...prev, pending_offer: undefined, active_transfer: undefined }));
        setError(err instanceof Error ? err.message : "File send failed.");
      }
    },
    [appendLog, sendChunkBinary, sendCtrl]
  );

  const finalizeIncomingFile = useCallback(
    (xfer: InTransfer) => {
      const parts: BlobPart[] = [];
      for (const c of xfer.chunks) {
        if (c) parts.push(c);
      }
      const blob = new Blob(parts, { type: xfer.mimeType || "application/octet-stream" });
      const url = URL.createObjectURL(blob);
      blobUrlsRef.current.push(url);
      const item: CompletedFileView = {
        transfer_id: xfer.id,
        direction: "in",
        file_name: xfer.fileName,
        kind: xfer.kind,
        total_size: xfer.totalSize,
        download_url: url,
        preview_url: xfer.kind === "image" ? url : undefined,
        timestamp: new Date().toISOString(),
      };
      inXferRef.current = null;
      setSnap((prev) => ({
        ...prev,
        pending_offer: undefined,
        active_transfer: undefined,
        completed_files: [item, ...prev.completed_files].slice(0, 50),
      }));
      appendLog("info", `Received "${xfer.fileName}"`);
      setNotice(`Received "${xfer.fileName}" — click Save / Download below.`);
    },
    [appendLog]
  );

  const acceptTransferInternal = useCallback(
    async (offer: {
      transfer_id: string;
      file_name: string;
      kind: string;
      mime_type: string;
      total_size: number;
      total_chunks: number;
    }) => {
      inXferRef.current = {
        id: offer.transfer_id,
        fileName: offer.file_name,
        kind: offer.kind,
        mimeType: offer.mime_type,
        totalSize: offer.total_size,
        totalChunks: offer.total_chunks,
        chunks: new Array<ArrayBuffer | null>(offer.total_chunks).fill(null),
        received: 0,
        startTime: performance.now(),
        bytesRecv: 0,
        lastEmit: 0,
      };
      setSnap((prev) => ({
        ...prev,
        pending_offer: undefined,
        active_transfer: {
          transfer_id: offer.transfer_id,
          direction: "in",
          file_name: offer.file_name,
          kind: offer.kind,
          total_size: offer.total_size,
          total_chunks: offer.total_chunks,
          chunks_done: 0,
          bytes_per_sec: 0,
        },
      }));
      await sendCtrl({ t: "file_accept", id: offer.transfer_id });
    },
    [sendCtrl]
  );

  useEffect(() => {
    handleBinaryRef.current = (buf: ArrayBuffer) => {
      const xfer = inXferRef.current;
      if (!xfer) return;
      const { index, data } = unpackChunk(buf);
      if (index < 0 || index >= xfer.totalChunks) return;
      if (xfer.chunks[index] === null) {
        xfer.chunks[index] = data;
        xfer.received++;
        xfer.bytesRecv += data.byteLength;
      }
      const now = performance.now();
      if (xfer.received === xfer.totalChunks || now - xfer.lastEmit > 120) {
        xfer.lastEmit = now;
        const elapsed = Math.max((now - xfer.startTime) / 1000, 0.05);
        setSnap((prev) => ({
          ...prev,
          active_transfer: {
            transfer_id: xfer.id,
            direction: "in",
            file_name: xfer.fileName,
            kind: xfer.kind,
            total_size: xfer.totalSize,
            total_chunks: xfer.totalChunks,
            chunks_done: xfer.received,
            bytes_per_sec: xfer.bytesRecv / elapsed,
          },
        }));
      }
    };
  }, []);

  useEffect(() => {
    handleCtrlRef.current = (pkt: CtrlPacket) => {
      switch (pkt.t) {
        case "text":
          if (!pkt.id || !pkt.body) return;
          setSnap((prev) => ({
            ...prev,
            messages: [
              ...prev.messages,
              {
                id: pkt.id!,
                direction: "in" as const,
                peer_name: peerNameRef.current || "Peer",
                body: pkt.body!,
                acked: true,
                timestamp: new Date().toISOString(),
              },
            ].slice(-MAX_MESSAGES),
          }));
          void sendCtrl({ t: "text_ack", id: pkt.id }).catch(() => {});
          break;

        case "text_ack":
          if (!pkt.id) return;
          setSnap((prev) => ({
            ...prev,
            messages: prev.messages.map((m) => (m.id === pkt.id ? { ...m, acked: true } : m)),
          }));
          break;

        case "role_handoff":
          roleRef.current = "SENDER";
          setSnap((prev) => ({
            ...prev,
            role: "SENDER",
            role_state: "IDLE",
            pending_role_request: undefined,
          }));
          appendLog("info", "Peer handed over sending turn — you are now SENDER.");
          void sendCtrl({ t: "role_ack" }).catch(() => {});
          break;

        case "role_ack":
          roleRef.current = "RECEIVER";
          setSnap((prev) => ({
            ...prev,
            role: "RECEIVER",
            role_state: "IDLE",
            pending_role_request: undefined,
          }));
          appendLog("info", "Role handed off — you are now RECEIVER.");
          break;

        case "role_request":
          setSnap((prev) => ({
            ...prev,
            role_state: "REQUEST_PENDING",
            pending_role_request: {
              peer_name: peerNameRef.current || "Peer",
              reason: pkt.reason,
            },
          }));
          break;

        case "role_deny":
          setSnap((prev) => ({ ...prev, role_state: "IDLE" }));
          appendLog("warn", `Peer kept sender turn${pkt.reason ? `: ${pkt.reason}` : ""}`);
          break;

        case "file_offer": {
          const offer = {
            transfer_id: pkt.id || makeId(),
            direction: "in" as const,
            file_name: pkt.file_name || "file",
            kind: pkt.kind || "file",
            mime_type: pkt.mime_type || "application/octet-stream",
            total_size: pkt.total_size || 0,
            total_chunks: pkt.total_chunks || 0,
            chunks_done: 0,
            resume: false,
          };
          if (autoAcceptRef.current) {
            void acceptTransferInternal(offer).catch((err) =>
              setError(err instanceof Error ? err.message : "Auto-accept failed.")
            );
          } else {
            setSnap((prev) => ({ ...prev, pending_offer: offer }));
            appendLog("info", `Incoming ${offer.kind} "${offer.file_name}"`);
          }
          break;
        }

        case "file_accept": {
          const out = outXferRef.current;
          if (out && out.id === pkt.id) {
            void streamOutgoingFile(out);
          }
          break;
        }

        case "file_reject":
          outXferRef.current = null;
          setSnap((prev) => ({ ...prev, pending_offer: undefined, active_transfer: undefined }));
          appendLog("warn", `Peer declined transfer${pkt.reason ? `: ${pkt.reason}` : ""}`);
          break;

        case "file_done": {
          const inX = inXferRef.current;
          if (inX && inX.id === pkt.id) {
            finalizeIncomingFile(inX);
          }
          break;
        }

        case "file_abort":
          if (outXferRef.current && outXferRef.current.id === pkt.id) {
            outXferRef.current.cancelled = true;
            outXferRef.current = null;
          }
          if (inXferRef.current && inXferRef.current.id === pkt.id) {
            inXferRef.current = null;
          }
          setSnap((prev) => ({ ...prev, pending_offer: undefined, active_transfer: undefined }));
          appendLog("warn", pkt.rollback ? "Transfer cancelled." : "Transfer paused.");
          break;
      }
    };
  }, [acceptTransferInternal, appendLog, finalizeIncomingFile, sendCtrl, streamOutgoingFile]);

  const attachDataChannel = useCallback(
    (dc: RTCDataChannel) => {
      dc.binaryType = "arraybuffer";
      dcRef.current = dc;
      dc.onopen = () => {
        window.clearTimeout(p2pTimerRef.current);
        setTransport("p2p");
        appendLog("info", "Direct private link connected.");
      };
      dc.onmessage = (ev) => {
        if (typeof ev.data === "string") {
          try {
            handleCtrlRef.current(JSON.parse(ev.data) as CtrlPacket);
          } catch {
            // ignore malformed
          }
        } else if (ev.data instanceof ArrayBuffer) {
          handleBinaryRef.current(ev.data);
        }
      };
      dc.onclose = () => {
        if (transportRef.current === "p2p" && relayAllowedRef.current && sharedKeyRef.current) {
          setTransport("relay");
          appendLog("warn", "Switched to encrypted backup connection.");
        }
      };
    },
    [appendLog, setTransport]
  );

  const applyWebRTCSignal = useCallback(
    async (pc: RTCPeerConnection, p: Record<string, unknown>) => {
      try {
        if (p.kind === "sdp" && p.description) {
          const desc = p.description as RTCSessionDescriptionInit;
          await pc.setRemoteDescription(desc);
          for (const c of pendingIceRef.current) {
            await pc.addIceCandidate(c).catch(() => {});
          }
          pendingIceRef.current = [];
          if (desc.type === "offer") {
            const answer = await pc.createAnswer();
            await pc.setLocalDescription(answer);
            sendSignal({ kind: "sdp", description: answer });
          }
        } else if (p.kind === "ice" && p.candidate) {
          const cand = p.candidate as RTCIceCandidateInit;
          if (pc.remoteDescription) {
            await pc.addIceCandidate(cand).catch(() => {});
          } else {
            pendingIceRef.current.push(cand);
          }
        }
      } catch {
        // Transient ICE/SDP errors handled by restartIce / relay fallback
      }
    },
    [sendSignal]
  );

  const startWebRTC = useCallback(
    (initiator: boolean, serverIceServers?: RTCIceServer[]) => {
      setTransport("connecting");
      iceRestartedRef.current = false;

      const iceServers =
        Array.isArray(serverIceServers) && serverIceServers.length > 0
          ? serverIceServers
          : DEFAULT_ICE_SERVERS;

      // Create RTCPeerConnection synchronously so incoming SDP offers / ICE
      // candidates are never dropped while awaiting async setup.
      const pc = new RTCPeerConnection({ iceServers });
      pcRef.current = pc;

      const fallbackToRelay = (reason: string) => {
        if (transportRef.current === "p2p") return;
        if (relayAllowedRef.current && sharedKeyRef.current) {
          setTransport("relay");
          appendLog("info", reason);
        } else {
          setError("Could not connect across this network. Please try again.");
        }
      };

      pc.onicecandidate = (ev) => {
        if (ev.candidate) {
          sendSignal({ kind: "ice", candidate: ev.candidate.toJSON() });
        }
      };

      const handleFailure = () => {
        if (transportRef.current === "p2p") return;
        if (initiator && !iceRestartedRef.current && pc.signalingState === "stable") {
          iceRestartedRef.current = true;
          appendLog("warn", "Retrying direct connection...");
          pc.restartIce();
          void pc
            .createOffer({ iceRestart: true })
            .then((offer) => pc.setLocalDescription(offer).then(() => offer))
            .then((offer) => sendSignal({ kind: "sdp", description: offer }))
            .catch(() => fallbackToRelay("Connected via encrypted backup link."));
          return;
        }
        fallbackToRelay("Using encrypted backup connection.");
      };

      pc.oniceconnectionstatechange = () => {
        if (pc.iceConnectionState === "failed") {
          handleFailure();
        }
      };

      pc.onconnectionstatechange = () => {
        if (pc.connectionState === "failed") {
          handleFailure();
        }
      };

      if (initiator) {
        const dc = pc.createDataChannel("knit-data", { ordered: true });
        attachDataChannel(dc);
        void pc
          .createOffer()
          .then((offer) => pc.setLocalDescription(offer).then(() => offer))
          .then((offer) => sendSignal({ kind: "sdp", description: offer }))
          .catch(() => fallbackToRelay("Using encrypted backup connection."));
      } else {
        pc.ondatachannel = (ev) => attachDataChannel(ev.channel);
      }

      // Replay any SDP/ICE signals that arrived before pc was created.
      if (pendingSignalsRef.current.length > 0) {
        const queued = pendingSignalsRef.current;
        pendingSignalsRef.current = [];
        void (async () => {
          for (const sig of queued) {
            await applyWebRTCSignal(pc, sig);
          }
        })();
      }

      // Generate E2E key pair concurrently for seamless encrypted relay fallback.
      void generateKeyPair()
        .then(async (kp) => {
          if (pcRef.current !== pc) return;
          keyPairRef.current = kp;
          if (pendingPeerPubRef.current) {
            const peerPub = pendingPeerPubRef.current;
            pendingPeerPubRef.current = null;
            sharedKeyRef.current = await deriveSharedKey(kp.privateKey, peerPub, roomCodeRef.current);
          }
          sendSignal({ kind: "e2e_pub", jwk: kp.publicKeyJwk });
        })
        .catch(() => {
          // ignore
        });

      // Fall back smoothly to E2E-encrypted WebSocket relay if P2P hasn't opened in time.
      p2pTimerRef.current = window.setTimeout(() => {
        fallbackToRelay("Connected via encrypted backup link.");
      }, P2P_TIMEOUT_MS);
    },
    [appendLog, applyWebRTCSignal, attachDataChannel, sendSignal, setTransport]
  );

  const openSocket = useCallback(
    (onOpen: (ws: WebSocket) => void) => {
      disconnect();
      const { wsUrl } = getSignalEndpoints();
      const ws = new WebSocket(wsUrl);
      ws.binaryType = "arraybuffer";
      wsRef.current = ws;

      ws.onopen = () => {
        setServerOnline(true);
        onOpen(ws);
      };

      ws.onerror = () => {
        setServerOnline(false);
        setBusy(false);
        setError("Service is currently unreachable. Please try again in a moment.");
      };

      ws.onclose = () => {
        if (wsRef.current === ws) {
          wsRef.current = null;
          cleanupPeer();
          setBusy(false);
          setSnap((prev) =>
            prev.status === "disconnected"
              ? prev
              : { ...EMPTY_SNAPSHOT, completed_files: prev.completed_files, logs: prev.logs }
          );
        }
      };

      ws.onmessage = async (ev) => {
        if (ev.data instanceof ArrayBuffer) {
          const key = sharedKeyRef.current;
          if (!key) return;
          try {
            const plain = await decryptBytes(key, ev.data);
            handleBinaryRef.current(plain);
          } catch {
            // ignore corrupted frame
          }
          return;
        }

        let msg: {
          type: string;
          code?: string;
          message?: string;
          peer_name?: string;
          initiator?: boolean;
          relay?: boolean;
          ice_servers?: RTCIceServer[];
          payload?: Record<string, unknown>;
        };
        try {
          msg = JSON.parse(String(ev.data));
        } catch {
          return;
        }

        switch (msg.type) {
          case "created": {
            const code = msg.code || "";
            roomCodeRef.current = code;
            const origin = typeof window !== "undefined" ? window.location.origin : "";
            const joinUrl = `${origin}/connect#${code}`;
            setBusy(false);
            setSnap((prev) => ({
              ...prev,
              status: "listening",
              mode: "host",
              room_code: code,
              join_url: joinUrl,
              qr_url: buildQrImageUrl(joinUrl),
              relay_available: msg.relay !== false,
              local_name: localNameRef.current,
              messages: [],
            }));
            appendLog("info", `Session created (${code})`);
            setNotice("Share this code or let the other device scan the QR.");
            break;
          }

          case "peer_joined": {
            const peerName = msg.peer_name || "Peer";
            const initiator = Boolean(msg.initiator);
            peerNameRef.current = peerName;
            roleRef.current = initiator ? "SENDER" : "RECEIVER";
            relayAllowedRef.current = msg.relay !== false;
            setBusy(false);
            setNotice("");
            setSnap((prev) => ({
              ...prev,
              status: "connected",
              peer_name: peerName,
              role: roleRef.current,
              role_state: "IDLE",
              relay_available: relayAllowedRef.current,
              messages: [],
            }));
            appendLog("info", `Paired with "${peerName}"`);
            startWebRTC(initiator, msg.ice_servers);
            break;
          }

          case "signal": {
            const p = msg.payload;
            if (!p) break;
            if (p.kind === "e2e_pub" && p.jwk) {
              if (!keyPairRef.current) {
                pendingPeerPubRef.current = p.jwk as JsonWebKey;
                break;
              }
              try {
                sharedKeyRef.current = await deriveSharedKey(
                  keyPairRef.current.privateKey,
                  p.jwk as JsonWebKey,
                  roomCodeRef.current
                );
              } catch {
                // ignore
              }
              break;
            }
            const pc = pcRef.current;
            if (!pc) {
              // Buffer early SDP/ICE messages until RTCPeerConnection is created.
              pendingSignalsRef.current.push(p);
              break;
            }
            void applyWebRTCSignal(pc, p);
            break;
          }

          case "relay_meta": {
            const box = msg.payload?.box;
            const key = sharedKeyRef.current;
            if (typeof box === "string" && key) {
              try {
                const pkt = await decryptJSON<CtrlPacket>(key, box);
                handleCtrlRef.current(pkt);
              } catch {
                // ignore
              }
            }
            break;
          }

          case "peer_left":
            cleanupPeer();
            setSnap((prev) => ({
              ...prev,
              status: prev.mode === "host" ? "listening" : "disconnected",
              peer_name: undefined,
              role: "",
              role_state: "IDLE",
              transport_mode: "",
              pending_offer: undefined,
              active_transfer: undefined,
              pending_role_request: undefined,
            }));
            appendLog("warn", "Peer disconnected.");
            break;

          case "error":
            setBusy(false);
            setError(msg.message || "Signaling error.");
            appendLog("error", msg.message || "Signaling error.");
            break;
        }
      };
    },
    [appendLog, applyWebRTCSignal, cleanupPeer, disconnect, startWebRTC]
  );

  const createRoom = useCallback(
    (name?: string) => {
      setError("");
      setNotice("");
      setBusy(true);
      localNameRef.current = name?.trim() || "Device 1";
      openSocket((ws) => {
        ws.send(JSON.stringify({ type: "create", name: localNameRef.current }));
      });
    },
    [openSocket]
  );

  const joinRoom = useCallback(
    (rawCode: string, name?: string) => {
      const code = extractRoomCode(rawCode);
      if (code.length !== 7) {
        setError("Enter the exact 7-character code from the other device.");
        return;
      }
      setError("");
      setNotice("");
      setBusy(true);
      roomCodeRef.current = code;
      localNameRef.current = name?.trim() || "Device 2";
      openSocket((ws) => {
        ws.send(JSON.stringify({ type: "join", code, name: localNameRef.current }));
      });
    },
    [openSocket]
  );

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

  const sendText = useCallback(
    async (body: string) => {
      const id = makeId();
      await sendCtrl({ t: "text", id, body });
      setSnap((prev) => ({
        ...prev,
        messages: [
          ...prev.messages,
          {
            id,
            direction: "out" as const,
            peer_name: localNameRef.current || "You",
            body,
            acked: false,
            timestamp: new Date().toISOString(),
          },
        ].slice(-MAX_MESSAGES),
      }));
    },
    [sendCtrl]
  );

  const sendFile = useCallback(
    async (file: File) => {
      if (roleRef.current !== "SENDER") {
        throw new Error("Ask for the sender turn before sharing files.");
      }
      if (outXferRef.current || inXferRef.current) {
        throw new Error("Wait for the current transfer to finish first.");
      }
      const id = makeId();
      const kind = detectKind(file);
      const totalChunks = Math.max(1, Math.ceil(file.size / CHUNK_SIZE));
      outXferRef.current = {
        id,
        file,
        kind,
        totalChunks,
        cancelled: false,
        startTime: performance.now(),
        bytesSent: 0,
        lastEmit: 0,
      };
      setSnap((prev) => ({
        ...prev,
        pending_offer: {
          transfer_id: id,
          direction: "out",
          file_name: file.name,
          kind,
          mime_type: file.type || "application/octet-stream",
          total_size: file.size,
          total_chunks: totalChunks,
          chunks_done: 0,
          resume: false,
        },
      }));
      await sendCtrl({
        t: "file_offer",
        id,
        file_name: file.name,
        kind,
        mime_type: file.type || "application/octet-stream",
        total_size: file.size,
        total_chunks: totalChunks,
      });
    },
    [sendCtrl]
  );

  const acceptTransfer = useCallback(async () => {
    const offer = snap.pending_offer;
    if (!offer || offer.direction !== "in") return;
    await acceptTransferInternal(offer);
  }, [acceptTransferInternal, snap.pending_offer]);

  const rejectTransfer = useCallback(
    async (reason?: string) => {
      const offer = snap.pending_offer;
      if (!offer) return;
      setSnap((prev) => ({ ...prev, pending_offer: undefined }));
      await sendCtrl({ t: "file_reject", id: offer.transfer_id, reason: reason || "" });
    },
    [sendCtrl, snap.pending_offer]
  );

  const pauseTransfer = useCallback(async () => {
    const active = snap.active_transfer;
    if (!active) return;
    if (outXferRef.current) {
      outXferRef.current.cancelled = true;
      outXferRef.current = null;
    }
    inXferRef.current = null;
    setSnap((prev) => ({ ...prev, active_transfer: undefined }));
    await sendCtrl({ t: "file_abort", id: active.transfer_id, rollback: false });
  }, [sendCtrl, snap.active_transfer]);

  const abortTransfer = useCallback(async () => {
    const id = snap.active_transfer?.transfer_id || snap.pending_offer?.transfer_id;
    if (!id) return;
    if (outXferRef.current) {
      outXferRef.current.cancelled = true;
      outXferRef.current = null;
    }
    inXferRef.current = null;
    setSnap((prev) => ({ ...prev, active_transfer: undefined, pending_offer: undefined }));
    await sendCtrl({ t: "file_abort", id, rollback: true });
  }, [sendCtrl, snap.active_transfer, snap.pending_offer]);

  const handoffRole = useCallback(async () => {
    if (roleRef.current !== "SENDER") return;
    setSnap((prev) => ({ ...prev, role_state: "HANDOFF_PENDING" }));
    await sendCtrl({ t: "role_handoff" });
  }, [sendCtrl]);

  const requestRole = useCallback(
    async (reason?: string) => {
      if (roleRef.current !== "RECEIVER") return;
      setSnap((prev) => ({ ...prev, role_state: "REQUEST_PENDING" }));
      await sendCtrl({ t: "role_request", reason: reason || "" });
    },
    [sendCtrl]
  );

  const acceptRole = useCallback(async () => {
    roleRef.current = "RECEIVER";
    setSnap((prev) => ({
      ...prev,
      role: "RECEIVER",
      role_state: "IDLE",
      pending_role_request: undefined,
    }));
    await sendCtrl({ t: "role_handoff" });
  }, [sendCtrl]);

  const denyRole = useCallback(
    async (reason?: string) => {
      setSnap((prev) => ({
        ...prev,
        role_state: "IDLE",
        pending_role_request: undefined,
      }));
      await sendCtrl({ t: "role_deny", reason: reason || "" });
    },
    [sendCtrl]
  );

  return {
    snap,
    serverOnline,
    busy,
    error,
    notice,
    autoAccept,
    setAutoAccept,
    setError,
    setNotice,
    runAction,
    createRoom,
    joinRoom,
    disconnect,
    sendText,
    sendFile,
    acceptTransfer,
    rejectTransfer,
    pauseTransfer,
    abortTransfer,
    handoffRole,
    requestRole,
    acceptRole,
    denyRole,
  };
}

export type RTCSession = ReturnType<typeof useWebRTCSession>;
