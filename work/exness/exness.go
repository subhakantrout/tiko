// Package exness signs requests to Exness's Trader API 1.0.2 and finds the
// account's Access Point, for the market data (package market) and the
// trading (package trading) that both read the one account.
//
// Every request carries six headers: EXN-API-KEY, EXN-IDEMPOTENCY-KEY,
// EXN-TIMESTAMP, EXN-SIGN-VERSION (1), EXN-DATA, a base64url JSON payload of
// the key, the idempotency key, the time, the version, the method, the path
// with its query and the body's SHA-256, and EXN-SIGN, the payload's Ed25519
// signature. Reads send an empty idempotency key; writes a fresh one.
package exness

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"candle/lang"
)

// Credentials are an Exness trading account's: the Gateway host Key
// Management shows, the account's number, the API key and its signing key
// (Exness's 128 hex digits, or a PKCS#8 PEM Ed25519 key).
type Credentials struct {
	Gateway, AccountID, APIKey, Secret string
}

// Ready is whether every field is filled in.
func (c Credentials) Ready() bool {
	return strings.TrimSpace(c.Gateway) != "" && strings.TrimSpace(c.AccountID) != "" && strings.TrimSpace(c.APIKey) != "" && strings.TrimSpace(c.Secret) != ""
}

// Validate tells what is wrong with the credentials, as the user can fix it.
func (c Credentials) Validate() error {
	if !c.Ready() {
		return errors.New(lang.T("Exness needs the Gateway URL, the account ID, the API key and the signing private key"))
	}
	if _, err := strconv.ParseUint(strings.TrimSpace(c.AccountID), 10, 64); err != nil {
		return errors.New(lang.T("The Exness account ID must be digits only"))
	}
	if u, err := url.Parse(strings.TrimSpace(c.Gateway)); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		return errors.New(lang.T("The Exness Gateway must be a URL starting with https://"))
	}
	_, err := ParseKey(c.Secret)
	return err
}

// ParseKey reads the signing key: the 128 hex digits Exness generates (the
// Ed25519 seed, then the public key), or an unencrypted PKCS#8 PEM.
func ParseKey(secret string) (ed25519.PrivateKey, error) {
	s := strings.TrimSpace(secret)
	if strings.Contains(s, "-----BEGIN") {
		block, _ := pem.Decode([]byte(s))
		if block == nil {
			return nil, errors.New(lang.T("The Exness private key is not a valid PEM"))
		}
		k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, errors.New(lang.T("The Exness private key is not a valid PEM"))
		}
		key, ok := k.(ed25519.PrivateKey)
		if !ok {
			return nil, errors.New(lang.T("The Exness private key must be an Ed25519 key"))
		}
		return key, nil
	}
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != ed25519.PrivateKeySize {
		return nil, errors.New(lang.T("The Exness private key must be 128 hex digits or a PKCS#8 PEM"))
	}
	key := ed25519.NewKeyFromSeed(raw[:ed25519.SeedSize])
	if !bytes.Equal(key.Public().(ed25519.PublicKey), raw[ed25519.SeedSize:]) {
		return nil, errors.New(lang.T("The last 32 bytes of the Exness private key do not match its public key"))
	}
	return key, nil
}

var b64 = base64.RawURLEncoding

// payload is what EXN-DATA carries, its fields in the order Exness documents.
type payload struct {
	APIKey         string `json:"api_key"`
	IdempotencyKey string `json:"idempotency_key"`
	Timestamp      int64  `json:"timestamp"`
	SignVersion    int    `json:"sign_version"`
	Method         string `json:"method"`
	Path           string `json:"path"`
	BodyHash       string `json:"body_hash"`
}

// Sign is the six signing headers of a request: path is its path and query
// exactly as sent, body its bytes, idem "" for a read.
func Sign(key ed25519.PrivateKey, apiKey, idem, method, path string, body []byte, ts int64) http.Header {
	sum := sha256.Sum256(body)
	data, _ := json.Marshal(payload{apiKey, idem, ts, 1, strings.ToUpper(method), path, b64.EncodeToString(sum[:])})
	h := http.Header{}
	h.Set("EXN-API-KEY", apiKey)
	h["Exn-Idempotency-Key"] = []string{idem} // sent even when empty, as reads must
	h.Set("EXN-TIMESTAMP", strconv.FormatInt(ts, 10))
	h.Set("EXN-SIGN-VERSION", "1")
	h.Set("EXN-DATA", b64.EncodeToString(data))
	h.Set("EXN-SIGN", b64.EncodeToString(ed25519.Sign(key, data)))
	return h
}

