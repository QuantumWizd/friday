package stocks

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Account connects Friday to the user's Upstox demat account with OAuth.
// It is READ-ONLY: holdings, positions, funds and profile. No order APIs.
//
// Upstox access tokens expire at 3:30 AM IST the next day, so the user logs
// in once per trading day. The token is kept in memory and in
// <dataDir>/upstox_session.json (mode 0600) so a restart keeps the session.
type Account struct {
	apiKey, apiSecret, redirectURL string
	path                           string
	http                           *http.Client

	mu      sync.RWMutex
	session *Session
	states  map[string]time.Time // pending OAuth states (CSRF protection)
}

// Session is a logged-in Upstox session.
type Session struct {
	AccessToken string    `json:"access_token"`
	UserID      string    `json:"user_id"`
	UserName    string    `json:"user_name"`
	Email       string    `json:"email"`
	Broker      string    `json:"broker"`
	IssuedAt    time.Time `json:"issued_at"`
	ExpiresAt   time.Time `json:"expires_at"`
}

// AccountStatus is safe to send to the browser (no token).
type AccountStatus struct {
	Configured  bool      `json:"configured"`
	Connected   bool      `json:"connected"`
	UserID      string    `json:"user_id,omitempty"`
	UserName    string    `json:"user_name,omitempty"`
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
	RedirectURL string    `json:"redirect_url"`
}

var ist = time.FixedZone("IST", 5*3600+1800)

func NewAccount(apiKey, apiSecret, redirectURL, dataDir string) *Account {
	a := &Account{
		apiKey: strings.TrimSpace(apiKey), apiSecret: strings.TrimSpace(apiSecret), redirectURL: redirectURL,
		path:   filepath.Join(dataDir, "upstox_session.json"),
		http:   &http.Client{Timeout: 20 * time.Second},
		states: map[string]time.Time{},
	}
	if b, err := os.ReadFile(a.path); err == nil {
		var s Session
		if json.Unmarshal(b, &s) == nil && s.AccessToken != "" && time.Now().Before(s.ExpiresAt) {
			a.session = &s
		}
	}
	return a
}

func (a *Account) Configured() bool { return a.apiKey != "" && a.apiSecret != "" }

// Token returns the current access token, or "" when not connected/expired.
func (a *Account) Token() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.session == nil || time.Now().After(a.session.ExpiresAt) {
		return ""
	}
	return a.session.AccessToken
}

func (a *Account) Status() AccountStatus {
	st := AccountStatus{Configured: a.Configured(), RedirectURL: a.redirectURL}
	a.mu.RLock()
	defer a.mu.RUnlock()
	if s := a.session; s != nil && time.Now().Before(s.ExpiresAt) {
		st.Connected, st.UserID, st.UserName, st.ExpiresAt = true, s.UserID, s.UserName, s.ExpiresAt
	}
	return st
}

// LoginURL returns the Upstox login page to send the browser to.
func (a *Account) LoginURL() (string, error) {
	if !a.Configured() {
		return "", fmt.Errorf("set UPSTOX_API_KEY and UPSTOX_API_SECRET in .env first")
	}
	b := make([]byte, 16)
	rand.Read(b)
	state := hex.EncodeToString(b)
	a.mu.Lock()
	for k, t := range a.states {
		if time.Since(t) > 15*time.Minute {
			delete(a.states, k)
		}
	}
	a.states[state] = time.Now()
	a.mu.Unlock()
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {a.apiKey},
		"redirect_uri":  {a.redirectURL},
		"state":         {state},
	}
	return "https://api.upstox.com/v2/login/authorization/dialog?" + q.Encode(), nil
}

