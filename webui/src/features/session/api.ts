import type { Snapshot } from "./types";

export const BRIDGE_URL =
  process.env.NEXT_PUBLIC_BRIDGE_URL?.replace(/\/$/, "") || "http://127.0.0.1:8787";

async function apiRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${BRIDGE_URL}${path}`, {
    ...init,
    headers: {
      ...(init?.body instanceof FormData ? {} : { "Content-Type": "application/json" }),
      ...init?.headers,
    },
  });
  const data = (await res.json().catch(() => ({}))) as T & { error?: string };
  if (!res.ok) {
    throw new Error(data.error || `Request failed (${res.status})`);
  }
  return data;
}

export const bridgeApi = {
  getState: () => apiRequest<Snapshot>("/api/state"),
  startHost: (payload: {
    bind?: string;
    port?: number;
    advertise_host?: string;
    name?: string;
    ttl?: string;
    upnp?: boolean;
    stun?: boolean;
    stun_server?: string;
    auto_accept?: boolean;
  }) =>
    apiRequest<Snapshot>("/api/host", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  join: (payload: {
    code?: string;
    addr?: string;
    token?: string;
    fp?: string;
    name?: string;
    auto_accept?: boolean;
  }) =>
    apiRequest<Snapshot>("/api/join", {
      method: "POST",
      body: JSON.stringify(payload),
    }),
  disconnect: () => apiRequest<Snapshot>("/api/disconnect", { method: "POST" }),
  sendText: (body: string) =>
    apiRequest<{ msg_id: string }>("/api/text", {
      method: "POST",
      body: JSON.stringify({ body }),
    }),
  sendFile: (file: File) => {
    const form = new FormData();
    form.append("file", file, file.name);
    return apiRequest<{ transfer_id: string; file_name: string }>("/api/file", {
      method: "POST",
      body: form,
    });
  },
  acceptTransfer: () => apiRequest("/api/transfer/accept", { method: "POST" }),
  rejectTransfer: (reason?: string) =>
    apiRequest("/api/transfer/reject", {
      method: "POST",
      body: JSON.stringify({ reason: reason || "" }),
    }),
  pauseTransfer: () => apiRequest("/api/transfer/pause", { method: "POST" }),
  abortTransfer: () => apiRequest("/api/transfer/abort", { method: "POST" }),
  handoffRole: () => apiRequest("/api/role/handoff", { method: "POST" }),
  requestRole: (reason?: string) =>
    apiRequest("/api/role/request", {
      method: "POST",
      body: JSON.stringify({ reason: reason || "" }),
    }),
  acceptRole: () => apiRequest("/api/role/accept", { method: "POST" }),
  denyRole: (reason?: string) =>
    apiRequest("/api/role/deny", {
      method: "POST",
      body: JSON.stringify({ reason: reason || "" }),
    }),
  previewUrl: (relativePath?: string) =>
    relativePath ? `${BRIDGE_URL}${relativePath}` : "",
};
