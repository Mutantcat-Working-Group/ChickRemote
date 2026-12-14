package rule

import (
	"net"
	"strings"
	"testing"
	"time"

	"org.mutantcat.chickreomte/code/client/conn"
)

type managerTestRule struct {
	name    string
	remote  string
	dynamic bool
	manager *Mgr
	links   []Link
}

func (r *managerTestRule) GetName() string     { return r.name }
func (r *managerTestRule) GetPort() uint16     { return 0 }
func (r *managerTestRule) GetTypeName() string { return "shell" }
func (r *managerTestRule) GetRemote() string   { return r.remote }
func (r *managerTestRule) GetTarget() string   { return r.remote }
func (r *managerTestRule) GetLinks() []Link    { return r.links }
func (r *managerTestRule) OnDisconnect(string) {}
func (r *managerTestRule) NewLink(string, string, net.Conn, *conn.Conn) Link {
	return nil
}
func (r *managerTestRule) IsDynamic() bool     { return r.dynamic }
func (r *managerTestRule) SetManager(mgr *Mgr) { r.manager = mgr }

type managerTestLink struct {
	closed bool
}

func (l *managerTestLink) GetID() string                { return "link" }
func (l *managerTestLink) GetBytes() (uint64, uint64)   { return 0, 0 }
func (l *managerTestLink) GetPackets() (uint64, uint64) { return 0, 0 }
func (l *managerTestLink) Close(bool)                   { l.closed = true }

func managerRuleCount(mgr *Mgr) int {
	n := 0
	mgr.Range(func(Rule) { n++ })
	return n
}

func TestMgrCloseAllClosesLinks(t *testing.T) {
	mgr := New()
	link := &managerTestLink{}
	r := &managerTestRule{name: "rule", links: []Link{link}}
	if !mgr.Add(r) {
		t.Fatal("rule rejected")
	}
	mgr.CloseAll()
	if !link.closed {
		t.Fatal("link was not closed during manager cleanup")
	}
}

func TestMgrValidatesNamesAndCapacity(t *testing.T) {
	mgr := New()
	if mgr.Add(&managerTestRule{name: ""}) {
		t.Fatal("empty rule name accepted")
	}
	if mgr.Add(&managerTestRule{name: strings.Repeat("x", MaxRuleNameLen+1)}) {
		t.Fatal("overlong rule name accepted")
	}
	for i := 0; i < MaxRules; i++ {
		if !mgr.Add(&managerTestRule{name: "rule-" + string(rune('a'+i%26)) + "-" + string(rune('a'+i/26))}) {
			t.Fatalf("rule %d rejected before capacity", i)
		}
	}
	if mgr.Add(&managerTestRule{name: "overflow"}) {
		t.Fatal("rule accepted beyond capacity")
	}
}

func TestMgrRejectsDuplicateRule(t *testing.T) {
	mgr := New()
	if !mgr.Add(&managerTestRule{name: "same", remote: "remote"}) {
		t.Fatal("first rule rejected")
	}
	if mgr.Add(&managerTestRule{name: "same", remote: "remote"}) {
		t.Fatal("duplicate rule accepted")
	}
}

func TestMgrTracksDynamicRuleReferencesAndRemovesLastLink(t *testing.T) {
	mgr := New()
	mgr.dynamicTTL = time.Hour
	r := &managerTestRule{name: "dynamic", remote: "remote", dynamic: true}
	if !mgr.Add(r) {
		t.Fatal("dynamic rule rejected")
	}
	if r.manager != mgr {
		t.Fatal("manager was not attached")
	}
	mgr.LinkAdded(r)
	mgr.LinkAdded(r)
	mgr.LinkClosed(r)
	if got := managerRuleCount(mgr); got != 1 {
		t.Fatalf("rule count = %d, want 1 while one link remains", got)
	}
	mgr.LinkClosed(r)
	if got := managerRuleCount(mgr); got != 0 {
		t.Fatalf("rule count = %d, want 0 after last link", got)
	}
}

func TestMgrDynamicRuleTTLAndStaticLifetime(t *testing.T) {
	mgr := New()
	mgr.dynamicTTL = 20 * time.Millisecond
	dynamic := &managerTestRule{name: "dynamic", dynamic: true}
	static := &managerTestRule{name: "static"}
	if !mgr.Add(dynamic) || !mgr.Add(static) {
		t.Fatal("rules rejected")
	}
	mgr.LinkAdded(static)
	mgr.LinkClosed(static)
	// Timer callbacks can be delayed on a loaded CI runner; wait for the
	// expiry instead of assuming it ran within one fixed sleep.
	deadline := time.Now().Add(2 * time.Second)
	for managerRuleCount(mgr) != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := managerRuleCount(mgr); got != 1 {
		t.Fatalf("rule count = %d, want only the static rule", got)
	}
	mgr.Range(func(r Rule) {
		if r.GetName() != "static" {
			t.Fatalf("expired dynamic rule still present: %s", r.GetName())
		}
	})
}

func TestMgrActiveLinkPreventsTTLExpiry(t *testing.T) {
	mgr := New()
	mgr.dynamicTTL = 20 * time.Millisecond
	r := &managerTestRule{name: "dynamic", dynamic: true}
	if !mgr.Add(r) {
		t.Fatal("dynamic rule rejected")
	}
	mgr.LinkAdded(r)
	time.Sleep(50 * time.Millisecond)
	if got := managerRuleCount(mgr); got != 1 {
		t.Fatal("active dynamic rule expired")
	}
	mgr.LinkClosed(r)
	if got := managerRuleCount(mgr); got != 0 {
		t.Fatal("dynamic rule survived its last link closing")
	}
}