// Exchange trades the OAuth code for an access token.
func (a *Account) Exchange(ctx context.Context, code, state string) error {
	a.mu.Lock()
	_, ok := a.states[state]
	delete(a.states, state)
	a.mu.Unlock()
	if !ok {
		return fmt.Errorf("login link expired or was not started from Friday — please try Connect again")
	}
	form := url.Values{
		"code":          {code},
		"client_id":     {a.apiKey},
		"client_secret": {a.apiSecret},
		"redirect_uri":  {a.redirectURL},
		"grant_type":    {"authorization_code"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.upstox.com/v2/login/authorization/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("upstox token: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("upstox token HTTP %d: %s", resp.StatusCode, trim(string(body), 300))
	}
	var t struct {
		AccessToken string `json:"access_token"`
		UserID      string `json:"user_id"`
		UserName    string `json:"user_name"`
		Email       string `json:"email"`
		Broker      string `json:"broker"`
	}
	if err := json.Unmarshal(body, &t); err != nil || t.AccessToken == "" {
		return fmt.Errorf("upstox token: unexpected response")
	}
	now := time.Now().In(ist)
	exp := time.Date(now.Year(), now.Month(), now.Day(), 3, 30, 0, 0, ist)
	if !exp.After(now) {
		exp = exp.AddDate(0, 0, 1)
	}
	s := &Session{AccessToken: t.AccessToken, UserID: t.UserID, UserName: t.UserName, Email: t.Email, Broker: t.Broker, IssuedAt: now, ExpiresAt: exp}
	a.mu.Lock()
	a.session = s
	a.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(a.path), 0o700); err == nil {
		b, _ := json.MarshalIndent(s, "", "  ")
		_ = os.WriteFile(a.path, b, 0o600)
	}
	return nil
}

// Disconnect forgets the session locally.
func (a *Account) Disconnect() {
	a.mu.Lock()
	a.session = nil
	a.mu.Unlock()
	_ = os.Remove(a.path)
}

// get calls an authenticated Upstox endpoint and decodes `data` into out.
func (a *Account) get(ctx context.Context, path string, out any) error {
	tok := a.Token()
	if tok == "" {
		return ErrNotConnected
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstoxAPI+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)
	if strings.HasPrefix(path, "/v3/") {
		req.Header.Set("Api-Version", "3.0")
	} else {
		req.Header.Set("Api-Version", "2.0")
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("upstox: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	switch {
	case resp.StatusCode == 401:
		a.Disconnect()
		return ErrNotConnected
	case resp.StatusCode == 423:
		return fmt.Errorf("Upstox funds service is closed between 12:00 AM and 5:30 AM IST")
	case resp.StatusCode != 200:
		return fmt.Errorf("upstox HTTP %d: %s", resp.StatusCode, trim(string(body), 300))
	}
	var env struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return fmt.Errorf("upstox decode: %w", err)
	}
	return json.Unmarshal(env.Data, out)
}

// ErrNotConnected means the user needs to log in to Upstox (again).
var ErrNotConnected = fmt.Errorf("Upstox is not connected — click Connect Upstox and log in")

// Holding is a long-term (delivery) holding in the demat account.
type Holding struct {
	Symbol        string  `json:"symbol"`
	Name          string  `json:"name"`
	ISIN          string  `json:"isin"`
	Quantity      float64 `json:"quantity"`
	AveragePrice  float64 `json:"average_price"`
	LastPrice     float64 `json:"last_price"`
	ClosePrice    float64 `json:"close_price"`
	Invested      float64 `json:"invested"`
	Value         float64 `json:"value"`
	PnL           float64 `json:"pnl"`
	PnLPct        float64 `json:"pnl_pct"`
	DayChange     float64 `json:"day_change"`
	DayChangePct  float64 `json:"day_change_pct"`
	Exchange      string  `json:"exchange"`
	InstrumentKey string  `json:"instrument_key"`
}

func (a *Account) Holdings(ctx context.Context) ([]Holding, error) {
	var rows []struct {
		ISIN          string  `json:"isin"`
		CompanyName   string  `json:"company_name"`
		TradingSymbol string  `json:"trading_symbol"`
		Tradingsymbol string  `json:"tradingsymbol"`
		Quantity      float64 `json:"quantity"`
		AveragePrice  float64 `json:"average_price"`
		LastPrice     float64 `json:"last_price"`
		ClosePrice    float64 `json:"close_price"`
		PnL           float64 `json:"pnl"`
		DayChange     float64 `json:"day_change"`
		DayChangePct  float64 `json:"day_change_percentage"`
		Exchange      string  `json:"exchange"`
		InstrumentTok string  `json:"instrument_token"`
	}
	if err := a.get(ctx, "/v2/portfolio/long-term-holdings", &rows); err != nil {
		return nil, err
	}
	out := make([]Holding, 0, len(rows))
	for _, r := range rows {
		sym := r.TradingSymbol
		if sym == "" {
			sym = r.Tradingsymbol
		}
		h := Holding{Symbol: strings.ToUpper(sym), Name: r.CompanyName, ISIN: r.ISIN, Quantity: r.Quantity,
			AveragePrice: r.AveragePrice, LastPrice: r.LastPrice, ClosePrice: r.ClosePrice, PnL: r.PnL,
			DayChange: r.DayChange, DayChangePct: r.DayChangePct, Exchange: r.Exchange, InstrumentKey: r.InstrumentTok}
		h.Invested = h.AveragePrice * h.Quantity
		h.Value = h.LastPrice * h.Quantity
		if h.PnL == 0 {
			h.PnL = h.Value - h.Invested
		}
		if h.Invested > 0 {
			h.PnLPct = h.PnL / h.Invested * 100
		}
		out = append(out, h)
	}
	return out, nil
}

// Position is an open intraday/short-term position.
type Position struct {
	Symbol       string  `json:"symbol"`
	Exchange     string  `json:"exchange"`
	Product      string  `json:"product"`
	Quantity     float64 `json:"quantity"`
	AveragePrice float64 `json:"average_price"`
	LastPrice    float64 `json:"last_price"`
	PnL          float64 `json:"pnl"`
	Realised     float64 `json:"realised"`
	Unrealised   float64 `json:"unrealised"`
}

func (a *Account) Positions(ctx context.Context) ([]Position, error) {
	var rows []struct {
		TradingSymbol string  `json:"trading_symbol"`
		Tradingsymbol string  `json:"tradingsymbol"`
		Exchange      string  `json:"exchange"`
		Product       string  `json:"product"`
		Quantity      float64 `json:"quantity"`
		AveragePrice  float64 `json:"average_price"`
		LastPrice     float64 `json:"last_price"`
		PnL           float64 `json:"pnl"`
		Realised      float64 `json:"realised"`
		Unrealised    float64 `json:"unrealised"`
	}
	if err := a.get(ctx, "/v2/portfolio/short-term-positions", &rows); err != nil {
		return nil, err
	}
	out := make([]Position, 0, len(rows))
	for _, r := range rows {
		sym := r.TradingSymbol
		if sym == "" {
			sym = r.Tradingsymbol
		}
		out = append(out, Position{Symbol: strings.ToUpper(sym), Exchange: r.Exchange, Product: r.Product, Quantity: r.Quantity,
			AveragePrice: r.AveragePrice, LastPrice: r.LastPrice, PnL: r.PnL, Realised: r.Realised, Unrealised: r.Unrealised})
	}
	return out, nil
}

// Funds summarises money available in the account (Upstox funds API v3).
type Funds struct {
	AvailableToTrade float64 `json:"available_to_trade"`
	Cash             float64 `json:"cash_available"`
	OpeningBalance   float64 `json:"opening_balance"`
	MarginUsed       float64 `json:"margin_used"`
	PledgeAvailable  float64 `json:"pledge_available"`
	UnsettledProfit  float64 `json:"unsettled_profit"`
}

func (a *Account) Funds(ctx context.Context) (*Funds, error) {
	var d struct {
		Available struct {
			Total float64 `json:"total"`
			Cash  struct {
				Total float64 `json:"total"`
				Cash  struct {
					OpeningBalance float64 `json:"opening_balance"`
				} `json:"cash"`
				MarginUsed struct {
					Total float64 `json:"total"`
				} `json:"margin_used"`
			} `json:"cash_available_to_trade"`
			Pledge struct {
				Total float64 `json:"total"`
			} `json:"pledge_available_to_trade"`
		} `json:"available_to_trade"`
		Unavailable struct {
			Cash struct {
				Unsettled struct {
					Today    float64 `json:"todays_profit"`
					Previous float64 `json:"previous_days"`
				} `json:"unsettled_profit"`
			} `json:"cash_unavailable_to_trade"`
		} `json:"unavailable_to_trade"`
	}
	if err := a.get(ctx, "/v3/user/get-funds-and-margin", &d); err != nil {
		return nil, err
	}
	return &Funds{
		AvailableToTrade: d.Available.Total,
		Cash:             d.Available.Cash.Total,
		OpeningBalance:   d.Available.Cash.Cash.OpeningBalance,
		MarginUsed:       d.Available.Cash.MarginUsed.Total,
		PledgeAvailable:  d.Available.Pledge.Total,
		UnsettledProfit:  d.Unavailable.Cash.Unsettled.Today + d.Unavailable.Cash.Unsettled.Previous,
	}, nil
}

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
