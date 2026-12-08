package code

import (
	"context"
	"errors"
	"net/http"
	"time"
)

const (
	maxCodeFragmentSize    = 32 * 1024
	maxCodeRequestBody     = 64 * 1024 * 1024
	maxRequestFragments    = maxCodeRequestBody / maxCodeFragmentSize
	maxConcurrentRequests  = 8
	maxAssemblyBufferBytes = 16 * 1024 * 1024
	requestAssemblyTimeout = 30 * time.Second
)

var (
	errRequestBodyTooLarge = errors.New("code-server request body exceeds 64MiB")
	errCodeRequestNotSent  = errors.New("code-server request fragment was not sent")
)

type codeRequestSender interface {
	SendCodeRequestFragment(to, linkID string, requestID uint64, method, uri string,
		body []byte, header http.Header, bodyIndex, bodyTotal uint32) (uint64, error)
}

type requestAssembly struct {
	total        uint32
	fragments    map[uint32][]byte
	size         int
	lastActivity time.Time
	method       string
	uri          string
	header       http.Header
}

func newRequestAssembly(total uint32) (*requestAssembly, error) {
	if total == 0 || total > maxRequestFragments {
		return nil, errRequestBodyTooLarge
	}
	return &requestAssembly{
		total:        total,
		fragments:    make(map[uint32][]byte, total),
		lastActivity: time.Now(),
	}, nil
}

func (assembly *requestAssembly) add(index uint32, body []byte) error {
	if index >= assembly.total {
		return errors.New("invalid code-server body fragment index")
	}
	if len(body) > maxCodeFragmentSize {
		return errRequestBodyTooLarge
	}
	if _, exists := assembly.fragments[index]; exists {
		return errors.New("duplicate code-server body fragment")
	}
	if assembly.size+len(body) > maxCodeRequestBody {
		return errRequestBodyTooLarge
	}
	assembly.fragments[index] = append([]byte(nil), body...)
	assembly.size += len(body)
	assembly.lastActivity = time.Now()
	return nil
}

func (assembly *requestAssembly) complete() bool {
	return len(assembly.fragments) == int(assembly.total)
}

func (assembly *requestAssembly) bytes() []byte {
	body := make([]byte, 0, assembly.size)
	for index := uint32(0); index < assembly.total; index++ {
		body = append(body, assembly.fragments[index]...)
	}
	return body
}

func (assembly *requestAssembly) expired(now time.Time) bool {
	return now.Sub(assembly.lastActivity) > requestAssemblyTimeout
}

func validAssemblyBufferSize(current, added int) bool {
	return added >= 0 && current >= 0 && added <= maxAssemblyBufferBytes-current
}

func checkRequestBodySize(size int64) error {
	if size > maxCodeRequestBody {
		return errRequestBodyTooLarge
	}
	return nil
}

func splitBody(body []byte) [][]byte {
	if len(body) == 0 {
		return [][]byte{nil}
	}
	parts := make([][]byte, 0, (len(body)+maxCodeFragmentSize-1)/maxCodeFragmentSize)
	for len(body) > 0 {
		n := len(body)
		if n > maxCodeFragmentSize {
			n = maxCodeFragmentSize
		}
		parts = append(parts, body[:n])
		body = body[n:]
	}
	return parts
}

func sendRequestFragments(ctx context.Context, sender codeRequestSender, to, linkID string,
	requestID uint64, method, uri string, body []byte, header http.Header) (uint64, error) {
	parts := splitBody(body)
	total := uint32(len(parts))
	var sent uint64
	for index, part := range parts {
		select {
		case <-ctx.Done():
			return sent, ctx.Err()
		default:
		}
		fragmentMethod, fragmentURI, fragmentHeader := "", "", http.Header(nil)
		if index == 0 {
			fragmentMethod, fragmentURI, fragmentHeader = method, uri, header
		}
		n, err := sender.SendCodeRequestFragment(to, linkID, requestID,
			fragmentMethod, fragmentURI, part, fragmentHeader, uint32(index), total)
		sent += n
		if err != nil {
			return sent, err
		}
		if n == 0 {
			return sent, errCodeRequestNotSent
		}
	}
	return sent, nil
}
