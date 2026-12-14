package network

import (
	"errors"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	VNCClipboardChunkSize = 32 * 1024
	MaxVNCClipboardSize   = 16 * 1024 * 1024
	maxClipboardChunks    = MaxVNCClipboardSize/VNCClipboardChunkSize + 1
	maxClipboardTransfers = 4
	maxClipboardAssembly  = 32 * 1024 * 1024
	clipboardTransferTTL  = time.Minute
)

// ClipboardItem is the platform-neutral clipboard representation used by VNC.
// Text is stored in Data as UTF-8 and images are PNG encoded.
type ClipboardItem struct {
	Type VncClipboardType
	Name string
	MIME string
	Data []byte
}

// NewVNCClipboardChunks splits a clipboard item into transport-sized frames.
func NewVNCClipboardChunks(transferID uint64, item ClipboardItem) ([]*VncClipboard, error) {
	if err := validateClipboardItem(item); err != nil {
		return nil, err
	}
	type span struct{ start, end int }
	var spans []span
	for start := 0; start < len(item.Data) || len(spans) == 0; {
		end := start + VNCClipboardChunkSize
		if end > len(item.Data) {
			end = len(item.Data)
		}
		if item.Type == VncClipboard_text && end < len(item.Data) {
			for end > start && !utf8.RuneStart(item.Data[end]) {
				end--
			}
		}
		spans = append(spans, span{start: start, end: end})
		start = end
	}
	total := len(spans)
	if total > maxClipboardChunks {
		return nil, errors.New("clipboard item too large")
	}
	chunks := make([]*VncClipboard, 0, total)
	for index, bounds := range spans {
		start, end := bounds.start, bounds.end
		chunk := &VncClipboard{
			Set:        true,
			XType:      item.Type,
			Name:       item.Name,
			Mime:       item.MIME,
			TransferId: transferID,
			ChunkIndex: uint32(index),
			ChunkTotal: uint32(total),
		}
		data := append([]byte(nil), item.Data[start:end]...)
		if item.Type == VncClipboard_text {
			chunk.Payload = &VncClipboard_Data{Data: string(data)}
		} else {
			chunk.Payload = &VncClipboard_BinaryData{BinaryData: data}
		}
		chunks = append(chunks, chunk)
	}
	return chunks, nil
}

func validateClipboardItem(item ClipboardItem) error {
	if len(item.Data) > MaxVNCClipboardSize {
		return errors.New("clipboard item too large")
	}
	switch item.Type {
	case VncClipboard_text:
		if !utf8.Valid(item.Data) {
			return errors.New("clipboard text is not valid UTF-8")
		}
		if item.MIME == "" {
			item.MIME = "text/plain"
		}
	case VncClipboard_image:
		if item.MIME == "" {
			item.MIME = "image/png"
		}
	case VncClipboard_file:
		if item.Name == "" {
			return errors.New("clipboard file name is required")
		}
	default:
		return errors.New("unsupported clipboard type")
	}
	return nil
}

type clipboardTransfer struct {
	item    ClipboardItem
	data    []byte
	total   uint32
	next    uint32
	updated time.Time
}

// VNCClipboardAssembler reassembles fragmented clipboard items. It is safe for
// concurrent use and expires incomplete transfers to avoid unbounded growth.
type VNCClipboardAssembler struct {
	mu        sync.Mutex
	transfers map[uint64]*clipboardTransfer
}

func NewVNCClipboardAssembler() *VNCClipboardAssembler {
	return &VNCClipboardAssembler{transfers: make(map[uint64]*clipboardTransfer)}
}

// Add consumes one frame. A result is returned only after the final chunk.
func (a *VNCClipboardAssembler) Add(chunk *VncClipboard) (ClipboardItem, bool, error) {
	var empty ClipboardItem
	if chunk == nil || !chunk.GetSet() {
		return empty, false, errors.New("invalid clipboard chunk")
	}
	// Legacy single-frame messages have chunk_total == 0.
	total := chunk.GetChunkTotal()
	if total == 0 {
		total = 1
	}
	index := chunk.GetChunkIndex()
	if total > maxClipboardChunks || index >= total {
		return empty, false, errors.New("invalid clipboard chunk metadata")
	}
	data, err := clipboardChunkData(chunk)
	if err != nil {
		return empty, false, err
	}
	item := ClipboardItem{Type: chunk.GetXType(), Name: chunk.GetName(), MIME: chunk.GetMime()}
	if err := validateClipboardItem(item); err != nil {
		return empty, false, err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	for id, transfer := range a.transfers {
		if now.Sub(transfer.updated) > clipboardTransferTTL {
			delete(a.transfers, id)
		}
	}
	transfer := a.transfers[chunk.GetTransferId()]
	if transfer == nil {
		if len(a.transfers) >= maxClipboardTransfers {
			return empty, false, errors.New("too many active clipboard transfers")
		}
		transfer = &clipboardTransfer{item: item, total: total, updated: now}
		a.transfers[chunk.GetTransferId()] = transfer
	}
	if transfer.total != total || transfer.item.Type != item.Type ||
		transfer.item.Name != item.Name || transfer.item.MIME != item.MIME {
		delete(a.transfers, chunk.GetTransferId())
		return empty, false, errors.New("conflicting clipboard transfer")
	}
	totalBytes := uint64(0)
	for _, active := range a.transfers {
		totalBytes += uint64(len(active.data))
	}
	if totalBytes+uint64(len(data)) > maxClipboardAssembly ||
		uint64(len(transfer.data))+uint64(len(data)) > MaxVNCClipboardSize {
		return empty, false, errors.New("clipboard item too large")
	}
	if index != transfer.next {
		return empty, false, errors.New("out-of-order clipboard chunk")
	}
	transfer.next++
	transfer.data = append(transfer.data, data...)
	transfer.updated = now
	if index+1 != total {
		return empty, false, nil
	}
	item.Data = append([]byte(nil), transfer.data...)
	delete(a.transfers, chunk.GetTransferId())
	if item.Type == VncClipboard_text && !utf8.Valid(item.Data) {
		return empty, false, errors.New("clipboard text is not valid UTF-8")
	}
	return item, true, nil
}

func clipboardChunkData(chunk *VncClipboard) ([]byte, error) {
	if chunk.GetXType() == VncClipboard_text {
		return []byte(chunk.GetData()), nil
	}
	if chunk.GetXType() == VncClipboard_image || chunk.GetXType() == VncClipboard_file {
		return append([]byte(nil), chunk.GetBinaryData()...), nil
	}
	return nil, errors.New("unsupported clipboard type")
}
