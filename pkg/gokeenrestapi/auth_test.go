package gokeenrestapi

import (
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"

	"github.com/go-resty/resty/v2"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/crypto/argon2"
)

var _ = Describe("Keenetic HTTP login", func() {
	AfterEach(CleanupTestConfig)

	It("finishes x-ndw4 and does not send the old proof", func() {
		router := newAuthRouter("ndw4", "password")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		SetupTestConfig(server.URL)

		Expect(Common.performAuth(resty.New().SetBaseURL(server.URL))).To(Succeed())
		Expect(router.ndw2Posts).To(BeZero())
		Expect(router.ndw4Finished).To(BeTrue())
	})

	It("uses x-ndw2 when x-ndw4 is advertised but does not start", func() {
		router := newAuthRouter("fallback", "password")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		SetupTestConfig(server.URL)

		Expect(Common.performAuth(resty.New().SetBaseURL(server.URL))).To(Succeed())
		Expect(router.ndw2Posts).To(Equal(1))
		Expect(router.ndw4Finished).To(BeFalse())
	})

	It("uses x-ndw2 when the router does not advertise x-ndw4", func() {
		router := newAuthRouter("ndw2", "password")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		SetupTestConfig(server.URL)

		Expect(Common.performAuth(resty.New().SetBaseURL(server.URL))).To(Succeed())
		Expect(router.ndw2Posts).To(Equal(1))
	})

	It("does not retry x-ndw2 when phase 1 returns an error object", func() {
		router := newAuthRouter("rejected", "password")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		SetupTestConfig(server.URL)

		err := Common.performAuth(resty.New().SetBaseURL(server.URL))
		Expect(err).To(MatchError(ContainSubstring("authentication failed")))
		Expect(router.ndw2Posts).To(BeZero())
	})

	It("sends the x-ndw2 fallback with an empty cookie", func() {
		var fallbackCookie *string
		calls := 0
		err := authenticateRouter(context.Background(), "old-session", "admin", "password", func(_ context.Context, method, _ string, body any, cookie string) (*resty.Response, error) {
			calls++
			payload, _ := body.(map[string]string)
			if method == http.MethodGet && calls > 1 {
				seen := cookie
				fallbackCookie = &seen
			}
			rec := httptest.NewRecorder()
			if payload["nonce"] != "" && payload["proof"] == "" {
				rec.WriteHeader(http.StatusUnauthorized)
			} else if method == http.MethodGet {
				http.SetCookie(rec, &http.Cookie{Name: "session", Value: "next"})
				rec.Header().Set("X-Ndm-Realm", "Keenetic Giga")
				rec.Header().Set("X-Ndm-Challenge", "challenge-token")
				rec.Header().Add("WWW-Authenticate", `x-ndw4-interactive endpoint="/auth"`)
				rec.WriteHeader(http.StatusUnauthorized)
			} else if payload["password"] == ndw2Password("admin", "password", "Keenetic Giga", "challenge-token") {
				rec.WriteHeader(http.StatusOK)
			} else {
				rec.WriteHeader(http.StatusUnauthorized)
			}
			res := rec.Result()
			defer res.Body.Close()
			_, _ = io.ReadAll(res.Body)
			return &resty.Response{RawResponse: res}, nil
		}, func(string) error { return nil })
		Expect(err).NotTo(HaveOccurred())
		Expect(fallbackCookie).NotTo(BeNil())
		Expect(*fallbackCookie).To(BeEmpty())
	})

	It("does not retry x-ndw2 after a wrong x-ndw4 proof", func() {
		router := newAuthRouter("ndw4", "other-password")
		server := httptest.NewServer(router)
		DeferCleanup(server.Close)
		SetupTestConfig(server.URL)

		err := Common.performAuth(resty.New().SetBaseURL(server.URL))
		Expect(err).To(MatchError(ContainSubstring("authentication failed")))
		Expect(router.ndw2Posts).To(BeZero())
	})
})

type authRouter struct {
	mu           sync.Mutex
	mode         string
	password     string
	ndw2Posts    int
	ndw4Finished bool
	sessions     map[string]*authSession
}

type authSession struct {
	clientNonce string
	combined    string
	salt        []byte
	authMessage string
	signature   string
}

func newAuthRouter(mode, password string) *authRouter {
	return &authRouter{mode: mode, password: password, sessions: map[string]*authSession{}}
}

func (r *authRouter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "fresh"})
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
			r.mu.Lock()
			r.ndw2Posts++
			r.mu.Unlock()
			if payload["password"] == ndw2Password("admin", "password", "Keenetic Giga", "challenge-token") {
				w.WriteHeader(http.StatusOK)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if payload["proof"] == "" && payload["signature-proof"] == "" {
			if r.mode == "fallback" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			if r.mode == "rejected" {
				writeNDW4(w, map[string]string{"e": "unknown login"})
				return
			}
			session := r.startNDW4(payload["nonce"])
			r.mu.Lock()
			r.sessions[cookieValue(cookie)] = session
			r.mu.Unlock()
			writeNDW4(w, map[string]any{"salt": base64.StdEncoding.EncodeToString(session.salt), "nonce": session.combined, "iter": 1, "memcost": 8})
			return
		}
		r.mu.Lock()
		session := r.sessions[cookieValue(cookie)]
		r.mu.Unlock()
		if session == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if payload["signature-proof"] != "" {
			r.mu.Lock()
			r.ndw4Finished = true
			r.mu.Unlock()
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

func (r *authRouter) startNDW4(clientNonce string) *authSession {
	salt := []byte("0123456789abcdef")
	combined := clientNonce + base64.StdEncoding.EncodeToString([]byte("server-nonce!!!!"))
	saltB64 := base64.StdEncoding.EncodeToString(salt)
	return &authSession{
		clientNonce: clientNonce,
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
