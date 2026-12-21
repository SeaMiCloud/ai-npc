package nps_mux

import (
	"errors"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	muxPingFlag uint8 = iota
	muxNewConnOk
	muxNewConnFail
	muxNewMsg
	muxNewMsgPart
	muxMsgSendOk
	muxNewConn
	muxConnClose
	muxPingReturn
	muxPing            int32 = -1
	maximumSegmentSize       = poolSizeWindow
	maximumWindowSize        = 1 << 27 // 1<<31-1 TCP slide window size is very large, we use 128M, reduce memory usage
	// 单连接在途数据上限。窗口仍按实测带宽增长，但不再堆到上百 MB。
	maxReceiveWindow = 4 << 20
)

type Mux struct {
	latency            uint64 // we store latency in bits, but it's float64
	conn               net.Conn
	connMap            *connMap
	newConnCh          chan *conn
	id                 int32
	closeChan          chan struct{}
	closeOnce          sync.Once
	isClose            atomic.Bool
	counter            *latencyCounter
	bw                 *bandwidth
	ready              chan struct{}
	readyOnce          sync.Once
	pingCheckTime      uint32 // we check the ping per 5s
	pingCheckThreshold uint32
	writeQueue         priorityQueue
}

func NewMux(c net.Conn, connType string, pingCheckThreshold int) *Mux {
	var checkThreshold uint32
	if pingCheckThreshold <= 0 {
		if connType == "kcp" {
			checkThreshold = 20
		} else {
			checkThreshold = 60
		}
	} else {
		checkThreshold = uint32(pingCheckThreshold)
	}
	m := &Mux{
		conn:               c,
		connMap:            NewConnMap(),
		id:                 0,
		closeChan:          make(chan struct{}),
		newConnCh:          make(chan *conn, 64),
		bw:                 new(bandwidth),
		ready:              make(chan struct{}),
		pingCheckThreshold: checkThreshold,
		counter:            newLatencyCounter(),
	}
	m.writeQueue.New()
	//read session by flag
	m.readSession()
	//ping
	m.ping()
	m.writeSession()
	return m
}

// IsClose returns whether the mux connection has been closed.
func (s *Mux) IsClose() bool { return s.isClose.Load() }

func (s *Mux) NewConn() (*conn, error) {
	if s.isClose.Load() {
		return nil, errors.New("the mux has closed")
	}
	conn := NewConn(s.getId(), s)
	//it must be Set before send
	if !s.connMap.Set(conn.connId, conn) {
		return nil, net.ErrClosed
	}
	s.sendInfo(muxNewConn, conn.connId, nil)
	//Set a timer timeout 120 second
	timer := time.NewTimer(time.Minute * 2)
	defer timer.Stop()
	select {
	case <-conn.connStatusOkCh:
		return conn, nil
	case <-timer.C:
	case <-conn.connStatusFailCh:
	case <-s.closeChan:
	}
	_ = conn.Close()
	return nil, errors.New("create connection fail，the server refused the connection")
}

func (s *Mux) Ready() <-chan struct{} { return s.ready }
func (s *Mux) Done() <-chan struct{}  { return s.closeChan }

func (s *Mux) Accept() (net.Conn, error) {
	select {
	case <-s.closeChan:
		return nil, net.ErrClosed
	case connection := <-s.newConnCh:
		if s.IsClose() {
			return nil, net.ErrClosed
		}
		return connection, nil
	}
}

func (s *Mux) Addr() net.Addr {
	return s.conn.LocalAddr()
}

func (s *Mux) sendInfo(flag uint8, id int32, data interface{}) {
	if s.isClose.Load() {
		return
	}
	pack := muxPack.Get()
	if err := pack.Set(flag, id, data); err != nil {
		pack.discard()
		_ = s.conn.Close()
		return
	}
	if !s.writeQueue.Push(pack) {
		pack.discard()
		_ = s.conn.Close()
	}
}

func (s *Mux) writeSession() {
	go func() {
		for {
			pack := s.writeQueue.Pop()
			if pack == nil {
				return
			}
			err := pack.Pack(s.conn)
			muxPack.Put(pack)
			if err != nil {
				_ = s.Close()
				return
			}
		}
	}()
}

func (s *Mux) ping() {
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			now, _ := time.Now().UTC().MarshalText()
			s.sendInfo(muxPingFlag, muxPing, now)
			select {
			case <-ticker.C:
				if atomic.AddUint32(&s.pingCheckTime, 1) > s.pingCheckThreshold {
					_ = s.Close()
					return
				}
			case <-s.closeChan:
				return
			}
		}
	}()
}

func (s *Mux) readSession() {
	go func() {
		defer s.Close()
		for !s.IsClose() {
			pack := muxPack.Get()
			s.bw.StartRead()
			n, err := pack.UnPack(s.conn)
			if err != nil {
				muxPack.Put(pack)
				return
			}
			s.bw.SetCopySize(n)
			atomic.StoreUint32(&s.pingCheckTime, 0)
			s.handleFrame(pack)
			if pack.content != nil {
				windowBuff.Put(pack.content)
			}
			muxPack.Put(pack)
		}
	}()
}