// IdempotencyKey is a fresh key for a write: "ob-" and 24 hex digits, within
// the 5 to 128 characters of [A-Za-z0-9._~-] Exness takes.
func IdempotencyKey() string {
	b := make([]byte, 12)
	rand.Read(b)
	return "ob-" + hex.EncodeToString(b)
}

// Client makes signed requests for one account.
type Client struct {
	HTTP  *http.Client
	Creds Credentials
	Now   func() time.Time // nil: time.Now
	// Urgent sends reads even while a throttle holds them back: those an
	// order waits on. Writes always go out.
	Urgent bool
}

const userAgent = "Tiko"

// subprotocol is the one Exness's streams answer a handshake with; a socket
// that did not offer it is dropped as a protocol violation.
const subprotocol = "exness-ws-protocol"

// accessPoints are the accounts' Access Points by Gateway, account and key:
// discovery is rate limited, so each is asked for once a run.
var accessPoints sync.Map

// throttles are when what Exness throttled may be asked for again: a whole
// host, or one endpoint of it for one key. Every Client shares them, as the
// charts and the account share the limits.
var throttles sync.Map

func (c *Client) endpoint(base, method, path string) string {
	path, _, _ = strings.Cut(path, "?")
	return c.Creds.APIKey + " " + method + " " + base + path
}

// held is the error of a read of an endpoint still throttled, nil when it
// may be sent. Exness asks clients to wait a throttle out, not to retry into it.
func (c *Client) held(base, method, path string) error {
	if c.Urgent || method != http.MethodGet {
		return nil
	}
	for _, key := range []string{base, c.endpoint(base, method, path)} {
		if e, ok := throttles.Load(key); ok && c.now().Before(e.(*Error).RetryAt) {
			return e.(*Error)
		}
	}
	return nil
}

// refused reads an error reply, and notes until when a 429 holds reads back:
// the endpoint for its own quota, else (the platform's, or Cloudflare's 1015
// in front of it) the host.
func (c *Client) refused(base, method, path string, res *http.Response, data []byte) error {
	e := parseError(res.StatusCode, data)
	if e.Status != http.StatusTooManyRequests {
		return e
	}
	key, rest := base, time.Minute
	if e.Name == "REQUEST_RATE_LIMIT" {
		key, rest = c.endpoint(base, method, path), 10*time.Second
	}
	if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
		rest = time.Duration(s) * time.Second
	}
	if at := c.now().Add(rest); at.After(e.RetryAt) {
		e.RetryAt = at
	}
	throttles.Store(key, e)
	return e
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) key() (ed25519.PrivateKey, error) {
	if err := c.Creds.Validate(); err != nil {
		return nil, err
	}
	return ParseKey(c.Creds.Secret)
}

// AccessPoint is the account's REST base URL, found through the Gateway the
// first time and kept.
func (c *Client) AccessPoint(ctx context.Context) (string, error) {
	gateway := strings.TrimRight(strings.TrimSpace(c.Creds.Gateway), "/")
	account := strings.TrimSpace(c.Creds.AccountID)
	cacheKey := gateway + "|" + account + "|" + c.Creds.APIKey
	if ap, ok := accessPoints.Load(cacheKey); ok {
		return ap.(string), nil
	}
	body, err := c.send(ctx, gateway, http.MethodGet, "/v1/trading/access-point?account_id="+url.QueryEscape(account), nil, "")
	if err != nil {
		return "", err
	}
	var got struct {
		AccessPoint string `json:"access_point"`
	}
	if json.Unmarshal(body, &got) != nil || got.AccessPoint == "" {
		return "", errors.New(lang.T("The Exness Gateway returned no Access Point"))
	}
	ap := strings.TrimRight(got.AccessPoint, "/")
	accessPoints.Store(cacheKey, ap)
	return ap, nil
}

