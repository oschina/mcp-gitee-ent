package utils

import (
	"container/list"
	"sync"
)

const entPathCacheLimit = 2000

type entPathEntry struct {
	id   int
	path string
}

// entPathStore is a bounded LRU cache: enterprise paths never expire, but the
// least recently used entry is evicted once the process tracks more enterprises
// than the limit.
type entPathStore struct {
	mu    sync.Mutex
	order *list.List
	items map[int]*list.Element
	limit int
}

func newEntPathStore(limit int) *entPathStore {
	return &entPathStore{
		order: list.New(),
		items: make(map[int]*list.Element),
		limit: limit,
	}
}

func (s *entPathStore) Get(enterpriseID int) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	element, ok := s.items[enterpriseID]
	if !ok {
		return "", false
	}
	s.order.MoveToFront(element)
	return element.Value.(entPathEntry).path, true
}

func (s *entPathStore) Set(enterpriseID int, path string) {
	if enterpriseID <= 0 || path == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if element, ok := s.items[enterpriseID]; ok {
		element.Value = entPathEntry{id: enterpriseID, path: path}
		s.order.MoveToFront(element)
		return
	}
	element := s.order.PushFront(entPathEntry{id: enterpriseID, path: path})
	s.items[enterpriseID] = element
	for s.order.Len() > s.limit {
		oldest := s.order.Back()
		if oldest == nil {
			break
		}
		entry, _ := oldest.Value.(entPathEntry)
		s.order.Remove(oldest)
		delete(s.items, entry.id)
	}
}

func (s *entPathStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.order.Init()
	s.items = make(map[int]*list.Element)
}

func (s *entPathStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.order.Len()
}