func (s *Mux) handleFrame(pack *muxPackager) {
	switch pack.flag {
	case muxNewConn:
		connection := NewConn(pack.id, s)
		if !s.connMap.Set(connection.connId, connection) {
			s.sendInfo(muxNewConnFail, connection.connId, nil)
			return
		}
		select {
		case s.newConnCh <- connection:
			s.sendInfo(muxNewConnOk, connection.connId, nil)
		default:
			s.sendInfo(muxNewConnFail, connection.connId, nil)
			_ = connection.Close()
		}
		return
	case muxPingFlag:
		s.sendInfo(muxPingReturn, muxPing, pack.content)
		return
	case muxPingReturn:
		var sent time.Time
		if sent.UnmarshalText(pack.content) == nil {
			s.readyOnce.Do(func() { close(s.ready) })
			if latency := time.Since(sent).Seconds(); latency > 0 && latency <= 60 {
				atomic.StoreUint64(&s.latency, math.Float64bits(s.counter.Latency(latency)))
			}
		}
		return
	}
	connection, ok := s.connMap.Get(pack.id)
	if !ok || connection.isClose.Load() {
		return
	}
	switch pack.flag {
	case muxNewMsg, muxNewMsgPart:
		if pack.length == 0 {
			return
		}
		err := connection.receiveWindow.Write(pack.content, pack.length, pack.flag == muxNewMsgPart, pack.id)
		if err != nil {
			_ = connection.Close()
		} else {
			pack.content = nil // ownership moved to the receive window
		}
	case muxNewConnOk:
		select {
		case connection.connStatusOkCh <- struct{}{}:
		default:
		}
	case muxNewConnFail:
		select {
		case connection.connStatusFailCh <- struct{}{}:
		default:
		}
	case muxMsgSendOk:
		connection.sendWindow.SetSize(pack.window)
	case muxConnClose:
		connection.closingFlag.Store(true)
		connection.receiveWindow.Stop()
		connection.sendWindow.CloseWindow()
	}
}

func (s *Mux) Close() error {
	s.closeOnce.Do(func() {
		s.isClose.Store(true)
		close(s.closeChan)
		_ = s.conn.Close()
		s.writeQueue.Stop()
		s.connMap.Close()
	})
	return nil
}

// Get New connId as unique flag
func (s *Mux) getId() (id int32) {
	//Avoid going beyond the scope
	if (math.MaxInt32 - atomic.LoadInt32(&s.id)) < 10000 {
		atomic.StoreInt32(&s.id, 0)
	}
	id = atomic.AddInt32(&s.id, 1)
	if _, ok := s.connMap.Get(id); ok {
		return s.getId()
	}
	return
}

type bandwidth struct {
	readBandwidth uint64 // store in bits, but it's float64
	readStart     time.Time
	lastReadStart time.Time
	bufLength     uint32
	calcThreshold uint32
}

func (Self *bandwidth) StartRead() {
	if Self.readStart.IsZero() {
		Self.readStart = time.Now()
	}
	if Self.bufLength >= Self.calcThreshold {
		Self.lastReadStart, Self.readStart = Self.readStart, time.Now()
		Self.calcBandWidth()
	}
}

func (Self *bandwidth) SetCopySize(n uint16) {
	Self.bufLength += uint32(n)
}

func (Self *bandwidth) calcBandWidth() {
	t := Self.readStart.Sub(Self.lastReadStart)
	const bufferSize = 5 << 20

	if Self.bufLength >= uint32(bufferSize) {
		atomic.StoreUint64(&Self.readBandwidth, math.Float64bits(float64(Self.bufLength)/t.Seconds()))
		// calculate the whole socket buffer, the time meaning to fill the buffer
	} else {
		Self.calcThreshold = uint32(bufferSize)
	}
	// socket buffer size is bigger than bufLength, so we don't calculate it
	Self.bufLength = 0
}

func (Self *bandwidth) Get() (bw float64) {
	// The zero value, 0 for numeric types
	bw = math.Float64frombits(atomic.LoadUint64(&Self.readBandwidth))
	if bw <= 0 {
		bw = 0
	}
	return
}

const counterBits = 4
const counterMask = 1<<counterBits - 1

func newLatencyCounter() *latencyCounter {
	return &latencyCounter{
		buf:     make([]float64, 1<<counterBits, 1<<counterBits),
		headMin: 0,
	}
}

type latencyCounter struct {
	buf []float64 //buf is a fixed length ring buffer,
	// if buffer is full, New value will replace the oldest one.
	headMin uint8 //head indicate the head in ring buffer,
	// in meaning, slot in list will be replaced;
	// min indicate this slot value is minimal in list.

	// we delineate the effective range with three times the minimum latency
	// average of effective latency for all current data as a mux latency
}

func (Self *latencyCounter) unpack(idxs uint8) (head, min uint8) {
	head = (idxs >> counterBits) & counterMask
	// we Set head is 4 bits
	min = idxs & counterMask
	return
}

func (Self *latencyCounter) pack(head, min uint8) uint8 {
	return head<<counterBits |
		min&counterMask
}

func (Self *latencyCounter) add(value float64) {
	head, min := Self.unpack(Self.headMin)
	Self.buf[head] = value
	if head == min {
		min = Self.minimal()
		//if head equals min, means the min slot already be replaced,
		// so we need to find another minimal value in the list,
		// and change the min indicator
	}
	if Self.buf[min] > value {
		min = head
	}
	head++
	Self.headMin = Self.pack(head, min)
}

func (Self *latencyCounter) minimal() (min uint8) {
	var val float64
	var i uint8
	for i = 0; i < counterMask; i++ {
		if Self.buf[i] > 0 {
			if val > Self.buf[i] {
				val = Self.buf[i]
				min = i
			}
		}
	}
	return
}

func (Self *latencyCounter) Latency(value float64) (latency float64) {
	Self.add(value)
	latency = Self.countSuccess()
	return
}

const lossRatio = 3

func (Self *latencyCounter) countSuccess() (successRate float64) {
	var i, success uint8
	_, min := Self.unpack(Self.headMin)
	for i = 0; i < counterMask; i++ {
		if Self.buf[i] <= lossRatio*Self.buf[min] && Self.buf[i] > 0 {
			success++
			successRate += Self.buf[i]
		}
	}
	// counting all the data in the ring buf, except zero
	successRate = successRate / float64(success)
	return
}
