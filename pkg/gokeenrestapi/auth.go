package gokeenrestapi

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha3"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-resty/resty/v2"
	"golang.org/x/crypto/argon2"
)

// errNDW4NotStarted means the router advertised x-ndw4-interactive but did not
// return a challenge. The caller takes a new session and uses x-ndw2.
var errNDW4NotStarted = errors.New("keenetic ndw4 challenge was not started")

// noAuthCookieKey marks one request that must not inherit the cached session cookie.
type noAuthCookieKey struct{}

type keeneticCaller func(ctx context.Context, method, path string, body any, cookie string) (*resty.Response, error)

// authenticateRouter completes the HTTP login a Keenetic router actually finishes.
// KeeneticOS 5.2 advertises both schemes. Some routers accept only x-ndw4 for the
// current password, and some still accept only x-ndw2. A failed x-ndw4 proof is not
// retried with x-ndw2: that would be a second failure.
func authenticateRouter(ctx context.Context, currentCookie, login, password string, call keeneticCaller, remember func(string) error) error {
	response, err := call(ctx, http.MethodGet, "/auth", nil, currentCookie)
	if err != nil {
		return fmt.Errorf("failed to connect to router: %w", err)
	}
	if response == nil {
		return errors.New("no response from router")
	}
	if response.StatusCode() == http.StatusOK || response.StatusCode() == http.StatusCreated || response.StatusCode() == http.StatusAccepted {
		return rememberSession(response, currentCookie, remember)
	}
	if response.StatusCode() != http.StatusUnauthorized {
		return fmt.Errorf("router unavailable (status: %d %s)", response.StatusCode(), response.Status())
	}

	cookie := sessionCookie(response)
	if cookie == "" {
		return errors.New("incomplete router authentication challenge")
	}
	if err := remember(cookie); err != nil {
		return fmt.Errorf("failed to save auth cookie: %w", err)
	}

	if offersNDW4(response.Header()) {
		err := ndw4Login(ctx, call, login, password, cookie, remember)
		if err == nil {
			return nil
		}
		if !errors.Is(err, errNDW4NotStarted) {
			return err
		}
		response, err = call(ctx, http.MethodGet, "/auth", nil, "")
		if err != nil {
			return fmt.Errorf("failed to connect to router: %w", err)
		}
		if response == nil || response.StatusCode() != http.StatusUnauthorized {
			if response == nil {
				return errors.New("no response from router")
			}
			return fmt.Errorf("router unavailable (status: %d %s)", response.StatusCode(), response.Status())
		}
		cookie = sessionCookie(response)
		if cookie == "" {
			return errors.New("incomplete router authentication challenge")
		}
		if err := remember(cookie); err != nil {
			return fmt.Errorf("failed to save auth cookie: %w", err)
		}
	}
	return ndw2Login(ctx, call, login, password, response.Header().Get("X-Ndm-Realm"), response.Header().Get("X-Ndm-Challenge"), cookie)
}

func rememberSession(response *resty.Response, current string, remember func(string) error) error {
	if cookie := sessionCookie(response); cookie != "" {
		return remember(cookie)
	}
	if current != "" {
		return nil
	}
	return nil
}

func offersNDW4(header http.Header) bool {
	for _, value := range header.Values("Www-Authenticate") {
		if strings.Contains(strings.ToLower(value), "x-ndw4-interactive") {
			return true
		}
	}
	return false
}

func sessionCookie(response *resty.Response) string {
	for _, value := range response.Header().Values("Set-Cookie") {
		cookie, _, _ := strings.Cut(value, ";")
		if strings.Contains(cookie, "=") {
			return strings.TrimSpace(cookie)
		}
	}
	return ""
}

func ndw2Login(ctx context.Context, call keeneticCaller, login, password, realm, challenge, cookie string) error {
	if realm == "" || challenge == "" {
		return errors.New("incomplete router authentication challenge")
	}
	response, err := call(ctx, http.MethodPost, "/auth", map[string]string{
		"login":    login,
		"password": ndw2Password(login, password, realm, challenge),
	}, cookie)
	if err != nil {
		return fmt.Errorf("authentication request failed: %w", err)
	}
	if response == nil || response.StatusCode() < 200 || response.StatusCode() >= 300 {
		return errors.New("authentication failed: verify your login and password")
	}
	return nil
}

func ndw2Password(login, password, realm, challenge string) string {
	sum := md5.Sum([]byte(login + ":" + realm + ":" + password)) //nolint:gosec // Keenetic x-ndw2 challenge-response protocol.
	mac := sha256.Sum256([]byte(challenge + hex.EncodeToString(sum[:])))
	return hex.EncodeToString(mac[:])
}

