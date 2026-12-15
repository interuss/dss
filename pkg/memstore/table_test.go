package memstore

import (
	"maps"
	"testing"

	"github.com/stretchr/testify/require"
)

func newTestTable() *Table[string, int] {
	t := NewTable(map[string]int{"a": 1, "b": 2})
	t.Checkpoint()
	return t
}

func TestTableGetSetDelete(t *testing.T) {
	tb := newTestTable()

	tb.Set("c", 3)
	tb.Set("a", 10)
	tb.Delete("b")

	v, ok := tb.Get("a")
	require.True(t, ok)
	require.Equal(t, 10, v)
	_, ok = tb.Get("b")
	require.False(t, ok)
	require.Equal(t, 2, tb.Len())
	require.Equal(t, map[string]int{"a": 10, "c": 3}, maps.Collect(tb.All()))
}

func TestTableRestore(t *testing.T) {
	tb := newTestTable()

	tb.Set("c", 3)
	tb.Set("a", 10)
	tb.Set("a", 11)
	tb.Delete("b")
	tb.Restore()

	require.Equal(t, map[string]int{"a": 1, "b": 2}, maps.Collect(tb.All()))
}

func TestTableRestoreTwice(t *testing.T) {
	tb := newTestTable()

	tb.Set("a", 10)
	tb.Restore()
	tb.Restore()

	require.Equal(t, map[string]int{"a": 1, "b": 2}, maps.Collect(tb.All()))
}

func TestTableCheckpoint(t *testing.T) {
	tb := newTestTable()

	tb.Set("a", 10)
	tb.Delete("b")
	tb.Checkpoint()
	tb.Set("c", 3)
	tb.Restore()

	require.Equal(t, map[string]int{"a": 10}, maps.Collect(tb.All()))
}

func TestTableRestoreWithoutCheckpoint(t *testing.T) {
	tb := NewTable(map[string]int{"a": 1})

	tb.Set("b", 2)
	tb.Restore()

	require.Equal(t, map[string]int{"a": 1}, maps.Collect(tb.All()))
}

func TestTableDeleteNewKeyLeavesJournal(t *testing.T) {
	tb := newTestTable()

	tb.Set("c", 3)
	tb.Delete("c")
	require.Empty(t, tb.undo)

	tb.Restore()
	require.Equal(t, map[string]int{"a": 1, "b": 2}, maps.Collect(tb.All()))
}

func TestTableDeleteDuringIteration(t *testing.T) {
	tb := newTestTable()

	for k := range tb.All() {
		tb.Delete(k)
	}
	require.Equal(t, 0, tb.Len())

	tb.Restore()
	require.Equal(t, map[string]int{"a": 1, "b": 2}, maps.Collect(tb.All()))
}
