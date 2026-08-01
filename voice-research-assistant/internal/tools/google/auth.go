// Package google provides Calendar and Gmail tools for Friday.
// OAuth2 tokens are stored in Postgres so Friday stays authenticated
// across restarts without re-authorising.
package google

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	gcalendar "google.golang.org/api/calendar/v3"
	"google.golang.org/api/gmail/v1"
	"google.golang.org/api/option"
)

// Scopes requested from the user on first OAuth2 sign-in.
var scopes = []string{
	gcalendar.CalendarReadonlyScope,
	gcalendar.CalendarEventsScope,
	gmail.GmailReadonlyScope,
	gmail.GmailSendScope,
	gmail.GmailModifyScope,
}

// Client wraps authenticated Google Calendar and Gmail services.
type Client struct {
	cfg  *oauth2.Config
	pool *pgxpool.Pool
}

// NewClient creates a Google OAuth2 client. clientID and clientSecret come
// from the Google Cloud Console; redirectURL should be http://localhost:8080/auth/google/callback.
func NewClient(pool *pgxpool.Pool, clientID, clientSecret, redirectURL string) *Client {
	cfg := &oauth2.Config{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		Scopes:       scopes,
		Endpoint:     google.Endpoint,
	}
	return &Client{cfg: cfg, pool: pool}
}

// AuthURL returns the URL the user must visit to grant access.
func (c *Client) AuthURL() string {
	return c.cfg.AuthCodeURL("friday-state", oauth2.AccessTypeOffline, oauth2.ApprovalForce)
}

// Exchange trades an auth code for tokens and persists them.
func (c *Client) Exchange(ctx context.Context, code string) error {
	tok, err := c.cfg.Exchange(ctx, code)
	if err != nil {
		return fmt.Errorf("token exchange: %w", err)
	}
	return c.saveToken(ctx, tok)
}

// IsAuthorised returns true if we have a stored token.
func (c *Client) IsAuthorised(ctx context.Context) bool {
	tok, err := c.loadToken(ctx)
	return err == nil && tok != nil
}

// CalendarService returns an authenticated Calendar service, refreshing the token if needed.
func (c *Client) CalendarService(ctx context.Context) (*gcalendar.Service, error) {
	ts, err := c.tokenSource(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := gcalendar.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, fmt.Errorf("calendar service: %w", err)
	}
	return svc, nil
}

// GmailService returns an authenticated Gmail service.
func (c *Client) GmailService(ctx context.Context) (*gmail.Service, error) {
	ts, err := c.tokenSource(ctx)
	if err != nil {
		return nil, err
	}
	svc, err := gmail.NewService(ctx, option.WithTokenSource(ts))
	if err != nil {
		return nil, fmt.Errorf("gmail service: %w", err)
	}
	return svc, nil
}

// tokenSource loads the stored token and wraps it in an auto-refreshing source
// that also persists the new token whenever it is refreshed.
func (c *Client) tokenSource(ctx context.Context) (oauth2.TokenSource, error) {
	tok, err := c.loadToken(ctx)
	if err != nil {
		return nil, fmt.Errorf("not authorised — visit /auth/google first")
	}
	ts := c.cfg.TokenSource(ctx, tok)
	return &persistingTokenSource{base: ts, client: c, ctx: ctx}, nil
}

// persistingTokenSource wraps an oauth2.TokenSource and writes refreshed
// tokens back to Postgres so they survive server restarts.
type persistingTokenSource struct {
	base   oauth2.TokenSource
	client *Client
	ctx    context.Context
}

func (p *persistingTokenSource) Token() (*oauth2.Token, error) {
	tok, err := p.base.Token()
	if err != nil {
		return nil, err
	}
	// Persist in the background — don't block the caller.
	go func() {
		_ = p.client.saveToken(p.ctx, tok)
	}()
	return tok, nil
}

// ── Token persistence ─────────────────────────────────────────────────────────

func (c *Client) saveToken(ctx context.Context, tok *oauth2.Token) error {
	_, err := c.pool.Exec(ctx, `
		INSERT INTO google_tokens (user_id, access_token, refresh_token, token_type, expiry, updated_at)
		VALUES ('owner', $1, $2, $3, $4, NOW())
		ON CONFLICT (user_id) DO UPDATE
		  SET access_token  = EXCLUDED.access_token,
		      refresh_token = CASE WHEN EXCLUDED.refresh_token != '' THEN EXCLUDED.refresh_token ELSE google_tokens.refresh_token END,
		      token_type    = EXCLUDED.token_type,
		      expiry        = EXCLUDED.expiry,
		      updated_at    = NOW()
	`, tok.AccessToken, tok.RefreshToken, tok.TokenType, tok.Expiry)
	return err
}

func (c *Client) loadToken(ctx context.Context) (*oauth2.Token, error) {
	var tok oauth2.Token
	var expiry *time.Time
	err := c.pool.QueryRow(ctx, `
		SELECT access_token, refresh_token, token_type, expiry
		FROM google_tokens WHERE user_id = 'owner'
	`).Scan(&tok.AccessToken, &tok.RefreshToken, &tok.TokenType, &expiry)
	if err != nil {
		return nil, err
	}
	if expiry != nil {
		tok.Expiry = *expiry
	}
	return &tok, nil
}
