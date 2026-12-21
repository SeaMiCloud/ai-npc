package nps_mux

import (
	"sync"
)

type connMap struct {
	cMap   map[int32]*conn
	closed bool
	sync.RWMutex
}

func NewConnMap() *connMap {
	cMap := &connMap{
		cMap: make(map[int32]*conn),
	}
	return cMap
}

func (s *connMap) Size() (n int) {
	s.RLock()
	n = len(s.cMap)
	s.RUnlock()
	return
}

func (s *connMap) Get(id int32) (*conn, bool) {
	s.RLock()
	v, ok := s.cMap[id]
	s.RUnlock()
	if ok && v != nil {
		return v, true
	}
	return nil, false
}

func (s *connMap) Set(id int32, v *conn) bool {
	s.Lock()
	defer s.Unlock()
	if s.closed || s.cMap[id] != nil {
		return false
	}
	s.cMap[id] = v
	return true
}

func (s *connMap) Close() {
	s.Lock()
	s.closed = true
	connections := s.cMap
	s.cMap = nil
	s.Unlock()
	for _, connection := range connections {
		_ = connection.Close()
	}
}

func (s *connMap) Delete(id int32) {
	s.Lock()
	delete(s.cMap, id)
	s.Unlock()
}
