package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSanitizeAndCollision(t *testing.T) {
	got, err := SanitizeFilename("../../evil/dir/photo.jpg")
	if err != nil || got != "photo.jpg" {
		t.Fatalf("SanitizeFilename: got=%q err=%v", got, err)
	}
	for _, bad := range []string{"", "..", ".", "/", "bad\x00name"} {
		if _, err := SanitizeFilename(bad); err == nil {
			t.Fatalf("expected error for unsafe filename %q", bad)
		}
	}

	dir := t.TempDir()
	p1, err := ResolveCollisionPath(dir, "doc.txt")
	if err != nil || filepath.Base(p1) != "doc.txt" {
		t.Fatalf("unexpected p1: %s %v", p1, err)
	}
	_ = os.WriteFile(p1, []byte("a"), 0o644)

	p2, err := ResolveCollisionPath(dir, "doc.txt")
	if err != nil || filepath.Base(p2) != "doc (1).txt" {
		t.Fatalf("unexpected p2: %s %v", p2, err)
	}
}

func TestStagingResumeCommitAndRollback(t *testing.T) {
	dir := t.TempDir()
	full := []byte("chunk0-data!chunk1-data!tail")
	sum := sha256.Sum256(full)
	meta := Meta{
		TransferID:  "11111111-2222-3333-4444-555555555555",
		Kind:        "file",
		FileName:    "sample.bin",
		TotalSize:   uint64(len(full)),
		ChunkSize:   12,
		TotalChunks: 3,
		FileSHA256:  hex.EncodeToString(sum[:]),
	}

	// Open, write chunk 0 only, and pause.
	s1, resumed, err := OpenStaging(dir, meta)
	if err != nil || resumed {
		t.Fatalf("OpenStaging 1: resumed=%v err=%v", resumed, err)
	}
	if err := s1.WriteChunk(0, full[0:12]); err != nil {
		t.Fatalf("WriteChunk 0: %v", err)
	}
	if err := s1.Pause(); err != nil {
		t.Fatalf("Pause: %v", err)
	}

	// Re-open -> must resume with chunk 0 already set.
	s2, resumed, err := OpenStaging(dir, meta)
	if err != nil || !resumed {
		t.Fatalf("OpenStaging 2: resumed=%v err=%v", resumed, err)
	}
	if !s2.Bitmap().Has(0) || s2.Bitmap().Has(1) || s2.Bitmap().Has(2) {
		t.Fatalf("unexpected resumed bitmap count=%d", s2.Bitmap().Count())
	}
	if err := s2.WriteChunk(1, full[12:24]); err != nil {
		t.Fatalf("WriteChunk 1: %v", err)
	}
	if err := s2.WriteChunk(2, full[24:]); err != nil {
		t.Fatalf("WriteChunk 2: %v", err)
	}

	finalPath, err := s2.Commit()
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	data, err := os.ReadFile(finalPath)
	if err != nil || string(data) != string(full) {
		t.Fatalf("committed file mismatch: err=%v data=%q", err, string(data))
	}
	partPath, metaPath := StagingPaths(dir, meta.TransferID)
	if _, err := os.Stat(partPath); !os.IsNotExist(err) {
		t.Fatalf("expected part file moved, stat err=%v", err)
	}
	if _, err := os.Stat(metaPath); !os.IsNotExist(err) {
		t.Fatalf("expected meta file deleted, stat err=%v", err)
	}

	// Test rollback wipes staging files completely.
	meta.TransferID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	meta.FileName = "rolled.bin"
	s3, _, err := OpenStaging(dir, meta)
	if err != nil {
		t.Fatalf("OpenStaging 3: %v", err)
	}
	if err := s3.WriteChunk(0, full[0:12]); err != nil {
		t.Fatalf("WriteChunk rollback: %v", err)
	}
	if err := s3.Rollback(); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	rp, rm := StagingPaths(dir, meta.TransferID)
	if _, err := os.Stat(rp); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back part deleted, err=%v", err)
	}
	if _, err := os.Stat(rm); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back meta deleted, err=%v", err)
	}
}

func TestCleanStaging(t *testing.T) {
	dir := t.TempDir()
	stagingDir := filepath.Join(dir, StagingDirName)
	if err := os.MkdirAll(stagingDir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	stalePart := filepath.Join(stagingDir, "old.knitpart")
	staleMeta := filepath.Join(stagingDir, "old.knitmeta")
	freshPart := filepath.Join(stagingDir, "new.knitpart")
	histFile := filepath.Join(stagingDir, "history.jsonl")

	for _, p := range []string{stalePart, staleMeta, freshPart, histFile} {
		if err := os.WriteFile(p, []byte("1234"), 0o644); err != nil {
			t.Fatalf("WriteFile(%s): %v", p, err)
		}
	}
	oldTime := time.Now().Add(-48 * time.Hour)
	for _, p := range []string{stalePart, staleMeta, histFile} {
		if err := os.Chtimes(p, oldTime, oldTime); err != nil {
			t.Fatalf("Chtimes(%s): %v", p, err)
		}
	}

	// Dry run leaves files intact.
	dry, err := CleanStaging(dir, 24*time.Hour, true)
	if err != nil {
		t.Fatalf("CleanStaging dryRun: %v", err)
	}
	if dry.FilesRemoved != 2 || dry.BytesFreed != 8 {
		t.Fatalf("unexpected dryRun result: %+v", dry)
	}
	if _, err := os.Stat(stalePart); err != nil {
		t.Fatalf("dryRun should not remove %s", stalePart)
	}

	// Real clean removes stale .knitpart/.knitmeta, preserves fresh .knitpart and history.jsonl.
	res, err := CleanStaging(dir, 24*time.Hour, false)
	if err != nil {
		t.Fatalf("CleanStaging: %v", err)
	}
	if res.FilesRemoved != 2 || res.BytesFreed != 8 {
		t.Fatalf("unexpected result: %+v", res)
	}
	for _, gone := range []string{stalePart, staleMeta} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed", gone)
		}
	}
	for _, keep := range []string{freshPart, histFile} {
		if _, err := os.Stat(keep); err != nil {
			t.Fatalf("expected %s preserved: %v", keep, err)
		}
	}
}
