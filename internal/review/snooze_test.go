package review_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/devenjarvis/docket/internal/demo"
	"github.com/devenjarvis/docket/internal/review"
)

func findItem(items []review.Item, key string) (review.Item, bool) {
	for _, it := range items {
		if it.Key == key {
			return it, true
		}
	}
	return review.Item{}, false
}

func TestSnoozeKeepsAndWakes(t *testing.T) {
	eng, home := start(t)
	var key string
	for i := 0; i < 200 && key == ""; i++ {
		if rs := eng.List().Reviews; len(rs) > 0 {
			key = rs[0].Key
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if key == "" {
		t.Fatal("no review to snooze")
	}
	now := time.Now()
	if err := eng.SnoozeKey(key, review.SnoozeChange, now); err != nil {
		t.Fatal(err)
	}
	if it, _ := findItem(eng.Unified(now), key); it.Snoozed != review.SnoozeChange || it.Band != review.BandWaiting {
		t.Fatalf("after snoozing: %+v", it)
	}
	if _, err := os.Stat(filepath.Join(home, "snoozed.json")); err != nil {
		t.Fatalf("the snooze was not saved: %v", err)
	}

	// A fresh engine on the same home still has it snoozed.
	again := review.New(home, demo.GitHub{Home: home}, demo.Checkout{Home: home})
	if it, _ := findItem(again.Unified(now), key); it.Snoozed == "" {
		t.Fatalf("the snooze did not survive a restart: %+v", it)
	}

	// Waking it by hand brings it back.
	if err := eng.SnoozeKey(key, "", now); err != nil {
		t.Fatal(err)
	}
	if it, _ := findItem(eng.Unified(now), key); it.Snoozed != "" {
		t.Fatalf("after waking: %+v", it)
	}

	if err := eng.SnoozeKey("o/nope#1", review.SnoozeChange, now); err == nil {
		t.Error("snoozed a pull request that is not in the inbox")
	}
	for _, kind := range []string{"forever", "tomorrow"} {
		if err := eng.SnoozeKey(key, kind, now); err == nil || err.Error() != "snooze until it changes" {
			t.Errorf("snooze %q: %v", kind, err)
		}
	}
}
