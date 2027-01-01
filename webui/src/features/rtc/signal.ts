const DEFAULT_SIGNAL_HTTP = "http://127.0.0.1:8080";

export const DEFAULT_ICE_SERVERS: RTCIceServer[] = [
  {
    urls: [
      "stun:stun.l.google.com:19302",
      "stun:stun1.l.google.com:19302",
      "stun:stun.cloudflare.com:3478",
    ],
  },
];

export function getSignalEndpoints(): { httpBase: string; wsUrl: string } {
  const raw = (process.env.NEXT_PUBLIC_SIGNAL_URL || DEFAULT_SIGNAL_HTTP).trim().replace(/\/$/, "");
  let httpBase = raw;
  let wsBase = raw;

  if (raw.startsWith("wss://")) {
    httpBase = "https://" + raw.slice("wss://".length);
    wsBase = raw;
  } else if (raw.startsWith("ws://")) {
    httpBase = "http://" + raw.slice("ws://".length);
    wsBase = raw;
  } else if (raw.startsWith("https://")) {
    httpBase = raw;
    wsBase = "wss://" + raw.slice("https://".length);
  } else if (raw.startsWith("http://")) {
    httpBase = raw;
    wsBase = "ws://" + raw.slice("http://".length);
  }

  // Strip trailing /ws if caller included it.
  if (httpBase.endsWith("/ws")) httpBase = httpBase.slice(0, -3);
  if (wsBase.endsWith("/ws")) wsBase = wsBase.slice(0, -3);

  return {
    httpBase,
    wsUrl: `${wsBase}/ws`,
  };
}

export async function fetchIceServers(): Promise<{
  iceServers: RTCIceServer[];
  relay: boolean;
}> {
  const { httpBase } = getSignalEndpoints();
  try {
    const res = await fetch(`${httpBase}/ice`, { cache: "no-store" });
    if (!res.ok) throw new Error("ICE fetch failed");
    const data = (await res.json()) as {
      ice_servers?: RTCIceServer[];
      relay?: boolean;
    };
    return {
      iceServers:
        Array.isArray(data.ice_servers) && data.ice_servers.length > 0
          ? data.ice_servers
          : [{ urls: "stun:stun.l.google.com:19302" }],
      relay: Boolean(data.relay),
    };
  } catch {
    return {
      iceServers: [{ urls: "stun:stun.l.google.com:19302" }],
      relay: true,
    };
  }
}

export function buildQrImageUrl(joinUrl: string): string {
  const { httpBase } = getSignalEndpoints();
  return `${httpBase}/qr?text=${encodeURIComponent(joinUrl)}`;
}
