package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

type Session struct {
	ID            string
	LoggedIn      bool
	APIToken      string
	KutPodURL     string
	ActivePodcast string
	CSRFToken     string
	LoginTime     time.Time
	PodcastsCache []PodcastInfo
	CacheTime     time.Time
}

type SessionManager struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	secret   []byte
	ttl      time.Duration
	cookie   string
}

func NewSessionManager(ttl time.Duration) *SessionManager {
	sm := &SessionManager{
		sessions: map[string]*Session{},
		secret:   []byte(randomHex(32)),
		ttl:      ttl,
		cookie:   "kutfast_sid",
	}
	go sm.cleanupLoop()
	return sm
}

func (sm *SessionManager) cleanupLoop() {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		sm.mu.Lock()
		now := time.Now()
		for id, s := range sm.sessions {
			if now.Sub(s.LoginTime) > sm.ttl*2 {
				delete(sm.sessions, id)
			}
		}
		sm.mu.Unlock()
	}
}

func (sm *SessionManager) sign(id string) string {
	mac := hmac.New(sha256.New, sm.secret)
	mac.Write([]byte(id))
	return id + "." + hex.EncodeToString(mac.Sum(nil))
}

func (sm *SessionManager) verify(val string) (string, bool) {
	parts := strings.SplitN(val, ".", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "", false
	}
	expected := sm.sign(parts[0])
	if !hmac.Equal([]byte(val), []byte(expected)) {
		return "", false
	}
	return parts[0], true
}

func (sm *SessionManager) GetOrCreate(w http.ResponseWriter, r *http.Request, defaultKutpod, defaultSlug, basePath string) *Session {
	if c, err := r.Cookie(sm.cookie); err == nil {
		if sid, ok := sm.verify(c.Value); ok {
			sm.mu.RLock()
			s, exists := sm.sessions[sid]
			sm.mu.RUnlock()
			if exists {
				if s.LoggedIn && time.Since(s.LoginTime) > sm.ttl {
					sm.Destroy(w, r, basePath)
				} else {
					return s
				}
			}
		}
	}
	return sm.create(w, r, defaultKutpod, defaultSlug, basePath)
}

func (sm *SessionManager) create(w http.ResponseWriter, r *http.Request, defaultKutpod, defaultSlug, basePath string) *Session {
	s := &Session{
		ID:            randomHex(24),
		KutPodURL:     defaultKutpod,
		ActivePodcast: defaultSlug,
		CSRFToken:     randomHex(32),
		LoginTime:     time.Now(),
	}
	sm.mu.Lock()
	sm.sessions[s.ID] = s
	sm.mu.Unlock()
	sm.setCookie(w, r, s.ID, basePath)
	return s
}

func (sm *SessionManager) Regenerate(w http.ResponseWriter, r *http.Request, old *Session, basePath string) *Session {
	sm.mu.Lock()
	delete(sm.sessions, old.ID)
	old.ID = randomHex(24)
	old.CSRFToken = randomHex(32)
	old.LoginTime = time.Now()
	sm.sessions[old.ID] = old
	sm.mu.Unlock()
	sm.setCookie(w, r, old.ID, basePath)
	return old
}

func (sm *SessionManager) Destroy(w http.ResponseWriter, r *http.Request, basePath string) {
	if c, err := r.Cookie(sm.cookie); err == nil {
		if sid, ok := sm.verify(c.Value); ok {
			sm.mu.Lock()
			delete(sm.sessions, sid)
			sm.mu.Unlock()
		}
	}
	p := basePath + "/"
	if basePath == "" {
		p = "/"
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sm.cookie,
		Value:    "",
		Path:     p,
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
}

func (sm *SessionManager) setCookie(w http.ResponseWriter, r *http.Request, sid, basePath string) {
	p := basePath + "/"
	if basePath == "" {
		p = "/"
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sm.cookie,
		Value:    sm.sign(sid),
		Path:     p,
		MaxAge:   int(sm.ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isHTTPS(r),
	})
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
