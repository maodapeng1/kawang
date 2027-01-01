package microsoft

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	autoteamcontract "github.com/dujiao-next/internal/modules/autoteam/contract"
)

// TokenRefresher calls the Microsoft consumer token endpoint.
type TokenRefresher struct {
	HTTPClient   *http.Client
	TokenURL     string
	DisableCalls bool
}

func NewTokenRefresher(disableCalls bool) *TokenRefresher {
	return &TokenRefresher{
		HTTPClient:   &http.Client{Timeout: 15 * time.Second},
		TokenURL:     "https://login.microsoftonline.com/consumers/oauth2/v2.0/token",
		DisableCalls: disableCalls,
	}
}

func (r *TokenRefresher) RefreshMailboxToken(ctx context.Context, clientID, refreshToken string) (*autoteamcontract.MailboxTokenRefreshResult, error) {
	if r.DisableCalls {
		return nil, errors.New("microsoft token refresh disabled")
	}
	clientID = strings.TrimSpace(clientID)
	refreshToken = strings.TrimSpace(refreshToken)
	if clientID == "" || refreshToken == "" {
		return nil, errors.New("missing oauth fields")
	}
	form := url.Values{}
	form.Set("client_id", clientID)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refreshToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := r.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("microsoft token refresh failed: status=%d", resp.StatusCode)
	}
	var payload struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	out := &autoteamcontract.MailboxTokenRefreshResult{
		AccessToken:  strings.TrimSpace(payload.AccessToken),
		RefreshToken: strings.TrimSpace(payload.RefreshToken),
	}
	out.RefreshTokenRotated = out.RefreshToken != "" && out.RefreshToken != refreshToken
	if out.RefreshToken == "" {
		out.RefreshToken = refreshToken
	}
	return out, nil
}