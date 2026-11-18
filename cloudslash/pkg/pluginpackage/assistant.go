package pluginpackage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SuggestPolicy uses the CloudSlash author-assistant HTTP adapter protocol.
// Adapters may connect any model. Only the explicitly supplied draft and request
// are sent; no files, credentials, inventory, or runtime capabilities are exposed.
func SuggestPolicy(ctx context.Context, endpoint, token, request string, draft PolicyDraft) (PolicyDraft, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return PolicyDraft{}, fmt.Errorf("invalid author assistant URL")
	}
	ip := net.ParseIP(u.Hostname())
	loopback := u.Hostname() == "localhost" || (ip != nil && ip.IsLoopback())
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return PolicyDraft{}, fmt.Errorf("author assistant requires HTTPS or local loopback HTTP")
	}
	if strings.TrimSpace(request) == "" || len(request) > 8192 || len(draft.Profile) > 1<<20 || len(draft.Fixtures) > 4<<20 {
		return PolicyDraft{}, fmt.Errorf("invalid or oversized assistant request")
	}
	if err := validateDraftBounds(draft); err != nil {
		return PolicyDraft{}, err
	}
	body, err := json.Marshal(struct {
		SchemaVersion int         `json:"schema_version"`
		Request       string      `json:"request"`
		Draft         PolicyDraft `json:"draft"`
	}{1, request, draft})
	if err != nil {
		return PolicyDraft{}, err
	}
	if len(body) > 6<<20 {
		return PolicyDraft{}, fmt.Errorf("assistant request exceeds 6 MiB encoded limit")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return PolicyDraft{}, fmt.Errorf("cannot create assistant request")
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return PolicyDraft{}, fmt.Errorf("author assistant request failed; check connection or cancellation")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return PolicyDraft{}, fmt.Errorf("author assistant returned HTTP %d", resp.StatusCode)
	}
	const maxResponse = 6 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse {
		return PolicyDraft{}, fmt.Errorf("invalid or oversized assistant response")
	}
	var result PolicyDraft
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return PolicyDraft{}, fmt.Errorf("assistant must return profile and fixtures JSON strings")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return PolicyDraft{}, fmt.Errorf("assistant must return one JSON object")
	}
	if err := validateDraftBounds(result); err != nil {
		return PolicyDraft{}, err
	}
	return result, nil
}
