// End-to-end encryption helpers using native browser WebCrypto (ECDH P-256 + AES-256-GCM).
// Used so even the optional WebSocket relay fallback never sees plaintext messages or file bytes.

const encoder = new TextEncoder();
const decoder = new TextDecoder();

export interface E2EKeyPair {
  privateKey: CryptoKey;
  publicKeyJwk: JsonWebKey;
}

export async function generateKeyPair(): Promise<E2EKeyPair> {
  const pair = await crypto.subtle.generateKey(
    { name: "ECDH", namedCurve: "P-256" },
    false,
    ["deriveBits"]
  );
  const publicKeyJwk = await crypto.subtle.exportKey("jwk", pair.publicKey);
  return { privateKey: pair.privateKey, publicKeyJwk };
}

export async function deriveSharedKey(
  ownPrivate: CryptoKey,
  peerPublicJwk: JsonWebKey,
  roomCode: string
): Promise<CryptoKey> {
  const peerPub = await crypto.subtle.importKey(
    "jwk",
    peerPublicJwk,
    { name: "ECDH", namedCurve: "P-256" },
    false,
    []
  );
  const sharedBits = await crypto.subtle.deriveBits(
    { name: "ECDH", public: peerPub },
    ownPrivate,
    256
  );
  // Mix the shared room code as salt/context into HKDF-SHA256.
  const baseKey = await crypto.subtle.importKey("raw", sharedBits, "HKDF", false, ["deriveKey"]);
  return crypto.subtle.deriveKey(
    {
      name: "HKDF",
      hash: "SHA-256",
      salt: encoder.encode(`knit-e2e-v1:${roomCode}`),
      info: encoder.encode("knit-aes-gcm-key"),
    },
    baseKey,
    { name: "AES-GCM", length: 256 },
    false,
    ["encrypt", "decrypt"]
  );
}

export async function encryptBytes(key: CryptoKey, plain: ArrayBuffer | Uint8Array): Promise<ArrayBuffer> {
  const iv = crypto.getRandomValues(new Uint8Array(12));
  const plainBuf = plain instanceof Uint8Array ? plain : new Uint8Array(plain);
  const ct = new Uint8Array(
    await crypto.subtle.encrypt({ name: "AES-GCM", iv }, key, plainBuf as BufferSource)
  );
  const out = new Uint8Array(iv.length + ct.length);
  out.set(iv, 0);
  out.set(ct, iv.length);
  return out.buffer;
}

export async function decryptBytes(key: CryptoKey, payload: ArrayBuffer): Promise<ArrayBuffer> {
  const raw = new Uint8Array(payload);
  if (raw.length < 13) throw new Error("Encrypted payload too short");
  const iv = raw.subarray(0, 12);
  const ct = raw.subarray(12);
  return crypto.subtle.decrypt({ name: "AES-GCM", iv }, key, ct);
}

export async function encryptJSON(key: CryptoKey, obj: unknown): Promise<string> {
  const enc = await encryptBytes(key, encoder.encode(JSON.stringify(obj)));
  const bytes = new Uint8Array(enc);
  let bin = "";
  for (let i = 0; i < bytes.length; i++) bin += String.fromCharCode(bytes[i]);
  return btoa(bin);
}

export async function decryptJSON<T>(key: CryptoKey, b64: string): Promise<T> {
  const bin = atob(b64);
  const bytes = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
  const plain = await decryptBytes(key, bytes.buffer);
  return JSON.parse(decoder.decode(plain)) as T;
}
