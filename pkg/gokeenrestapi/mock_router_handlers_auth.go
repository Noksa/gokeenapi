package gokeenrestapi

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"golang.org/x/crypto/argon2"
)

type mockHTTPAuth struct {
	mode         string
	password     string
	ndw2Posts    int
	ndw4Finished bool
	getCookies   []string
	sessions     map[string]*authSession
}

type authSession struct {
	combined    string
	salt        []byte
	authMessage string
}

// WithHTTPAuth configures HTTP login negotiation on the shared mock router.
// Modes simulate routers completing x-ndw4, older-only firmware, and error responses.
func WithHTTPAuth(mode, password string) MockRouterOption {
	return func(m *MockRouter) {
		m.httpAuth = &mockHTTPAuth{mode: mode, password: password, sessions: map[string]*authSession{}}
		m.authRealm = "Keenetic Giga"
		m.authChallenge = "challenge-token"
		m.monitoringLogin = "admin"
		m.monitoringPassword = password
	}
}

func (m *MockRouter) handleHTTPAuth(w http.ResponseWriter, req *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.httpAuth
	switch req.Method {
	case http.MethodGet:
		r.getCookies = append(r.getCookies, req.Header.Get("Cookie"))
		m.sessionCookie = fmt.Sprintf("session=fresh-%d", len(r.getCookies))
		w.Header().Set("Set-Cookie", m.sessionCookie+"; Path=/")
		w.Header().Set("X-Ndm-Realm", "Keenetic Giga")
		w.Header().Set("X-Ndm-Challenge", "challenge-token")
		if r.mode != "ndw2" {
			w.Header().Add("WWW-Authenticate", `x-ndw4-interactive endpoint="/auth"`)
		}
		w.Header().Add("WWW-Authenticate", `x-ndw2-interactive realm="Keenetic Giga" challenge="challenge-token"`)
		w.WriteHeader(http.StatusUnauthorized)
	case http.MethodPost:
		body, _ := io.ReadAll(req.Body)
		var payload map[string]string
		_ = json.Unmarshal(body, &payload)
		cookie, _ := req.Cookie("session")
		if payload["password"] != "" {
			r.ndw2Posts++
			if payload["password"] == ndw2Password("admin", r.password, "Keenetic Giga", "challenge-token") && req.Header.Get("Cookie") == m.sessionCookie {
				m.monitoringAuthenticated = true
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if payload["proof"] == "" && payload["signature-proof"] == "" {
			switch r.mode {
			case "invalid-base64":
				w.Header().Set("X-Ndm-Data", "%%%")
				w.WriteHeader(http.StatusUnauthorized)
				return
			case "invalid-json":
				w.Header().Set("X-Ndm-Data", base64.StdEncoding.EncodeToString([]byte("{")))
				w.WriteHeader(http.StatusUnauthorized)
				return
			case "server-error":
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if r.mode == "fallback" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.mode == "rejected" {
				writeNDW4(w, map[string]string{"e": "unknown login"})
				return
			}
			session := r.startNDW4(payload["nonce"])
			r.sessions[cookieValue(cookie)] = session
			writeNDW4(w, map[string]any{"salt": base64.StdEncoding.EncodeToString(session.salt), "nonce": session.combined, "iter": 1, "memcost": 8})
			return
		}
		session := r.sessions[cookieValue(cookie)]
		if session == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if payload["signature-proof"] != "" {
			if r.mode == "final-error" {
				raw, _ := json.Marshal(map[string]string{"e": "login rejected"})
				w.Header().Set("X-Ndm-Data", base64.StdEncoding.EncodeToString(raw))
				w.WriteHeader(http.StatusOK)
				return
			}
			salted := argon2.IDKey([]byte(r.password), session.salt, 1, 8, 1, 64)
			clientKey := hmacSHA3(salted, "NDW4 Interactive Client Key")
			serverKey := hmacSHA3(salted, "NDW4 Interactive Server Key")
			signature := base64.StdEncoding.EncodeToString(hmacSHA3(serverKey, session.authMessage))
			message := session.authMessage + ";signature4=" + signature
			if payload["nonce"] != session.combined || !hmac.Equal(decodeProof(payload["signature-proof"], clientKey), hmacSHA3(sha3Sum(clientKey), message)) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			m.monitoringAuthenticated = true
			r.ndw4Finished = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"method":"x-ndw4-interactive"}`))
			return
		}
		salted := argon2.IDKey([]byte(r.password), session.salt, 1, 8, 1, 64)
		clientKey := hmacSHA3(salted, "NDW4 Interactive Client Key")
		storedKey := sha3Sum(clientKey)
		serverKey := hmacSHA3(salted, "NDW4 Interactive Server Key")
		if !hmac.Equal(decodeProof(payload["proof"], clientKey), hmacSHA3(storedKey, session.authMessage)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		signature := base64.StdEncoding.EncodeToString(hmacSHA3(serverKey, session.authMessage))
		writeNDW4(w, map[string]string{"signature": signature})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (r *mockHTTPAuth) startNDW4(clientNonce string) *authSession {
	salt := []byte("0123456789abcdef")
	combined := clientNonce + base64.StdEncoding.EncodeToString([]byte("server-nonce!!!!"))
	saltB64 := base64.StdEncoding.EncodeToString(salt)
	return &authSession{
		combined:    combined,
		salt:        salt,
		authMessage: "login1=admin,nonce1=" + clientNonce + ";iter2=1,memcost2=8,nonce2=" + combined + ",salt2=" + saltB64 + ";login3=admin,nonce3=" + combined,
	}
}

func writeNDW4(w http.ResponseWriter, payload any) {
	raw, _ := json.Marshal(payload)
	w.Header().Set("X-Ndm-Data", base64.StdEncoding.EncodeToString(raw))
	w.WriteHeader(http.StatusUnauthorized)
}

func decodeProof(proof string, clientKey []byte) []byte {
	raw, err := base64.StdEncoding.DecodeString(proof)
	if err != nil || len(raw) != len(clientKey) {
		return nil
	}
	out := make([]byte, len(raw))
	for i := range raw {
		out[i] = raw[i] ^ clientKey[i]
	}
	return out
}

func cookieValue(cookie *http.Cookie) string {
	if cookie == nil {
		return ""
	}
	return cookie.Value
}
