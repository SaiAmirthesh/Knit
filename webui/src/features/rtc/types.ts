export type TransportMode = "" | "connecting" | "p2p" | "relay";

export interface MessageItem {
  id: string;
  direction: "out" | "in";
  peer_name: string;
  body: string;
  acked: boolean;
  timestamp: string;
}

export interface TransferOfferView {
  transfer_id: string;
  direction: "out" | "in";
  file_name: string;
  kind: string;
  mime_type: string;
  total_size: number;
  total_chunks: number;
  chunks_done: number;
  resume: boolean;
}

export interface ActiveTransferView {
  transfer_id: string;
  direction: "out" | "in";
  file_name: string;
  kind: string;
  total_size: number;
  total_chunks: number;
  chunks_done: number;
  bytes_per_sec: number;
}

export interface CompletedFileView {
  transfer_id: string;
  direction: "out" | "in";
  file_name: string;
  kind: string;
  total_size: number;
  preview_url?: string;
  download_url?: string;
  timestamp: string;
}

export interface LogEntry {
  level: "info" | "warn" | "error";
  message: string;
  timestamp: string;
}

export interface RoleRequestView {
  peer_name: string;
  reason?: string;
}

export interface Snapshot {
  status: "disconnected" | "listening" | "connected";
  mode: "" | "host" | "join";
  room_code?: string;
  join_url?: string;
  qr_url?: string;
  transport_mode: TransportMode;
  relay_available: boolean;
  local_name?: string;
  peer_name?: string;
  role?: "SENDER" | "RECEIVER" | "";
  role_state: "IDLE" | "REQUEST_PENDING" | "HANDOFF_PENDING";
  pending_role_request?: RoleRequestView;
  pending_offer?: TransferOfferView;
  active_transfer?: ActiveTransferView;
  messages: MessageItem[];
  completed_files: CompletedFileView[];
  logs: LogEntry[];
}