// Do sends a signed request to the account's Access Point: path holds the
// query, body is marshaled to JSON when not nil, idem is "" for a read. It
// answers the body of a 2xx reply, or an *Error.
func (c *Client) Do(ctx context.Context, method, path string, body any, idem string) ([]byte, error) {
	ap, err := c.AccessPoint(ctx)
	if err != nil {
		return nil, err
	}
	var raw []byte
	if body != nil {
		if raw, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	return c.send(ctx, ap, method, path, raw, idem)
}

// Account is the path of the account's own resource under prefix, as
// "/v1/trading/accounts/123/" + rest.
func (c *Client) Account(prefix, rest string) string {
	return prefix + "/accounts/" + url.PathEscape(strings.TrimSpace(c.Creds.AccountID)) + rest
}

func (c *Client) send(ctx context.Context, base, method, path string, body []byte, idem string) ([]byte, error) {
	key, err := c.key()
	if err != nil {
		return nil, err
	}
	if err := c.held(base, method, path); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range Sign(key, c.Creds.APIKey, idem, method, path, body, c.now().UnixMilli()) {
		req.Header[k] = v
	}
	req.Header.Set("User-Agent", userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 != 2 {
		return nil, c.refused(base, method, path, res, data)
	}
	return data, nil
}

// Dial opens a signed WebSocket to the account's Access Point at path.
func (c *Client) Dial(ctx context.Context, path string) (*websocket.Conn, error) {
	key, err := c.key()
	if err != nil {
		return nil, err
	}
	ap, err := c.AccessPoint(ctx)
	if err != nil {
		return nil, err
	}
	if err := c.held(ap, http.MethodGet, path); err != nil {
		return nil, err
	}
	u := "wss" + strings.TrimPrefix(strings.TrimPrefix(ap, "https"), "http")
	if strings.HasPrefix(ap, "http://") { // a test server
		u = "ws" + strings.TrimPrefix(ap, "http")
	}
	h := Sign(key, c.Creds.APIKey, "", http.MethodGet, path, nil, c.now().UnixMilli())
	h.Set("User-Agent", userAgent)
	conn, res, err := websocket.Dial(ctx, u+path, &websocket.DialOptions{HTTPClient: c.HTTP, HTTPHeader: h, Subprotocols: []string{subprotocol}})
	if err != nil {
		if res != nil && res.Body != nil {
			data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<16))
			return nil, c.refused(ap, http.MethodGet, path, res, data)
		}
		return nil, err
	}
	conn.SetReadLimit(1 << 20)
	return conn, nil
}

// Error is an Exness API error: its public code and name, and the HTTP
// status it came with (0 for an asynchronous result or a WebSocket reply).
type Error struct {
	Status      int
	Code        int
	Name        string
	Description string
	RetryAt     time.Time // when a throttled request may be sent again; zero for other errors
}

func (e *Error) Error() string {
	text := Message(e.Name)
	if text == "" {
		text = e.Description
	}
	if text == "" && e.Status != 0 {
		text = http.StatusText(e.Status)
	}
	if !e.RetryAt.IsZero() {
		if e.Name == "" { // the page of the network in front of the API
			text = Message("SYSTEM_RATE_LIMIT")
		}
		text = lang.F("%s (retry after %s)", text, e.RetryAt.Local().Format("15:04:05"))
	}
	if e.Name == "" {
		return fmt.Sprintf("Exness HTTP %d: %s", e.Status, text)
	}
	return fmt.Sprintf("Exness %s (%d): %s", e.Name, e.Code, text)
}

// parseError reads an error reply: {code, error_message, description}, or
// a page from the network in front of the API.
func parseError(status int, data []byte) *Error {
	var got struct {
		Code         int    `json:"code"`
		ErrorCode    int    `json:"error_code"`
		ErrorMessage string `json:"error_message"`
		Description  string `json:"description"`
		RetryAfter   any    `json:"retry_after"` // AUTH_RATE_LIMIT's, a UTC time
	}
	if json.Unmarshal(data, &got) != nil {
		text := strings.TrimSpace(string(data))
		if len(text) > 200 {
			text = text[:200]
		}
		return &Error{Status: status, Description: text}
	}
	e := &Error{Status: status, Code: max(got.Code, got.ErrorCode), Name: got.ErrorMessage, Description: got.Description}
	if s, ok := got.RetryAfter.(string); ok {
		e.RetryAt, _ = time.Parse(time.RFC3339, s)
	}
	return e
}

// Message is what a public error name means, in the language shown; "" for
// a name this build does not know.
func Message(name string) string {
	if m, ok := messages[name]; ok {
		return lang.T(m)
	}
	return ""
}

