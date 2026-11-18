// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright 2024-2026 CloudSlash Contributors

package notifier

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendMessagePostsJSONToWebhook(t *testing.T) {
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = b
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewSlackClient(srv.URL, "")
	if err := c.SendMessage("hello world"); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(got, &payload); err != nil {
		t.Fatalf("webhook body is not JSON: %v (%s)", err, got)
	}
	if payload["text"] != "hello world" {
		t.Errorf("posted text = %v, want %q", payload["text"], "hello world")
	}
}

func TestSendBudgetAlertPosts(t *testing.T) {
	var got []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := NewSlackClient(srv.URL, "")
	if err := c.SendBudgetAlert(1200, 30); err != nil {
		t.Fatalf("SendBudgetAlert: %v", err)
	}
	if len(got) == 0 {
		t.Error("SendBudgetAlert posted an empty body")
	}
}

func TestEmptyWebhookShortCircuits(t *testing.T) {
	c := NewSlackClient("", "")
	if err := c.SendAnalysisReport(SlackSummary{}); err != nil {
		t.Errorf("SendAnalysisReport with no webhook = %v, want nil", err)
	}
	if err := c.SendMessage("x"); err != nil {
		t.Errorf("SendMessage with no webhook = %v, want nil", err)
	}
}

func TestConstructPayloadStatusIcon(t *testing.T) {
	tests := []struct {
		name    string
		savings float64
		want    string
	}{
		{"zero savings - green", 0, "🟢"},
		{"positive savings - yellow", 100, "🟡"},
		{"large savings - red", 5000, "🔴"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewSlackClient("", "")
			payload := c.constructPayload(SlackSummary{TotalSavings: tt.savings})
			blocks := payload["blocks"].([]map[string]interface{})
			header, _ := blocks[0]["text"].(map[string]interface{})["text"].(string)
			if !strings.HasPrefix(header, tt.want) {
				t.Errorf("header %q does not start with %q", header, tt.want)
			}
		})
	}
}

func TestConstructPayloadIncludesChannelWhenSet(t *testing.T) {
	c := NewSlackClient("", "#ops")
	payload := c.constructPayload(SlackSummary{})
	if payload["channel"] != "#ops" {
		t.Errorf("payload[channel] = %v, want %q", payload["channel"], "#ops")
	}
}

func TestConstructPayloadOmitsChannelWhenEmpty(t *testing.T) {
	c := NewSlackClient("", "")
	payload := c.constructPayload(SlackSummary{})
	if _, ok := payload["channel"]; ok {
		t.Error("payload should not include a channel key when none is configured")
	}
}

func TestConstructPayloadHighImpactBlockThreshold(t *testing.T) {
	tests := []struct {
		name    string
		savings float64
		wantLen int
	}{
		{"below threshold", 100, 4}, // header, context, divider, section
		{"above threshold", 600, 5}, // + high-impact section
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewSlackClient("", "")
			blocks := c.constructPayload(SlackSummary{TotalSavings: tt.savings})["blocks"].([]map[string]interface{})
			if len(blocks) != tt.wantLen {
				t.Errorf("blocks len = %d, want %d", len(blocks), tt.wantLen)
			}
		})
	}
}

func TestUpdateWebhookHotSwap(t *testing.T) {
	c := NewSlackClient("old-url", "old-chan")
	c.UpdateWebhook("new-url", "new-chan")

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.WebhookURL != "new-url" {
		t.Errorf("WebhookURL = %q, want %q", c.WebhookURL, "new-url")
	}
	if c.Channel != "new-chan" {
		t.Errorf("Channel = %q, want %q", c.Channel, "new-chan")
	}
}
