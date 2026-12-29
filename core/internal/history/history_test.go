package history

import (
	"testing"
)

func TestAppendAndLoad(t *testing.T) {
	dir := t.TempDir()
	entries, err := Load(dir, 10)
	if err != nil {
		t.Fatalf("Load empty: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected 0 entries, got %d", len(entries))
	}

	for _, name := range []string{"a.txt", "b.png", "c.zip"} {
		if err := Append(dir, Entry{
			Direction: "in",
			PeerName:  "peer",
			FileName:  name,
			Status:    "completed",
		}); err != nil {
			t.Fatalf("Append(%s): %v", name, err)
		}
	}

	got, err := Load(dir, 2)
	if err != nil {
		t.Fatalf("Load(2): %v", err)
	}
	if len(got) != 2 || got[0].FileName != "b.png" || got[1].FileName != "c.zip" {
		t.Fatalf("unexpected history entries: %+v", got)
	}
}
