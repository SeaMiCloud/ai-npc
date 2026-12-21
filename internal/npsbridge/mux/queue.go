package nps_mux

import (
	"container/list"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

const dequeueBits = 32

// Control frames and stream-open frames retain the original NPS priority.
// Data and stream-close frames share a FIFO so the last bytes precede EOF.
type priorityQueue struct {
	mu          sync.Mutex
	cond        *sync.Cond
	queues      [3]list.List
	size        int
	middleBurst int
	stopped     bool
}

func (q *priorityQueue) New() {
	q.cond = sync.NewCond(&q.mu)
}

func (q *priorityQueue) Push(p *muxPackager) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped || q.size == 4096 {
		return false
	}
	priority := 2
	switch p.flag {
	case muxPingFlag, muxPingReturn:
		priority = 0
	case muxNewConn, muxNewConnOk, muxNewConnFail:
		priority = 1
	}
	q.queues[priority].PushBack(p)
	q.size++
	q.cond.Signal()
	return true
}

func (q *priorityQueue) Pop() *muxPackager {
	q.mu.Lock()
	defer q.mu.Unlock()
	for q.size == 0 && !q.stopped {
		q.cond.Wait()
	}
	if q.stopped {
		return nil
	}
	priority := 2
	switch {
	case q.queues[0].Len() > 0:
		priority = 0
	case q.queues[1].Len() > 0 && (q.middleBurst < 8 || q.queues[2].Len() == 0):
		priority = 1
		q.middleBurst++
	default:
		q.middleBurst = 0
	}
	queue := &q.queues[priority]
	q.size--
	return queue.Remove(queue.Front()).(*muxPackager)
}

func (q *priorityQueue) Stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.stopped = true
	for i := range q.queues {
		queue := &q.queues[i]
		for queue.Len() > 0 {
			queue.Remove(queue.Front()).(*muxPackager).discard()
		}
	}
	q.size = 0
	q.cond.Broadcast()
}

type listElement struct {
	Buf  []byte
	L    uint16
	Part bool
}

func (Self *listElement) Reset() {
	Self.L = 0
	Self.Buf = nil
	Self.Part = false
}

func newListElement(buf []byte, l uint16, part bool) (element *listElement, err error) {
	if uint16(len(buf)) != l {
		err = errors.New("listElement: buf length not match")
		return
	}
	element = listEle.Get()
	element.Buf = buf
	element.L = l
	element.Part = part
	return
}

type receiveWindowQueue struct {
	mu       sync.Mutex
	elements list.List
	length   uint32
	changed  chan struct{}
	stopped  bool
	deadline time.Time
}

func newReceiveWindowQueue() *receiveWindowQueue {
	return &receiveWindowQueue{changed: make(chan struct{})}
}

func (q *receiveWindowQueue) notify() {
	close(q.changed)
	q.changed = make(chan struct{})
}

func (q *receiveWindowQueue) Push(element *listElement) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped || q.length+uint32(element.L) > maxReceiveWindow || q.elements.Len() >= 8192 {
		return false
	}
	q.elements.PushBack(element)
	q.length += uint32(element.L)
	q.notify()
	return true
}

func (q *receiveWindowQueue) Pop() (*listElement, error) {
	for {
		q.mu.Lock()
		if element := q.pop(); element != nil {
			q.mu.Unlock()
			return element, nil
		}
		if q.stopped {
			q.mu.Unlock()
			return nil, io.EOF
		}
		changed, deadline := q.changed, q.deadline
		q.mu.Unlock()

		if deadline.IsZero() {
			<-changed
			continue
		}
		timer := time.NewTimer(time.Until(deadline))
		select {
		case <-changed:
			timer.Stop()
		case <-timer.C:
			return nil, os.ErrDeadlineExceeded
		}
	}
}

func (q *receiveWindowQueue) pop() *listElement {
	if q.elements.Len() == 0 {
		return nil
	}
	element := q.elements.Remove(q.elements.Front()).(*listElement)
	q.length -= uint32(element.L)
	return element
}

func (q *receiveWindowQueue) TryPop() *listElement {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pop()
}

func (q *receiveWindowQueue) Len() uint32 {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.length
}

func (q *receiveWindowQueue) Stop() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.stopped = true
	q.notify()
}

func (q *receiveWindowQueue) SetTimeOut(t time.Time) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.deadline = t
	q.notify()
}
