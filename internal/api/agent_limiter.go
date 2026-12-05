package api

import (
	"net"
	"sync"
	"time"
)

type failureWindow struct {
	count   int
	resetAt time.Time
}

type failureLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	all    map[string]failureWindow
}

func newFailureLimiter(limit int, window time.Duration) *failureLimiter {
	return &failureLimiter{limit: limit, window: window, all: map[string]failureWindow{}}
}

// recordFailure 记录一次失败；返回 false 表示已超出窗口限额。
func (l *failureLimiter) recordFailure(key string) bool {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.all) > 1024 {
		for k, w := range l.all {
			if now.After(w.resetAt) {
				delete(l.all, k)
			}
		}
	}
	w := l.all[key]
	if now.After(w.resetAt) {
		w = failureWindow{resetAt: now.Add(l.window)}
	}
	if w.count >= l.limit {
		l.all[key] = w
		return false
	}
	w.count++
	l.all[key] = w
	return true
}

// directIP 只使用 TCP RemoteAddr；认证限流不信任可伪造的转发头。
func directIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return remoteAddr
	}
	return host
}