// messages are the public error codes of exness-trading.yaml's
// PublicApiErrorCode, by name.
var messages = map[string]string{
	"SYSTEM_RATE_LIMIT":                     "The trading platform is throttling requests; try again later",
	"SYSTEM_TEMPORARY_UNAVAILABLE":          "Exness is temporarily unavailable; try again later",
	"SYSTEM_INTERNAL_ERROR":                 "Exness internal error; try again later or contact Exness Support",
	"AUTH_RATE_LIMIT":                       "Too many requests: the API quota is used up",
	"AUTH_INVALID_API_KEY":                  "The API key is invalid, expired or not for this account",
	"AUTH_INVALID_SIGNATURE":                "Invalid signature: check that the private key belongs to the API key and that this computer's clock is right",
	"AUTH_PERMISSION_DENIED":                "The API key is not allowed for this account, source IP or operation",
	"ACCOUNT_NOT_FOUND":                     "Trading account not found; check the account ID",
	"ACCOUNT_DISABLED":                      "Trading is disabled on the account",
	"ACCOUNT_CLOSE_ONLY":                    "The account is close-only",
	"REQUEST_INVALID":                       "Invalid request",
	"REQUEST_INVALID_PARAMETERS":            "Invalid request parameters",
	"REQUEST_INVALID_PRICE":                 "Invalid price, or more decimals than the instrument allows",
	"REQUEST_INVALID_TIMEFRAME":             "Unsupported candle timeframe",
	"REQUEST_INVALID_TIME_RANGE":            "Invalid candle time range",
	"REQUEST_INVALID_COUNT":                 "Too many candles requested",
	"REQUEST_INVALID_LIMIT":                 "Invalid limit parameter",
	"REQUEST_INVALID_CURSOR":                "Invalid page cursor",
	"REQUEST_INVALID_PRICE_TYPE":            "Invalid price type",
	"REQUEST_INVALID_FILTER_COMBINATION":    "These filters cannot be combined",
	"REQUEST_UNSUPPORTED_MEDIA_TYPE":        "Unsupported request format",
	"REQUEST_METHOD_NOT_ALLOWED":            "Method not allowed",
	"REQUEST_ORDER_NOT_FOUND":               "The order does not exist or can no longer be changed",
	"REQUEST_POSITION_NOT_FOUND":            "The position does not exist or is closed",
	"REQUEST_OPERATION_NOT_FOUND":           "Operation not found (operation status is kept for 24 hours)",
	"REQUEST_RATE_LIMIT":                    "Too many requests: the API quota is used up",
	"MARKET_INSTRUMENT_NOT_FOUND":           "The account has no such instrument",
	"MARKET_TRADE_DISABLED":                 "Trading in this instrument is disabled",
	"MARKET_CLOSE_ONLY":                     "This instrument is close-only",
	"MARKET_SESSION_CLOSED":                 "The instrument's market is closed",
	"MARKET_NO_QUOTES":                      "The instrument has no quotes",
	"TRADING_RULE_INVALID_VOLUME":           "Invalid volume",
	"TRADING_RULE_VOLUME_TOO_SMALL":         "The volume is below the instrument's minimum",
	"TRADING_RULE_VOLUME_TOO_LARGE":         "The volume is above the instrument's maximum",
	"TRADING_RULE_INVALID_VOLUME_STEP":      "The volume does not fit the instrument's volume step",
	"TRADING_RULE_INVALID_REMAINING_VOLUME": "The volume left after the close is invalid",
	"TRADING_RULE_INVALID_PRICE_LEVELS":     "The price, stop loss or take profit is too close to the market or on the wrong side",
	"TRADING_RULE_INSUFFICIENT_MARGIN":      "Insufficient margin",
	"TRADING_RULE_MARGIN_LEVEL_TOO_LOW":     "The margin level is too low",
	"TRADING_RULE_OPERATION_RESTRICTED":     "The account or instrument restricts this operation",
	"TRADING_RULE_TOO_MANY_PENDING_ORDERS":  "Too many pending orders",
	"TRADING_RULE_TOO_MANY_OPEN_POSITIONS":  "Too many open positions",
	"EXECUTION_REQUOTE":                     "The price moved (requote); try again",
	"EXECUTION_REJECTED":                    "Execution rejected",
}
