package memstore

import (
	"iter"
	"maps"
)

// Table is a map that can go back to its last checkpoint.
// Values must not be modified in place, use Set.
type Table[K comparable, V any] struct {
	items map[K]V
	// undo holds the value at the last checkpoint of each changed key.
	undo map[K]original[V]
}

type original[V any] struct {
	value   V
	present bool
}

func NewTable[K comparable, V any](items map[K]V) *Table[K, V] {
	if items == nil {
		items = map[K]V{}
	}
	return &Table[K, V]{items: items, undo: map[K]original[V]{}}
}

func (t *Table[K, V]) Get(k K) (V, bool) {
	v, ok := t.items[k]
	return v, ok
}

func (t *Table[K, V]) Set(k K, v V) {
	t.journal(k)
	t.items[k] = v
}

func (t *Table[K, V]) Delete(k K) {
	t.journal(k)
	delete(t.items, k)
	// The key did not exist at the checkpoint: nothing to undo.
	if !t.undo[k].present {
		delete(t.undo, k)
	}
}

func (t *Table[K, V]) journal(k K) {
	if _, ok := t.undo[k]; ok {
		return
	}
	v, present := t.items[k]
	t.undo[k] = original[V]{value: v, present: present}
}

func (t *Table[K, V]) Len() int {
	return len(t.items)
}

// Set and Delete can be called while iterating.
func (t *Table[K, V]) All() iter.Seq2[K, V] {
	return maps.All(t.items)
}

func (t *Table[K, V]) Keys() iter.Seq[K] {
	return maps.Keys(t.items)
}

// Clone returns a table with the current items, which are shared and must not be modified in place.
func (t *Table[K, V]) Clone() *Table[K, V] {
	return NewTable(maps.Clone(t.items))
}

// Checkpoint saves the current state.
func (t *Table[K, V]) Checkpoint() {
	t.undo = map[K]original[V]{}
}

// Restore goes back to the last checkpoint.
func (t *Table[K, V]) Restore() {
	for k, o := range t.undo {
		if o.present {
			t.items[k] = o.value
		} else {
			delete(t.items, k)
		}
	}
	t.undo = map[K]original[V]{}
}
