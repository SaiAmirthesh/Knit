package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"Knit/internal/storage"
)

const FileName = "history.jsonl"

// Entry records a completed, paused, or aborted transfer in the local history log.
type Entry struct {
	Timestamp  string `json:"timestamp"`
	Direction  string `json:"direction"` // "in" or "out"
	PeerName   string `json:"peer_name,omitempty"`
	TransferID string `json:"transfer_id,omitempty"`
	FileName   string `json:"file_name,omitempty"`
	Kind       string `json:"kind,omitempty"`
	TotalSize  uint64 `json:"total_size,omitempty"`
	FinalPath  string `json:"final_path,omitempty"`
	Status     string `json:"status"` // "completed", "paused", "aborted", "rejected"
	Reason     string `json:"reason,omitempty"`
}

var mu sync.Mutex

// Path returns the JSONL history file path inside <destDir>/.knit/history.jsonl.
func Path(destDir string) string {
	return filepath.Join(destDir, storage.StagingDirName, FileName)
}

// Append writes a single entry as a JSON line to <destDir>/.knit/history.jsonl.
func Append(destDir string, e Entry) error {
	if destDir == "" {
		return nil
	}
	if e.Timestamp == "" {
		e.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	mu.Lock()
	defer mu.Unlock()

	p := Path(destDir)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(line)
	return err
}

// Load returns up to the most recent limit entries (all if limit <= 0), newest last.
func Load(destDir string, limit int) ([]Entry, error) {
	mu.Lock()
	defer mu.Unlock()

	f, err := os.Open(Path(destDir))
	if errors.Is(err, os.ErrNotExist) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	entries := []Entry{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 16*1024), 256*1024)
	for scanner.Scan() {
		var e Entry
		if err := json.Unmarshal(scanner.Bytes(), &e); err == nil {
			entries = append(entries, e)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	return entries, nil
}