func ndw4Login(ctx context.Context, call keeneticCaller, login, password, cookie string, remember func(string) error) error {
	nonce := make([]byte, 16)
	if _, err := randRead(nonce); err != nil {
		return err
	}
	clientNonce := base64.StdEncoding.EncodeToString(nonce)
	response, err := call(ctx, http.MethodPost, "/auth", map[string]string{"login": login, "nonce": clientNonce}, cookie)
	if err != nil {
		return fmt.Errorf("authentication request failed: %w", err)
	}
	if response == nil {
		return errors.New("no response from router")
	}
	if refreshed := sessionCookie(response); refreshed != "" {
		cookie = refreshed
		if err := remember(cookie); err != nil {
			return fmt.Errorf("failed to save auth cookie: %w", err)
		}
	}
	fields, err := ndw4Data(response)
	if err != nil {
		return err
	}
	if ndw4Rejected(fields) {
		return errors.New("authentication failed: verify your login and password")
	}
	var saltB64, combinedNonce string
	if err := json.Unmarshal(fields["salt"], &saltB64); err != nil {
		return errors.New("authentication failed: verify your login and password")
	}
	if err := json.Unmarshal(fields["nonce"], &combinedNonce); err != nil || !strings.HasPrefix(combinedNonce, clientNonce) {
		return errors.New("authentication failed: verify your login and password")
	}
	iterRaw, iter, ok := ndw4Uint(fields["iter"], 1, 64)
	memRaw, memory, memOK := ndw4Uint(fields["memcost"], 8, 262144)
	if !ok || !memOK {
		return errors.New("authentication failed: verify your login and password")
	}
	salt, err := decodeBase64(saltB64)
	if err != nil || len(salt) != 16 {
		return errors.New("authentication failed: verify your login and password")
	}

	salted := argon2.IDKey([]byte(password), salt, uint32(iter), uint32(memory), 1, 64)
	clientKey := hmacSHA3(salted, "NDW4 Interactive Client Key")
	storedKey := sha3Sum(clientKey)
	serverKey := hmacSHA3(salted, "NDW4 Interactive Server Key")
	authMessage := fmt.Sprintf("login1=%s,nonce1=%s;iter2=%s,memcost2=%s,nonce2=%s,salt2=%s;login3=%s,nonce3=%s",
		login, clientNonce, iterRaw, memRaw, combinedNonce, saltB64, login, combinedNonce)

	response, err = call(ctx, http.MethodPost, "/auth", map[string]string{
		"login": login,
		"nonce": combinedNonce,
		"proof": ndw4Proof(clientKey, storedKey, authMessage),
	}, cookie)
	if err != nil {
		return fmt.Errorf("authentication request failed: %w", err)
	}
	if response == nil {
		return errors.New("no response from router")
	}
	if refreshed := sessionCookie(response); refreshed != "" {
		cookie = refreshed
		if err := remember(cookie); err != nil {
			return fmt.Errorf("failed to save auth cookie: %w", err)
		}
	}
	proofFields, err := ndw4Data(response)
	if err != nil {
		return errors.New("authentication failed: verify your login and password")
	}
	if ndw4Rejected(proofFields) {
		return errors.New("authentication failed: verify your login and password")
	}
	var signatureB64 string
	if err := json.Unmarshal(proofFields["signature"], &signatureB64); err != nil {
		return errors.New("authentication failed: verify your login and password")
	}
	signature, err := decodeBase64(signatureB64)
	if err != nil || !hmac.Equal(signature, hmacSHA3(serverKey, authMessage)) {
		return errors.New("authentication failed: verify your login and password")
	}

	response, err = call(ctx, http.MethodPost, "/auth", map[string]string{
		"login":           login,
		"nonce":           combinedNonce,
		"signature-proof": ndw4Proof(clientKey, storedKey, authMessage+";signature4="+signatureB64),
	}, cookie)
	if err != nil {
		return fmt.Errorf("authentication request failed: %w", err)
	}
	if response == nil || response.StatusCode() < 200 || response.StatusCode() >= 300 {
		return errors.New("authentication failed: verify your login and password")
	}
	if response.Header().Get("X-Ndm-Data") != "" {
		fields, err := ndw4Data(response)
		if err != nil || ndw4Rejected(fields) {
			return errors.New("authentication failed: verify your login and password")
		}
	}
	if refreshed := sessionCookie(response); refreshed != "" {
		if err := remember(refreshed); err != nil {
			return fmt.Errorf("failed to save auth cookie: %w", err)
		}
	}
	return nil
}

func ndw4Rejected(fields map[string]json.RawMessage) bool {
	for _, key := range []string{"error", "e"} {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		var text string
		if err := json.Unmarshal(raw, &text); err != nil || text != "" {
			return true
		}
	}
	return false
}

func ndw4Uint(raw json.RawMessage, min, max uint64) (string, uint32, bool) {
	text := strings.Trim(string(raw), `"`)
	if text == "" {
		return "", 0, false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return "", 0, false
		}
	}
	value, err := strconv.ParseUint(text, 10, 32)
	if err != nil || value < min || value > max {
		return "", 0, false
	}
	return text, uint32(value), true
}

func ndw4Data(response *resty.Response) (map[string]json.RawMessage, error) {
	// Intermediate 401 responses carry the next step of the login handshake.
	if response.StatusCode() != http.StatusUnauthorized && (response.StatusCode() < 200 || response.StatusCode() >= 300) {
		return nil, errors.New("authentication failed: unexpected router response")
	}
	encoded := response.Header().Get("X-Ndm-Data")
	if encoded == "" {
		return nil, errNDW4NotStarted
	}
	raw, err := decodeBase64(encoded)
	if err != nil || len(raw) == 0 {
		return nil, errors.New("invalid router authentication challenge")
	}
	fields := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, errors.New("invalid router authentication challenge")
	}
	return fields, nil
}

func ndw4Proof(clientKey, storedKey []byte, message string) string {
	mac := hmacSHA3(storedKey, message)
	out := make([]byte, len(clientKey))
	for i := range out {
		out[i] = clientKey[i] ^ mac[i]
	}
	return base64.StdEncoding.EncodeToString(out)
}

func hmacSHA3(key []byte, message string) []byte {
	mac := hmac.New(func() hash.Hash { return sha3.New512() }, key)
	_, _ = mac.Write([]byte(message))
	return mac.Sum(nil)
}

func sha3Sum(value []byte) []byte {
	sum := sha3.Sum512(value)
	return sum[:]
}

func decodeBase64(value string) ([]byte, error) {
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil {
		return decoded, nil
	}
	return base64.RawStdEncoding.DecodeString(value)
}

// randRead is replaced in tests that need a fixed client nonce.
var randRead = rand.Read
