package server

import (
	"sync"
	"sync/atomic"
	"time"
)

// Stats holds counters for metrics and web dashboard.
type Stats struct {
	BytesUp       atomic.Uint64
	BytesDown     atomic.Uint64
	ActiveConns   atomic.Int64
	ConnAttempts  atomic.Uint64
	ConnFailures  atomic.Uint64
	StartTime     time.Time
	mu            sync.RWMutex
	trafficPoints []trafficPoint
}

type trafficPoint struct {
	T time.Time
	Up, Down uint64
}

func NewStats() *Stats {
	return &Stats{StartTime: time.Now()}
}

func (s *Stats) AddRelayBytes(up, down uint64) {
	s.BytesUp.Add(up)
	s.BytesDown.Add(down)
}

func (s *Stats) SnapshotTrafficRing(maxPoints int) (points []trafficPoint) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.trafficPoints) == 0 {
		return nil
	}
	n := len(s.trafficPoints)
	if n > maxPoints {
		points = append(points, s.trafficPoints[n-maxPoints:]...)
	} else {
		points = append(points, s.trafficPoints...)
	}
	return points
}

func (s *Stats) TickTrafficSample() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trafficPoints = append(s.trafficPoints, trafficPoint{
		T:    time.Now(),
		Up:   s.BytesUp.Load(),
		Down: s.BytesDown.Load(),
	})
	const maxKeep = 360
	if len(s.trafficPoints) > maxKeep {
		s.trafficPoints = s.trafficPoints[len(s.trafficPoints)-maxKeep:]
	}
}
