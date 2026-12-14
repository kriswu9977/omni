package sshx

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
)

// TransferState represents a file upload/download status (F-SH-10).
type TransferState int32

const (
	TransferQueued TransferState = iota
	TransferRunning
	TransferDone
	TransferFailed
	TransferCanceled
)

func (s TransferState) String() string {
	switch s {
	case TransferQueued:
		return "排队中"
	case TransferRunning:
		return "传输中"
	case TransferDone:
		return "已完成"
	case TransferFailed:
		return "失败"
	case TransferCanceled:
		return "已取消"
	default:
		return ""
	}
}

// Transfer tracks a single SFTP upload or download (§4.16).
type Transfer struct {
	ID     string
	Host   string
	Up     bool
	Name   string
	Local  string
	Remote string
	Size   atomic.Int64
	Done   atomic.Int64
	State  atomic.Int32
	Err    string
	cancel context.CancelFunc
}

func (t *Transfer) Percent() float32 {
	sz := t.Size.Load()
	if sz <= 0 {
		if TransferState(t.State.Load()) == TransferDone {
			return 100
		}
		return 0
	}
	p := float32(t.Done.Load()) * 100 / float32(sz)
	if p > 100 {
		return 100
	}
	return p
}

func (t *Transfer) Cancel() {
	if t.cancel != nil {
		t.cancel()
	}
	t.State.Store(int32(TransferCanceled))
}

// Queue manages concurrent SFTP transfers with bounded parallelism.
type Queue struct {
	mu     sync.Mutex
	items  []*Transfer
	slots  chan struct{}
	notify func()
}

func NewQueue(concurrency int, notify func()) *Queue {
	if concurrency <= 0 {
		concurrency = 3
	}
	return &Queue{
		slots:  make(chan struct{}, concurrency),
		notify: notify,
	}
}

func (q *Queue) Enqueue(t *Transfer) {
	q.mu.Lock()
	q.items = append([]*Transfer{t}, q.items...)
	q.mu.Unlock()
	if q.notify != nil {
		q.notify()
	}
}

func (q *Queue) Items() []*Transfer {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]*Transfer, len(q.items))
	copy(out, q.items)
	return out
}

func (q *Queue) ClearCompleted() {
	q.mu.Lock()
	var kept []*Transfer
	for _, it := range q.items {
		st := TransferState(it.State.Load())
		if st == TransferQueued || st == TransferRunning {
			kept = append(kept, it)
		}
	}
	q.items = kept
	q.mu.Unlock()
	if q.notify != nil {
		q.notify()
	}
}

// CopyWithProgress copies from src to dst updating done atomically.
func CopyWithProgress(ctx context.Context, dst io.Writer, src io.Reader, done *atomic.Int64) error {
	buf := make([]byte, 32*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return werr
			}
			done.Add(int64(n))
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// ModeToRWX converts a Unix permission octal (e.g. 0644) and entry kind to "-rw-r--r--".
func ModeToRWX(isDir, isLink bool, octal int) string {
	prefix := "-"
	if isDir {
		prefix = "d"
	} else if isLink {
		prefix = "l"
	}
	triplet := func(v int) string {
		r, w, x := "-", "-", "-"
		if v&4 != 0 {
			r = "r"
		}
		if v&2 != 0 {
			w = "w"
		}
		if v&1 != 0 {
			x = "x"
		}
		return r + w + x
	}
	return prefix + triplet((octal>>6)&7) + triplet((octal>>3)&7) + triplet(octal&7)
}

// FormatOctal formats Unix permission bits as "0644".
func FormatOctal(octal int) string {
	return fmt.Sprintf("%03o", octal&0o777)
}

// FormatSize formats byte counts cleanly for the SFTP table.
func FormatSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	default:
		return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
	}
}
