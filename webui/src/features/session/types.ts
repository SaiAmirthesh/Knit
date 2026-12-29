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
  final_path?: string;
  preview_url?: string;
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

export interface AltInvite {
  label: string;
  code: string;
}

export interface Snapshot {
  status: "disconnected" | "listening" | "connected";
  mode: "" | "host" | "join";
  invite_code?: string;
  alt_invites: AltInvite[];
  nat_status?: string;
  auto_accept?: boolean;
  phone_url?: string;
  phone_short_url?: string;
  phone_qr_svg?: string;
  phone_connected?: boolean;
  host_addr?: string;
  local_name?: string;
  peer_name?: string;
  conn_id?: string;
  role?: "SENDER" | "RECEIVER" | "";
  role_state?: string;
  pending_role_request?: RoleRequestView;
  dest_dir: string;
  pending_offer?: TransferOfferView;
  active_transfer?: ActiveTransferView;
  messages: MessageItem[];
  completed_files: CompletedFileView[];
  logs: LogEntry[];
}
