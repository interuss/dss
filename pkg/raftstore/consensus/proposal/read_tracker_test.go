package proposal

import (
	"testing"
	"time"
)

const defaultReleaseTimeout = 100 * time.Millisecond

func assertReleased(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(defaultReleaseTimeout):
		t.Fatal("expected pending read to be released")
	}
}

func assertNotReleased(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
		t.Fatal("expected pending read to still be pending")
	case <-time.After(defaultReleaseTimeout):
	}
}

func TestReadIndexTracker_AppliedIndexAlreadyCaughtUp(t *testing.T) {
	r := NewReadTracker()
	done := r.Track("read-1")

	r.SetIndex("read-1", 5, 10)

	assertReleased(t, done)
}

func TestReadIndexTracker_AppliedIndexCatchesUpLater(t *testing.T) {
	r := NewReadTracker()
	done := r.Track("read-1")

	r.SetIndex("read-1", 10, 5)
	assertNotReleased(t, done)

	r.ReleaseUpTo(9)
	assertNotReleased(t, done)

	r.ReleaseUpTo(10)
	assertReleased(t, done)
}

func TestReadIndexTracker_MultiplePendingReadsReleaseIndependently(t *testing.T) {
	r := NewReadTracker()
	doneA := r.Track("read-a")
	doneB := r.Track("read-b")

	r.SetIndex("read-a", 3, 0)
	r.SetIndex("read-b", 8, 0)

	r.ReleaseUpTo(3)
	assertReleased(t, doneA)
	assertNotReleased(t, doneB)

	r.ReleaseUpTo(8)
	assertReleased(t, doneB)
}
