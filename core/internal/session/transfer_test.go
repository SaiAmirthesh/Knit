package session

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Knit/internal/auth"
	"Knit/internal/storage"
	"Knit/internal/transfer"
)

func writeTempPayload(t *testing.T, name string, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return p
}

func TestChunkedFileTransferAndZeroByte(t *testing.T) {
	destDir := t.TempDir()
	host := startLocalHost(t, Config{PeerName: "host", ChunkSize: 64 * 1024, DestDir: destDir})
	inv, _ := auth.ParseInvite(host.InviteCode())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := Join(ctx, inv, Config{PeerName: "client", ChunkSize: 64 * 1024, DestDir: destDir})
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	defer client.Close()
	waitEvent(t, host.Events(), EventConnected, 2*time.Second)

	// 1. Multi-chunk binary file (300 KiB = 5 chunks at 64 KiB).
	payload := make([]byte, 300*1024)
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	src := writeTempPayload(t, "archive.bin", payload)

	tid, err := host.SendFile(src)
	if err != nil {
		t.Fatalf("SendFile: %v", err)
	}
	offerEv := waitEvent(t, client.Events(), EventTransferOffer, 2*time.Second)
	if offerEv.TotalChunks != 5 || offerEv.Resume || offerEv.TransferID != tid {
		t.Fatalf("unexpected offer: %+v", offerEv)
	}
	if err := client.AcceptTransfer(); err != nil {
		t.Fatalf("AcceptTransfer: %v", err)
	}

	doneClient := waitEvent(t, client.Events(), EventTransferDone, 5*time.Second)
	waitEvent(t, host.Events(), EventTransferDone, 5*time.Second)

	got, err := os.ReadFile(doneClient.FinalPath)
	if err != nil {
		t.Fatalf("ReadFile final: %v", err)
	}
	if sha256.Sum256(got) != sha256.Sum256(payload) {
		t.Fatal("SHA-256 mismatch on received file")
	}

	// 2. Zero-byte file edge case.
	emptySrc := writeTempPayload(t, "empty.txt", nil)
	if _, err := host.SendFile(emptySrc); err != nil {
		t.Fatalf("SendFile empty: %v", err)
	}
	emptyOffer := waitEvent(t, client.Events(), EventTransferOffer, 2*time.Second)
	if emptyOffer.TotalChunks != 0 {
		t.Fatalf("expected 0 chunks for empty file, got %d", emptyOffer.TotalChunks)
	}
	if err := client.AcceptTransfer(); err != nil {
		t.Fatalf("AcceptTransfer empty: %v", err)
	}
	emptyDone := waitEvent(t, client.Events(), EventTransferDone, 3*time.Second)
	waitEvent(t, host.Events(), EventTransferDone, 3*time.Second)
	emptyGot, err := os.ReadFile(emptyDone.FinalPath)
	if err != nil || len(emptyGot) != 0 {
		t.Fatalf("empty file mismatch: len=%d err=%v", len(emptyGot), err)
	}
}

