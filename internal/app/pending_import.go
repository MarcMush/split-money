package app

import (
	"crypto/rand"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const pendingImportTTL = 15 * time.Minute

// pendingImports keeps uploaded files that wait for a confirmation, so the
// warning page can import the same file after the user answers.
type pendingImports struct {
	mu    sync.Mutex
	dir   string
	files map[string]time.Time
}

func (p *pendingImports) save(content []byte) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dir == "" {
		dir, err := os.MkdirTemp("", "split-money-import-")
		if err != nil {
			return "", err
		}
		p.dir = dir
	}
	if p.files == nil {
		p.files = make(map[string]time.Time)
	}
	p.dropExpired()

	token := rand.Text()
	if err := os.WriteFile(filepath.Join(p.dir, token), content, 0o600); err != nil {
		return "", err
	}
	p.files[token] = time.Now().Add(pendingImportTTL)
	return token, nil
}

func (p *pendingImports) take(token string) ([]byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	deadline, ok := p.files[token]
	if !ok || time.Now().After(deadline) {
		p.forget(token)
		return nil, false
	}
	content, err := os.ReadFile(filepath.Join(p.dir, token))
	p.forget(token)
	return content, err == nil
}

func (p *pendingImports) discard(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.forget(token)
}

func (p *pendingImports) forget(token string) {
	if p.dir != "" {
		os.Remove(filepath.Join(p.dir, token))
	}
	delete(p.files, token)
}

func (p *pendingImports) dropExpired() {
	now := time.Now()
	for token, deadline := range p.files {
		if now.After(deadline) {
			p.forget(token)
		}
	}
}
