package utils

import "testing"

func TestEntPathStoreEvictsLeastRecentlyUsed(t *testing.T) {
	store := newEntPathStore(2)
	store.Set(1, "one")
	store.Set(2, "two")

	if _, ok := store.Get(1); !ok {
		t.Fatal("entry 1 should be cached")
	}
	store.Set(3, "three")

	if _, ok := store.Get(2); ok {
		t.Fatal("entry 2 should be evicted as least recently used")
	}
	if value, ok := store.Get(3); !ok || value != "three" {
		t.Fatalf("entry 3 = %q, want three", value)
	}
}

func TestEntPathStoreUpdatesExistingEntry(t *testing.T) {
	store := newEntPathStore(2)
	store.Set(1, "old")
	store.Set(1, "new")

	if value, _ := store.Get(1); value != "new" {
		t.Fatalf("entry 1 = %q, want new", value)
	}
	if got := store.Len(); got != 1 {
		t.Fatalf("len = %d, want 1", got)
	}
}

func TestEntPathStoreRespectsLimit(t *testing.T) {
	store := newEntPathStore(entPathCacheLimit)
	for i := 1; i <= entPathCacheLimit+1; i++ {
		store.Set(i, "path")
	}

	if got := store.Len(); got != entPathCacheLimit {
		t.Fatalf("len = %d, want %d", got, entPathCacheLimit)
	}
	if _, ok := store.Get(1); ok {
		t.Fatal("oldest entry should be evicted")
	}
}
