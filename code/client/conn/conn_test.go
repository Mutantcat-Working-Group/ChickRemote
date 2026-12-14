package conn

import (
	"context"
	"sync"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/global"
	"org.mutantcat.chickreomte/code/network"
)

func testConn() *Conn {
	return &Conn{
		cfg:          &global.Configure{WriteTimeout: time.Millisecond},
		ctx:          context.Background(),
		read:         make(map[string]chan *network.Msg),
		drop:         make(map[string]time.Time),
		unknownRead:  make(chan *network.Msg, 1),
		onDisconnect: make(chan string, 1),
	}
}

func TestDisconnectClosesLink(t *testing.T) {
	c := testConn()
	c.AddLink("link")
	ch := c.ChanRead("link")
	c.handleLinkedMessage(&network.Msg{XType: network.Msg_disconnect, LinkId: "link"})
	select {
	case <-ch:
	default:
		t.Fatal("disconnect did not unblock link reader")
	}
}

func TestUnknownReadIsClosedForMissingLink(t *testing.T) {
	c := testConn()
	select {
	case <-c.ChanRead("missing"):
	default:
		t.Fatal("missing link would block indefinitely")
	}
}

func TestConcurrentDispatchClose(t *testing.T) {
	for i := 0; i < 100; i++ {
		c := testConn()
		c.AddLink("link")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); c.Requeue("link", &network.Msg{}) }()
		go func() { defer wg.Done(); c.ChanClose("link") }()
		wg.Wait()
	}
}

func TestSlowLinkTimeoutClosesSession(t *testing.T) {
	c := testConn()
	c.cfg.WriteTimeout = time.Millisecond
	c.AddLink("link")
	ch := c.read["link"]
	for i := 0; i < cap(ch); i++ {
		ch <- &network.Msg{}
	}
	if !c.handleLinkedMessage(&network.Msg{XType: network.Msg_vnc_image, LinkId: "link"}) {
		t.Fatal("read loop stopped")
	}
	deadline := time.After(time.Second)
	for {
		select {
		case _, ok := <-ch:
			if !ok {
				return
			}
		case <-deadline:
			t.Fatal("timed-out link was not closed")
		}
	}
}

func TestDisconnectIsHandledDuringDropWindow(t *testing.T) {
	c := testConn()
	c.AddLink("link")
	c.addDrop("link")
	c.handleLinkedMessage(&network.Msg{XType: network.Msg_disconnect, LinkId: "link"})
	select {
	case <-c.ChanRead("link"):
	default:
		t.Fatal("disconnect during drop window did not close the link")
	}
}

func TestAddLinkClearsDropMarker(t *testing.T) {
	c := testConn()
	c.addDrop("link")
	c.AddLink("link")
	c.handleLinkedMessage(&network.Msg{XType: network.Msg_vnc_image, LinkId: "link"})
	select {
	case <-c.ChanRead("link"):
	default:
		t.Fatal("recreated link inherited a stale drop marker")
	}
}

func TestCloseUnblocksFullLinkChannel(t *testing.T) {
	c := testConn()
	c.cfg.WriteTimeout = time.Second
	c.AddLink("link")
	ch := c.read["link"]
	for i := 0; i < cap(ch); i++ {
		ch <- &network.Msg{}
	}

	dispatched := make(chan struct{})
	go func() {
		c.handleLinkedMessage(&network.Msg{XType: network.Msg_vnc_image, LinkId: "link"})
		close(dispatched)
	}()
	time.Sleep(20 * time.Millisecond)
	closed := make(chan struct{})
	go func() {
		c.ChanClose("link")
		close(closed)
	}()

	for name, done := range map[string]<-chan struct{}{"dispatch": dispatched, "close": closed} {
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
			t.Fatalf("%s did not unblock after link close", name)
		}
	}
}
