// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package commands

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/DrSkyle/cloudslash/v2/pkg/auth"
	envconfig "github.com/DrSkyle/cloudslash/v2/pkg/config"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"
)

// Palette shared by login/logout output — matches the futureglass aesthetic in root.go.
var (
	loginTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#00FF99"))
	loginDimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#9D8FB0"))
	loginCheckStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#A8E6CF"))
)

// LoginCmd is the entry-point for `cs login`. It orchestrates a browser-based
// OAuth handshake with Horizon so the user never has to paste tokens manually.
var LoginCmd = &cobra.Command{
	Use:   "login",
	Short: "Authenticate with CloudSlash Horizon",
	RunE:  runLogin,
}

// LogoutCmd tears down the local session. Defined here because it is the
// mirror operation to login — keeping them co-located makes the auth flow easy
// to reason about as a unit.
var LogoutCmd = &cobra.Command{
	Use:   "logout",
	Short: "Log out from CloudSlash Horizon",
	RunE:  runLogout,
}

// runLogin drives the three-legged OAuth flow:
//  1. Spin up a local callback server on 127.0.0.1:9876
//  2. Open the Horizon auth page in the system browser with a one-time state token
//  3. Wait for the redirect, extract the JWT, and persist it
func runLogin(cmd *cobra.Command, args []string) error {
	// Use a random state token to defend against CSRF on the loopback callback.
	state, err := randomHex(16)
	if err != nil {
		return fmt.Errorf("could not generate state token: %w", err)
	}

	// done is closed by the callback handler once a token has been saved,
	// letting the main goroutine unblock and print the success message.
	done := make(chan struct{})
	var finish sync.Once

	// callbackErr carries any error surfaced inside the HTTP handler back to
	// the main goroutine — HTTP handlers cannot return errors conventionally.
	var callbackErr error
	var loggedInEmail, loggedInOrg string

	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		// Reject anything that doesn't carry the exact state we issued.
		// This guards against a malicious page opening the callback URL.
		if r.Method != http.MethodPost || r.FormValue("state") != state {
			http.Error(w, "state mismatch", http.StatusBadRequest)
			return
		}

		tokenValue := r.FormValue("token")
		orgID := r.FormValue("org_id")
		if tokenValue == "" || orgID == "" {
			http.Error(w, "token and organization are required", http.StatusBadRequest)
			return
		}
		token := auth.AuthToken{
			AccessToken: tokenValue,
			Email:       r.FormValue("email"),
			OrgID:       orgID,
			ExpiresAt:   tokenExpiry(tokenValue),
		}

		if err := auth.SaveToken(token); err != nil {
			callbackErr = fmt.Errorf("failed to persist token: %w", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			finish.Do(func() { close(done) })
			return
		}

		loggedInEmail = token.Email
		loggedInOrg = token.OrgID

		// Friendly browser page — the user doesn't need to copy anything.
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><body style="font-family:sans-serif;text-align:center;padding:40px"><h2>✓ Authenticated</h2><p>You can close this tab and return to the terminal.</p></body></html>`)

		finish.Do(func() { close(done) })
	})

	// Bind to loopback explicitly so we never accidentally listen on a public interface.
	listener, err := net.Listen("tcp", "127.0.0.1:9876")
	if err != nil {
		return fmt.Errorf("could not start local callback server on :9876: %w", err)
	}

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second, // Slowloris mitigation — see golang-security G112
	}
	go func() {
		// The server will return ErrServerClosed once we call Shutdown — ignore that.
		_ = server.Serve(listener)
	}()

	authURL := fmt.Sprintf(
		"%s/?cli_state=%s&cli_redirect_uri=http%%3A%%2F%%2F127.0.0.1%%3A9876%%2Fcallback",
		envconfig.HorizonAppURL(),
		state,
	)

	fmt.Println(loginTitleStyle.Render("Opening browser for authentication..."))
	fmt.Println(loginDimStyle.Render("If browser doesn't open, visit: " + authURL))

	if err := openBrowser(authURL); err != nil {
		// Non-fatal — the user can still copy-paste the URL from the line above.
		fmt.Fprintln(os.Stderr, loginDimStyle.Render("Could not open browser automatically."))
	}

	// Give the user up to 5 minutes to complete the browser auth flow.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	select {
	case <-done:
		// Shut the local server down cleanly; we no longer need it.
		_ = server.Shutdown(context.Background())

		if callbackErr != nil {
			return callbackErr
		}

		fmt.Printf(
			"%s Logged in as %s (org: %s)\n",
			loginCheckStyle.Render("✓"),
			loginTitleStyle.Render(loggedInEmail),
			loginDimStyle.Render(loggedInOrg),
		)
		return nil

	case <-ctx.Done():
		_ = server.Shutdown(context.Background())
		return fmt.Errorf("login timed out after 5 minutes — please try again")
	}
}

func tokenExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Now()
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Now()
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(payload, &claims) != nil || claims.Exp <= 0 {
		return time.Now()
	}
	return time.Unix(claims.Exp, 0)
}

// runLogout removes the persisted token file. The user's Horizon session on
// the server side remains valid until it naturally expires; this just prevents
// further CLI commands from using the old token without re-authenticating.
func runLogout(cmd *cobra.Command, args []string) error {
	if err := auth.ClearToken(); err != nil {
		return fmt.Errorf("could not remove token: %w", err)
	}
	fmt.Println(loginDimStyle.Render("Logged out."))
	return nil
}

// openBrowser launches the user's default browser on macOS and Linux.
// We deliberately skip Windows support for now because the primary
// CloudSlash deployment target is Unix-like CI/dev environments.
func openBrowser(url string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		// Best-effort on Linux; xdg-open may not be installed in headless envs.
		return exec.Command("xdg-open", url).Start()
	}
}

// randomHex returns n random bytes encoded as a lowercase hex string.
// 16 bytes → 128 bits of entropy, which is well above the CSRF protection threshold.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