func TestTransferResumeSkipsVerifiedChunks(t *testing.T) {
	destDir := t.TempDir()
	const chunkSize uint32 = 32 * 1024
	payload := make([]byte, 8*int(chunkSize)) // 8 exact chunks
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	src := writeTempPayload(t, "resume.bin", payload)

	// Pre-stage chunks 0..3 as if a prior connection dropped at 50%.
	offer, err := transfer.PrepareFile(src, chunkSize)
	if err != nil {
		t.Fatalf("PrepareFile: %v", err)
	}
	st, _, err := storage.OpenStaging(destDir, storage.Meta{
		TransferID:  offer.TransferID,
		Kind:        string(offer.Kind),
		FileName:    offer.FileName,
		MimeType:    offer.MimeType,
		TotalSize:   offer.TotalSize,
		ChunkSize:   offer.ChunkSize,
		TotalChunks: offer.TotalChunks,
		FileSHA256:  offer.FileSHA256,
	})
	if err != nil {
		t.Fatalf("OpenStaging: %v", err)
	}
	for i := uint64(0); i < 4; i++ {
		start := i * uint64(chunkSize)
		if err := st.WriteChunk(i, payload[start:start+uint64(chunkSize)]); err != nil {
			t.Fatalf("WriteChunk %d: %v", i, err)
		}
	}
	if err := st.Pause(); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	// Reconnect and re-send the exact same file -> must resume with 4/8 already saved.
	host := startLocalHost(t, Config{PeerName: "host", ChunkSize: chunkSize, DestDir: destDir})
	inv, _ := auth.ParseInvite(host.InviteCode())

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client, err := Join(ctx, inv, Config{PeerName: "client", ChunkSize: chunkSize, DestDir: destDir})
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	defer client.Close()
	waitEvent(t, host.Events(), EventConnected, 2*time.Second)

	if _, err := host.SendFile(src); err != nil {
		t.Fatalf("SendFile: %v", err)
	}
	offerEv := waitEvent(t, client.Events(), EventTransferOffer, 2*time.Second)
	if !offerEv.Resume || offerEv.ChunksDone != 4 || offerEv.TotalChunks != 8 {
		t.Fatalf("expected resume 4/8, got %+v", offerEv)
	}
	if err := client.AcceptTransfer(); err != nil {
		t.Fatalf("AcceptTransfer: %v", err)
	}

	// Count actual chunk ACKs received by host — must be exactly 4 (chunks 4..7), not 8!
	var hostAckEvents int
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	var hostDone bool
	for !hostDone {
		select {
		case ev := <-host.Events():
			switch ev.Type {
			case EventTransferProgress:
				hostAckEvents++
				if ev.ChunksDone < 5 || ev.ChunksDone > 8 {
					t.Fatalf("unexpected resumed progress ChunksDone=%d (expected 5..8)", ev.ChunksDone)
				}
			case EventTransferDone:
				hostDone = true
			}
		case <-deadline.C:
			t.Fatal("timed out waiting for resumed transfer completion")
		}
	}
	if hostAckEvents != 4 {
		t.Fatalf("expected exactly 4 resumed chunks transmitted, got %d progress events", hostAckEvents)
	}

	doneClient := waitEvent(t, client.Events(), EventTransferDone, 5*time.Second)
	got, err := os.ReadFile(doneClient.FinalPath)
	if err != nil {
		t.Fatalf("ReadFile resumed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("resumed file bytes do not match original")
	}
}

func TestTransferRollbackDeletesStaging(t *testing.T) {
	destDir := t.TempDir()
	host := startLocalHost(t, Config{PeerName: "host", ChunkSize: 16 * 1024, DestDir: destDir})
	inv, _ := auth.ParseInvite(host.InviteCode())

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := Join(ctx, inv, Config{PeerName: "client", ChunkSize: 16 * 1024, DestDir: destDir})
	if err != nil {
		t.Fatalf("Join: %v", err)
	}
	defer client.Close()
	waitEvent(t, host.Events(), EventConnected, 2*time.Second)

	payload := bytes.Repeat([]byte("R"), 64*1024)
	src := writeTempPayload(t, "rollback.bin", payload)

	tid, err := host.SendFile(src)
	if err != nil {
		t.Fatalf("SendFile: %v", err)
	}
	waitEvent(t, client.Events(), EventTransferOffer, 2*time.Second)
	if err := client.AcceptTransfer(); err != nil {
		t.Fatalf("AcceptTransfer: %v", err)
	}

	// Abort with rollback from Receiver side.
	if err := client.AbortTransfer(); err != nil {
		t.Fatalf("AbortTransfer: %v", err)
	}
	ev := waitEvent(t, host.Events(), EventTransferAborted, 2*time.Second)
	if !ev.Rollback || ev.TransferID != tid {
		t.Fatalf("expected rollback abort on host, got %+v", ev)
	}

	partPath, metaPath := storage.StagingPaths(destDir, tid)
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back .knitpart removed, stat err=%v", err)
	}
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back .knitmeta removed, stat err=%v", err)
	}
}
