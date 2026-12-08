package rule

import (
	"net"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"org.mutantcat.chickreomte/code/client/conn"
)

const (
	// MaxRuleNameLen bounds remote-controlled rule names.
	MaxRuleNameLen = 64
	// MaxRules bounds the number of configured and dynamic rules.
	MaxRules = 256
	// DynamicRuleTTL bounds how long an unused remote-created rule is retained.
	DynamicRuleTTL = 5 * time.Minute
)

// Link link interface
type Link interface {
	GetID() string
	// GetBytes rx, tx
	GetBytes() (uint64, uint64)
	// GetPackets rx, tx
	GetPackets() (uint64, uint64)
}

// Rule rule interface
type Rule interface {
	GetName() string
	GetPort() uint16
	GetTypeName() string
}

// LinkedRule linked rule interface
type LinkedRule interface {
	NewLink(id, remote string, localConn net.Conn, remoteConn *conn.Conn) Link
	GetRemote() string
	GetTarget() string
	GetLinks() []Link
	OnDisconnect(string)
}

type dynamicRule interface {
	IsDynamic() bool
	SetManager(*Mgr)
}

type ruleState struct {
	rule    Rule
	key     string
	refs    int
	timer   *time.Timer
	dynamic bool
}

// Mgr rule manager
type Mgr struct {
	sync.RWMutex
	rules      []Rule
	states     map[Rule]*ruleState
	keys       map[string]struct{}
	dynamicTTL time.Duration
}

// New new rule manager
func New() *Mgr {
	return &Mgr{
		states:     make(map[Rule]*ruleState),
		keys:       make(map[string]struct{}),
		dynamicTTL: DynamicRuleTTL,
	}
}

// Add adds a rule. It returns false for an invalid name, a duplicate rule, or
// when the rule limit has been reached.
func (mgr *Mgr) Add(rule Rule) bool {
	if rule == nil || !validRuleName(rule.GetName()) {
		return false
	}
	key := ruleKey(rule)
	mgr.Lock()
	defer mgr.Unlock()
	if _, exists := mgr.keys[key]; exists || len(mgr.rules) >= MaxRules {
		return false
	}
	state := &ruleState{rule: rule, key: key}
	if dynamic, ok := rule.(dynamicRule); ok {
		state.dynamic = dynamic.IsDynamic()
		if state.dynamic {
			ttl := mgr.dynamicTTL
			if ttl <= 0 {
				ttl = DynamicRuleTTL
			}
			state.timer = time.AfterFunc(ttl, func() { mgr.expire(state) })
		}
		dynamic.SetManager(mgr)
	}
	mgr.rules = append(mgr.rules, rule)
	mgr.states[rule] = state
	mgr.keys[key] = struct{}{}
	return true
}

// LinkAdded records an active link and suspends the unused-rule TTL.
func (mgr *Mgr) LinkAdded(rule Rule) {
	mgr.Lock()
	defer mgr.Unlock()
	state := mgr.states[rule]
	if state == nil {
		return
	}
	if state.refs == 0 && state.timer != nil {
		state.timer.Stop()
	}
	state.refs++
}

// LinkClosed releases a link. Dynamic rules disappear with their last link.
func (mgr *Mgr) LinkClosed(rule Rule) {
	mgr.Lock()
	defer mgr.Unlock()
	state := mgr.states[rule]
	if state == nil || state.refs == 0 {
		return
	}
	state.refs--
	if state.dynamic && state.refs == 0 {
		mgr.removeLocked(state)
	}
}

func (mgr *Mgr) expire(state *ruleState) {
	mgr.Lock()
	defer mgr.Unlock()
	if mgr.states[state.rule] != state || state.refs != 0 {
		return
	}
	mgr.removeLocked(state)
}

func (mgr *Mgr) removeLocked(state *ruleState) {
	if state.timer != nil {
		state.timer.Stop()
	}
	delete(mgr.states, state.rule)
	delete(mgr.keys, state.key)
	for i, rule := range mgr.rules {
		if rule == state.rule {
			mgr.rules = append(mgr.rules[:i], mgr.rules[i+1:]...)
			break
		}
	}
	if dynamic, ok := state.rule.(dynamicRule); ok {
		dynamic.SetManager(nil)
	}
}

// GetLinked get rule by name
func (mgr *Mgr) GetLinked(name, remote string) LinkedRule {
	mgr.RLock()
	defer mgr.RUnlock()
	for _, r := range mgr.rules {
		lr, ok := r.(LinkedRule)
		if !ok {
			continue
		}
		if r.GetName() == name && lr.GetRemote() == remote {
			return lr
		}
	}
	return nil
}

// Range range rules
func (mgr *Mgr) Range(fn func(Rule)) {
	mgr.RLock()
	defer mgr.RUnlock()
	for _, t := range mgr.rules {
		fn(t)
	}
}

// CloseAll closes every active rule link during process shutdown.
func (mgr *Mgr) CloseAll() {
	var links []interface{ Close(bool) }
	mgr.Range(func(r Rule) {
		if linked, ok := r.(LinkedRule); ok {
			for _, link := range linked.GetLinks() {
				if closer, ok := link.(interface{ Close(bool) }); ok {
					links = append(links, closer)
				}
			}
		}
	})
	for _, link := range links {
		link.Close(true)
	}
}

// OnDisconnect on disconnect message
func (mgr *Mgr) OnDisconnect(id string) {
	var links []LinkedRule
	mgr.Range(func(r Rule) {
		if lr, ok := r.(LinkedRule); ok {
			links = append(links, lr)
		}
	})
	for _, link := range links {
		go link.OnDisconnect(id)
	}
}

func validRuleName(name string) bool {
	if len(name) == 0 || len(name) > MaxRuleNameLen || !utf8.ValidString(name) {
		return false
	}
	if strings.ContainsAny(name, "/\\") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func ruleKey(rule Rule) string {
	remote := ""
	if linked, ok := rule.(LinkedRule); ok {
		remote = linked.GetRemote()
	}
	return rule.GetTypeName() + "\x00" + rule.GetName() + "\x00" + remote
}
