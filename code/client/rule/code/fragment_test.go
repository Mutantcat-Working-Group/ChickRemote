package code

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"
)

func TestRequestAssemblyReassemblesOutOfOrderFragments(t *testing.T) {
	assembly, err := newRequestAssembly(3)
	if err != nil {
		t.Fatal(err)
	}
	if err := assembly.add(2, []byte("c")); err != nil {
		t.Fatal(err)
	}
	if err := assembly.add(0, []byte("a")); err != nil {
		t.Fatal(err)
	}
	if assembly.complete() {
		t.Fatal("assembly completed before fragment 1")
	}
	if err := assembly.add(1, []byte("b")); err != nil {
		t.Fatal(err)
	}
	if !assembly.complete() || string(assembly.bytes()) != "abc" {
		t.Fatalf("complete=%v body=%q", assembly.complete(), assembly.bytes())
	}
}

func TestRequestAssemblyRejectsInvalidFragments(t *testing.T) {
	if _, err := newRequestAssembly(0); err == nil {
		t.Fatal("zero fragment total accepted")
	}
	if _, err := newRequestAssembly(maxRequestFragments + 1); err == nil {
		t.Fatal("oversize fragment total accepted")
	}
	assembly, err := newRequestAssembly(2)
	if err != nil {
		t.Fatal(err)
	}
	if err := assembly.add(2, []byte("x")); err == nil {
		t.Fatal("out-of-range fragment index accepted")
	}
	if err := assembly.add(0, make([]byte, maxCodeFragmentSize+1)); err == nil {
		t.Fatal("oversize fragment accepted")
	}
	if err := assembly.add(0, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := assembly.add(0, []byte("y")); err == nil {
		t.Fatal("duplicate fragment accepted")
	}
}

func TestWorkspaceRequestCapacityIsBounded(t *testing.T) {
	ws := &Workspace{}
	for i := 0; i < maxConcurrentRequests; i++ {
		if !ws.reserveRequest() {
			t.Fatalf("request slot %d rejected", i)
		}
	}
	if ws.reserveRequest() {
		t.Fatal("request accepted beyond concurrent limit")
	}
	ws.releaseRequest()
	if !ws.reserveRequest() {
		t.Fatal("request slot was not released")
	}
}

func TestWorkspaceAssemblyBufferBudget(t *testing.T) {
	if !validAssemblyBufferSize(0, maxAssemblyBufferBytes) {
		t.Fatal("exact assembly buffer budget rejected")
	}
	if validAssemblyBufferSize(1, maxAssemblyBufferBytes) {
		t.Fatal("assembly buffer budget bypass accepted")
	}
	if validAssemblyBufferSize(0, -1) {
		t.Fatal("negative assembly size accepted")
	}
}

func TestRequestAssemblyExpires(t *testing.T) {
	assembly, err := newRequestAssembly(1)
	if err != nil {
		t.Fatal(err)
	}
	if assembly.expired(time.Now()) {
		t.Fatal("new assembly expired")
	}
	assembly.lastActivity = time.Now().Add(-2 * requestAssemblyTimeout)
	if !assembly.expired(time.Now()) {
		t.Fatal("idle assembly did not expire")
	}
}

type fragmentSenderCall struct {
	method string
	uri    string
	body   []byte
	header http.Header
	index  uint32
	total  uint32
}

type fakeFragmentSender struct {
	calls  []fragmentSenderCall
	send   uint64
	err    error
	zero   bool
	cancel context.CancelFunc
}

func (f *fakeFragmentSender) SendCodeRequestFragment(_, _ string, _ uint64, method, uri string, body []byte, header http.Header, index, total uint32) (uint64, error) {
	f.calls = append(f.calls, fragmentSenderCall{
		method: method, uri: uri, body: append([]byte(nil), body...),
		header: header.Clone(), index: index, total: total,
	})
	if f.cancel != nil {
		f.cancel()
	}
	if f.zero {
		return 0, f.err
	}
	return f.send, f.err
}

func TestSendRequestFragmentsBodyAndMetadata(t *testing.T) {
	body := make([]byte, maxCodeFragmentSize+1)
	body[0], body[maxCodeFragmentSize] = 'a', 'b'
	header := http.Header{"X-Test": {"value"}}
	sender := &fakeFragmentSender{send: 1}
	n, err := sendRequestFragments(context.Background(), sender, "target", "link", 7,
		http.MethodPost, "/save?x=1", body, header)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(sender.calls) != 2 {
		t.Fatalf("sent=%d calls=%d", n, len(sender.calls))
	}
	first, second := sender.calls[0], sender.calls[1]
	if first.index != 0 || first.total != 2 || first.method != http.MethodPost || first.uri != "/save?x=1" ||
		!reflect.DeepEqual(first.header, header) || len(first.body) != maxCodeFragmentSize || first.body[0] != 'a' {
		t.Fatalf("unexpected first fragment: %+v", first)
	}
	if second.index != 1 || second.total != 2 || second.method != "" || second.uri != "" || second.header != nil ||
		len(second.body) != 1 || second.body[0] != 'b' {
		t.Fatalf("unexpected second fragment: %+v", second)
	}
}

func TestSendRequestFragmentsRejectsSilentSendFailure(t *testing.T) {
	sender := &fakeFragmentSender{zero: true}
	if _, err := sendRequestFragments(context.Background(), sender, "target", "link", 1,
		http.MethodPost, "/", []byte("x"), nil); !errors.Is(err, errCodeRequestNotSent) {
		t.Fatalf("zero-byte send error = %v", err)
	}
	want := errors.New("transport failed")
	sender = &fakeFragmentSender{err: want}
	if _, err := sendRequestFragments(context.Background(), sender, "target", "link", 1,
		http.MethodPost, "/", []byte("x"), nil); !errors.Is(err, want) {
		t.Fatalf("transport error = %v", err)
	}
}

func TestSendRequestFragmentsStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sender := &fakeFragmentSender{send: 1, cancel: cancel}
	body := make([]byte, 2*maxCodeFragmentSize)
	if _, err := sendRequestFragments(ctx, sender, "target", "link", 1,
		http.MethodPost, "/", body, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation error = %v", err)
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sent %d fragments after cancellation", len(sender.calls))
	}
}

type fakeConnectSender struct {
	calls int
	send  uint64
	err   error
}

func (f *fakeConnectSender) SendCodeConnectWithError(_, _ string, _ uint64, _ string, _ http.Header) (uint64, error) {
	f.calls++
	return f.send, f.err
}

func TestSendConnectPropagatesErrorsAndCancellation(t *testing.T) {
	want := errors.New("connect transport failed")
	sender := &fakeConnectSender{err: want}
	if _, err := sendConnect(context.Background(), sender, "target", "link", 1, "/ws", nil); !errors.Is(err, want) {
		t.Fatalf("connect error = %v", err)
	}
	sender = &fakeConnectSender{}
	if _, err := sendConnect(context.Background(), sender, "target", "link", 1, "/ws", nil); !errors.Is(err, errCodeRequestNotSent) {
		t.Fatalf("zero-byte connect error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	sender = &fakeConnectSender{send: 1}
	if _, err := sendConnect(ctx, sender, "target", "link", 1, "/ws", nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error = %v", err)
	}
	if sender.calls != 0 {
		t.Fatal("connect sent after cancellation")
	}
}
