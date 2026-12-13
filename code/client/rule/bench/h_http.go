package bench

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/lwch/logging"
	"github.com/lwch/runtime"
	"org.mutantcat.chickreomte/code/client/conn"
	"org.mutantcat.chickreomte/code/network"
)

var (
	errConnectTimeout  = errors.New("benchmark connection timed out")
	errBenchConnClosed = errors.New("benchmark connection closed")
)

func waitConnect(ctx context.Context, ch <-chan *network.Msg, timeout time.Duration) (*network.Msg, error) {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case msg := <-ch:
		if msg == nil {
			return nil, errBenchConnClosed
		}
		return msg, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, errConnectTimeout
	}
}

func (bench *Bench) http(conn *conn.Conn, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, err := runtime.UUID(16, "0123456789abcdef")
	if err != nil {
		logging.Error("failed to generate link_id for bench: %s, err=%v",
			bench.Name, err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	conn.AddLink(id)
	conn.SendConnectReq(id, bench.cfg)
	defer func() {
		conn.SendDisconnect(bench.cfg.Target, id)
		conn.ChanClose(id)
	}()
	ch := conn.ChanRead(id)
	if _, err := waitConnect(r.Context(), ch, bench.timeout); err != nil {
		conn.ChanClose(id)
		status := http.StatusBadGateway
		if errors.Is(err, errConnectTimeout) {
			status = http.StatusGatewayTimeout
		} else if errors.Is(err, context.Canceled) {
			status = http.StatusRequestTimeout
		}
		http.Error(w, err.Error(), status)
		return
	}
	fmt.Fprint(w, id)
}
